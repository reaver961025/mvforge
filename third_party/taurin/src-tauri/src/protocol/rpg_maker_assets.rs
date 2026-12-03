use std::{
    fs, io,
    path::{Component, Path, PathBuf},
};

use tauri::http::{header, HeaderName, HeaderValue, Method, Response, StatusCode};

pub const RPG_MAKER_PROTOCOL_SCHEME: &str = "rpgmv";

pub fn index_url() -> Result<tauri::Url, Box<dyn std::error::Error>> {
    tauri::Url::parse(&format!(
        "{RPG_MAKER_PROTOCOL_SCHEME}://localhost/index.html"
    ))
    .map_err(Into::into)
}

pub fn serve(www_dir: &Path, request: &tauri::http::Request<Vec<u8>>) -> Response<Vec<u8>> {
    if request.method() == Method::OPTIONS {
        return response(StatusCode::NO_CONTENT, "text/plain", Vec::new());
    }

    let Some(path) = resolve_rpg_maker_asset_path(www_dir, request.uri().path()) else {
        return response(
            StatusCode::BAD_REQUEST,
            "text/plain",
            b"invalid RPG Maker asset path".to_vec(),
        );
    };

    match fs::read(&path) {
        Ok(contents) => respond_asset(request, &path, contents),
        Err(error) if error.kind() == io::ErrorKind::NotFound => {
            // mvforge patch: even when a reference was left pointing at the
            // original PNG/JPG (exotic plugin loaders) or uses a different
            // letter case (games authored on Windows), the asset still
            // resolves: try the .avif twin, then a case-insensitive match.
            if let Some((alt_path, contents)) = read_with_image_fallback(&path) {
                return respond_asset(request, &alt_path, contents);
            }
            if request.uri().path() == "/VirtualController.js" {
                return response(
                    StatusCode::OK,
                    "text/javascript; charset=utf-8",
                    b"// Optional RPG Maker mobile controller shim for desktop runtime.\n"
                        .to_vec(),
                );
            }
            response(StatusCode::NOT_FOUND, "text/plain", b"not found".to_vec())
        }
        Err(error) => response(
            StatusCode::INTERNAL_SERVER_ERROR,
            "text/plain",
            format!("failed to read RPG Maker asset: {error}").into_bytes(),
        ),
    }
}

/// Serves asset contents, transcoding AVIF to PNG when the system WebView
/// cannot decode AVIF natively (non-Windows targets only; WebView2/Chromium
/// supports AVIF out of the box).
fn respond_asset(
    request: &tauri::http::Request<Vec<u8>>,
    path: &Path,
    contents: Vec<u8>,
) -> Response<Vec<u8>> {
    let mut mime = content_type(path);
    let contents = if mime == "image/avif" {
        match transcode_avif_to_png(&contents) {
            Ok(png) => {
                mime = "image/png";
                png
            }
            Err(error) => {
                eprintln!(
                    "[taurin] AVIF transcode failed for {}: {error}",
                    path.display()
                );
                contents
            }
        }
    } else {
        contents
    };
    rpg_maker_asset_response(request, mime, contents)
}

/// Tries alternative on-disk names for a missing image reference:
/// the .avif twin first, then any case-insensitive match in the directory.
fn read_with_image_fallback(path: &Path) -> Option<(PathBuf, Vec<u8>)> {
    let ext = path.extension()?.to_str()?.to_ascii_lowercase();
    if !matches!(ext.as_str(), "png" | "jpg" | "jpeg" | "bmp" | "gif" | "webp") {
        return None; // fallback applies to converted images only
    }

    // 1) the AVIF twin with the exact same stem/case
    let twin = path.with_extension("avif");
    if let Ok(contents) = fs::read(&twin) {
        return Some((twin, contents));
    }

    // 2) case-insensitive match in the same directory (Windows-authored games)
    let dir = path.parent()?;
    let wanted = path.file_name()?.to_str()?.to_ascii_lowercase();
    let wanted_avif = {
        let stem = wanted.trim_end_matches(|c: char| c != '.');
        format!("{}avif", stem)
    };
    if let Ok(entries) = fs::read_dir(dir) {
        for entry in entries.flatten() {
            let file_name = entry.file_name();
            let Some(name) = file_name.to_str() else {
                continue;
            };
            let lowered = name.to_ascii_lowercase();
            if lowered == wanted || lowered == wanted_avif {
                if let Ok(contents) = fs::read(entry.path()) {
                    return Some((entry.path(), contents));
                }
            }
        }
    }
    None
}

/// Decodes AVIF bytes and re-encodes them as PNG so the system WebView can
/// display them. Only linked on non-Windows targets (see Cargo.toml).
#[cfg(not(target_os = "windows"))]
fn transcode_avif_to_png(avif: &[u8]) -> Result<Vec<u8>, String> {
    let image = image::load_from_memory(avif).map_err(|error| format!("decode: {error}"))?;
    let mut png = Vec::with_capacity(avif.len().saturating_mul(2));
    image
        .write_to(&mut std::io::Cursor::new(&mut png), image::ImageFormat::Png)
        .map_err(|error| format!("encode: {error}"))?;
    Ok(png)
}

