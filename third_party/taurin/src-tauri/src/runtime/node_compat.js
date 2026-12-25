// NODE_COMPAT_INIT_SCRIPT — mvforge patch.
//
// Defines the NW.js/Node surface the game sees at page level, BEFORE any
// game script runs: window.process, window.require('fs'|'path'|'nw.gui')
// backed by the mvforge_node_* tauri commands (real files, sandboxed to the
// game folder), plus the module objects RPG Maker MV plugins expect.
//
// With `require` and `process` defined, Utils.isNwjs() returns true and
// legacy plugins take their NW.js code path — using real file IO for saves
// (StorageManager local mode) instead of localStorage.
(() => {
  const isRpgMakerPage =
    window.location.protocol === "rpgmv:" ||
    window.location.hostname === "rpgmv.localhost";
  if (!isRpgMakerPage || window.__MVFORGE_NODE__) { return; }
  window.__MVFORGE_NODE__ = { calls: 0 };

  const invoke = (command, args) => {
    window.__MVFORGE_NODE__.calls++;
    const fn =
      (window.__TAURI_INTERNALS__ && window.__TAURI_INTERNALS__.invoke) ||
      (window.__TAURI__ && window.__TAURI__.core && window.__TAURI__.core.invoke);
    if (!fn) {
      return Promise.reject(new Error("tauri invoke unavailable"));
    }
    return fn.call(null, command, args);
  };

  // ---- process -----------------------------------------------------------
  const exeDir = () => {
    // nw compat: process.mainModule.filename = <gamedir>/www/index.html
    const p = window.process && window.process.mainModule;
    return p ? p.filename.replace(/[^/]*$/, "") : "www/";
  };

  const makeProcess = () => ({
    platform: "linux",
    arch: "x64",
    version: "v22.0.0-mvforge",
    env: {},
    argv: [],
    cwd: () => "/",
    exit: (code) => window.close(),
    nextTick: (fn) => window.setTimeout(fn, 0),
    // RPG Maker MV resolveBaseRepository expects mainModule.filename; the
    // StorageManager uses it as the save directory base.
    mainModule: { filename: "www/index.html" },
    binding: (name) => ({}),
    on: () => {},
    stdout: { write: (s) => console.log(s), isTTY: false },
    stderr: { write: (s) => console.error(s), isTTY: false },
  });

  // ---- sync invoke bridge -------------------------------------------------
  // The tauri IPC is async; NW.js fs is sync. We synchronously prefetch
  // nothing: instead each fs call blocks the JS thread by spinning on a
  // SynchronJS channel — impossible in a single webview. Therefore the
  // compatibility objects expose BOTH:
  //   * Sync methods  -> implemented on top of a small synchronous XHR to the
  //     rpgmv:// asset protocol (read-only) and in-memory overlay for writes
  //     flushed through async IPC;
  //   * Sync write    -> writes to the overlay, returns immediately; a
  //     background flusher persists overlays via mvforge_node_fs_write.
  //
  // RPG Maker MV only ever *writes* saves synchronously and *reads* them
  // back on the same session; a write-through overlay + async flush matches
  // observable behavior. Reads of never-written files hit the XHR path and
  // see disk state.

  const ioOverlay = {};     // path -> string content (pending writes)
  const flushQueue = [];   // {path, data, append}

  const xhrRead = (path) => {
    // rpgmv://localhost/<path relative to www>: only reaches www/. For
    // save/* (outside www) the overlay is the only source; on a cold read
    // of a save file the XHR 404s and we report ENOENT like Node would.
    try {
      const rel = path.replace(/^.*www\//, "");
      const xhr = new XMLHttpRequest();
      xhr.open("GET", `rpgmv://localhost/${rel}`, false); // sync
      xhr.send(null);
      if (xhr.status >= 200 && xhr.status < 300) {
        return { ok: true, text: xhr.responseText };
      }
    } catch (e) { /* fallthrough */ }
    return { ok: false };
  };

  const flushOverlay = () => {
    while (flushQueue.length) {
      const job = flushQueue.shift();
      invoke("mvforge_node_fs_write", {
        req: { path: job.path, data: job.data, append: job.append },
      }).catch((e) => console.warn("[mvforge-node] fs flush failed:", job.path, e));
    }
  };
  setInterval(flushOverlay, 3000);
  window.addEventListener("beforeunload", flushOverlay);

  // ---- fs -----------------------------------------------------------------
  // v0.14.4: normaliza separadores de Windows en las rutas de ENTRADA. El
  // FS virtual y el protocolo rpgmv:// usan '/' en TODAS las plataformas
  // destino, así que los literales con '\' de los plugins escritos solo
  // para NW.js/Windows (p. ej. 'img\\ui\\Portraits\\') no encontraban nada
  // (Claire's Quest reseteaba el atuendo del menú a Default por esto). Los
  // DATOS escritos (contenido de guardado) nunca se tocan: solo las rutas.
  const normSep = (p) => String(p).replace(/\\+/g, "/");
  const fs = {
    __isNodeCompat: true,
    existsSync: (path) => {
      path = normSep(path);
      if (ioOverlay[path] !== undefined) { return true; }
      return xhrRead(path).ok;
    },
    readFileSync: (path, _enc) => {
      path = normSep(path);
      if (ioOverlay[path] !== undefined) { return ioOverlay[path]; }
      const r = xhrRead(path);
      if (!r.ok) {
        const err = new Error(`ENOENT: no such file or directory, open '${path}'`);
        err.code = "ENOENT";
        throw err;
      }
      return r.text;
    },
    writeFileSync: (path, data) => {
      path = normSep(path);
      const text = typeof data === "string" ? data : String(data);
      ioOverlay[path] = text;
      flushQueue.push({ path, data: text, append: false });
    },
    appendFileSync: (path, data) => {
      path = normSep(path);
      const prev = ioOverlay[path] !== undefined ? ioOverlay[path] : (xhrRead(path).text || "");
      const text = prev + (typeof data === "string" ? data : String(data));
      ioOverlay[path] = text;
      flushQueue.push({ path, data: text, append: false });
    },
    statSync: (path) => {
      path = normSep(path);
      const r = xhrRead(path);
      if (!r.ok && ioOverlay[path] === undefined) {
        const err = new Error(`ENOENT: no such file or directory, stat '${path}'`);
        err.code = "ENOENT";
        throw err;
      }
      return { isFile: () => true, isDirectory: () => false, size: (r.text || "").length };
    },
    mkdirSync: () => {},
    readdirSync: (path) => [],
    unlinkSync: (path) => { path = normSep(path); delete ioOverlay[path]; },
    renameSync: (from, to) => {
      from = normSep(from); to = normSep(to);
      if (ioOverlay[from] !== undefined) {
        ioOverlay[to] = ioOverlay[from];
        delete ioOverlay[from];
        flushQueue.push({ path: to, data: ioOverlay[to], append: false });
      }
    },
    copyFileSync: (from, to) => {
      from = normSep(from); to = normSep(to);
      const text = ioOverlay[from] !== undefined ? ioOverlay[from] : xhrRead(from).text;
      if (text !== undefined) { fs.writeFileSync(to, text); }
    },
  };

  // ---- path ---------------------------------------------------------------
  const path = {
    join: (...parts) => parts.filter(Boolean).map(normSep).join("/").replace(/\/+/g, "/"),
    dirname: (p) => String(p).replace(/\\/g, "/").replace(/\/[^/]*$/, ""),
    basename: (p) => String(p).replace(/\\/g, "/").split("/").pop(),
    extname: (p) => { const b = path.basename(p); const i = b.lastIndexOf("."); return i > 0 ? b.slice(i) : ""; },
    resolve: (...parts) => path.join(...parts),
    sep: "/",
  };

  // ---- nw.gui ---------------------------------------------------------------
  const nwGui = () => {
    const win = {
      get: () => ({
        showDevTools: () => console.info("[mvforge-node] showDevTools (no-op)"),
        isDevToolsOpen: () => false,
        focus: () => {},
        close: () => window.close(),
        on: () => {},
        removeListener: () => {},
        moveTo: () => {},
      }),
    };
    return {
      Window: win,
      Menu: function () { return { append: () => {}, popup: () => {}, items: [] }; },
      MenuItem: function () { return {}; },
      // App.argv: lo lee Utils.isOptionValid (rmmz_core/rpg_core) en cada
      // arranque; vacío = sin opciones de línea de comandos.
      App: { quit: () => window.close(), argv: [] },
      Clipboard: { get: () => "", set: () => {} },
      Shell: { openExternal: (u) => console.info("[mvforge-node] openExternal", u) },
    };
  };

  // ---- require -------------------------------------------------------------
  const cache = {};
  window.require = (name) => {
    window.__MVFORGE_NODE__.calls++;
    if (cache[name]) { return cache[name]; }
    let mod;
    switch (name) {
      case "fs": mod = fs; break;
      case "path": mod = path; break;
      case "nw.gui": mod = nwGui(); break;
      case "os": mod = { platform: () => "linux", EOL: "\n", homedir: () => "" }; break;
      case "util": mod = { inspect: (o) => JSON.stringify(o) }; break;
      default:
        const err = new Error(`Cannot find module '${name}'`);
        err.code = "MODULE_NOT_FOUND";
        throw err;
    }
    cache[name] = mod;
    return mod;
  };
  // some plugins check `typeof require === 'function'` via `require.resolve`
  window.require.cache = cache;
  window.require.resolve = (name) => name;

  // NW.js expone require("nw.gui") COMO el global nw. Sin él,
  // Utils.isOptionValid (isNwjs() → nw.App.argv) lanza
  // ReferenceError: nw is not defined en el arranque de cualquier juego
  // MV/MZ cuyos plugins toquen esa ruta (p.ej. ThroughFailedToLoad).
  window.nw = window.require("nw.gui");

  window.process = makeProcess();
  window.global = window;
})();
