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
		if res.Audio.CacheHits > 0 {
			printf("audio: %d WAV → OGG Opus (%.1f MB → %.1f MB, %d desde caché)",
				res.Audio.Converted, float64(res.Audio.OrigBytes)/1048576, float64(res.Audio.OpusBytes)/1048576, res.Audio.CacheHits)
		} else {
			printf("audio: %d WAV → OGG Opus (%.1f MB → %.1f MB)",
				res.Audio.Converted, float64(res.Audio.OrigBytes)/1048576, float64(res.Audio.OpusBytes)/1048576)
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
	enc, err := audioconv.Find()
	if err != nil {
		fatal("audio: %v", err)
	}
	printf("codificador: %s", enc.Name())
	printf("dry-run: los originales del proyecto quedan intactos (usa 'build' para aplicar sobre el release)")
	res, err := enc.ConvertTree(context.Background(), filepath.Join(proj.Root, "audio"), 0, true, nil)
	if err != nil {
		fatal("audio: %v", err)
	}
	var conv int
	var orig int64
	for _, r := range res {
		conv++
		orig += r.OrigBytes
	}
	if conv == 0 {
		printf("audio: no hay archivos .wav para convertir")
		return
	}
	printf("candidatos: %d WAV (%.1f MB) → .ogg Opus 96k", conv, float64(orig)/1048576)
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
	// caché que 'build' (mismo proyecto, mismos parámetros)
	var cache *convcache.Cache
	if c2, err := convcache.Open(proj.Root); err == nil {
		cache = c2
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
