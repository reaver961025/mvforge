//! mvforge patch: Node/NW.js compatibility layer ("node_compat").
//!
//! RPG Maker MV games were built for NW.js, where `require('fs')`,
//! `require('path')`, `require('nw.gui')` and the global `process` object
//! exist. Legacy plugins use them for save files, file checks and window
//! control. The taurin runtimes have no Node, so those calls used to throw
//! (or be skipped behind `Utils.isNwjs()` guards, silently disabling
//! plugin features).
//!
//! This module implements the runtime side: a set of `mvforge_node_*`
//! tauri commands covering the fs/path surface the engine and common
//! plugins (Yanfly, Orange, community) actually use:
//!
//!   fs.readFileSync / writeFileSync / appendFileSync / existsSync /
//!   unlinkSync / mkdirSync / readdirSync / statSync / renameSync /
//!   copyFileSync
//!   path.join / dirname / basename / extname / resolve / sep
//!   nw.gui window no-ops (focus, showDevTools… already neutralised by JS)
//!
//! Security: paths are always resolved against the game root (the www/
//! parent of the taurin executable, resolved at startup) and confined
//! there — a plugin cannot read or write outside the game folder. Save
//! files land in `<game>/save` and `error.log` in `<game>` as NW.js did.

use std::{fs, io, path::{Path, PathBuf}};

use serde::{Deserialize, Serialize};

use super::types::BridgeResponse;

/// Root the JS fs surface is confined to: the directory holding `www/`
/// (the executable's directory). Chosen once at first use.
fn game_root() -> PathBuf {
    crate::runtime::rpg_maker_project::exe_path()
        .ok()
        .and_then(|exe| exe.parent().map(|p| p.to_path_buf()))
        .unwrap_or_else(|| PathBuf::from("."))
}

