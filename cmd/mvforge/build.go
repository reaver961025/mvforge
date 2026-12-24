// Build, install, convert and audio commands.
package main

import (
        "context"
        "fmt"
        "os"
        "path/filepath"
        "sort"
        "strings"
        "time"

        "github.com/reaver961025/mvforge/pkg/audioconv"
        "github.com/reaver961025/mvforge/pkg/avifconv"
        "github.com/reaver961025/mvforge/pkg/config"
        "github.com/reaver961025/mvforge/pkg/convcache"
        "github.com/reaver961025/mvforge/pkg/installer"
        "github.com/reaver961025/mvforge/pkg/loc"
        "github.com/reaver961025/mvforge/pkg/packager"
        "github.com/reaver961025/mvforge/pkg/pipeline"
        "github.com/reaver961025/mvforge/pkg/taurinrt"
)

func cmdBuild(args []string) {
        c := parseCommon(args, true, true)
        proj := loadProject(c)
        cfg := loadCfg(c)
        if c.runtime != "" {
                cfg.Runtime.Engine = c.runtime
        }

        variants := []string{}
        if strings.TrimSpace(c.variants) != "" {
                for _, v := range strings.Split(c.variants, ",") {
                        if v = strings.TrimSpace(v); v != "" {
                                variants = append(variants, v)
                        }
                }
        }

        t0 := time.Now()
        runOne := func(variant, locFile string) {
                if variant != "" {
                        printf("\n=== variante %s ===", variant)
                }
                res, err := pipeline.Run(context.Background(), pipeline.Options{
                        ProjectPath: c.project,
                        Cfg:         cfg,
                        Platform:    c.platform,
                        Formats:     strings.Split(c.formats, ","),
                        OutputDir:   c.out,
                        WorkDir:     c.work,
                        Parallelism: 0,
                        LocFile:     locFile,
                        Variant:     variant,
                        Report: func(e pipeline.Event) {
                                if e.Level == "warn" {
                                        printf("[aviso] %s", e.Detail)
                                } else {
                                        printf("[%s] %s", e.Step, e.Detail)
                                }
                        },
                })
                if err != nil {
                        fatal("build: %v", err)
                }
                printSummary(res)
                // el staging queda en /tmp/mvforge-build-*: limpiarlo tras el
                // resumen (la GUI/TUI/MCP ya lo hacen; el CLI no)
                pipeline.CleanupStaging(res)
        }

        runOne("", "")
        for _, v := range variants {
                locFile := filepath.Join(proj.Root, "loc", v+".csv")
                if _, err := os.Stat(locFile); err != nil {
                        fatal("variantes: falta %s (genera el catálogo con 'mvforge loc extract')", locFile)
                }
                runOne(v, locFile)
        }
        printf("\ntiempo total: %s", time.Since(t0).Round(time.Millisecond))
}

func printSummary(res *pipeline.Result) {
        printf("\n=== resumen ===")
        if res.Loc != nil {
                printf("loc: %s", res.Loc.Summary())
        }
        if res.Avif != nil {
                if res.Avif.CacheHits > 0 {
                        printf("avif: %d convertidas (%d desde caché), %d fallos, %.1f MB → %.1f MB en %s",
                                res.Avif.Converted, res.Avif.CacheHits, res.Avif.Failed,
                                float64(res.Avif.OrigBytes)/1048576, float64(res.Avif.AvifBytes)/1048576,
                                res.Avif.Duration.Round(time.Millisecond))
                } else {
                        printf("avif: %d convertidas, %d fallos, %.1f MB → %.1f MB en %s",
                                res.Avif.Converted, res.Avif.Failed,
                                float64(res.Avif.OrigBytes)/1048576, float64(res.Avif.AvifBytes)/1048576,
                                res.Avif.Duration.Round(time.Millisecond))
                }
                qualities := make([]string, 0, len(res.Avif.Quality))
                for k, v := range res.Avif.Quality {
                        qualities = append(qualities, fmt.Sprintf("%s=%d", k, v))
                }
                sort.Strings(qualities)
                printf("calidad por carpeta: %s", strings.Join(qualities, ", "))
        }
        if res.Rewrite != nil {
                printf("refs: %d archivos reescritos, %d literales .png/.jpg → .avif", res.Rewrite.FilesChanged, res.Rewrite.Replacements)
        }
        if res.Prune != nil {
                printf("poda: %s", res.Prune.Summary())
        }
        if res.Audio != nil {
                label := "WAV → OGG Opus"
                if res.Audio.Format != "" {
                        label = fmt.Sprintf("→ %s", res.Audio.Format)
                        if res.Audio.Bitrate > 0 {
                                label = fmt.Sprintf("→ %s %dk", res.Audio.Format, res.Audio.Bitrate)
                        }
                }
                extra := ""
                if res.Audio.CacheHits > 0 {
                        extra = fmt.Sprintf(", %d desde caché", res.Audio.CacheHits)
                }
                printf("audio: %d ficheros %s (%.1f MB → %.1f MB%s)",
                        res.Audio.Converted, label, float64(res.Audio.OrigBytes)/1048576,
                        float64(res.Audio.OpusBytes)/1048576, extra)
                if res.Audio.PurgedFiles > 0 {
                        printf("audio-purga: %d duplicados de formato muerto eliminados (%.1f MB — formatos que el motor nunca pide)",
                                res.Audio.PurgedFiles, float64(res.Audio.PurgedBytes)/1048576)
                }
                if res.Audio.DeadAudio > 0 {
                        printf("audio-muerto: %d ficheros de audio referenciados en formato no cargable (ver avisos; quedan en silencio)",
                                res.Audio.DeadAudio)
                }
        }
        printf("errorlog: %v", res.ErrLog)
        if res.Webview != nil {
                printf("webview: %s", res.Webview.Summary())
        }
        printf("\nartefactos:")
        for _, a := range res.Artifacts {
                printf("  %-10s %s (%.2f MB)", a.Kind, a.Path, float64(a.Size)/1048576)
        }
}

