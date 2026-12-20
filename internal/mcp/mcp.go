// Package mcp implements the MCP server (Model Context Protocol) for AI
// agents: tools to analyze/build/prune games, plus skills (resources) that
// teach the agent how to use mvforge.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/reaver961025/mvforge/pkg/assetaudit"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/engine"
	"github.com/reaver961025/mvforge/pkg/pipeline"
	"github.com/reaver961025/mvforge/pkg/rpgmvcrypt"
	"github.com/reaver961025/mvforge/pkg/webviewcheck"

	"github.com/reaver961025/mvforge/internal/version"
)

// ---------- input/output types ----------

type emptyIn struct{}

type versionOut struct {
	Version string `json:"version"`
}

type webviewOut struct {
	Found        bool     `json:"found"`
	Version      string   `json:"version,omitempty"`
	AVIFNative   bool     `json:"avif_native"`
	Obsolete     bool     `json:"obsolete"`
	Source       string   `json:"source,omitempty"`
	Notes        []string `json:"notes"`
	Instructions []string `json:"instructions"`
}

type analyzeIn struct {
	Path string `json:"path" jsonschema:"ruta raíz del proyecto RPG Maker MV"`
}

type analyzeOut struct {
	Title       string   `json:"title"`
	Root        string   `json:"root"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
	Images      int      `json:"images"`
	ImageMB     float64  `json:"image_mb"`
	Audio       int      `json:"audio"`
	Plugins     []string `json:"plugins"`
	PruneDryRun []string `json:"prune_dry_run,omitempty"`
	PruneMB     float64  `json:"prune_mb"`
}

type buildIn struct {
	Project  string         `json:"project" jsonschema:"ruta raíz del proyecto MV"`
	Platform string         `json:"platform,omitempty" jsonschema:"linux o windows (default linux)"`
	Formats  []string       `json:"formats,omitempty" jsonschema:"portable,web,sfx,deb,appimage,all (web=zip HTML5 para hosts estáticos/itch.io)"`
	Out      string         `json:"out,omitempty" jsonschema:"directorio de salida (default dist-cli)"`
	Quality  map[string]int `json:"quality,omitempty" jsonschema:"calidad AVIF por subcarpeta de img (0-100), ej. pictures=75"`
	Engine   string         `json:"engine,omitempty" jsonschema:"runtime del release: wry (WebView del sistema) o cef (Chromium embebido, oficial CEF); default wry"`
	Variants []string       `json:"variants,omitempty" jsonschema:"idiomas separados; cada uno aplica loc/<lang>.csv y añade artefactos -<lang>"`
	LocDir   string         `json:"loc_dir,omitempty" jsonschema:"directorio con <lang>.csv; default <project>/loc"`
	Patches  []string       `json:"patches,omitempty" jsonschema:"parches de motor: resolution, preload (vacío = ninguno)"`
	ErrLog   *bool          `json:"errlog,omitempty" jsonschema:"inyecta el logger de errores en runtime (default true)"`
}

type buildOut struct {
	Artifacts []artifactOut `json:"artifacts"`
	Avif      string        `json:"avif_summary"`
	Prune     string        `json:"prune_summary"`
	Webview   string        `json:"webview_summary"`
	ErrLog    bool          `json:"errlog_injected"`
	Runtime   string        `json:"runtime_engine,omitempty"`
}

type artifactOut struct {
	Kind string  `json:"kind"`
	Path string  `json:"path"`
	MB   float64 `json:"mb"`
}

type cryptIn struct {
	Project      string `json:"project" jsonschema:"ruta raíz del proyecto MV"`
	Key          string `json:"key,omitempty" jsonschema:"clave hex de 32 caracteres; por defecto se lee de data/System.json"`
	RemoveSource bool   `json:"remove_source,omitempty" jsonschema:"borra el original tras convertirlo con éxito"`
	UpdateSystem *bool  `json:"update_system,omitempty" jsonschema:"ajusta hasEncryptedImages/hasEncryptedAudio en System.json (default true)"`
}

type cryptOut struct {
	Mode     string   `json:"mode"`
	Summary  string   `json:"summary"`
	Failures []string `json:"failures,omitempty"`
}

// addCryptTool registra mvforge_decrypt_assets / mvforge_encrypt_assets,
// la misma pasada que el CLI pero expuesta a agentes IA.
func addCryptTool(s *mcp.Server, name, desc string, mode rpgmvcrypt.Mode) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc},
		func(ctx context.Context, req *mcp.CallToolRequest, in cryptIn) (*mcp.CallToolResult, cryptOut, error) {
			if in.Project == "" {
				return nil, cryptOut{}, fmt.Errorf("falta 'project'")
			}
			proj, err := engine.Detect(in.Project)
			if err != nil {
				return nil, cryptOut{}, err
			}
			var k rpgmvcrypt.Key
			if strings.TrimSpace(in.Key) != "" {
				k, err = rpgmvcrypt.ParseKey(in.Key)
			} else {
				k, err = rpgmvcrypt.LoadKey(proj.Root)
			}
			if err != nil {
				return nil, cryptOut{}, err
			}
			update := true
			if in.UpdateSystem != nil {
				update = *in.UpdateSystem
			}
			st, err := rpgmvcrypt.Run(ctx, rpgmvcrypt.Options{
				Root: proj.Root, Mode: mode, Key: k, Engine: proj.Spec(),
				RemoveSource: in.RemoveSource, UpdateSystem: update,
			})
			if err != nil {
				return nil, cryptOut{}, err
			}
			return nil, cryptOut{Mode: string(mode), Summary: st.Summary(), Failures: st.Failures}, nil
		})
}

// NewServer builds the mcp.Server with all tools and skills.
func NewServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "mvforge", Version: version.Version}, nil)

	addCommonTools(s)
	addCryptTool(s, "mvforge_decrypt_assets",
		"Descifra los assets RPG Maker MV del proyecto (rpgmvp/rpgmvo/rpgmvm → png/ogg/m4a) con la clave de data/System.json: deja los assets en claro, listos para la conversión AVIF, y ajusta las banderas hasEncrypted* de System.json para que el motor cargue archivos planos.",
		rpgmvcrypt.DecryptMode)
	addCryptTool(s, "mvforge_encrypt_assets",
		"Cifra los assets planos del proyecto (png/ogg/m4a → rpgmvp/rpgmvo/rpgmvm) al formato RPG Maker MV con la clave de data/System.json y activa las banderas hasEncrypted*.",
		rpgmvcrypt.EncryptMode)
	addDoctorTool(s)
	addLocTools(s)
	addSkills(s)
	return s
}

func addCommonTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "mvforge_version",
		Description: "Versión de mvforge.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in emptyIn) (*mcp.CallToolResult, versionOut, error) {
		return nil, versionOut{Version: version.Version}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "mvforge_check_webview",
		Description: "Comprueba el WebView del sistema (WebKitGTK/WebView2): presencia, versión, soporte AVIF nativo y si es obsoleto. Devuelve instrucciones de corrección si falta.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in emptyIn) (*mcp.CallToolResult, webviewOut, error) {
		r := webviewcheck.Check()
		return nil, webviewOut{
			Found: r.Found, Version: r.Version, AVIFNative: r.AVIFSupported,
			Obsolete: r.Obsolete, Source: r.Source,
			Notes: r.Notes, Instructions: r.Instructions,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "mvforge_analyze_project",
		Description: "Analiza un proyecto RPG Maker MV: título, resolución, plugins, nº de imágenes/audio y qué recursos no usados se eliminarían en un release (dry-run).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in analyzeIn) (*mcp.CallToolResult, analyzeOut, error) {
		if in.Path == "" {
			return nil, analyzeOut{}, fmt.Errorf("falta 'path'")
		}
		proj, err := engine.Detect(in.Path)
		if err != nil {
			return nil, analyzeOut{}, err
		}
		out := analyzeOut{
			Title: proj.Title, Root: proj.Root, Width: proj.Width, Height: proj.Height,
			Plugins: engine.PluginNames(proj.Root),
		}
		var imgBytes int64
		for _, f := range proj.Images() {
			if st, err := os.Stat(f); err == nil {
				imgBytes += st.Size()
			}
		}
		out.Images = len(proj.Images())
		out.ImageMB = float64(imgBytes) / 1048576
		out.Audio = len(proj.Audio())
		rep, err := assetaudit.Audit(proj.Root, assetaudit.Options{KeepSystemImg: true})
		if err == nil {
			out.PruneDryRun = rep.Candidates
			out.PruneMB = float64(rep.FreedBytes) / 1048576
			if len(out.PruneDryRun) > 200 {
				out.PruneDryRun = append(out.PruneDryRun[:200], "…")
			}
		}
		return nil, out, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "mvforge_build",
		Description: "Construye un release mejorado del juego: convierte img/ a AVIF (calidad configurable por subcarpeta), reescribe referencias, poda recursos sin usar, inyecta el logger de errores y empaqueta con el runtime taurin. Formatos: portable (7z), web (zip HTML5 con index.html en la raíz, listo para hosts estáticos e itch.io), sfx (instalador Windows), deb, appimage. La operación puede tardar minutos.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in buildIn) (*mcp.CallToolResult, buildOut, error) {
		if in.Project == "" {
			return nil, buildOut{}, fmt.Errorf("falta 'project'")
		}
		platform := in.Platform
		if platform == "" {
			platform = "linux"
		}
		formats := in.Formats
		if len(formats) == 0 {
			formats = []string{"portable"}
		}
		out := in.Out
		if out == "" {
			out = "dist-cli"
		}
		proj, err := engine.Detect(in.Project)
		if err != nil {
			return nil, buildOut{}, err
		}
		locDir := in.LocDir
		if locDir == "" {
			locDir = filepath.Join(proj.Root, "loc")
		}
		cfg := config.Default()
		if len(in.Quality) > 0 {
			cfg.Avif.Folders = in.Quality
			if err := cfg.Validate(); err != nil {
				return nil, buildOut{}, err
			}
		}
		if in.ErrLog != nil {
			cfg.ErrorLog.Enabled = *in.ErrLog
		}
		if len(in.Patches) > 0 {
			cfg.Patches.Enabled = in.Patches
		}
		if in.Engine != "" {
			cfg.Runtime.Engine = in.Engine
		}

		run := func(variant, locFile string) (*pipeline.Result, error) {
			var log []string
			res, err := pipeline.Run(ctx, pipeline.Options{
				ProjectPath: in.Project,
				Cfg:         cfg,
				Platform:    platform,
				Formats:     formats,
				OutputDir:   out,
				LocFile:     locFile,
				Variant:     variant,
				Report: func(e pipeline.Event) {
					if e.Level == "warn" {
						log = append(log, "[aviso] "+e.Detail)
					} else {
						log = append(log, "["+e.Step+"] "+e.Detail)
					}
				},
			})
			if err != nil {
				return res, fmt.Errorf("%w; progreso: %s", err, strings.Join(log, " | "))
			}
			return res, nil
		}

		bo := buildOut{}
		merge := func(res *pipeline.Result) {
			defer pipeline.CleanupStaging(res)
			bo.ErrLog = bo.ErrLog || res.ErrLog
			if res.RuntimeEngine != "" {
				bo.Runtime = res.RuntimeEngine
			}
			for _, a := range res.Artifacts {
				bo.Artifacts = append(bo.Artifacts, artifactOut{Kind: a.Kind, Path: a.Path, MB: float64(a.Size) / 1048576})
			}
			if res.Avif != nil {
				bo.Avif = fmt.Sprintf("%d convertidas, %d fallos, %.1f MB → %.1f MB",
					res.Avif.Converted, res.Avif.Failed,
					float64(res.Avif.OrigBytes)/1048576, float64(res.Avif.AvifBytes)/1048576)
			}
			if res.Prune != nil {
				bo.Prune = res.Prune.Summary()
			}
			if res.Webview != nil {
				bo.Webview = res.Webview.Summary()
			}
		}

		res, err := run("", "")
		if err != nil {
			return nil, buildOut{}, err
		}
		merge(res)

		// variantes: un run extra por idioma (loc/<lang>.csv), como el CLI
		for _, v := range in.Variants {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			locFile := filepath.Join(locDir, v+".csv")
			if _, err := os.Stat(locFile); err != nil {
				return nil, buildOut{}, fmt.Errorf("variantes: falta %s (genera el catálogo con mvforge loc extract)", locFile)
			}
			res, err := run(v, locFile)
			if err != nil {
				return nil, buildOut{}, err
			}
			merge(res)
		}
		return nil, bo, nil
	})
}

// addSkills registers resources under mvforge://skills/ that teach agents
// how to drive mvforge end-to-end.
func addSkills(s *mcp.Server) {
	skills := []struct {
		slug, name, text string
	}{
		{"usage", "Cómo usar mvforge", skillUsage},
		{"build", "Receta completa de build", skillBuild},
		{"config", "Configuración TOML y calidad por carpeta", skillConfig},
		{"troubleshooting", "Diagnóstico (webview, AVIF, sandbox)", skillTroubleshooting},
	}
	for _, sk := range skills {
		sk := sk
		s.AddResource(&mcp.Resource{
			URI:         "mvforge://skills/" + sk.slug,
			Name:        sk.name,
			MIMEType:    "text/markdown",
			Description: "Skill mvforge: " + sk.name,
		}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{
				Contents: []*mcp.ResourceContents{{
					URI:      req.Params.URI,
					MIMEType: "text/markdown",
					Text:     sk.text,
				}},
			}, nil
		})
	}
}

// ServeStdio runs the server on stdio.
func ServeStdio() error {
	s := NewServer()
	return s.Run(context.Background(), &mcp.StdioTransport{})
}

// ServeHTTP runs the server over streamable HTTP at addr.
func ServeHTTP(addr string) error {
	s := NewServer()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	mux := http.NewServeMux()
	mux.Handle("/mcp", handler)
	// health raíz para descubrimiento rápido
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"server": "mvforge", "mcp": "/mcp", "version": version.Version})
	})
	fmt.Printf("mvforge MCP (HTTP streamable) en http://localhost%s/mcp\n", addr)
	return http.ListenAndServe(addr, mux)
}

var _ = filepath.Join