#[cfg(target_os = "windows")]
fn transcode_avif_to_png(_avif: &[u8]) -> Result<Vec<u8>, String> {
    // WebView2 (Chromium) decodes AVIF natively; no transcoding needed.
    Err("AVIF transcode not built on Windows (WebView2 supports AVIF)".to_string())
}

fn resolve_rpg_maker_asset_path(www_dir: &Path, request_path: &str) -> Option<PathBuf> {
    let asset_path = request_path.trim_start_matches('/');
    let asset_path = if asset_path.is_empty() {
        "index.html".to_string()
    } else {
        percent_decode(asset_path)?
    };

    let mut safe_asset_path = PathBuf::new();
    for component in Path::new(&asset_path).components() {
        match component {
            Component::Normal(path) => safe_asset_path.push(path),
            Component::CurDir => {}
            _ => return None,
        }
    }

    Some(www_dir.join(safe_asset_path))
}

fn percent_decode(value: &str) -> Option<String> {
    let bytes = value.as_bytes();
    let mut decoded = Vec::with_capacity(bytes.len());
    let mut index = 0;

    while index < bytes.len() {
        if bytes[index] == b'%' {
            let high = from_hex(*bytes.get(index + 1)?)?;
            let low = from_hex(*bytes.get(index + 2)?)?;
            decoded.push((high << 4) | low);
            index += 3;
        } else {
            decoded.push(bytes[index]);
            index += 1;
        }
    }

    String::from_utf8(decoded).ok()
}

fn from_hex(byte: u8) -> Option<u8> {
    match byte {
        b'0'..=b'9' => Some(byte - b'0'),
        b'a'..=b'f' => Some(byte - b'a' + 10),
        b'A'..=b'F' => Some(byte - b'A' + 10),
        _ => None,
    }
}

fn rpg_maker_asset_response(
    request: &tauri::http::Request<Vec<u8>>,
    content_type: &'static str,
    contents: Vec<u8>,
) -> Response<Vec<u8>> {
    if let Some((start, end)) = request
        .headers()
        .get(header::RANGE)
        .and_then(|range| range.to_str().ok())
        .and_then(|range| parse_range(range, contents.len()))
    {
        let body = contents[start..=end].to_vec();
        return response_with_headers(
            StatusCode::PARTIAL_CONTENT,
            content_type,
            body,
            &[
                (
                    header::CONTENT_RANGE,
                    format!("bytes {start}-{end}/{}", contents.len()),
                ),
                (header::CONTENT_LENGTH, (end - start + 1).to_string()),
            ],
        );
    }

    let content_length = contents.len().to_string();
    response_with_headers(
        StatusCode::OK,
        content_type,
        contents,
        &[(header::CONTENT_LENGTH, content_length)],
    )
}

fn parse_range(range: &str, length: usize) -> Option<(usize, usize)> {
    let range = range.strip_prefix("bytes=")?;
    let (start, end) = range.split_once('-')?;

    if length == 0 {
        return None;
    }

    let start = if start.is_empty() {
        let suffix_length = end.parse::<usize>().ok()?.min(length);
        length - suffix_length
    } else {
        start.parse::<usize>().ok()?
    };
    let end = if end.is_empty() {
        length - 1
    } else {
        end.parse::<usize>().ok()?.min(length - 1)
    };

    (start <= end).then_some((start, end))
}

fn response(status: StatusCode, content_type: &'static str, body: Vec<u8>) -> Response<Vec<u8>> {
    response_with_headers(status, content_type, body, &[])
}

fn response_with_headers(
    status: StatusCode,
    content_type: &'static str,
    body: Vec<u8>,
    headers: &[(HeaderName, String)],
) -> Response<Vec<u8>> {
    let mut builder = Response::builder()
        .status(status)
        .header(header::CONTENT_TYPE, content_type)
        .header(
            header::ACCESS_CONTROL_ALLOW_ORIGIN,
            HeaderValue::from_static("*"),
        )
        .header(
            header::ACCESS_CONTROL_ALLOW_METHODS,
            HeaderValue::from_static("GET, OPTIONS"),
        )
        .header(
            header::ACCESS_CONTROL_ALLOW_HEADERS,
            HeaderValue::from_static("*"),
        )
        .header(header::ACCEPT_RANGES, HeaderValue::from_static("bytes"));

    for (name, value) in headers {
        builder = builder.header(name, value);
    }

    builder
        .body(body)
        .expect("failed to build RPG Maker asset response")
}

fn content_type(path: &Path) -> &'static str {
    match path.extension().and_then(|extension| extension.to_str()) {
        Some("html") => "text/html; charset=utf-8",
        Some("js") => "text/javascript; charset=utf-8",
        Some("json") => "application/json; charset=utf-8",
        Some("css") => "text/css; charset=utf-8",
        Some("png") => "image/png",
        Some("jpg") | Some("jpeg") => "image/jpeg",
        Some("avif") => "image/avif",
        Some("ogg") => "audio/ogg",
        Some("m4a") => "audio/mp4",
        Some("ttf") => "font/ttf",
        Some("txt") => "text/plain; charset=utf-8",
        _ => "application/octet-stream",
    }
}
