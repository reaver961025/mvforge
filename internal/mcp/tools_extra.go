// Additional MCP tools: doctor (full diagnostics) and loc (translation
// catalogs), mirroring the CLI subcommands so AI agents get the same
// capabilities as interactive users.
package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/doctor"
	"github.com/reaver961025/mvforge/pkg/loc"
	"github.com/reaver961025/mvforge/pkg/mvproject"
)

// doctorIn is the shared input of mvforge_doctor.
type doctorIn struct {
	Project  string `json:"project" jsonschema:"ruta raíz del proyecto MV"`
	Platform string `json:"platform,omitempty" jsonschema:"linux o windows (default linux)"`
	Config   string `json:"config,omitempty" jsonschema:"ruta a mvforge.toml (opcional)"`
}

// addDoctorTool registers mvforge_doctor: the same report as `mvforge doctor`.
func addDoctorTool(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "mvforge_doctor",
		Description: "Diagnóstico completo del proyecto: integridad del núcleo MV, plugins sin archivo, referencias rotas, recursos, WebView del sistema y runtimes vendoreados (wry/cef). Equivalente a `mvforge doctor`.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in doctorIn) (*mcp.CallToolResult, doctor.Report, error) {
		if in.Project == "" {
			return nil, doctor.Report{}, fmt.Errorf("falta 'project'")
		}
		proj, err := mvproject.Detect(in.Project)
		if err != nil {
			return nil, doctor.Report{}, err
		}
		platform := in.Platform
		if platform == "" {
			platform = "linux"
		}
		cfg, err := config.Load(in.Config)
		if err != nil {
			return nil, doctor.Report{}, err
		}
		rep, err := doctor.Run(proj.Root, doctor.Options{
			Platform:      platform,
			KeepSystemImg: cfg.Prune.KeepSystemImg,
			KeepGlobs:     cfg.Prune.Keep,
		})
		if err != nil {
			return nil, doctor.Report{}, err
		}
		return nil, *rep, nil
	})
}

// locExtractIn/Out and locApplyIn/Out model the loc tools.
type locExtractIn struct {
	Project string `json:"project" jsonschema:"ruta raíz del proyecto MV"`
	Out     string `json:"out,omitempty" jsonschema:"CSV de salida (default <project>/loc/mvforge-textos.csv)"`
}

type locExtractOut struct {
	CSV   string         `json:"csv"`
	Total int            `json:"total"`
	Files map[string]int `json:"files"`
}

type locApplyIn struct {
	Project string `json:"project" jsonschema:"ruta raíz del proyecto MV"`
	CSV     string `json:"csv" jsonschema:"catálogo CSV con traducciones (columna translation)"`
	Out     string `json:"out,omitempty" jsonschema:"directorio de salida (default <project>-loc; el original nunca se toca)"`
}

type locApplyOut struct {
	Summary string   `json:"summary"`
	Total   int      `json:"total"`
	Stale   []string `json:"stale,omitempty"`
	Missing []string `json:"missing,omitempty"`
	Target  string   `json:"target"`
}

// addLocTools registers mvforge_loc_extract / mvforge_loc_apply.
func addLocTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "mvforge_loc_extract",
		Description: "Extrae el catálogo de textos traducibles (diálogos, opciones, descripciones) a un CSV con IDs estables. Equivalente a `mvforge loc extract`.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in locExtractIn) (*mcp.CallToolResult, locExtractOut, error) {
		if in.Project == "" {
			return nil, locExtractOut{}, fmt.Errorf("falta 'project'")
		}
		if _, err := mvproject.Detect(in.Project); err != nil {
			return nil, locExtractOut{}, err
		}
		out := in.Out
		if out == "" {
			out = filepath.Join(in.Project, "loc", "mvforge-textos.csv")
		}
		rep, err := loc.Extract(loc.Options{ProjectDir: in.Project})
		if err != nil {
			return nil, locExtractOut{}, err
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return nil, locExtractOut{}, err
		}
		if err := loc.WriteCatalog(out, rep.Rows); err != nil {
			return nil, locExtractOut{}, err
		}
		return nil, locExtractOut{CSV: out, Total: rep.Total, Files: rep.Files}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "mvforge_loc_apply",
		Description: "Aplica un catálogo CSV de traducciones sobre una copia del proyecto (el original queda intacto). Equivalente a `mvforge loc apply`.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in locApplyIn) (*mcp.CallToolResult, locApplyOut, error) {
		if in.Project == "" || in.CSV == "" {
			return nil, locApplyOut{}, fmt.Errorf("falta 'project' o 'csv'")
		}
		if _, err := mvproject.Detect(in.Project); err != nil {
			return nil, locApplyOut{}, err
		}
		if _, err := os.Stat(in.CSV); err != nil {
			return nil, locApplyOut{}, fmt.Errorf("catálogo no encontrado: %s", in.CSV)
		}
		out := in.Out
		if out == "" {
			out = in.Project + "-loc"
		}
		if err := os.RemoveAll(out); err != nil {
			return nil, locApplyOut{}, err
		}
		if err := loc.CopyTree(in.Project, out); err != nil {
			return nil, locApplyOut{}, err
		}
		rep, err := loc.Apply(loc.ApplyOptions{ProjectDir: out, CSVPath: in.CSV})
		if err != nil {
			return nil, locApplyOut{}, err
		}
		return nil, locApplyOut{
			Summary: rep.Summary(), Total: rep.Total,
			Stale: rep.Stale, Missing: rep.Missing, Target: out,
		}, nil
	})
}
