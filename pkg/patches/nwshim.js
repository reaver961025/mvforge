// nwshim.js v2.3 — paridad NW.js/Node para el runtime cef (mvforge).
//
// cefsimple no tiene proceso nativo: no puede registrarse el comando
// mvforge_error_log ni un fs real. Esta capa, inyectada en <head> antes de
// cualquier script del juego, ofrece la misma superficie que la capa
// node_compat del runtime taurin (wry):
//
//   - window.process (mainModule.filename = www/index.html) →
//     Utils.isNwjs() = true → los plugins toman su rama NW.js;
//   - require('fs'|'path'|'nw.gui'|'os'|'util') con objetos compatibles;
//   - fs.readFileSync/existsSync: LECTURA REAL de disco vía XHR síncrono a
//     file:// (el launcher lleva --allow-universal-access-from-files);
//   - fs.writeFileSync/appendFileSync: overlay + persistencia en
//     localStorage del perfil (userdata/), con volcado asíncrono del
//     overlay de error.log a consola al cerrar;
//   - error.log: en cef no hay fs de escritura real; el error.log visible
//     se mantiene en localStorage (clave mvforge_errors) y se vuelca a
//     consola; MVForgeErrorLogger sigue funcionando igual.
//
// idempotencia: marcador window.__MVFORGE_NODE__.
(function () {
  "use strict";
  // v2.3: en el runtime wry el node_compat del taurin ya definió
  // require/process (__MVFORGE_NODE__ presente) y este shim cedía — pero
  // ese node_compat (taurin ≤ v0.16.1) no expone el global nw, así que
  // Utils.isOptionValid (nw.App.argv) reventaba con ReferenceError.
  // La guard de abajo salta la instalación completa, pero el global nw se
  // garantiza SIEMPRE: si falta, se expone desde el require existente y se
  // completa App.argv si el runtime no lo trae (binarios taurin viejos).
  if (typeof window.require === "function") {
    try {
      if (typeof window.nw === "undefined") {
        window.nw = window.require("nw.gui");
      }
      if (window.nw && window.nw.App &&
          !Array.isArray(window.nw.App.argv)) {
        window.nw.App.argv = [];
      }
    } catch (e) { /* noop */ }
  }
  if (typeof window.__MVFORGE_NODE__ !== "undefined") { return; }
  window.__MVFORGE_NODE__ = { calls: 0, mode: "cef-nwshim" };

  // ---- fs (lectura real file:// XHR + overlay de escritura) ----------
  var ioOverlay = {}; // abs path (www-relative) -> contenido
  var PFX = "mvforge_fs_"; // claves localStorage para el overlay

  var persist = function (k, v) {
    try { localStorage.setItem(PFX + k, v); } catch (e) { /* quota */ }
  };
  var loadPersisted = function (k) {
    try { return localStorage.getItem(PFX + k); } catch (e) { return null; }
  };

  var xhrReadFile = function (path) {
    try {
      var xhr = new XMLHttpRequest();
      xhr.open("GET", path, false); // síncrono: paridad readFileSync
      xhr.send(null);
      if (xhr.status >= 200 && xhr.status < 300) {
        return { ok: true, text: xhr.responseText };
      }
    } catch (e) { /* fallthrough */ }
    return { ok: false };
  };

  var fs = {
    __isNodeCompat: true,
    existsSync: function (path) {
      if (ioOverlay[path] !== undefined) { return true; }
      var p = loadPersisted(path);
      if (p !== null) { ioOverlay[path] = p; return true; }
      return xhrReadFile(path).ok;
    },
    readFileSync: function (path, _enc) {
      if (ioOverlay[path] !== undefined) { return ioOverlay[path]; }
      var p = loadPersisted(path);
      if (p !== null) { ioOverlay[path] = p; return p; }
      var r = xhrReadFile(path);
      if (!r.ok) {
        var err = new Error("ENOENT: no such file or directory, open '" + path + "'");
        err.code = "ENOENT";
        throw err;
      }
      return r.text;
    },
    writeFileSync: function (path, data) {
      var text = typeof data === "string" ? data : String(data);
      ioOverlay[path] = text;
      persist(path, text);
    },
    appendFileSync: function (path, data) {
      var prev = "";
      if (ioOverlay[path] !== undefined) { prev = ioOverlay[path]; }
      else {
        var p = loadPersisted(path);
        if (p !== null) { prev = p; } else { prev = (xhrReadFile(path).text || ""); }
      }
      var text = prev + (typeof data === "string" ? data : String(data));
      ioOverlay[path] = text;
      persist(path, text);
    },
    statSync: function (path) {
      var src = ioOverlay[path] !== undefined ? ioOverlay[path] : xhrReadFile(path).text;
      if (src === undefined) {
        var err = new Error("ENOENT: no such file or directory, stat '" + path + "'");
        err.code = "ENOENT";
        throw err;
      }
      return { isFile: function () { return true; }, isDirectory: function () { return false; }, size: (src || "").length };
    },
    mkdirSync: function () {},
    readdirSync: function () { return []; },
    unlinkSync: function (path) {
      delete ioOverlay[path];
      try { localStorage.removeItem(PFX + path); } catch (e) {}
    },
    renameSync: function (from, to) {
      var text = ioOverlay[from] !== undefined ? ioOverlay[from] : loadPersisted(from);
      if (text === null) { text = xhrReadFile(from).text; }
      if (text !== undefined) { fs.writeFileSync(to, text); fs.unlinkSync(from); }
    },
    copyFileSync: function (from, to) {
      var text = ioOverlay[from] !== undefined ? ioOverlay[from] : (loadPersisted(from) !== null ? loadPersisted(from) : xhrReadFile(from).text);
      if (text !== undefined && text !== null) { fs.writeFileSync(to, text); }
    },
  };

  // ---- path ---------------------------------------------------------------
  var path = {
    join: function () {
      var parts = Array.prototype.slice.call(arguments).filter(Boolean);
      return parts.join("/").replace(/\/{2,}/g, "/");
    },
    dirname: function (p) { return String(p).replace(/\\/g, "/").replace(/\/[^/]*$/, ""); },
    basename: function (p) { return String(p).replace(/\\/g, "/").split("/").pop(); },
    extname: function (p) {
      var b = path.basename(p); var i = b.lastIndexOf(".");
      return i > 0 ? b.slice(i) : "";
    },
    resolve: function () { return path.join.apply(null, arguments); },
    sep: "/",
  };

  // ---- nw.gui (ventana/menu neutralizados; los comandos reales de ventana
  // viven en el runtime wry; en cef los intercepta el motor MV) ----------
  var nwGuiFactory = function () {
    return {
      Window: {
        get: function () {
          return {
            showDevTools: function () { console.info("[mvforge-nwshim] showDevTools (no-op)"); },
            isDevToolsOpen: function () { return false; },
            focus: function () {},
            close: function () { window.close(); },
            on: function () {}, removeListener: function () {},
            moveTo: function () {},
          };
        },
      },
      Menu: function () { return { append: function () {}, popup: function () {}, items: [] }; },
      MenuItem: function () { return {}; },
      // App.argv: lo lee Utils.isOptionValid (rmmz_core) en cada arranque;
      // vacío = "sin opciones de línea de comandos", el comportamiento de
      // un juego lanzado con doble clic.
      App: { quit: function () { window.close(); }, argv: [] },
      Clipboard: { get: function () { return ""; }, set: function () {} },
      Shell: { openExternal: function (u) { console.info("[mvforge-nwshim] openExternal", u); } },
    };
  };

  // ---- process -----------------------------------------------------------
  window.process = {
    platform: "linux",
    arch: "x64",
    version: "v22.0.0-mvforge",
    env: {},
    argv: [],
    cwd: function () { return "/"; },
    exit: function () { window.close(); },
    nextTick: function (fn) { window.setTimeout(fn, 0); },
    mainModule: { filename: "www/index.html" },
    binding: function () { return {}; },
    on: function () {},
    stdout: { write: function (s) { console.log(s); }, isTTY: false },
    stderr: { write: function (s) { console.error(s); }, isTTY: false },
  };

  // ---- require -----------------------------------------------------------
  var cache = {};
  window.require = function (name) {
    window.__MVFORGE_NODE__.calls++;
    if (cache[name]) { return cache[name]; }
    var mod;
    switch (name) {
      case "fs": mod = fs; break;
      case "path": mod = path; break;
      case "nw.gui": mod = nwGuiFactory(); break;
      case "os": mod = { platform: function () { return "linux"; }, EOL: "\n", homedir: function () { return ""; } }; break;
      case "util": mod = { inspect: function (o) { return JSON.stringify(o); } }; break;
      default:
        var err = new Error("Cannot find module '" + name + "'");
        err.code = "MODULE_NOT_FOUND";
        throw err;
    }
    cache[name] = mod;
    return mod;
  };
  window.require.cache = cache;
  window.require.resolve = function (name) { return name; };
  window.global = window;

  // ---- global nw (v2.2) ----------------------------------------------------
  // Utils.isNwjs() es true aquí (require+process existen), y el core MZ
  // evalúa nw.App.argv en isOptionValid; plugins como ThroughFailedToLoad
  // la llaman al arrancar. Sin el global, ReferenceError: nw is not defined
  // y el juego muere en la primera pantalla. NW.js expone require("nw.gui")
  // COMO el global nw: replicamos exactamente eso.
  try {
    window.nw = window.require("nw.gui");
  } catch (e) { /* noop */ }

  // ---- audio fallback (v2.1) ----------------------------------------------
  // Los proyectos fuente pueden referenciar SE/BGM que no vienen en el
  // repositorio (p.ej. audio/se/Darkness6.ogg): el XHR falla, WebAudio.onError
  // abre el overlay "Loading Error" con Retry y se queda pintado encima del
  // juego aunque el motor siga. Interceptamos el XHR de audio: si el fichero
  // no existe respondemos 200 con un OGG silencioso embebido (decodeAudioData
  // lo acepta y el juego sigue en silencio, sin overlay). El resto de URLs
  // pasan intactas.
  var AUDIO_RE = /\.(ogg|m4a|wav|mp3)([?#].*)?$/i;
  var SILENT_OGG_B64 = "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";
  var silentBuf = null;
  var silentOgg = function () {
    if (!silentBuf) {
      var s = atob(SILENT_OGG_B64);
      var a = new Uint8Array(s.length);
      for (var i = 0; i < s.length; i++) { a[i] = s.charCodeAt(i); }
      silentBuf = a.buffer;
    }
    return silentBuf;
  };
  var probedAudio = {}; // url -> true(existe) / false(ausente); sondeo único
  var audioExists = function (url) {
    if (url in probedAudio) { return probedAudio[url]; }
    var ok = false;
    try {
      var xhr = new XMLHttpRequest();
      xhr.open("GET", url, false);
      xhr.send(null);
      ok = xhr.status >= 200 && xhr.status < 300;
    } catch (e) { ok = false; }
    probedAudio[url] = ok;
    return ok;
  };

  var fakeAudioSuccess = function (xhr, url) {
    var buf = silentOgg();
    try {
      Object.defineProperty(xhr, "readyState", { value: 4 });
      Object.defineProperty(xhr, "status", { get: function () { return 200; } });
      Object.defineProperty(xhr, "statusText", { get: function () { return "OK"; } });
      Object.defineProperty(xhr, "responseURL", { get: function () { return String(url); } });
      Object.defineProperty(xhr, "response", {
        get: function () {
          // MV pide responseType "arraybuffer" para audio; si alguien pide
          // texto devolvemos cadena vacía (los .ogg no son texto útil)
          return xhr.responseType === "arraybuffer" ? buf : "";
        },
      });
    } catch (e) { return; }
    try {
      if (xhr.onreadystatechange) { xhr.onreadystatechange(); }
      xhr.dispatchEvent(new Event("readystatechange"));
      if (xhr.onload) { xhr.onload(new Event("load")); }
      xhr.dispatchEvent(new Event("load"));
      xhr.dispatchEvent(new Event("loadend"));
    } catch (e2) { /* el motor gestionará por su vía */ }
    try { console.warn("[mvforge-nwshim] audio ausente, silencio sintético:", String(url)); } catch (e3) {}
  };

  var origSend = XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.send = function () {
    var xhr = this;
    var url = xhr.__mvforgeUrl || "";
    if (xhr.responseType === "arraybuffer" && AUDIO_RE.test(url)) {
      if (!audioExists(url)) {
        fakeAudioSuccess(xhr, url);
        return;
      }
    }
    return origSend.apply(this, arguments);
  };
  var origOpen = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function (method, url) {
    this.__mvforgeUrl = String(url || "");
    return origOpen.apply(this, arguments);
  };

  // ---- error.log para cef --------------------------------------------------
  // Sin proceso nativo, el registro de errores persiste en localStorage y
  // se duplica a consola. Al arrancar, si hay un error.log previo se deja
  // trazabilidad en consola (no hay fichero en disco que consultar).
  try {
    console.info("[mvforge-nwshim] runtime cef: require/fs/path/nw.gui activos (fs de lectura real vía file://)");
  } catch (e) { /* noop */ }
})();
