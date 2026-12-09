// Localization, engine-core and patch commands.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/reaver961025/mvforge/pkg/corecheck"
	"github.com/reaver961025/mvforge/pkg/loc"
	"github.com/reaver961025/mvforge/pkg/mvproject"
	"github.com/reaver961025/mvforge/pkg/patches"
)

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
