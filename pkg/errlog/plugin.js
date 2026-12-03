/*:
 * @plugindesc Captura errores del juego en runtime (stacktrace completo) y los escribe en error.log junto al ejecutable. Inyectado por mvforge.
 * @author mvforge
 * @help
 * Registra errores no capturados, promesas rechazadas, fallos de carga de
 * recursos y errores del motor RPG Maker MV en un archivo error.log junto al
 * ejecutable del juego (via el comando del runtime taurin), con copia de
 * seguridad en localStorage. No requiere configuración.
 */
(function () {
  "use strict";
  if (typeof window.MVForgeErrorLogger !== "undefined") { return; }

  var MAX_STACK = 8000;
  var MAX_MSG = 2000;

  function truncate(s, n) {
    s = String(s == null ? "" : s);
    return s.length > n ? s.slice(0, n) + "…[truncado]" : s;
  }

  function tauriInvoke() {
    try {
      if (window.__TAURI_INTERNALS__ && typeof window.__TAURI_INTERNALS__.invoke === "function") {
        return window.__TAURI_INTERNALS__.invoke.apply(null, arguments);
      }
      if (window.__TAURI__ && window.__TAURI__.core && typeof window.__TAURI__.core.invoke === "function") {
        return window.__TAURI__.core.invoke.apply(null, arguments);
      }
    } catch (e) { /* noop */ }
    return null;
  }

  function record(level, message, stack, extra) {
    var entry = {
      t: new Date().toISOString(),
      level: level,
      msg: truncate(message, MAX_MSG)
    };
    if (stack) { entry.stack = truncate(stack, MAX_STACK); }
    if (extra) { entry.extra = truncate(extra, MAX_MSG); }

    // 1) runtime taurin: append directo a error.log
    var p = tauriInvoke("mvforge_error_log", {
      level: entry.level,
      message: entry.msg + (entry.stack ? "\n" + entry.stack : ""),
      stack: entry.stack || ""
    });
    if (p && typeof p.catch === "function") {
      p.catch(function (e) {
        console.warn("[MVForge] no se pudo escribir error.log:", e);
      });
    }

    // 2) NW.js clásico: fs.appendFileSync junto al juego
    try {
      var fs = require("fs");
      var path = require("path");
      var base = path.dirname(process.mainModule.filename);
      fs.appendFileSync(path.join(base, "error.log"),
        JSON.stringify(entry) + "\n", "utf8");
    } catch (e) { /* navegador/taurin: ignorar */ }

    // 3) respaldo en localStorage (lo vuelca el propio plugin en el arranque)
    try {
      var arr = JSON.parse(localStorage.getItem("mvforge_errors") || "[]");
      arr.push(entry);
      while (arr.length > 50) { arr.shift(); }
      localStorage.setItem("mvforge_errors", JSON.stringify(arr));
    } catch (e) { /* noop */ }

    if (typeof console !== "undefined" && console.error) {
      console.error("[MVForge][" + entry.level + "]", entry.msg, entry.stack || "");
    }
    return entry;
  }

  window.MVForgeErrorLogger = {
    version: "1.0.0",
    record: record,
    flushLocalStorage: function () {
      try {
        var raw = localStorage.getItem("mvforge_errors");
        if (!raw) { return; }
        var arr = JSON.parse(raw);
        for (var i = 0; i < arr.length; i++) {
          var e = arr[i];
          tauriInvoke("mvforge_error_log", {
            level: e.level || "info",
            message: "[persistido] " + (e.msg || "") + (e.stack ? "\n" + e.stack : ""),
            stack: e.stack || ""
          });
        }
        localStorage.removeItem("mvforge_errors");
      } catch (err) { /* noop */ }
    }
  };

  // errores JS no capturados
  window.addEventListener("error", function (ev) {
    if (ev && ev.error && ev.error.__mvforge) { return; }
    var msg = (ev.message || "Error");
    if (ev.filename) { msg += " @ " + ev.filename + ":" + (ev.lineno || 0) + ":" + (ev.colno || 0); }
    record("error", msg, ev.error && ev.error.stack);
  });

  // promesas rechazadas sin handler
  window.addEventListener("unhandledrejection", function (ev) {
    var r = ev && ev.reason;
    record("error", "unhandledrejection: " + ((r && (r.message || r)) || String(r)),
      r && r.stack);
  });

  // volcar errores persistidos de sesiones anteriores (una sola vez)
  window.MVForgeErrorLogger.flushLocalStorage();

  // hooks del motor (cuando estén definidos)
  var hookTimer = setInterval(function () {
    var pending = 0;
    if (typeof SceneManager === "undefined") { pending = 1; }

    if (!pending && SceneManager && SceneManager.catchException && !SceneManager.__mvforge) {
      SceneManager.__mvforge = true;
      var origCatch = SceneManager.catchException;
      SceneManager.catchException = function (e) {
        record("error", "SceneManager.catchException: " + ((e && e.message) || e), e && e.stack);
        return origCatch.call(this, e);
      };
    }
    if (!pending && typeof Graphics !== "undefined" && Graphics.printError && !Graphics.__mvforge) {
      Graphics.__mvforge = true;
      var origPrint = Graphics.printError;
      Graphics.printError = function (name, message, err) {
        record("error", "Graphics.printError: " + name + " — " + message,
          err && (err.stack || err));
        return origPrint.call(this, name, message, err);
      };
    }
    if (!pending && typeof Bitmap !== "undefined" && Bitmap.prototype && Bitmap.prototype._onError && !Bitmap.prototype.__mvforge) {
      Bitmap.prototype.__mvforge = true;
      var origBmpErr = Bitmap.prototype._onError;
      Bitmap.prototype._onError = function () {
        var url = this._url || (this.baseTexture && this.baseTexture.imageUrl) || "(desconocida)";
        record("error", "Bitmap: fallo al cargar imagen: " + url, null);
        return origBmpErr.call(this);
      };
    }
    if (!pending && typeof AudioManager !== "undefined" && AudioManager && !AudioManager.__mvforge) {
      AudioManager.__mvforge = true;
      var audioErr = AudioManager.checkReadiness || null; // best-effort: usar onError de WebAudio si existe
    }
    if (!pending) {
      clearInterval(hookTimer);
    }
  }, 200);
  // límite de seguridad para el sondeo
  setTimeout(function () { clearInterval(hookTimer); }, 60000);
})();
