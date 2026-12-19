// WINPATHS_INIT_SCRIPT — mvforge patch (v0.14.4, always-on).
//
// Normalizes Windows-style path separators in the fs/path modules the game
// obtains through require(). Legacy plugins written only for NW.js on
// Windows build file paths with backslashes:
//
//	StorageManager.checkFileExistence -> path.join(base, 'img\\ui\\Portraits\\' + file)
//
// The mvforge runtimes serve the game through a virtual filesystem whose
// paths ALWAYS use '/' (the rpgmv:// asset protocol and the node_compat
// bridge), on every target platform — so a backslash literal never matches
// and existence checks fail silently (Claire's Quest reset the menu outfit
// to Default on Linux for this reason). Wrapping the module methods to
// normalize '\' -> '/' on input makes those plugins work on every release
// platform without touching the game scripts.
//
// Runs from <head> before any game script. On wry the native node_compat
// layer has already defined window.require, so the modules are patched
// in place; on cef the nwshim defines them a moment later, so a property
// hook patches them as soon as require is assigned. Module objects carry a
// __winpaths marker so re-wrapping is a no-op (idempotent).
(() => {
  if (window.__MVFORGE_WINPATHS__) { return; }
  window.__MVFORGE_WINPATHS__ = { patched: 0 };

  const norm = (p) => String(p).replace(/\\+/g, "/");

  // fs wrappers: only the PATH arguments are normalized, never the data
  // payload (save files may legitimately contain backslashes).
  const wrapFirst = (orig) => function (p) {
    const args = Array.prototype.slice.call(arguments);
    if (typeof args[0] === "string") { args[0] = norm(args[0]); }
    return orig.apply(this, args);
  };
  const wrapTwo = (orig) => function (a, b) {
    const norm2 = (x) => (typeof x === "string" ? norm(x) : x);
    return orig.call(this, norm2(a), norm2(b));
  };

  const patchFs = (mod) => {
    if (!mod || typeof mod !== "object" || mod.__winpaths) { return; }
    mod.__winpaths = true;
    ["existsSync", "readFileSync", "writeFileSync", "appendFileSync", "statSync", "unlinkSync", "mkdirSync", "readdirSync"]
      .forEach((k) => { if (typeof mod[k] === "function") { mod[k] = wrapFirst(mod[k]); } });
    if (typeof mod.renameSync === "function") { mod.renameSync = wrapTwo(mod.renameSync); }
    if (typeof mod.copyFileSync === "function") { mod.copyFileSync = wrapTwo(mod.copyFileSync); }
    window.__MVFORGE_WINPATHS__.patched++;
  };

  const patchPath = (mod) => {
    if (!mod || typeof mod !== "object" || mod.__winpaths) { return; }
    mod.__winpaths = true;
    const wrapAll = (orig) => function () {
      const args = Array.prototype.slice.call(arguments).map((a) => (typeof a === "string" ? norm(a) : a));
      return orig.apply(this, args);
    };
    ["join", "resolve", "dirname", "basename", "extname", "normalize", "relative"]
      .forEach((k) => { if (typeof mod[k] === "function") { mod[k] = wrapAll(mod[k]); } });
    if ("sep" in mod) { mod.sep = "/"; }
    window.__MVFORGE_WINPATHS__.patched++;
  };

  const patchModules = () => {
    try {
      const c = window.require && window.require.cache;
      if (c) {
        if (c.path) { patchPath(c.path); }
        if (c.fs) { patchFs(c.fs); }
      }
    } catch (e) { /* ignore */ }
  };

  const wrapRequire = () => {
    try {
      if (typeof window.require !== "function" || window.require.__winpaths) { return; }
      const orig = window.require;
      const wrapped = function (name) {
        const m = orig.apply(this, arguments);
        try {
          if (name === "path") { patchPath(m); }
          if (name === "fs") { patchFs(m); }
        } catch (e) { /* ignore */ }
        return m;
      };
      wrapped.__winpaths = true;
      for (const k in orig) { try { wrapped[k] = orig[k]; } catch (e) { /* ignore */ } }
      window.require = wrapped;
    } catch (e) { /* ignore */ }
  };

  const applyNow = () => {
    if (typeof window.require !== "function") { return false; }
    patchModules();
    wrapRequire();
    patchModules(); // el require envuelto expone cache si antes no existía
    return true;
  };

  if (applyNow()) { return; }

  // cef: nwshim aún no ha definido require. Intercepta la asignación y
  // envuelve los módulos en cuanto existan; si algo reasigna require más
  // tarde, el propio envoltorio per-call lo vuelve a cubrir.
  let real;
  try {
    Object.defineProperty(window, "require", {
      configurable: true,
      get: () => real,
      set: (fn) => {
        real = fn;
        patchModules();
        wrapRequire();
        patchModules();
      },
    });
  } catch (e) { /* ignore */ }
})();
