// Package pipeline orchestrates the full release build:
// detect → webview check → stage copy → AVIF conversion → reference rewrite
// → asset pruning → error-logger injection → taurin runtime → packaging
// (portable 7z, Windows SFX, deb, AppImage) and install.sh.
//
// The source project is never modified: all mutations happen on a staged
// copy. Progress is reported through a callback so any interface (CLI, TUI,
// GUI, MCP) can reuse the same core.
package pipeline

import (
        "context"
        "fmt"
        "io"
        "os"
        "path/filepath"
        "sort"
        "strings"
        "time"

        "github.com/reaver961025/mvforge/pkg/assetaudit"
        "github.com/reaver961025/mvforge/pkg/casefix"
        "github.com/reaver961025/mvforge/pkg/audioconv"
        "github.com/reaver961025/mvforge/pkg/avifconv"
        "github.com/reaver961025/mvforge/pkg/cefvendor"
        "github.com/reaver961025/mvforge/pkg/config"
        "github.com/reaver961025/mvforge/pkg/convcache"
        "github.com/reaver961025/mvforge/pkg/corecheck"
        "github.com/reaver961025/mvforge/pkg/installer"
        "github.com/reaver961025/mvforge/pkg/loc"
        "github.com/reaver961025/mvforge/pkg/mvproject"
        "github.com/reaver961025/mvforge/pkg/packager"
        "github.com/reaver961025/mvforge/pkg/patches"
        "github.com/reaver961025/mvforge/pkg/refrewrite"
        "github.com/reaver961025/mvforge/pkg/relfilter"
        "github.com/reaver961025/mvforge/pkg/rpgmvcrypt"
        "github.com/reaver961025/mvforge/pkg/taurinrt"
        "github.com/reaver961025/mvforge/pkg/webviewcheck"
)

// Event is a progress notification.
type Event struct {
        Step     string  `json:"step"`     // "convert", "rewrite", "prune", "package"...
        Detail   string  `json:"detail"`   // human-readable detail
        Progress float64 `json:"progress"` // 0..1 overall
        Level    string  `json:"level"`    // "info" | "warn" | "error"
}

// Options for a pipeline run.
type Options struct {
        ProjectPath string
        Cfg         config.Config
        // Platform: "linux" or "windows".
        Platform string
        // Formats: subset of portable, sfx (windows), deb, appimage, installsh.
        Formats []string
        // OutputDir receives the artifacts.
        OutputDir string
        // WorkDir for the staged copy (default: os temp).
        WorkDir string
        // Parallelism for AVIF conversion.
        Parallelism int
        // LocFile is an optional CSV translation catalog (see pkg/loc) applied
        // to the staged data/ right after the copy, enabling language variants.
        LocFile string
        // Variant is the language tag of LocFile; it becomes the artifact-name
        // suffix (e.g. "es" → Title-es-portable.7z) and empty means base build.
        Variant string
        // Report receives progress events (optional).
        Report func(Event)
}

// Result summarizes the whole run.
type Result struct {
        Project       *mvproject.Project       `json:"project"`
        Webview       *webviewcheck.Result     `json:"webview"`
        Avif          *AvifSummary             `json:"avif"`
        Audio         *AudioSummary            `json:"audio"`
        Rewrite       *refrewrite.Stats        `json:"rewrite"`
        Prune         *assetaudit.Report       `json:"prune"`
        CaseFix       *casefix.Report          `json:"casefix,omitempty"`
        Decrypt       int                      `json:"decrypt,omitempty"`
        ErrLog        bool                     `json:"errlog"`
        Patches       []string                 `json:"patches"`
        Core          *corecheck.UpgradeReport `json:"core,omitempty"`
        RuntimeEngine string                   `json:"runtime_engine"`
        Loc           *loc.ApplyReport         `json:"loc,omitempty"`
        StagingDir    string                   `json:"staging_dir"`
        StagedGame    string                   `json:"staged_game"`
        Runtime       *taurinrt.Runtime        `json:"-"`
        Artifacts     []Artifact               `json:"artifacts"`
}

// AudioSummary aggregates the audio stage: dead-format purge + transcode.
type AudioSummary struct {
        Converted int   `json:"converted"`
        Failed    int   `json:"failed"`
        OrigBytes int64 `json:"orig_bytes"`
        OpusBytes int64 `json:"opus_bytes"`
        // CacheHits cuenta los .ogg servidos desde el caché de conversiones.
        CacheHits int `json:"cache_hits"`
        // Format/Bitrate (v0.14): formato final elegido ("" = modo legado
        // WAV→OGG Opus) y bitrate objetivo aplicado (0 = default del formato).
        Format   string   `json:"format,omitempty"`
        Bitrate  int      `json:"bitrate,omitempty"`
        KeepExts []string `json:"keep_exts,omitempty"`
        // PurgedFiles/PurgedBytes: duplicados de audio purgados por estar en
        // extensiones que el motor nunca pide en el destino.
        PurgedFiles int   `json:"purged_files,omitempty"`
        PurgedBytes int64 `json:"purged_bytes,omitempty"`
        // DeadAudio: audio REFERENCIADO pero en formato no cargable (el juego
        // queda en silencio para esos nombres; ver los avisos del prune).
        DeadAudio int `json:"dead_audio,omitempty"`
}

