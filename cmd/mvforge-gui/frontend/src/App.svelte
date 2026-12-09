<script>
  import { onMount } from 'svelte';

  let project = $state('.');
  let platform = $state('linux');
  let formats = $state({ portable: true, web: false, sfx: false, deb: false, appimage: false });
  let outDir = $state('dist-cli');
  let qualities = $state([{ folder: 'pictures', quality: 75 }]);
  let patches = $state({ resolution: false, preload: false });
  let errlog = $state(true);
  let coreDir = $state('');
  let runtimeEngine = $state('wry');
  let cefDir = $state('');

  let locCsv = $state('');
  let locOut = $state('');
  let locDry = $state(true);
  let locBusy = $state(false);
  let locReport = $state(null);
  let locError = $state('');

  let webview = $state(null);
  let analysis = $state(null);
  let analyzing = $state(false);
  let events = $state([]);
  let running = $state(false);
  let result = $state(null);
  let buildError = $state('');
  let es = null;

  const API = window.location.origin.startsWith('http')
    ? window.location.origin
    : `http://127.0.0.1:${window.__MVFORGE_PORT__ || 4477}`;

  async function j(method, path, body) {
    const res = await fetch(API + path, {
      method,
      headers: { 'Content-Type': 'application/json' },
      body: body ? JSON.stringify(body) : undefined,
    });
    if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || res.statusText);
    return res.json();
  }

  let apiVersion = $state('');
  let distCli = $state(false);

  onMount(async () => {
    try {
      webview = await j('GET', '/api/webview');
    } catch (e) {
      webview = { found: false, instructions: ['no se pudo consultar el webview: ' + e] };
    }
    try {
      const h = await j('GET', '/api/health');
      apiVersion = h.version || '';
    } catch {}
    // dist-cli vacío en el repo: se construye con npm (frontend: README)
    try {
      await fetch(API + '/index.html', { method: 'HEAD' });
    } catch {}
  });

  async function analyze() {
    analyzing = true;
    analysis = null;
    try {
      analysis = await j('POST', '/api/check', { path: project });
    } catch (e) {
      analysis = { error: e.message };
    }
    analyzing = false;
  }

  function selectedFormats() {
    return Object.entries(formats).filter(([, v]) => v).map(([k]) => k);
  }

  function selectedPatches() {
    return Object.entries(patches).filter(([, v]) => v).map(([k]) => k);
  }

  async function applyLoc() {
    if (locBusy) return;
    locBusy = true;
    locReport = null;
    locError = '';
    try {
      locReport = await j('POST', '/api/loc', {
        project,
        csv: locCsv,
        out: locOut || undefined,
        dry_run: locDry,
      });
    } catch (e) {
      locError = e.message;
    }
    locBusy = false;
  }

  async function build() {
    if (running) return;
    running = true;
    result = null;
    buildError = '';
    events = [];
    try {
      const quality = {};
      for (const q of qualities) {
        if (q.folder) quality[q.folder] = Number(q.quality) || 100;
      }
      await j('POST', '/api/build', {
        project,
        platform,
        formats: selectedFormats(),
        out: outDir,
        quality,
        patches: selectedPatches(),
        errlog,
        core_dir: coreDir || undefined,
        runtime_engine: runtimeEngine,
        runtime_cef_dir: runtimeEngine === 'cef' && cefDir ? cefDir : undefined,
      });
      listenEvents();
    } catch (e) {
      buildError = e.message;
      running = false;
    }
  }

  async function cancelBuild() {
    try {
      await j('POST', '/api/cancel');
      buildError = 'cancelado';
    } catch (e) {
      buildError = e.message;
    }
  }

  function listenEvents() {
    if (es) es.close();
    es = new EventSource(API + '/api/events');
    es.onmessage = (m) => {
      const e = JSON.parse(m.data);
      events = [...events, e];
      if (e.step === 'done' || e.level === 'error') {
        es.close();
        es = null;
        running = false;
        fetchJob();
      }
    };
    es.onerror = () => {
      es.close();
      es = null;
      running = false;
      fetchJob();
    };
  }

  async function fetchJob() {
    try {
      const job = await j('GET', '/api/job');
      if (job && job.result) result = job.result;
      if (job && job.error) buildError = job.error;
    } catch {}
  }

  function addQuality() {
    qualities = [...qualities, { folder: '', quality: 100 }];
  }

  function removeQuality(i) {
    qualities = qualities.filter((_, idx) => idx !== i);
  }

  const progress = $derived(events.length ? events[events.length - 1].progress || 0 : 0);
</script>