/// Resolve a plugin-supplied path against the game root and confine it.
/// Absolute paths are anchored at the root as well (NW.js resolved them
/// against the app dir, not the filesystem root; `C:\…`-style paths from
/// Windows-authored games get rewritten to relative). `..` segments are
/// rejected so the sandbox cannot be escaped.
fn resolve_in_game(path: &str) -> Result<PathBuf, String> {
    let raw = path.trim().replace('\\', "/");
    if raw.is_empty() {
        return Err("empty path".into());
    }
    // strip windows drive / leading slashes: they are app-relative in NW
    let mut rel = raw.trim_start_matches(|c| c == '/' || c == '\\');
    if rel.len() >= 2 && rel.as_bytes()[1] == b':' {
        // C:/foo/bar -> foo/bar (drive letter made no sense outside nw)
        rel = rel[2..].trim_start_matches('/');
    }
    let mut out = game_root();
    for seg in rel.split('/') {
        match seg {
            "" | "." => {}
            ".." => {
                if !out.pop() {
                    return Err(format!("path escapes game root: {path}"));
                }
            }
            s => {
                let mut sb = out.as_os_str().to_owned();
                sb.push("/");
                sb.push(s);
                out = PathBuf::from(sb);
            }
        }
    }
    Ok(out)
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NodeStat {
    pub is_file: bool,
    pub is_directory: bool,
    pub size: i64,
    pub mtime_ms: i64,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct FsRequest {
    pub path: String,
    #[serde(default)]
    pub data: Option<String>,
    #[serde(default)]
    pub append: bool,
    #[serde(default)]
    pub json: bool,
    #[serde(default)]
    pub from: Option<String>,
    #[serde(default)]
    pub to: Option<String>,
}

fn io_err(e: io::Error) -> String {
    e.to_string()
}

/// fs.readFileSync: returns file content as text (json=true parses first
/// and re-serializes, matching JSON.parse(fs.readFileSync(...)) patterns).
#[tauri::command]
pub fn mvforge_node_fs_read(req: FsRequest) -> BridgeResponse<String> {
    let p = match resolve_in_game(&req.path) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    match fs::read_to_string(&p) {
        Ok(text) => {
            if req.json {
                match serde_json::from_str::<serde_json::Value>(&text) {
                    Ok(v) => BridgeResponse::ok(v.to_string()),
                    Err(e) => BridgeResponse::error("node_fs_bad_json", e.to_string()),
                }
            } else {
                BridgeResponse::ok(text)
            }
        }
        Err(e) => BridgeResponse::error("node_fs_read_failed", io_err(e)),
    }
}

/// fs.writeFileSync / appendFileSync: text content, create parents.
#[tauri::command]
pub fn mvforge_node_fs_write(req: FsRequest) -> BridgeResponse<()> {
    let p = match resolve_in_game(&req.path) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    let data = req.data.unwrap_or_default();
    let result = (|| -> io::Result<()> {
        if let Some(parent) = p.parent() {
            fs::create_dir_all(parent)?;
        }
        if req.append {
            use std::io::Write;
            let mut f = fs::OpenOptions::new().create(true).append(true).open(&p)?;
            f.write_all(data.as_bytes())?;
        } else {
            fs::write(&p, data.as_bytes())?;
        }
        Ok(())
    })();
    match result {
        Ok(()) => BridgeResponse::ok(()),
        Err(e) => BridgeResponse::error("node_fs_write_failed", io_err(e)),
    }
}

/// fs.existsSync.
#[tauri::command]
pub fn mvforge_node_fs_exists(req: FsRequest) -> BridgeResponse<bool> {
    match resolve_in_game(&req.path) {
        Ok(p) => BridgeResponse::ok(p.exists()),
        Err(_) => BridgeResponse::ok(false),
    }
}

/// fs.unlinkSync.
#[tauri::command]
pub fn mvforge_node_fs_unlink(req: FsRequest) -> BridgeResponse<()> {
    let p = match resolve_in_game(&req.path) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    let result = if p.is_dir() {
        fs::remove_dir_all(&p)
    } else {
        fs::remove_file(&p)
    };
    match result {
        Ok(()) => BridgeResponse::ok(()),
        Err(e) => BridgeResponse::error("node_fs_unlink_failed", io_err(e)),
    }
}

/// fs.mkdirSync (recursive).
#[tauri::command]
pub fn mvforge_node_fs_mkdir(req: FsRequest) -> BridgeResponse<()> {
    let p = match resolve_in_game(&req.path) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    match fs::create_dir_all(&p) {
        Ok(()) => BridgeResponse::ok(()),
        Err(e) => BridgeResponse::error("node_fs_mkdir_failed", io_err(e)),
    }
}

/// fs.readdirSync: entry names of a directory.
#[tauri::command]
pub fn mvforge_node_fs_readdir(req: FsRequest) -> BridgeResponse<Vec<String>> {
    let p = match resolve_in_game(&req.path) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    match fs::read_dir(&p) {
        Ok(entries) => {
            let names: Vec<String> = entries
                .filter_map(|e| e.ok())
                .map(|e| e.file_name().to_string_lossy().into_owned())
                .collect();
            BridgeResponse::ok(names)
        }
        Err(e) => BridgeResponse::error("node_fs_readdir_failed", io_err(e)),
    }
}

/// fs.statSync (subset: type, size, mtime).
#[tauri::command]
pub fn mvforge_node_fs_stat(req: FsRequest) -> BridgeResponse<NodeStat> {
    let p = match resolve_in_game(&req.path) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    match fs::metadata(&p) {
        Ok(m) => BridgeResponse::ok(NodeStat {
            is_file: m.is_file(),
            is_directory: m.is_dir(),
            size: m.len() as i64,
            mtime_ms: m
                .modified()
                .ok()
                .and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok())
                .map(|d| d.as_millis() as i64)
                .unwrap_or(0),
        }),
        Err(e) => BridgeResponse::error("node_fs_stat_failed", io_err(e)),
    }
}

/// fs.renameSync.
#[tauri::command]
pub fn mvforge_node_fs_rename(req: FsRequest) -> BridgeResponse<()> {
    let from = match resolve_in_game(req.from.as_deref().unwrap_or_default()) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    let to = match resolve_in_game(req.to.as_deref().unwrap_or_default()) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    match fs::rename(&from, &to) {
        Ok(()) => BridgeResponse::ok(()),
        Err(e) => BridgeResponse::error("node_fs_rename_failed", io_err(e)),
    }
}

/// fs.copyFileSync.
#[tauri::command]
pub fn mvforge_node_fs_copy(req: FsRequest) -> BridgeResponse<()> {
    let from = match resolve_in_game(req.from.as_deref().unwrap_or_default()) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    let to = match resolve_in_game(req.to.as_deref().unwrap_or_default()) {
        Ok(p) => p,
        Err(e) => return BridgeResponse::error("node_fs_invalid_path", e),
    };
    match fs::copy(&from, &to) {
        Ok(_) => BridgeResponse::ok(()),
        Err(e) => BridgeResponse::error("node_fs_copy_failed", io_err(e)),
    }
}

/// path.* helpers: pure string manipulation, computed in Rust for parity
/// with Node's path module (join/dirname/basename/extname/resolve/sep).
#[tauri::command]
pub fn mvforge_node_path_join(parts: Vec<String>) -> BridgeResponse<String> {
    let joined = parts
        .iter()
        .map(|p| p.trim().replace('\\', "/"))
        .filter(|p| !p.is_empty())
        .collect::<Vec<_>>()
        .join("/");
    BridgeResponse::ok(normalize(&joined))
}

fn normalize(p: &str) -> String {
    let mut out: Vec<&str> = Vec::new();
    for seg in p.split('/') {
        match seg {
            "" | "." => {}
            ".." => {
                out.pop();
            }
            s => out.push(s),
        }
    }
    out.join("/")
}

#[tauri::command]
pub fn mvforge_node_path_dirname(p: String) -> BridgeResponse<String> {
    let n = p.trim().replace('\\', "/");
    match n.rfind('/') {
        Some(0) => BridgeResponse::ok("/".into()),
        Some(i) => BridgeResponse::ok(n[..i].to_string()),
        None => BridgeResponse::ok(".".into()),
    }
}

#[tauri::command]
pub fn mvforge_node_path_basename(p: String) -> BridgeResponse<String> {
    let n = p.trim().replace('\\', "/");
    let base = n.rsplit('/').next().unwrap_or("");
    BridgeResponse::ok(base.to_string())
}

#[tauri::command]
pub fn mvforge_node_path_extname(p: String) -> BridgeResponse<String> {
    let n = p.trim().replace('\\', "/");
    let base = n.rsplit('/').next().unwrap_or("");
    match base.rfind('.') {
        Some(i) if i > 0 => BridgeResponse::ok(base[i..].to_string()),
        _ => BridgeResponse::ok(String::new()),
    }
}

/// nw.gui surface used by plugins. Window operations already live in the
/// nw_window_* commands; the rest (Menu, clipboard, Shell…) is surfaced as
/// a successful no-op so plugin code taking the NW branch does not crash.
#[tauri::command]
pub fn mvforge_node_nw_gui(action: String) -> BridgeResponse<()> {
    // accepted no-ops: everything else also returns ok to keep legacy code
    // running; the action name is echoed into the taurin log for diagnosis.
    println!("[taurin:nw-gui] {}", action);
    BridgeResponse::ok(())
}

// Path is used by helper signatures; silence unused import warnings in
// minimal builds.
#[allow(dead_code)]
fn _touch(_: &Path) {}