// Artifact is one produced file.
type Artifact struct {
        Kind string `json:"kind"` // portable7z, sfx, deb, appimage, installsh
        Path string `json:"path"`
        Size int64  `json:"size"`
}

// AvifSummary aggregates conversion results.
type AvifSummary struct {
        Converted int            `json:"converted"`
        Failed    int            `json:"failed"`
        OrigBytes int64          `json:"orig_bytes"`
        AvifBytes int64          `json:"avif_bytes"`
        Duration  time.Duration  `json:"duration_ms"`
        Quality   map[string]int `json:"quality"` // subfolder -> quality used
        // CacheHits cuenta los .avif servidos desde el caché de conversiones
        // (no se re-codificaron).
        CacheHits int `json:"cache_hits"`
}

func (o Options) emit(step, detail string, progress float64) {
        if o.Report != nil {
                o.Report(Event{Step: step, Detail: detail, Progress: progress, Level: "info"})
        }
}

func (o Options) emitWarn(detail string) {
        if o.Report != nil {
                o.Report(Event{Step: "warn", Detail: detail, Level: "warn"})
        }
}

// Run executes the full pipeline.
func Run(ctx context.Context, o Options) (*Result, error) {
        res := &Result{}

        // OutputDir absoluto desde el inicio: la GUI/TUI pueden lanzarse con
        // cualquier cwd y las rutas de artefactos reportadas (GUI/MCP) deben
        // ser completas; también estabiliza os.Rename de artefactos.
        if o.OutputDir != "" {
                if abs, err := filepath.Abs(o.OutputDir); err == nil {
                        o.OutputDir = abs
                }
        }

        // 1) detect
        o.emit("detect", "detectando proyecto…", 0.02)
        proj, err := mvproject.Detect(o.ProjectPath)
        if err != nil {
                return nil, err
        }
        res.Project = proj
        o.emit("detect", fmt.Sprintf("proyecto: %s (%dx%d, título %q)", proj.Root, proj.Width, proj.Height, proj.Title), 0.05)

        // 2) webview check (informational; the pipeline continues regardless)
        wv := webviewcheck.Check()
        res.Webview = &wv
        if !wv.Found {
                o.emitWarn("webview no encontrado: " + strings.Join(wv.Instructions, " | "))
        } else if wv.Obsolete {
                o.emitWarn("webview obsoleto: " + strings.Join(wv.Notes, " | "))
        }

        // 3) staging copy
        work := o.WorkDir
        if work == "" {
                work, err = os.MkdirTemp("", "mvforge-build-*")
                if err != nil {
                        return nil, err
                }
        }
        staging := filepath.Join(work, "game")
        o.emit("stage", "copiando el proyecto a staging…", 0.08)
        if err := copyTree(proj.Root, staging); err != nil {
                return nil, fmt.Errorf("pipeline: copiando a staging: %w", err)
        }
        // 3a) auditoría de la raíz: los ficheros sueltos junto a index.html
        // que ningún texto del juego referencia (presets del generador del
        // editor, notas del autor, tooling) son datos accesorios del
        // proyecto de entrada — no llegan al release.
        if dropped := relfilter.AuditRootFiles(staging, func(msg string) {
                o.emitWarn(msg)
        }); len(dropped) > 0 {
                o.emit("stage", fmt.Sprintf("stage: %d ficheros sueltos de la raíz sin referencia eliminados (datos accesorios del proyecto)", len(dropped)), 0.085)
        }
        res.StagingDir = staging
        res.StagedGame = staging

        // 3b) localization variant: apply a translation catalog to the staged
        // data/ before any other step touches the copy.
        if o.LocFile != "" {
                o.emit("loc", fmt.Sprintf("aplicando el catálogo de traducción (%s)…", o.Variant), 0.09)
                lrep, err := loc.Apply(loc.ApplyOptions{ProjectDir: staging, CSVPath: o.LocFile})
                if err != nil {
                        return nil, fmt.Errorf("loc: %w", err)
                }
                res.Loc = lrep
                o.emit("loc", "loc: "+lrep.Summary(), 0.095)
                for _, id := range lrep.Stale {
                        o.emitWarn("loc: texto desfasado (el original cambió): " + id)
                }
                for _, id := range lrep.Missing {
                        o.emitWarn("loc: destino no encontrado (el evento cambió): " + id)
                }
        }

        // 3c) core upgrade: transplant an updated engine core (RPG-MV-Ace,
        // pixi 5/8 rebuilds) into staging before anything touches the copy.
        if o.Cfg.Core.UpgradeDir != "" {
                dir := o.Cfg.Core.UpgradeDir
                if !filepath.IsAbs(dir) {
                        dir = filepath.Join(proj.Root, dir)
                }
                o.emit("core", "trasplantando el core actualizado desde "+dir+"…", 0.1)
                rep, err := corecheck.Upgrade(corecheck.UpgradeOptions{Source: dir, Target: staging})
                if err != nil {
                        return nil, fmt.Errorf("core: %w", err)
                }
                res.Core = rep
                o.emit("core", "core: "+rep.Text, 0.105)
        }

        // 3d) auto-decrypt: proyectos con imágenes/audio cifrados (cabecera
        // RPGMV: extensiones .rpgmvp/.rpgmvo/.rpgmvm y variantes .png_/.ogg_
        // /.m4a_ de Translator++). El staging es una copia: se descifra ahí,
        // el proyecto original no se toca. Sin esto la conversión AVIF se
        // salta los archivos cifrados (no son .png) y el release conserva
        // archivos que ningún paso puede procesar.
        if rpgmvcrypt.HasEncrypted(staging) {
                o.emit("decrypt", "proyecto cifrado detectado: descifrando en staging…", 0.1)
                k, err := rpgmvcrypt.LoadKey(staging)
                if err != nil {
                        return nil, fmt.Errorf("decrypt: %w (¿proyecto sin clave en System.json? usa mvforge decrypt manual)", err)
                }
                st, err := rpgmvcrypt.Run(ctx, rpgmvcrypt.Options{
                        Root: staging, Mode: rpgmvcrypt.DecryptMode, Key: k,
                        RemoveSource: true, UpdateSystem: true,
                })
                if err != nil {
                        return nil, fmt.Errorf("decrypt: %w", err)
                }
                res.Decrypt = st.Scanned - st.Skipped - st.Failed
                o.emit("decrypt", fmt.Sprintf("decrypt: %d archivos descifrados (%d fallidos)", st.Converted, st.Failed), 0.1)
                for i, f := range st.Failures {
                        if i == 5 {
                                o.emitWarn(fmt.Sprintf("decrypt: … y %d fallos más", len(st.Failures)-i))
                                break
                        }
                        o.emitWarn("decrypt: " + f)
                }
        }

        // 3.5) caché de conversiones persistente: fuera del árbol del juego
        // (el release de un juego llevó una vez la caché dentro de www/).
        // Los builds siguientes (y las variantes de distribución -variants)
        // reutilizan las conversiones AVIF/audio sin re-codificar. La clave
        // mezcla el hash del archivo fuente con calidad/effort/bitrate y la
        // versión del codificador: cambiar un parámetro convierte en un
        // cache miss, no en un resultado equivocado. Se abre una vez por Run
        // y lo comparten los pasos 4 y 4b.
        var cache *convcache.Cache
        if o.Cfg.Conversions.CacheEnabled(o.Platform) {
                cacheDir := convcache.ResolveDir(proj.Root, o.Cfg.Conversions.CacheDir)
                if c, err := convcache.OpenRoot(cacheDir); err != nil {
                        // disco del padre no escribible: mejor caché dentro del
                        // árbol (los copiadores la excluyen) que sin caché
                        if c2, err2 := convcache.Open(proj.Root); err2 == nil {
                                cache = c2
                                o.emitWarn("caché de conversiones: " + err.Error() + " — usando " + c2.Dir())
                        } else {
                                o.emitWarn("caché de conversiones: " + err.Error() + " — se re-codificará")
                        }
                } else {
                        cache = c
                        if o.Cfg.Conversions.CleanCache {
                                cache.Prune()
                        }
                        if mb := float64(cache.SizeBytes()) / 1048576; mb > 0 {
                                o.emit("cache", fmt.Sprintf("caché de conversiones: %.1f MB reutilizables en %s", mb, c.Dir()), 0.095)
                        }
                }
        }

        // 4) AVIF conversion
        if o.Cfg.Avif.Enabled {
                o.emit("convert", "convirtiendo imágenes a AVIF…", 0.1)
                bin, err := avifconv.Find(taurinrt.CurrentPlatform(), "amd64")
                if err != nil {
                        return nil, err
                }
                results, err := bin.ConvertTree(ctx, filepath.Join(staging, "img"), o.Parallelism, o.Cfg.Avif.Effort,
                        func(rel string) int { return o.Cfg.Avif.QualityForPath(rel) }, true, cache)
                if err != nil {
                        return nil, err
                }
                sum := &AvifSummary{Quality: map[string]int{}}
                for _, r := range results {
                        if r.Err != nil {
                                sum.Failed++
                                o.emitWarn(fmt.Sprintf("avif: %s: %v", filepath.Base(r.Src), r.Err))
                                continue
                        }
                        sum.Converted++
                        sum.OrigBytes += r.OrigBytes
                        sum.AvifBytes += r.NewBytes
                        sum.Duration += r.Duration
                        sum.Quality[r.Subfolder] = r.Quality
                        if r.CacheHit {
                                sum.CacheHits++
                        }
                }
                res.Avif = sum
                if sum.Failed > 0 {
                        o.emitWarn(fmt.Sprintf("AVIF: %d imágenes fallaron", sum.Failed))
                }
                o.emit("convert", fmt.Sprintf("AVIF: %d imágenes (%.1f MB → %.1f MB)",
                        sum.Converted, float64(sum.OrigBytes)/1048576, float64(sum.AvifBytes)/1048576), 0.45)
        } else {
                o.emit("convert", "conversión AVIF deshabilitada", 0.45)
        }

        // 4b) audio (v0.14): purga de duplicados en formatos que el motor nunca
        // pide en el destino + transcodificación al formato final elegido
        // (opus/vorbis/mp3/aac, bitrate configurable). Va antes del rewrite para
        // que los reescritores de literales y del audioFileExt vean el estado
        // final de audio/.
        var audioKeep []string
        if o.Cfg.Audio.Enabled {
                audioKeep = o.audioKeepExts()
                sum := &AudioSummary{KeepExts: audioKeep}
                o.emit("audio", fmt.Sprintf("audio: el motor pide %s; purgando duplicados de otros formatos…",
                        strings.Join(audioKeep, ", ")), 0.48)
                purged, pstats := audioconv.PurgeDeadFormats(filepath.Join(staging, "audio"), audioKeep, false)
                sum.PurgedFiles, sum.PurgedBytes = pstats.Files, pstats.Bytes
                if pstats.Files > 0 {
                        o.emit("audio", fmt.Sprintf("audio: %d duplicados en formato muerto purgados (%.1f MB)",
                                pstats.Files, float64(pstats.Bytes)/1048576), 0.49)
                        for i, p := range purged {
                                if i == 8 {
                                        o.emitWarn(fmt.Sprintf("audio: … y %d duplicados muertos más", len(purged)-i))
                                        break
                                }
                                o.emitWarn("audio: duplicado no cargable eliminado: " + p)
                        }
                }

                format, _ := audioconv.ParseFormat(o.Cfg.Audio.Format)
                var enc *audioconv.Encoder
                if format != "" {
                        if e, err := audioconv.FindFFmpeg(); err == nil {
                                enc = e
                        } else if e2, err2 := audioconv.Find(); err2 == nil {
                                enc = e2
                                o.emitWarn("audio: ffmpeg no disponible; " + e2.Name() +
                                        " solo convierte WAV/FLAC → Opus (no transcodifica OGG/M4A/MP3 ya comprimidos)")
                        }
                } else if e, err := audioconv.Find(); err == nil {
                        enc = e
                }
                if enc == nil {
                        if format != "" {
                                o.emitWarn("audio: sin codificador — transcodificación omitida")
                        } else {
                                o.emitWarn("audio: sin codificador — paso WAV omitido")
                        }
                } else {
                        label := "WAV → OGG Opus"
                        if format != "" {
                                label = fmt.Sprintf("audio → %s %dk", format, bitrateFor(format, o.Cfg.Audio.Bitrate))
                        }
                        o.emit("audio", "audio: transcodificando "+label+"…", 0.5)
                        results, err := enc.ConvertTree(ctx, filepath.Join(staging, "audio"),
                                audioconv.Opts{Format: format, Bitrate: o.Cfg.Audio.Bitrate},
                                o.Parallelism, false, cache)
                        if err != nil {
                                // no abortar todo el build por un audio problemático:
                                // degradar a warning como el paso AVIF
                                o.emitWarn("audio: " + err.Error())
                        }
                        for _, r := range results {
                                if r.Err != nil {
                                        sum.Failed++
                                        o.emitWarn("audio: " + r.Err.Error())
                                        continue
                                }
                                if r.Skipped {
                                        continue
                                }
                                sum.Converted++
                                sum.OrigBytes += r.OrigBytes
                                sum.OpusBytes += r.NewBytes
                                if r.CacheHit {
                                        sum.CacheHits++
                                }
                        }
                        sum.Format, sum.Bitrate = o.Cfg.Audio.Format, o.Cfg.Audio.Bitrate
                        if sum.Converted > 0 {
                                extra := ""
                                if sum.CacheHits > 0 {
                                        extra = fmt.Sprintf(", %d desde caché", sum.CacheHits)
                                }
                                o.emit("audio", fmt.Sprintf("audio: %d ficheros %s (%.1f MB → %.1f MB%s)",
                                        sum.Converted, label, float64(sum.OrigBytes)/1048576,
                                        float64(sum.OpusBytes)/1048576, extra), 0.52)
                        }
                }
                res.Audio = sum
        }

        // 5) reference rewrite
        o.emit("rewrite", "reescribiendo referencias…", 0.5)
        st, err := refrewrite.Rewrite(staging)
        if err != nil {
                return nil, err
        }
        res.Rewrite = st
        if o.Cfg.Audio.Format != "" {
                // audio final distinto del .ogg estándar (mp3/aac) o refuerzo del
                // .ogg: parche del audioFileExt del motor + literales de audio hacia
                // la extensión final del release
                f, _ := audioconv.ParseFormat(o.Cfg.Audio.Format)
                aSt, err := refrewrite.RewriteAudio(staging, f.Ext())
                if err != nil {
                        return nil, err
                }
                st.FilesChanged += aSt.FilesChanged
                st.Replacements += aSt.Replacements
                st.EnginePatches = append(st.EnginePatches, aSt.EnginePatches...)
        }
        for _, note := range st.EnginePatches {
                o.emit("rewrite", note, 0.52)
        }
        if len(st.RemainingRefs) > 0 {
                o.emitWarn(fmt.Sprintf("quedan %d referencias .png/.jpg en JS (el runtime taurin las resuelve vía fallback .avif)", len(st.RemainingRefs)))
        }

        // 6) prune
        if o.Cfg.Prune.Enabled {
                o.emit("prune", "auditando recursos sin usar…", 0.55)
                rep, err := assetaudit.Audit(staging, assetaudit.Options{
                        KeepSystemImg: o.Cfg.Prune.KeepSystemImg,
                        KeepGlobs:     o.Cfg.Prune.Keep,
                        AudioKeepExts: audioKeep,
                })
                if err != nil {
                        return nil, err
                }
                res.Prune = rep
                n, err := assetaudit.Prune(staging, rep)
                if err != nil {
                        return nil, err
                }
                o.emit("prune", fmt.Sprintf("poda: %s (se eliminaron %d archivos)", rep.Summary(), n), 0.62)
                if len(rep.AudioDead) > 0 {
                        if res.Audio != nil {
                                res.Audio.DeadAudio = len(rep.AudioDead)
                        }
                        for i, d := range rep.AudioDead {
                                if i == 8 {
                                        o.emitWarn(fmt.Sprintf("prune: … y %d más de audio referenciado en formato no cargable", len(rep.AudioDead)-i))
                                        break
                                }
                                o.emitWarn("prune: audio referenciado en formato que el motor no carga en el destino (quedará en silencio): " + d)
                        }
                }
        }

        // 6b) casefix: alias de mayúsculas/minúsculas. Tras la poda, el
        // disco tiene solo lo que sobrevive; los nombres que el juego pide
        // con otro caso (juegos autorados en Windows + plugins que componen
        // nombres en runtime) reciben un hardlink con el caso pedido. Sin
        // esto el menú abre sin retratos en Linux ("fallo al cargar imagen:
        // img/menus/faces/faces3/actor_1.avif").
        {
                cfRep, err := casefix.Fix(staging)
                if err != nil {
                        return nil, fmt.Errorf("casefix: %w", err)
                }
                res.CaseFix = cfRep
                if len(cfRep.Aliases) > 0 {
                        o.emit("casefix", "casefix: "+cfRep.Summary(), 0.63)
                        for i, a := range cfRep.Aliases {
                                if i == 6 {
                                        o.emit("casefix", fmt.Sprintf("casefix: … y %d alias más", len(cfRep.Aliases)-i), 0.63)
                                        break
                                }
                                o.emit("casefix", "casefix: "+a, 0.63)
                        }
                }
        }

        // 7) engine patches (registry; errlog keeps its legacy [error_log] switch)
        active := patches.Select(o.Cfg.ErrorLog.Enabled, o.Cfg.Patches.Enabled)
        for _, id := range o.Cfg.Patches.Enabled {
                if patches.Get(id) == nil {
                        o.emitWarn("patches: desconocido " + id + " (disponibles: " +
                                strings.Join(patches.IDs(), ", ") + ")")
                }
        }
        for _, p := range active {
                o.emit("patch", fmt.Sprintf("parche %s v%s: %s…", p.ID, p.Version, p.Name), 0.65)
                changed, err := p.Apply(staging)
                if err != nil {
                        return nil, fmt.Errorf("parche %s: %w", p.ID, err)
                }
                _ = changed
                res.Patches = append(res.Patches, p.ID+":"+p.Version)
                if p.ID == "errlog" {
                        res.ErrLog = true
                }
        }

        // 8) runtime + packaging
        if err := os.MkdirAll(o.OutputDir, 0o755); err != nil {
                return nil, err
        }
        engine := o.Cfg.Runtime.Engine
        if engine == "" {
                engine = taurinrt.EngineWry
        }
        if !taurinrt.ValidEngine(engine) {
                return nil, fmt.Errorf("runtime %q desconocido (usa wry o cef)", engine)
        }
        rt, err := taurinrt.FindEngine(o.Platform, engine)
        if err != nil {
                if engine == taurinrt.EngineCef {
                        // el usuario pidió cef explícitamente: sin binario no hay
                        // fallback silencioso a wry
                        return nil, fmt.Errorf("runtime cef: %w", err)
                }
                o.emitWarn("runtime taurin no vendored para " + o.Platform + " — solo se empaqueta el juego (sin runtime)")
                rt = nil
        }
        if rt != nil && engine == taurinrt.EngineCef {
                cefDir := o.Cfg.Runtime.CefDir
                if cefDir == "" {
                        // sin cef_dir: usar la distribución CEF vendorizada en el repo
                        // (third_party/cef/packages → caché del usuario). Si tampoco hay
                        // paquetes vendorizados, error claro con ambas salidas.
                        vend, verr := cefvendor.Ensure(o.Platform, func(m string) { o.emit("runtime", m, 0.85) })
                        if verr != nil {
                                return nil, fmt.Errorf("runtime cef: falta [runtime] cef_dir con la distribución CEF (icudtl.dat, libcef.*, chrome_elf.dll, *.pak) y no hay paquetes vendorizados: %w", verr)
                        }
                        cefDir = vend
                        o.emit("runtime", fmt.Sprintf("CEF vendorizado: Chromium %s desde %s", cefvendor.ChromiumVersion, cefDir), 0.88)
                } else {
                        if !filepath.IsAbs(cefDir) {
                                cefDir = filepath.Join(proj.Root, cefDir)
                        }
                }
                if err := taurinrt.ValidateCefBundle(cefDir, o.Platform); err != nil {
                        return nil, err
                }
                rt.CefDir = cefDir
                o.emit("runtime", "runtime cef: Chromium embebido desde "+cefDir, 0.9)
        }
        res.Runtime = rt
        res.RuntimeEngine = engine

        formats := o.Formats
        if len(formats) == 0 {
                formats = []string{"portable"}
        }
        want := func(f string) bool {
                for _, x := range formats {
                        if x == f || x == "all" {
                                return true
                        }
                }
                return false
        }

        // 8a) portable (staging release dir reused by every installer)
        releaseDir := filepath.Join(work, "release")
        san := packager.SanitizeTitle(proj.Title)
        if o.Variant != "" {
                san += "-" + o.Variant
        }
        var stagedGame string
        po := packager.Options{
                Platform:         o.Platform,
                Engine:           engine,
                GameTitle:        san, // con sufijo de variante: cada build nombra su propio dir/7z
                CompressionLevel: o.Cfg.Package.CompressionLevel(),
        }
        if rt != nil {
                po.RuntimeExe = rt.ExePath()
                // libdav1d del bundle (solo wry/linux); cef no la necesita. v0.13.0:
                // RPATH plano — las libs se copian al mismo nivel que el exe.
                if taurinrt.NeedsDav1d(o.Platform, engine) {
                        if libDir := filepath.Join(rt.Dir, "lib"); libExists(libDir) {
                                po.RuntimeLibDir = libDir
                        }
                }
                po.RuntimeCefDir = rt.CefDir
                if o.Platform == "windows" && engine == taurinrt.EngineWry {
                        // WebView2Loader.dll y demás DLLs junto al exe
                        dlls, _ := filepath.Glob(filepath.Join(rt.Dir, "*.dll"))
                        po.RuntimeExtras = dlls
                }
                gd, err := packager.Stage(releaseDir, staging, po)
                if err != nil {
                        return nil, err
                }
                stagedGame = gd
                res.StagedGame = gd
        } else {
                // sin runtime: solo se empaqueta el juego (www) tal cual
                stagedGame = staging
        }

        meta := installer.Meta{
                Name:        san,
                Title:       proj.Title,
                Version:     "1.0.0",
                ExeName:     taurinrt.ExeNameFor(o.Platform, engine),
                Description: proj.Title + " (RPG Maker MV, runtime taurin " + engine + ")",
        }
        if rt != nil {
                // flags del engine (cef añade --url="file://$PWD/www/index.html" y
                // --cache-path="…/userdata"): AppRun y el launcher del .deb los
                // necesitan para que la URL resuelva (ambos hacen cd al directorio
                // del juego antes del exec)
                meta.LaunchArgs = strings.Join(rt.LaunchArgs(), " ")
                if engine == taurinrt.EngineCef {
                        // el launcher cef (cefclient en windows) abre su ventana a
                        // 800x600 fijos; la preferencia cefclient.window_restore
                        // pre-sembrada con la resolución del juego (package.json) hace
                        // que la ventana se abra al tamaño correcto
                        if err := taurinrt.SeedCefWindowPrefs(stagedGame, proj.Width, proj.Height); err != nil {
                                return nil, err
                        }
                }
        }
        if o.Variant != "" {
                meta.Title = proj.Title + " [" + o.Variant + "]"
                meta.Description = meta.Title + " (RPG Maker MV, runtime taurin " + engine + ")"
        }

        if want("portable") {
                o.emit("package", "comprimiendo bundle portable (7z)…", 0.7)
                target := stagedGame
                if target == staging {
                        // sin runtime: copiar www tal cual a un dir release
                        gd := filepath.Join(releaseDir, san)
                        if err := copyTree(staging, filepath.Join(gd, "www")); err != nil {
                                return nil, err
                        }
                        target = gd
                }
                archive, err := packager.Compress7z(target, o.Cfg.Package.CompressionLevel())
                if err != nil {
                        return nil, err
                }
                res.Artifacts = append(res.Artifacts, artifact("portable7z", archive))
                o.emit("package", "portable: "+filepath.Base(archive), 0.8)
        }

        // 8b) web (HTML5): zip con index.html en la raíz, listo para hosts
        // estáticos/itch.io. Siempre usa el staging procesado (sin runtime ni
        // launchers), independientemente de que haya runtime taurin vendored.
        if want("web") {
                o.emit("package", "preparando el bundle web (HTML5)…", 0.78)
                for _, w := range packager.WebRootCheck(staging) {
                        o.emitWarn("web: " + w)
                }
                out := filepath.Join(o.OutputDir, san+"-web.zip")
                if _, err := packager.CompressZip(staging, out, o.Cfg.Package.CompressionLevel()); err != nil {
                        return nil, err
                }
                res.Artifacts = append(res.Artifacts, artifact("web", out))
                o.emit("package", "web: "+filepath.Base(out), 0.8)
        }

        if want("sfx") && o.Platform == "windows" && stagedGame != staging {
                o.emit("package", "generando instalador SFX de Windows…", 0.82)
                seven, err := packager.Find7zz()
                if err != nil {
                        return nil, err
                }
                out := filepath.Join(o.OutputDir, san+"-setup.exe")
                if _, err := installer.BuildWindowsSFX(stagedGame, meta, out, seven, o.Cfg.Package.CompressionLevel()); err != nil {
                        return nil, err
                }
                res.Artifacts = append(res.Artifacts, artifact("sfx", out))
                o.emit("package", "instalador: "+filepath.Base(out), 0.9)
        }

        if o.Platform == "linux" && stagedGame != staging {
                if want("deb") {
                        o.emit("package", "generando .deb…", 0.84)
                        out := filepath.Join(o.OutputDir, san+"_1.0.0_amd64.deb")
                        if _, err := installer.BuildDeb(stagedGame, meta, out); err != nil {
                                return nil, err
                        }
                        res.Artifacts = append(res.Artifacts, artifact("deb", out))
                }
                if want("appimage") {
                        o.emit("package", "generando AppImage (squashfs xz)…", 0.88)
                        out := filepath.Join(o.OutputDir, san+"-x86_64.AppImage")
                        if _, err := installer.BuildAppImage(stagedGame, meta, out, "xz"); err != nil {
                                return nil, err
                        }
                        res.Artifacts = append(res.Artifacts, artifact("appimage", out))
                }
        }

        // mover artefactos al OutputDir (Compress7z ya escribe junto al staging)
        for i, a := range res.Artifacts {
                if filepath.Dir(a.Path) != o.OutputDir {
                        dst := filepath.Join(o.OutputDir, filepath.Base(a.Path))
                        if err := os.Rename(a.Path, dst); err != nil {
                                if err := copyFile(a.Path, dst); err != nil {
                                        return nil, err
                                }
                                os.Remove(a.Path)
                        }
                        res.Artifacts[i].Path = dst
                        res.Artifacts[i].Size = fileSize(dst)
                } else {
                        res.Artifacts[i].Size = fileSize(a.Path)
                }
        }

        // install.sh junto al 7z (linux); con variante lleva sufijo para no
        // sobrescribir el install.sh de la build base
        if o.Platform == "linux" && want("portable") {
                shName := "install.sh"
                if o.Variant != "" {
                        shName = "install-" + o.Variant + ".sh"
                }
                sh := filepath.Join(o.OutputDir, shName)
                if err := os.WriteFile(sh, []byte(installer.RenderInstallSh(meta)), 0o755); err != nil {
                        return nil, err
                }
                res.Artifacts = append(res.Artifacts, artifact("installsh", sh))
        }

        sort.Slice(res.Artifacts, func(i, j int) bool { return res.Artifacts[i].Kind < res.Artifacts[j].Kind })
        o.emit("done", "pipeline completado", 1.0)
        return res, nil
}