<main>
  <header>
    <h1>mvforge <span class="tag">GUI</span>{#if apiVersion}<span class="ver">v{apiVersion}</span>{/if}</h1>
    <p class="sub">Releases mejorados de RPG Maker MV · AVIF · poda · taurin · parches · loc</p>
    {#if webview}
      <span class="badge {webview.found ? (webview.obsolete ? 'warn' : 'ok') : 'bad'}">
        {webview.found
          ? `WebView ${webview.version || '?'}${webview.avif_supported ? ' · AVIF nativo' : ' · sin AVIF nativo (el runtime transcodifica)'}`
          : 'WebView no encontrado'}
      </span>
    {/if}
  </header>

  <section class="card">
    <h2>1 · Proyecto</h2>
    <label>
      Ruta del juego (con index.html, js/, data/, img/)
      <input type="text" bind:value={project} placeholder="/ruta/al/proyecto" />
    </label>
    <div class="row">
      <button class="primary" onclick={analyze} disabled={analyzing}>
        {analyzing ? 'Analizando…' : 'Analizar'}
      </button>
      {#if analysis?.project}
        <div class="chips">
          <span class="chip">🎮 {analysis.project.title}</span>
          <span class="chip">{analysis.project.width}×{analysis.project.height}</span>
          <span class="chip">🖼 {analysis.images} img · {analysis.image_mb.toFixed(1)} MB</span>
          <span class="chip">🔊 {analysis.audio} audio</span>
          {#if analysis.core}
            <span class="chip {analysis.core.updated ? 'warn' : ''}">🧩 core: {analysis.core.rpgmaker_version || 'MV ?'} · pixi {analysis.core.pixi_version || '?'}</span>
          {/if}
          {#if analysis.prune}
            <span class="chip warn">🗑 {analysis.prune.candidates.length} sin usar · {(analysis.prune.freed_bytes / 1048576).toFixed(0)} MB liberables</span>
          {/if}
        </div>
      {:else if analysis?.error}
        <p class="error">✗ {analysis.error}</p>
      {/if}
    </div>
  </section>

  <section class="card">
    <h2>2 · Configuración</h2>
    <div class="grid">
      <label>Plataforma</label>
      <div class="row">
        <label class="radio"><input type="radio" value="linux" bind:group={platform} /> Linux</label>
        <label class="radio"><input type="radio" value="windows" bind:group={platform} /> Windows</label>
      </div>

      <label>Runtime de escritorio (taurin)</label>
      <div class="row">
        <label class="radio"><input type="radio" value="wry" bind:group={runtimeEngine} /> wry — WebView del sistema</label>
        <label class="radio"><input type="radio" value="cef" bind:group={runtimeEngine} /> cef — Chromium embebido</label>
      </div>
      {#if runtimeEngine === 'cef'}
        <label>Distribución CEF (requerida por el runtime cef)</label>
        <input type="text" bind:value={cefDir} placeholder="ruta con icudtl.dat, libcef.*, chrome_elf.dll, *.pak, locales/…" />
        <p class="hint">
          cef empaqueta el <b>Chromium oficial precompilado</b> (CEF ${''}
          <code>158.0.8127.108</code>): nada se compila. Sin cef_dir se usa la
          distribución vendorizada en el repo (<code>third_party/cef/packages</code>).
          Con <b>wry</b> el juego usa el WebView del sistema (más ligero).
        </p>
      {/if}

      <label>Formatos de salida</label>
      <div class="row">
        <label class="check"><input type="checkbox" bind:checked={formats.portable} /> portable 7z</label>
        <label class="check"><input type="checkbox" bind:checked={formats.web} /> web HTML5 (zip)</label>
        <label class="check"><input type="checkbox" bind:checked={formats.sfx} disabled={platform !== 'windows'} /> SFX instalador</label>
        <label class="check"><input type="checkbox" bind:checked={formats.deb} disabled={platform !== 'linux'} /> .deb</label>
        <label class="check"><input type="checkbox" bind:checked={formats.appimage} disabled={platform !== 'linux'} /> AppImage</label>
      </div>

      <label>Directorio de salida</label>
      <input type="text" bind:value={outDir} />

      <label>
        Calidad AVIF por carpeta de img/
        <button class="mini" onclick={addQuality}>+ añadir</button>
      </label>
      <div class="qualt">
        {#each qualities as q, i}
          <div class="row qrow">
            <input type="text" placeholder="carpeta" bind:value={q.folder} />
            <input type="number" min="0" max="100" bind:value={q.quality} />
            <span>%</span>
            <button class="mini danger" onclick={() => removeQuality(i)}>✕</button>
          </div>
        {/each}
        <p class="hint">Sin entrada: calidad por defecto 100 (casi sin pérdida).</p>
      </div>

      <label>Parches de motor (opt-in, se aplican sobre la copia staging)</label>
      <div class="row">
        <label class="check"><input type="checkbox" bind:checked={patches.resolution} /> resolution · escalado dinámico</label>
        <label class="check"><input type="checkbox" bind:checked={patches.preload} /> preload · precarga agresiva</label>
        <label class="check"><input type="checkbox" bind:checked={errlog} /> errlog · registro de errores</label>
      </div>
      <p class="hint"><code>mvforge patches list</code> para el registro completo.</p>

      <label>Core de motor actualizado (opcional)</label>
      <input type="text" bind:value={coreDir} placeholder="ruta a RPG-MV-Ace o a un rebuild pixi 5/8 (vacío = sin cambio)" />
      <p class="hint">
        Trasplanta el core sobre la copia staging y ajusta los scripts del index.html
        (plugins.js y main.js se conservan). <code>mvforge core check</code> para inspeccionar.
      </p>
    </div>
  </section>

  <section class="card">
    <h2>3 · Build</h2>
    <div class="row">
      <button class="primary big" onclick={build} disabled={running}>
        {running ? `Construyendo… ${Math.round(progress * 100)}%` : '⚒ Construir release'}
      </button>
      {#if running}
        <button class="danger" onclick={cancelBuild}>✕ Cancelar</button>
      {/if}
    </div>
    {#if running}
      <div class="bar"><div class="fill" style="width: {progress * 100}%"></div></div>
    {/if}

    {#if events.length}
      <div class="log">
        {#each events as e}
          <div class="line {e.level}">
            <span class="step">[{e.step}]</span> {e.detail}
          </div>
        {/each}
      </div>
    {/if}

    {#if buildError}
      <p class="error">✗ {buildError}</p>
    {/if}

    {#if result}
      <div class="summary">
        {#if result.avif}
          <p>
            🖼 AVIF: {result.avif.converted} imágenes · {result.avif.failed} fallos ·
            {(result.avif.orig_bytes / 1048576).toFixed(1)} → {(result.avif.avif_bytes / 1048576).toFixed(1)} MB
          </p>
        {/if}
        {#if result.prune}
          <p>🗑 Poda: {result.prune.referenced} referenciados · {result.prune.candidates.length} eliminados</p>
        {/if}
        {#if result.rewrite}
          <p>🔗 Refs: {result.rewrite.files_changed} archivos reescritos · {result.rewrite.replacements} literales</p>
        {/if}
        {#if result.patches?.length}
          <p>🧩 Parches: {result.patches.join(' · ')}</p>
        {/if}
        {#if result.core}
          <p>🧩 Core: {result.core.text}</p>
        {/if}
        {#if result.runtime_engine}
          <p>🚀 Runtime: {result.runtime_engine === 'cef' ? 'cef — Chromium embebido' : 'wry — WebView del sistema'}</p>
        {/if}
        <p>📋 error.log plugin: {result.errlog ? 'inyectado ✓' : 'no'}</p>
        <table>
          <thead><tr><th>Artefacto</th><th>Ruta</th><th>Tamaño</th></tr></thead>
          <tbody>
            {#each result.artifacts as a}
              <tr>
                <td>{a.kind}</td>
                <td class="mono">{a.path}</td>
                <td>{(a.size / 1048576).toFixed(2)} MB</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </section>

  <section class="card">
    <h2>3 · Localización</h2>
    <p class="hint">
      Aplica un catálogo CSV (columnas id,original,translation,ref) sobre una copia del
      proyecto; los originales quedan intactos. Con «simular» solo informa, sin escribir.
    </p>
    <div class="grid">
      <label>Catálogo CSV</label>
      <input type="text" bind:value={locCsv} placeholder="/ruta/al/mvforge-textos.csv" />

      <label>Directorio de salida (vacío = &lt;proyecto&gt;-loc)</label>
      <input type="text" bind:value={locOut} placeholder="deja vacío para usar el predeterminado" />

      <label class="check row">
        <input type="checkbox" bind:checked={locDry} /> simular (dry-run, no escribe nada)
      </label>
    </div>
    <div class="row" style="margin-top: 10px">
      <button class="primary" onclick={applyLoc} disabled={locBusy || !locCsv}>
        {locBusy ? 'Aplicando…' : locDry ? 'Simular traducción' : '⚒ Aplicar traducción'}
      </button>
    </div>
    {#if locError}
      <p class="error">✗ {locError}</p>
    {/if}
    {#if locReport}
      <div class="summary">
        <p>🌐 {locReport.summary} de {locReport.total} textos</p>
        <p class="hint mono">
          destino: {locReport.target}
          {#if locReport.stale?.length}
            · desfasados: {locReport.stale.join(', ')}
          {/if}
          {#if locReport.missing?.length}
            · sin destino: {locReport.missing.join(', ')}
          {/if}
        </p>
      </div>
    {/if}
  </section>

  {#if webview && !webview.found}
    <section class="card warnbox">
      <h2>WebView</h2>
      {#each webview.instructions as ins}<p>→ {ins}</p>{/each}
    </section>
  {/if}
</main>

<style>
  :global(body) {
    margin: 0;
    font-family: system-ui, 'Segoe UI', Roboto, sans-serif;
    background: #0f1117;
    color: #e6e9f0;
  }
  main {
    max-width: 860px;
    margin: 0 auto;
    padding: 24px 16px 60px;
  }
  header h1 {
    margin: 0;
    font-size: 1.7rem;
  }
  .tag {
    font-size: 0.6em;
    vertical-align: super;
    color: #7aa2f7;
  }
  .ver {
    margin-left: 8px;
    font-size: 0.75rem;
    color: #73daca;
  }
  .sub {
    color: #8b93a7;
    margin: 4px 0 12px;
    font-size: 0.9rem;
  }
  .card {
    background: #161a23;
    border: 1px solid #232936;
    border-radius: 12px;
    padding: 16px 20px;
    margin: 16px 0;
  }
  .card h2 {
    margin: 0 0 12px;
    font-size: 1rem;
    color: #7aa2f7;
  }
  label {
    display: block;
    font-size: 0.85rem;
    color: #aab3c5;
    margin: 6px 0;
  }
  input[type='text'],
  input[type='number'] {
    width: 100%;
    box-sizing: border-box;
    background: #0f1117;
    color: #e6e9f0;
    border: 1px solid #2a3142;
    border-radius: 8px;
    padding: 8px 10px;
    margin-top: 4px;
    font-size: 0.95rem;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
    margin: 8px 0;
  }
  .radio,
  .check {
    display: inline-flex;
    gap: 6px;
    align-items: center;
    color: #e6e9f0;
    cursor: pointer;
  }
  button {
    background: #2a3142;
    color: #e6e9f0;
    border: 0;
    border-radius: 8px;
    padding: 8px 18px;
    font-size: 0.9rem;
    cursor: pointer;
  }
  button:disabled {
    opacity: 0.45;
    cursor: default;
  }
  button.primary {
    background: #7aa2f7;
    color: #0f1117;
    font-weight: 600;
  }
  button.big {
    padding: 12px 32px;
    font-size: 1.05rem;
  }
  button.mini {
    padding: 3px 10px;
    font-size: 0.78rem;
  }
  button.danger {
    background: #a5425b;
  }
  .badge {
    border-radius: 999px;
    padding: 4px 12px;
    font-size: 0.78rem;
    font-weight: 600;
  }
  .badge.ok {
    background: #1d3b2a;
    color: #73daca;
  }
  .badge.warn {
    background: #3b351d;
    color: #e0af68;
  }
  .badge.bad {
    background: #3b1d24;
    color: #f7768e;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .chip {
    background: #0f1117;
    border: 1px solid #2a3142;
    border-radius: 999px;
    padding: 4px 10px;
    font-size: 0.78rem;
  }
  .chip.warn {
    border-color: #e0af68;
    color: #e0af68;
  }
  .bar {
    height: 10px;
    background: #0f1117;
    border-radius: 6px;
    overflow: hidden;
    margin: 10px 0;
  }
  .fill {
    height: 100%;
    background: linear-gradient(90deg, #7aa2f7, #73daca);
    transition: width 0.4s;
  }
  .log {
    background: #0a0c10;
    border: 1px solid #232936;
    border-radius: 8px;
    max-height: 220px;
    overflow-y: auto;
    padding: 10px;
    font-family: ui-monospace, monospace;
    font-size: 0.78rem;
    margin: 10px 0;
  }
  .line.warn {
    color: #e0af68;
  }
  .line.error {
    color: #f7768e;
  }
  .step {
    color: #7aa2f7;
  }
  .error {
    color: #f7768e;
  }
  .summary p {
    margin: 4px 0;
    font-size: 0.9rem;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    margin-top: 10px;
    font-size: 0.85rem;
  }
  th,
  td {
    text-align: left;
    padding: 6px 10px;
    border-bottom: 1px solid #232936;
  }
  .mono {
    font-family: ui-monospace, monospace;
    font-size: 0.78rem;
  }
  .qualt .qrow input[type='text'] {
    width: 220px;
  }
  .qualt .qrow input[type='number'] {
    width: 90px;
  }
  .hint {
    color: #8b93a7;
    font-size: 0.78rem;
  }
  .warnbox {
    border-color: #e0af68;
  }
  .grid {
    display: grid;
    grid-template-columns: 1fr;
  }
  @media (max-width: 640px) {
    .qualt .qrow input[type='text'] {
      width: 150px;
    }
  }
</style>