func cmdAudio(args []string) {
        c := parseCommon(args, false, false)
        proj := loadProject(c)
        cfg := loadCfg(c)
        audioDir := filepath.Join(proj.Root, "audio")

        if !cfg.Audio.Enabled {
                printf("audio: paso deshabilitado ([audio] enabled=false)")
                return
        }
        keep := audioKeepFor(cfg)
        printf("audio: el motor pide %s en el release (formatos conservados)", strings.Join(keep, ", "))

        // a) duplicados de formato muerto (dry-run: los originales intactos)
        purged, pstats := audioconv.PurgeDeadFormats(audioDir, keep, true)
        if pstats.Files > 0 {
                printf("purga plan: %d duplicados en formato muerto (%.1f MB) — el build los elimina", pstats.Files, float64(pstats.Bytes)/1048576)
                for i, p := range purged {
                        if i == 10 {
                                printf("  … y %d más", len(purged)-i)
                                break
                        }
                        printf("  %s", p)
                }
        } else {
                printf("purga plan: sin duplicados de formato muerto")
        }

        // b) transcodificación (dry-run)
        format, _ := audioconv.ParseFormat(cfg.Audio.Format)
        var enc *audioconv.Encoder
        if format != "" {
                if e, err := audioconv.FindFFmpeg(); err == nil {
                        enc = e
                } else if e2, err2 := audioconv.Find(); err2 == nil {
                        enc = e2
                        printf("[aviso] ffmpeg no disponible: %s no transcodifica OGG/M4A/MP3 ya comprimidos", e2.Name())
                }
        } else {
                if e, err := audioconv.Find(); err == nil {
                        enc = e
                }
        }
        if enc == nil {
                printf("codificador: NINGUNO — el build omitirá la transcodificación (instala ffmpeg o vendorea third_party/audioconv)")
                return
        }
        printf("codificador: %s", enc.Name())
        printf("dry-run: los originales del proyecto quedan intactos (usa 'build' para aplicar sobre el release)")
        results, err := enc.ConvertTree(context.Background(), audioDir,
                audioconv.Opts{Format: format, Bitrate: cfg.Audio.Bitrate}, 0, true, nil)
        if err != nil {
                fatal("audio: %v", err)
        }
        var conv int
        var orig int64
        for _, r := range results {
                conv++
                orig += r.OrigBytes
        }
        if conv == 0 {
                if format == "" {
                        printf("audio: no hay archivos .wav para convertir (formato final = keep)")
                } else {
                        printf("audio: no hay archivos de audio que transcodificar")
                }
                return
        }
        if format == "" {
                printf("candidatos: %d WAV (%.1f MB) → .ogg Opus 96k", conv, float64(orig)/1048576)
        } else {
                br := cfg.Audio.Bitrate
                if br == 0 {
                        br = format.DefaultBitrate()
                }
                printf("candidatos: %d ficheros de audio (%.1f MB) → %s %dk (%s)",
                        conv, float64(orig)/1048576, format, br, format.Ext())
        }
}

// audioKeepFor resuelve para los comandos informativos (audio/prune/doctor)
// las extensiones de audio que el release conservará con la config dada.
func audioKeepFor(cfg config.Config) []string {
        if len(cfg.Audio.KeepExts) > 0 {
                return cfg.Audio.KeepExts
        }
        keep := audioconv.AutoKeepExts(false)
        if f, ok := audioconv.ParseFormat(cfg.Audio.Format); ok {
                if !slicesContains(keep, f.Ext()) {
                        keep = append(keep, f.Ext())
                }
        }
        return keep
}

