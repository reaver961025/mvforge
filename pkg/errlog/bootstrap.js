// bootstrap.js — captura mínima de errores ANTES de que cargue cualquier
// script del juego (infectado en index.html por mvforge). Si el motor JS ni
// siquiera carga, esto deja constancia en localStorage y consola; el plugin
// completo (MVForgeErrorLogger) lo vuelca a error.log cuando el runtime sí
// está operativo. Marcado con "mvforge-bootstrap" para idempotencia.
/* mvforge-bootstrap */
(function () {
  "use strict";
  function emit(m, stack) {
    try { console.error("[MVForge][bootstrap]", m, stack || ""); } catch (e) {}
    try {
      var a = JSON.parse(localStorage.getItem("mvforge_errors") || "[]");
      a.push({ t: new Date().toISOString(), level: "error", msg: String(m).slice(0, 2000), stack: String(stack || "").slice(0, 8000) });
      while (a.length > 50) { a.shift(); }
      localStorage.setItem("mvforge_errors", JSON.stringify(a));
    } catch (e) {}
    try {
      var inv = (window.__TAURI_INTERNALS__ && window.__TAURI_INTERNALS__.invoke) ||
                (window.__TAURI__ && window.__TAURI__.core && window.__TAURI__.core.invoke);
      if (typeof inv === "function") {
        inv("mvforge_error_log", { level: "error", message: String(m), stack: String(stack || "") });
      }
    } catch (e) {}
  }
  window.addEventListener("error", function (ev) {
    emit((ev.message || "Error") + (ev.filename ? " @ " + ev.filename + ":" + (ev.lineno || 0) : ""), ev.error && ev.error.stack);
  });
  window.addEventListener("unhandledrejection", function (ev) {
    var r = ev && ev.reason;
    emit("unhandledrejection: " + ((r && (r.message || r)) || String(r)), r && r.stack);
  });
})();
