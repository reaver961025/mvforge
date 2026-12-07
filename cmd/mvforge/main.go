// Command mvforge builds enhanced RPG Maker MV game releases: AVIF image
// conversion with per-folder quality, reference rewriting, unused-asset
// pruning, taurin runtime bundling, webview diagnostics, error logging and
// portable/installer packaging.
package main

import (
	"context"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/reaver961025/mvforge/pkg/assetaudit"
	"github.com/reaver961025/mvforge/pkg/audioconv"
	"github.com/reaver961025/mvforge/pkg/avifconv"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/corecheck"
	"github.com/reaver961025/mvforge/pkg/doctor"
	"github.com/reaver961025/mvforge/pkg/installer"
	"github.com/reaver961025/mvforge/pkg/loc"
	"github.com/reaver961025/mvforge/pkg/mvproject"
	"github.com/reaver961025/mvforge/pkg/packager"
	"github.com/reaver961025/mvforge/pkg/patches"
	"github.com/reaver961025/mvforge/pkg/pipeline"
	"github.com/reaver961025/mvforge/pkg/rpgmvcrypt"
	"github.com/reaver961025/mvforge/pkg/taurinrt"
)

const version = "0.10.0"

const usage = `mvforge ` + version + ` — releases mejorados de juegos RPG Maker MV

Uso:
  mvforge build    -project DIR [-config FILE] [-platform linux|windows]
                   [-formats portable,web,sfx,deb,appimage,all] [-out DIR] [-level 0-9]
                   [-variants es,en]  un paquete extra por idioma (loc/<lang>.csv)
  mvforge doctor   -project DIR [-platform linux|windows]
                   diagnostica el proyecto: integridad del núcleo, webview/runtime,
                   tamaños por formato, candidatos a poda, referencias rotas y plugins
  mvforge check    -project DIR     alias de doctor
  mvforge prune    -project DIR     muestra qué se eliminaría (dry-run) con la config actual
  mvforge convert  -project DIR     solo convierte imágenes (en una copia staging)
  mvforge audio    -project DIR     solo convierte audio WAV/M4A a OGG Opus (staging)
  mvforge decrypt  -project DIR [-key HEX] [-remove] [-update-system false]
                   descifra los assets RPG Maker MV: rpgmvp/rpgmvo/rpgmvm →
                   png/ogg/m4a con la clave de data/System.json; deja los
                   assets en claro y baja hasEncryptedImages/hasEncryptedAudio
  mvforge encrypt  -project DIR [-key HEX] [-remove] [-update-system false]
                   cifra los assets planos (png/ogg/m4a) al formato RPG Maker
                   MV: rpgmvp/rpgmvo/rpgmvm
  mvforge loc      extract -project DIR [-out FILE]
                   vuelca todo el texto traducible (diálogos, nombres, términos del
                   sistema) a un CSV con IDs estables; re-ejecutar conserva traducciones
  mvforge loc      apply -project DIR -loc FILE [-out DIR]
                   inyecta las traducciones del catálogo en una copia del proyecto
  mvforge patches  list              parches de motor opcionales disponibles (registro)
  mvforge core     check -project DIR
                   versiones declaradas por el core (RPGMAKER_VERSION, pixi)
  mvforge core     upgrade -project DIR -from CORE [-out DIR]
                   trasplanta un core actualizado (RPG-MV-Ace, pixi 5/8) a una copia
  mvforge install  -project DIR     instala el juego directamente en este equipo
  mvforge mcp                       servidor MCP para agentes IA (stdio)
  mvforge mcp-http [-addr :3333]    servidor MCP sobre HTTP streamable
  mvforge tui                       interfaz de terminal interactiva
  mvforge version

Flags globales (antes del subcomando no hace falta; van después):
  -project   ruta raíz del proyecto RPG Maker MV (contiene index.html, js/, data/, img/)
  -config    ruta a mvforge.toml (opcional; defaults incorporados)
  -platform  linux (default) | windows
  -formats   lista separada por comas: portable,web,sfx,deb,appimage,all
             web = zip con index.html en la raíz, listo para hosts estáticos (itch.io…)
  -variants  idiomas separados por comas; cada uno busca loc/<lang>.csv junto al
             proyecto y añade artefactos con sufijo -<lang> (build)
  -out       directorio de salida (default ./dist-cli)
  -level     compresión 7z 0..9 (default: la de la config, 9)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "build":
		cmdBuild(args)
	case "doctor", "check":
		cmdDoctor(args)
	case "prune":
		cmdPrune(args)
	case "convert":
		cmdConvert(args)
	case "audio":
		cmdAudio(args)
	case "decrypt":
		cmdCrypt(rpgmvcrypt.DecryptMode, args)
	case "encrypt":
		cmdCrypt(rpgmvcrypt.EncryptMode, args)
	case "loc":
		cmdLoc(args)
	case "patches":
		cmdPatches(args)
	case "core":
		cmdCore(args)
	case "install":
		cmdInstall(args)
	case "version":
		fmt.Println("mvforge " + version)
	case "mcp":
		runMCPServer("stdio", "")
	case "mcp-http":
		addr := ":3333"
		fs := flag.NewFlagSet("mcp-http", flag.ExitOnError)
		fs.StringVar(&addr, "addr", addr, "dirección HTTP")
		fs.Parse(args)
		runMCPServer("http", addr)
	case "tui":
		runTUI()
	default:
		fmt.Fprintf(os.Stderr, "subcomando desconocido: %s\n\n%s", cmd, usage)
		os.Exit(2)
	}
}

type common struct {
	project, cfgPath, platform, formats, out, variants, runtime string
	level                                                       int
}

func parseCommon(args []string, withFormats, withVariants bool) common {
	fs := flag.NewFlagSet(cmd(), flag.ExitOnError)
	c := common{platform: "linux", formats: "portable", out: "dist-cli", level: -1}
	fs.StringVar(&c.project, "project", "", "ruta del proyecto MV")
	fs.StringVar(&c.cfgPath, "config", "", "ruta a mvforge.toml")
	fs.StringVar(&c.platform, "platform", c.platform, "linux|windows")
	fs.StringVar(&c.runtime, "runtime", "", "wry|cef (wry = WebView del sistema; cef = Chromium embebido, default: config)")
	if withFormats {
		fs.StringVar(&c.formats, "formats", c.formats, "portable,sfx,deb,appimage,all")
	}
	if withVariants {
		fs.StringVar(&c.variants, "variants", "", "idiomas separados por comas (es,en)")
	}
	fs.StringVar(&c.out, "out", c.out, "directorio de salida")
	fs.IntVar(&c.level, "level", c.level, "nivel de compresión 7z (0..9)")
	fs.Parse(args)
	return c
}

func cmd() string {
	if len(os.Args) > 1 {
		return os.Args[1]
	}
	return "mvforge"
}

func loadProject(c common) *mvproject.Project {
	if c.project == "" {
		fatal("falta -project (carpeta raíz del juego RPG Maker MV)")
	}
	p, err := mvproject.Detect(c.project)
	if err != nil {
		fatal("%v", err)
	}
	printf("proyecto: %s — %q (%dx%d)", p.Root, p.Title, p.Width, p.Height)
	return p
}

func loadCfg(c common) config.Config {
	cfg, err := config.Load(c.cfgPath)
	if err != nil {
		fatal("%v", err)
	}
	if c.level >= 0 && c.level <= 9 {
		switch {
		case c.level == 0:
			cfg.Package.Compression = "store"
		case c.level <= 3:
			cfg.Package.Compression = "fast"
		case c.level <= 5:
			cfg.Package.Compression = "normal"
		default:
			cfg.Package.Compression = "max"
		}
	}
	return cfg
}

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
		printf("avif: %d convertidas, %d fallos, %.1f MB → %.1f MB en %s",
			res.Avif.Converted, res.Avif.Failed,
			float64(res.Avif.OrigBytes)/1048576, float64(res.Avif.AvifBytes)/1048576,
			res.Avif.Duration.Round(time.Millisecond))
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
		printf("audio: %d WAV → OGG Opus (%.1f MB → %.1f MB)",
			res.Audio.Converted, float64(res.Audio.OrigBytes)/1048576, float64(res.Audio.OpusBytes)/1048576)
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

func cmdPatches(args []string) {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "list", "":
		printf("parches de motor disponibles (se aplican en orden de registro):")
		for _, p := range patches.Registry {
			def := ""
			if p.DefaultOn {
				def = " [activo por defecto; se controla con [error_log]]"
			}
			printf("  %-10s v%-6s %s%s", p.ID, p.Version, p.Name, def)
			printf("             %s", p.Description)
		}
		printf("\nactiva parches con [patches] enabled = [\"resolution\", \"preload\"] en mvforge.toml;")
		printf("se aplican sobre la copia staging (el proyecto fuente nunca se toca).")
	default:
		fatal("patches: subcomando desconocido %q (solo hay 'list')", sub)
	}
}

func cmdCore(args []string) {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet("core "+sub, flag.ExitOnError)
	var project, from, out string
	fs.StringVar(&project, "project", "", "ruta del proyecto MV")
	fs.StringVar(&from, "from", "", "core actualizado: proyecto MV o carpeta con js/ (upgrade)")
	fs.StringVar(&out, "out", "", "salida (upgrade: directorio, default <project>-core)")
	fs.Parse(args)

	switch sub {
	case "check", "":
		if project == "" {
			fatal("core check: falta -project")
		}
		info := corecheck.Detect(project)
		printf("core: %s", info.Summary())
		if len(info.CoreFiles) > 0 {
			printf("  archivos: %s", strings.Join(info.CoreFiles, ", "))
		}
		if info.Updated {
			printf("  el core no es el stock de MV (pixi >= 5): los plugins heredados pueden comportarse distinto")
		}
	case "upgrade":
		if project == "" {
			fatal("core upgrade: falta -project")
		}
		if from == "" {
			fatal("core upgrade: falta -from (core actualizado)")
		}
		if out == "" {
			out = project + "-core"
		}
		printf("copiando el proyecto a %s…", out)
		if err := os.RemoveAll(out); err != nil {
			fatal("core upgrade: %v", err)
		}
		if err := loc.CopyTree(project, out); err != nil {
			fatal("core upgrade: %v", err)
		}
		rep, err := corecheck.Upgrade(corecheck.UpgradeOptions{Source: from, Target: out})
		if err != nil {
			fatal("core upgrade: %v", err)
		}
		printf("core: %s", rep.Text)
		for _, s := range rep.Removed {
			printf("[aviso] script retirado del index: %s", s)
		}
		printf("proyecto con core actualizado: %s (los originales quedan intactos)", out)
	default:
		fatal("core: subcomando desconocido %q (usa 'core check' o 'core upgrade')", sub)
	}
}

func cmdLoc(args []string) {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet("loc "+sub, flag.ExitOnError)
	var project, out, locFile string
	fs.StringVar(&project, "project", "", "ruta del proyecto MV")
	fs.StringVar(&out, "out", "", "salida (extract: CSV, default <project>/loc/mvforge-textos.csv; apply: directorio, default <project>-loc)")
	fs.StringVar(&locFile, "loc", "", "catálogo CSV con traducciones (apply)")
	fs.Parse(args)

	if project == "" {
		fatal("loc %s: falta -project", sub)
	}
	if _, err := mvproject.Detect(project); err != nil {
		fatal("loc %s: %v", sub, err)
	}

	switch sub {
	case "extract":
		if out == "" {
			out = filepath.Join(project, "loc", "mvforge-textos.csv")
		}
		rep, err := loc.Extract(loc.Options{ProjectDir: project})
		if err != nil {
			fatal("loc extract: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			fatal("loc extract: %v", err)
		}
		if err := loc.WriteCatalog(out, rep.Rows); err != nil {
			fatal("loc extract: %v", err)
		}
		printf("catálogo: %s", out)
		printf("textos: %d", rep.Total)
		names := make([]string, 0, len(rep.Files))
		for n := range rep.Files {
			names = append(names, n)
		}
		sort.Strings(names)
		files := make([]string, 0, len(names))
		for _, n := range names {
			files = append(files, fmt.Sprintf("%s=%d", n, rep.Files[n]))
		}
		printf("por archivo: %s", strings.Join(files, ", "))
		printf("\ntraduce la columna 'translation' (los IDs son estables; re-ejecutar extract conserva lo ya traducido)")
	case "apply":
		if locFile == "" {
			fatal("loc apply: falta -loc (catálogo CSV)")
		}
		if out == "" {
			out = project + "-loc"
		}
		printf("copiando el proyecto a %s…", out)
		if err := os.RemoveAll(out); err != nil {
			fatal("loc apply: %v", err)
		}
		if err := loc.CopyTree(project, out); err != nil {
			fatal("loc apply: %v", err)
		}
		rep, err := loc.Apply(loc.ApplyOptions{ProjectDir: out, CSVPath: locFile})
		if err != nil {
			fatal("loc apply: %v", err)
		}
		printf("loc: %s de %d textos", rep.Summary(), rep.Total)
		for _, id := range rep.Stale {
			printf("[aviso] desfasado (el original cambió): %s", id)
		}
		for _, id := range rep.Missing {
			printf("[aviso] destino no encontrado: %s", id)
		}
		printf("proyecto traducido: %s (los originales quedan intactos)", out)
	default:
		fatal("loc: subcomando desconocido %q (usa 'loc extract' o 'loc apply')", sub)
	}
}

func cmdDoctor(args []string) {
	c := parseCommon(args, false, false)
	proj := loadProject(c)
	cfg := loadCfg(c)

	rep, err := doctor.Run(proj.Root, doctor.Options{
		Platform:      c.platform,
		KeepSystemImg: cfg.Prune.KeepSystemImg,
		KeepGlobs:     cfg.Prune.Keep,
	})
	if err != nil {
		fatal("doctor: %v", err)
	}

	// núcleo
	printf("núcleo: %s (%d/%d archivos presentes)", rep.Engine.Kind, len(rep.Engine.Present), len(rep.Engine.Present)+len(rep.Engine.Missing))
	if len(rep.Engine.Missing) > 0 {
		printf("  FALTAN: %s", strings.Join(rep.Engine.Missing, ", "))
	}
	if rep.Engine.MixerPlugin {
		printf("  plugin RPG Mixer de RPG-MV-Ace instalado (audio multiformato en runtime)")
	}
	printf("core: %s", corecheck.Detect(proj.Root).Summary())

	// plugins
	if len(rep.Plugins) > 0 {
		printf("plugins: %d en plugins.js", len(rep.Plugins))
		if len(rep.MissingPlugins) > 0 {
			printf("  SIN ARCHIVO: %s", strings.Join(rep.MissingPlugins, ", "))
		}
	}

	// entorno
	printf("webview: %s", rep.Webview.Summary())
	printf("runtime taurin (%s): %s", c.platform, rep.Runtime)

	// recursos
	printf("img:    %s", fmtExtStats(rep.Images))
	printf("audio:  %s", fmtExtStats(rep.Audio))
	printf("auditoría: %s", rep.Audit.Summary())
	if len(rep.BrokenRefs) > 0 {
		printf("referencias rotas (%d):", len(rep.BrokenRefs))
		for i, b := range rep.BrokenRefs {
			if i >= 15 {
				printf("  … y %d más", len(rep.BrokenRefs)-15)
				break
			}
			printf("  %s", b)
		}
	}

	for _, w := range rep.Warnings {
		printf("[aviso] %s", w)
	}
	printf("veredicto: %s", rep.Verdict())
}

// fmtExtStats renders per-extension stats sorted by size (largest first).
func fmtExtStats(s doctor.ExtStats) string {
	type row struct {
		ext   string
		count int
		bytes int64
	}
	rows := make([]row, 0, len(s.ByExt))
	for e, x := range s.ByExt {
		rows = append(rows, row{e, x.Count, x.Bytes})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].bytes > rows[j].bytes })
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		parts = append(parts, fmt.Sprintf("%s %d (%.1f MB)", r.ext, r.count, float64(r.bytes)/1048576))
	}
	return fmt.Sprintf("%d archivos, %.1f MB [%s]", s.Total, float64(s.TotalBytes)/1048576, strings.Join(parts, ", "))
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
	res, err := enc.ConvertTree(context.Background(), filepath.Join(proj.Root, "audio"), 0, true)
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
func cmdCrypt(mode rpgmvcrypt.Mode, args []string) {
	fs := flag.NewFlagSet(string(mode), flag.ExitOnError)
	project := fs.String("project", "", "ruta raíz del proyecto MV (index.html, js/, data/, img/)")
	keyHex := fs.String("key", "", "clave hex de 32 caracteres; por defecto se lee de data/System.json")
	remove := fs.Bool("remove", false, "borra el archivo original tras convertirlo con éxito")
	updateSystem := fs.Bool("update-system", true, "ajusta hasEncryptedImages/hasEncryptedAudio en System.json")
	fs.Parse(args)

	if *project == "" {
		fatal("falta -project (carpeta raíz del juego RPG Maker MV)")
	}
	proj, err := mvproject.Detect(*project)
	if err != nil {
		fatal("%v", err)
	}
	printf("proyecto: %s — %q", proj.Root, proj.Title)

	var k rpgmvcrypt.Key
	if strings.TrimSpace(*keyHex) != "" {
		k, err = rpgmvcrypt.ParseKey(*keyHex)
	} else {
		k, err = rpgmvcrypt.LoadKey(proj.Root)
		if err == nil {
			printf("clave: leída de data/System.json (%s…)", hex.EncodeToString(k[:8]))
		}
	}
	if err != nil {
		fatal("%s: %v", mode, err)
	}

	st, err := rpgmvcrypt.Run(context.Background(), rpgmvcrypt.Options{
		Root: proj.Root, Mode: mode, Key: k,
		RemoveSource: *remove, UpdateSystem: *updateSystem,
	})
	if err != nil {
		fatal("%s: %v", mode, err)
	}
	printf("%s: %s", mode, st.Summary())
	for _, f := range st.Failures {
		printf("  fallo: %s", f)
	}
}

func cmdPrune(args []string) {
	c := parseCommon(args, false, false)
	proj := loadProject(c)
	cfg := loadCfg(c)
	rep, err := assetaudit.Audit(proj.Root, assetaudit.Options{
		KeepSystemImg: cfg.Prune.KeepSystemImg,
		KeepGlobs:     cfg.Prune.Keep,
	})
	if err != nil {
		fatal("%v", err)
	}
	printf("%s — dry-run (usa 'build' para aplicar sobre el release):", rep.Summary())
	for _, cand := range rep.Candidates {
		printf("  %s", cand)
	}
}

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
	res, err := bin.ConvertTree(context.Background(), filepath.Join(proj.Root, "img"), 0,
		func(rel string) int { return cfg.Avif.QualityForPath(rel) }, false)
	if err != nil {
		fatal("%v", err)
	}
	var conv, fail int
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
	}
	printf("convertidas: %d (fallos %d) — %.1f MB → %.1f MB (dry: originales intactos)", conv, fail, float64(orig)/1048576, float64(av)/1048576)
}

func cmdInstall(args []string) {
	c := parseCommon(args, true, false)
	proj := loadProject(c)
	// instalar directamente: staging + runtime + InstallLocal
	cfg := loadCfg(c)
	work, err := os.MkdirTemp("", "mvforge-install-*")
	if err != nil {
		fatal("%v", err)
	}
	res, err := pipeline.Run(context.Background(), pipeline.Options{
		ProjectPath: c.project,
		Cfg:         cfg,
		Platform:    c.platform,
		Formats:     []string{},
		OutputDir:   work,
		WorkDir:     work,
	})
	if err != nil {
		fatal("install: %v", err)
	}
	meta := installer.Meta{
		Name:    packager.SanitizeTitle(proj.Title),
		Title:   proj.Title,
		Version: "1.0.0",
		ExeName: taurinrt.ExeName(c.platform),
	}
	if res.StagedGame == "" || res.StagedGame == res.StagingDir {
		fatal("install: no hay runtime taurin vendored para %s (ejecuta scripts/build_taurin_%s.sh)", c.platform, c.platform)
	}
	dest, err := installer.InstallLocal(res.StagedGame, meta, "")
	if err != nil {
		fatal("install: %v", err)
	}
	printf("instalado en %s — ejecuta '%s' desde el PATH o búscalo en el menú de aplicaciones.", dest, meta.Name)
}

func printf(format string, a ...any) {
	fmt.Printf(format+"\n", a...)
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "mvforge: "+format+"\n", a...)
	os.Exit(1)
}