func slicesContains(list []string, v string) bool {
        for _, x := range list {
                if strings.EqualFold(x, v) {
                        return true
                }
        }
        return false
}

// cmdCrypt ejecuta mvforge decrypt / mvforge encrypt sobre el proyecto:
// convierte en sitio img/ y audio/ al formato RPGMV o al plano, con la clave
// de data/System.json (o -key) y las banderas hasEncrypted* al día.

func cmdConvert(args []string) {
        c := parseCommon(args, false, false)
        proj := loadProject(c)
        cfg := loadCfg(c)
        bin, err := avifconv.Find(taurinrt.CurrentPlatform(), "amd64")
        if err != nil {
                fatal("%v", err)
        }
        if v, err := bin.Version(context.Background()); err == nil {
                printf("avifenc: %s", v)
        } else {
                fatal("el avifenc vendido no funciona en este sistema: %v", err)
        }
        // convertir sobre una copia staging: el proyecto fuente queda intacto
        // (coherente con la ayuda y con 'audio')
        work, err := os.MkdirTemp("", "mvforge-convert-*")
        if err != nil {
                fatal("%v", err)
        }
        defer os.RemoveAll(work)
        staging := filepath.Join(work, "img")
        if err := loc.CopyTree(filepath.Join(proj.Root, "img"), staging); err != nil {
                fatal("convert: %v", err)
        }
        // caché de conversiones: 'convert' también alimenta/reusa el mismo
        // caché que 'build' (mismo proyecto, mismos parámetros). Misma
        // política de ubicación: nunca dentro del árbol del juego.
        var cache *convcache.Cache
        if c2, err := convcache.OpenRoot(convcache.ResolveDir(proj.Root, cfg.Conversions.CacheDir)); err == nil {
                cache = c2
        } else if c3, err3 := convcache.Open(proj.Root); err3 == nil {
                cache = c3
        }
        res, err := bin.ConvertTree(context.Background(), staging, 0, cfg.Avif.Effort,
                func(rel string) int { return cfg.Avif.QualityForPath(rel) }, false, cache)
        if err != nil {
                fatal("%v", err)
        }
        var conv, fail, hits int
        var orig, av int64
        for _, r := range res {
                if r.Err != nil {
                        fail++
                        printf("  fallo: %s: %v", filepath.Base(r.Src), r.Err)
                        continue
                }
                conv++
                orig += r.OrigBytes
                av += r.NewBytes
                if r.CacheHit {
                        hits++
                }
        }
        printf("convertidas: %d (fallos %d, %d desde caché) — %.1f MB → %.1f MB (dry: originales intactos, resultado en %s)",
                conv, fail, hits, float64(orig)/1048576, float64(av)/1048576, work)
}

func cmdInstall(args []string) {
        c := parseCommon(args, true, false)
        proj := loadProject(c)
        // instalar directamente: staging + runtime + InstallLocal
        cfg := loadCfg(c)
        if c.runtime != "" {
                cfg.Runtime.Engine = c.runtime
        }
        work, err := os.MkdirTemp("", "mvforge-install-*")
        if err != nil {
                fatal("%v", err)
        }
        defer os.RemoveAll(work)
        engine := cfg.Runtime.Engine
        if engine == "" {
                engine = taurinrt.EngineWry
        }
        res, err := pipeline.Run(context.Background(), pipeline.Options{
                ProjectPath: c.project,
                Cfg:         cfg,
                Platform:    c.platform,
                // "none": install solo necesita el staging staged, no artefactos;
                // un formato desconocido hace que want() skip todos los pasos de
                // empaquetado (7z/SFX/deb/appimage) — antes comprimía un 7z
                // completo que luego se borraba con el work dir
                Formats:   []string{"none"},
                OutputDir: work,
                WorkDir:   work,
        })
        if err != nil {
                fatal("install: %v", err)
        }
        defer pipeline.CleanupStaging(res)
        meta := installer.Meta{
                Name:    packager.SanitizeTitle(proj.Title),
                Title:   proj.Title,
                Version: "1.0.0",
                ExeName: taurinrt.ExeNameFor(c.platform, engine),
        }
        if res.Runtime == nil {
                fatal("install: no hay runtime vendored para %s/%s (third_party/taurin-bin)", c.platform, engine)
        }
        dest, err := installer.InstallLocal(res.StagedGame, meta, "")
        if err != nil {
                fatal("install: %v", err)
        }
        printf("instalado en %s — ejecuta '%s' desde el PATH o búscalo en el menú de aplicaciones.", dest, meta.Name)
}