// CleanupStaging removes the working tree of a finished run. Run leaves
// StagingDir/StagedGame in place because callers legitimately read them
// (tests, cmd install, MCP/GUI reports); this helper lets long-lived
// processes drop the scratch tree once they are done with it.
func CleanupStaging(res *Result) {
        if res == nil {
                return
        }
        if res.StagingDir != "" {
                // v0.16: -work compartido — solo se retira el staging del
                // build (<work>/game y <work>/release); el directorio base
                // puede contener más cosas del usuario. Con el tmp del
                // sistema (default) el padre era el propio MkdirTemp y
                // removeAll(dir(game)) equivale a removeAll(dir).
                os.RemoveAll(res.StagingDir)
                if p := filepath.Join(filepath.Dir(res.StagingDir), "release"); p != res.StagingDir {
                        os.RemoveAll(p)
                }
        }
}

func artifact(kind, path string) Artifact {
        return Artifact{Kind: kind, Path: path, Size: fileSize(path)}
}

func fileSize(p string) int64 {
        st, err := os.Stat(p)
        if err != nil {
                return 0
        }
        return st.Size()
}

func copyTree(src, dst string) error {
        // img/ y audio/ (los árboles de GBs) se enlazan en duro cuando es posible:
        // el pipeline nunca muta esos ficheros en sitio dentro del staging — la
        // conversión REEMPLAZA (crea el .avif y desvincula el original) y el prune
        // solo borra, así que el enlace es seguro y evita duplicar GBs en /tmp.
        // El resto (js/, data/, index.html…) sí se reescribe in situ durante
        // rewrite/patch, y por eso se copia byte a byte.
        linkable := func(rel string) bool {
                return rel == "img" || strings.HasPrefix(rel, "img/") ||
                        rel == "audio" || strings.HasPrefix(rel, "audio/")
        }
        return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
                if err != nil {
                        return err
                }
                rel, err := filepath.Rel(src, p)
                if err != nil {
                        return err
                }
                // v0.14.3: el staging es la semilla del release — nada que no
                // pertenezca al juego (caché de conversiones, markdown, manifests de
                // Node, dotfiles, basura del SO) entra aquí. El filtro se aplica en
                // AMBAS copias (proyecto→staging y staging→release) por defensa en
                // profundidad.
                if rel != "." {
                        if d.IsDir() && relfilter.IsJunkDir(d.Name()) {
                                return filepath.SkipDir
                        }
                        if !d.IsDir() && relfilter.IsJunkFile(d.Name()) {
                                return nil
                        }
                }
                target := filepath.Join(dst, rel)
                if d.IsDir() {
                        return os.MkdirAll(target, 0o755)
                }
                if !d.Type().IsRegular() {
                        return nil
                }
                info, err := d.Info()
                if err != nil {
                        return err
                }
                perm := info.Mode().Perm()
                base := filepath.Base(p)
                if base == "taurin" || base == "taurin.exe" || strings.HasSuffix(base, ".sh") {
                        perm = 0o755
                }
                if linkable(rel) {
                        if os.Link(p, target) == nil {
                                return nil
                        }
                        // filesystem lleno o cross-device: copia byte a byte
                }
                return copyFile(p, target, perm)
        })
}

