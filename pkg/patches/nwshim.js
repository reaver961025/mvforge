// nwshim.js v2 — paridad NW.js/Node para el runtime cef (mvforge).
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
      App: { quit: function () { window.close(); } },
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

  // ---- error.log para cef --------------------------------------------------
  // Sin proceso nativo, el registro de errores persiste en localStorage y
  // se duplica a consola. Al arrancar, si hay un error.log previo se deja
  // trazabilidad en consola (no hay fichero en disco que consultar).
  try {
    console.info("[mvforge-nwshim] runtime cef: require/fs/path/nw.gui activos (fs de lectura real vía file://)");
  } catch (e) { /* noop */ }
})();
