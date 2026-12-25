//! mvforge patch: keep the game window at the game's aspect ratio while
//! letting the player resize it freely.
//!
//! There is no `set_aspect_ratio` in tauri/tao, and the platforms differ:
//!
//!   - Linux (GTK): a native geometry hint (GDK_HINT_ASPECT with
//!     min_aspect == max_aspect == game ratio) makes the WM enforce the
//!     ratio DURING the drag — no flicker, no rubber-banding. GTK needs a
//!     base size alongside the aspect (the hint computes
//!     (base + n*inc) ratios), so base = game resolution and inc = 0.
//!   - Windows (Win32): tao exposes no WM_SIZING interception, so the
//!     ratio is enforced reactively: a Resized-event listener computes the
//!     closest size at the game ratio and calls set_size. Win32 applies it
//!     at the end of the drag segment, which looks native enough in
//!     practice (one quick snap at the end of the gesture).
//!
//! Maximized and fullscreen windows are exempt on both platforms: maximize
//! must fill the work area (the engine letterboxes by itself via its
//! stretch mode — see pkg/patches/resolution.js); anchoring the ratio
//! there would fight the WM and flicker.
//!
//! The same module exports the initial window size policy: the game's
//! native resolution, clamped to the current monitor work area, so a
//! 1920x1080 game opens fully visible on an 1366x768 laptop instead of
//! overflowing the screen (and being unresizable on some desktops).

use tauri::WebviewWindow;

#[cfg(target_os = "linux")]
mod native {
    use tauri::WebviewWindow;

    /// Anchors the window aspect ratio with a native GDK geometry hint so
    /// the WM enforces it during the resize drag itself.
    pub fn enforce_aspect(window: &WebviewWindow, game_width: f64, game_height: f64) {
        use gtk::prelude::GtkWindowExt;

        let gtk_window = match window.gtk_window() {
            Ok(w) => w,
            Err(error) => {
                eprintln!("[taurin:aspect] no GTK window handle: {error}");
                return;
            }
        };
        let ratio = game_width / game_height;
        // base = resolución del juego, incremento 0: la proporción
        // (base_w + n*0) / (base_h + n*0) es exactamente la del juego.
        // gravity Center mantiene la ventana centrada al corregir el WM.
        let geometry = gdk::Geometry::new(
            0,
            0,
            i32::MAX,
            i32::MAX,
            game_width as i32,
            game_height as i32,
            0,
            0,
            ratio,
            ratio,
            gdk::Gravity::Center,
        );
        let hints = gdk::WindowHints::ASPECT | gdk::WindowHints::BASE_SIZE;
        gtk_window.set_geometry_hints(None::<&gtk::Widget>, Some(&geometry), hints);
        println!("[taurin:aspect] GDK geometry hint aplicado (ratio {ratio:.4})");
    }
}

#[cfg(not(target_os = "linux"))]
mod native {
    use std::{
        sync::{Arc, Mutex},
        time::Duration,
    };

    use tauri::{LogicalSize, WebviewWindow, WindowEvent};

    /// Win32 path: enforce the ratio reactively. Every Resized event that
    /// deviates from the game ratio is answered with a set_size to the
    /// nearest ratio-correct size (width kept, height derived — the
    /// horizontal drag is the dominant gesture for games). Corrections
    /// echo back as Resized events that already match the ratio and are
    /// ignored. A short debounce coalesces the resize storm of a drag.
    pub fn enforce_aspect(window: &WebviewWindow, game_width: f64, game_height: f64) {
        let ratio = game_width / game_height;
        let pending: Arc<Mutex<Option<LogicalSize<f64>>>> = Arc::new(Mutex::new(None));

        window.on_window_event({
            let window = window.clone();
            let pending = Arc::clone(&pending);
            move |event| {
                let WindowEvent::Resized(size) = event else {
                    return;
                };
                if window.is_maximized().unwrap_or(false) || window.is_fullscreen().unwrap_or(false)
                {
                    return;
                }
                let scale = window.scale_factor().unwrap_or(1.0);
                let logical = size.to_logical::<f64>(scale);
                if logical.width <= 0.0 || logical.height <= 0.0 {
                    return;
                }
                let current = logical.width / logical.height;
                if (current - ratio).abs() / ratio < 0.005 {
                    return; // ya está en proporción (eco de nuestra corrección)
                }
                let target = LogicalSize::new(
                    logical.width,
                    (logical.width / ratio).round().max(1.0),
                );
                if let Ok(mut slot) = pending.lock() {
                    *slot = Some(target);
                }
                let window = window.clone();
                let pending = Arc::clone(&pending);
                // Debounce en un hilo propio (tokio no es dependencia del
                // crate): el último Resized del arrastre gana y el set_size
                // se aplica una sola vez, 45 ms después de la última señal.
                std::thread::spawn(move || {
                    std::thread::sleep(Duration::from_millis(45));
                    if let Ok(mut slot) = pending.lock() {
                        if let Some(target) = slot.take() {
                            let _ = window.set_size(target);
                        }
                    }
                });
            }
        });
    }
}

/// Installs the aspect-ratio keeper on the main window. No-op when the
/// game resolution is not usable.
pub fn install(window: WebviewWindow, game_width: f64, game_height: f64) {
    if !game_width.is_finite()
        || !game_height.is_finite()
        || game_width <= 0.0
        || game_height <= 0.0
    {
        return;
    }
    native::enforce_aspect(&window, game_width, game_height);
    println!(
        "[taurin:aspect] ventana anclada a la proporción del juego {game_width}x{game_height}"
    );
}

/// Initial window size for the game: its native resolution clamped to the
/// current monitor work area (so the title bar stays visible and the
/// window remains draggable), preserving the game aspect ratio.
pub fn initial_size(window: &WebviewWindow, game_width: f64, game_height: f64) -> (f64, f64) {
    let mut width = game_width;
    let mut height = game_height;

    if let Ok(Some(monitor)) = window.current_monitor() {
        let scale = monitor.scale_factor();
        let work = monitor.work_area(); // físico
        let max_w = work.size.width as f64 / scale;
        let max_h = work.size.height as f64 / scale;
        if width > max_w || height > max_h {
            // reducir al mayor tamaño que quepa manteniendo la proporción
            let scale_down = (max_w / width).min(max_h / height);
            width = (width * scale_down).round().max(1.0);
            height = (height * scale_down).round().max(1.0);
            println!(
                "[taurin:aspect] resolución del juego mayor que la pantalla: abriendo a {width}x{height} (proporción preservada)"
            );
        }
    }

    (width, height)
}