func copyFile(src, dst string, perm ...os.FileMode) error {
        in, err := os.Open(src)
        if err != nil {
                return err
        }
        defer in.Close()
        if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
                return err
        }
        p := os.FileMode(0o644)
        if len(perm) > 0 {
                p = perm[0]
        }
        out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, p)
        if err != nil {
                return err
        }
        defer out.Close()
        _, err = io.Copy(out, in)
        return err
}

// libExists reports whether the runtime bundle ships its lib/ directory.
func libExists(dir string) bool {
        st, err := os.Stat(dir)
        return err == nil && st.IsDir()
}

// audioKeepExts resuelve las extensiones de audio que el release conserva:
// las fijadas por el usuario en [audio] keep_exts o, si no, el automático del
// objetivo (.ogg en escritorio; + .m4a si el build incluye el formato web,
// que puede abrirse en Safari). Cuando se transcodifica a un formato final
// cuya extensión no está en la lista, se añade: el motor pedirá esa
// extensión tras el parche de audioFileExt.
func (o Options) audioKeepExts() []string {
        if len(o.Cfg.Audio.KeepExts) > 0 {
                return o.Cfg.Audio.KeepExts
        }
        web := false
        for _, f := range o.Formats {
                if f == "web" || f == "all" {
                        web = true
                        break
                }
        }
        keep := audioconv.AutoKeepExts(web)
        if f, ok := audioconv.ParseFormat(o.Cfg.Audio.Format); ok {
                if !extInList(keep, f.Ext()) {
                        keep = append(keep, f.Ext())
                }
        }
        return keep
}

// bitrateFor devuelve el bitrate efectivo de un formato (el fijado por el
// build o el default del formato).
func bitrateFor(f audioconv.Format, br int) int {
        if br > 0 {
                return br
        }
        return f.DefaultBitrate()
}

func extInList(exts []string, ext string) bool {
        for _, e := range exts {
                if strings.EqualFold(e, ext) {
                        return true
                }
        }
        return false
}
