// Diagnostics, pruning and RPG MV asset crypto commands.
package main

import (
	"context"
	"encoding/hex"
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/reaver961025/mvforge/pkg/assetaudit"
	"github.com/reaver961025/mvforge/pkg/corecheck"
	"github.com/reaver961025/mvforge/pkg/doctor"
	"github.com/reaver961025/mvforge/pkg/engine"
	"github.com/reaver961025/mvforge/pkg/rpgmvcrypt"
)

func cmdDoctor(args []string) {
	c := parseCommon(args, false, false)
	proj := loadProject(c)
	cfg := loadCfg(c)

	var audioKeep []string
	if cfg.Audio.Enabled {
		audioKeep = audioKeepFor(cfg)
	}
	rep, err := doctor.Run(proj.Root, doctor.Options{
		Platform:      c.platform,
		KeepSystemImg: cfg.Prune.KeepSystemImg,
		KeepGlobs:     cfg.Prune.Keep,
		AudioKeepExts: audioKeep,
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
	if len(rep.Audit.AudioDead) > 0 {
		printf("audio no cargable (%d): referenciado por nombre pero el motor pide %s —",
			len(rep.Audit.AudioDead), strings.Join(audioKeepFor(cfg), ", "))
		for i, d := range rep.Audit.AudioDead {
			if i >= 10 {
				printf("  … y %d más", len(rep.Audit.AudioDead)-10)
				break
			}
			printf("  %s", d)
		}
	}
	if len(rep.Audit.DynamicFolders) > 0 {
		printf("carpetas de carga dinámica (%d): %s", len(rep.Audit.DynamicFolders),
			strings.Join(rep.Audit.DynamicFolders, ", "))
		printf("  se conservan enteras en la poda (%d archivos salvados por la regla)", rep.Audit.DynamicKept)
	}
	if len(rep.WindowsPaths) > 0 {
		printf("rutas estilo Windows en %d archivos JS (el parche winpaths las normaliza en runtime):", len(rep.WindowsPaths))
		for i, w := range rep.WindowsPaths {
			if i >= 10 {
				printf("  … y %d más", len(rep.WindowsPaths)-10)
				break
			}
			printf("  %s", w)
		}
	}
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
	proj, err := engine.Detect(*project)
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
		Root: proj.Root, Mode: mode, Key: k, Engine: proj.Spec(),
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
	var audioKeep []string
	if cfg.Audio.Enabled {
		audioKeep = audioKeepFor(cfg)
	}
	rep, err := assetaudit.Audit(proj.Root, assetaudit.Options{
		KeepSystemImg: cfg.Prune.KeepSystemImg,
		KeepGlobs:     cfg.Prune.Keep,
		AudioKeepExts: audioKeep,
	})
	if err != nil {
		fatal("%v", err)
	}
	printf("%s — dry-run (usa 'build' para aplicar sobre el release):", rep.Summary())
	for _, cand := range rep.Candidates {
		printf("  %s", cand)
	}
	if len(rep.AudioDead) > 0 {
		printf("audio referenciado en formato no cargable (el motor pide %s; quedará en silencio):",
			strings.Join(audioKeepFor(cfg), ", "))
		for i, d := range rep.AudioDead {
			if i >= 10 {
				printf("  … y %d más", len(rep.AudioDead)-10)
				break
			}
			printf("  %s", d)
		}
	}
}
