// Package tui implements the interactive terminal interface (bubbletea).
// It is a thin layer over the pipeline core: collects project path,
// platform, engine (wry/cef), formats and picture quality, then runs the
// pipeline with a live event log and a final summary.
package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/reaver961025/mvforge/internal/version"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/mvproject"
	"github.com/reaver961025/mvforge/pkg/pipeline"
	"github.com/reaver961025/mvforge/pkg/taurinrt"
)

type step int

const (
	stepProject step = iota
	stepOptions
	stepRun
	stepDone
)

// formatChoices por plataforma, alineadas con el CLI.
func formatChoicesFor(platform int) []string {
	if platform == 1 {
		return []string{"portable", "web", "sfx"}
	}
	return []string{"portable", "web", "deb", "appimage"}
}

type model struct {
	step    step
	pathIn  textinput.Model
	proj    *mvproject.Project
	projErr string

	platform int // 0 linux, 1 windows
	engine   int // 0 wry, 1 cef
	fmtCur   int // índice del formato activo en formatChoices
	formats  map[string]bool
	picQ     int

	logs     []string
	result   *pipeline.Result
	runErr   string
	quitting bool
	width    int
}

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	okStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	dimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
)

type runFinishedMsg struct {
	res *pipeline.Result
	err error
}

type logMsg struct{ line string }

// prog es el programa bubbletea activo (para enviar eventos del pipeline a
// la UI desde su goroutine).
var prog *tea.Program

// Run launches the TUI.
func Run() error {
	ti := textinput.New()
	ti.Placeholder = "/ruta/al/proyecto (con index.html, js/, data/, img/)"
	ti.Focus()
	ti.Width = 60
	ti.SetValue(".")

	m := &model{
		pathIn:  ti,
		formats: map[string]bool{"portable": true},
		picQ:    75,
	}
	prog = tea.NewProgram(m, tea.WithAltScreen())
	_, err := prog.Run()
	return err
}

func (m *model) Init() tea.Cmd { return textinput.Blink }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC, tea.KeyEsc:
			m.quitting = true
			return m, tea.Quit
		case tea.KeyEnter:
			switch m.step {
			case stepProject:
				p, err := mvproject.Detect(m.pathIn.Value())
				if err != nil {
					m.projErr = err.Error()
					return m, nil
				}
				m.proj, m.projErr = p, ""
				m.step = stepOptions
			case stepOptions:
				m.step = stepRun
				return m, m.startBuild()
			case stepDone:
				m.quitting = true
				return m, tea.Quit
			}
		case tea.KeyTab, tea.KeyShiftTab:
			if m.step == stepOptions {
				m.platform = 1 - m.platform
				m.fmtCur = 0
				if m.platform == 1 {
					// windows: deb/appimage no aplican; conservar el resto
					delete(m.formats, "deb")
					delete(m.formats, "appimage")
				} else {
					// linux: sfx no aplica; conservar el resto
					delete(m.formats, "sfx")
				}
			}
		case tea.KeyRight:
			if m.step == stepOptions {
				m.picQ = clampQ(m.picQ + 5)
			}
		case tea.KeyLeft:
			if m.step == stepOptions {
				m.picQ = clampQ(m.picQ - 5)
			}
		case tea.KeySpace:
			if m.step == stepOptions {
				f := formatChoicesFor(m.platform)[m.fmtCur]
				m.formats[f] = !m.formats[f]
			}
		}
		if m.step == stepOptions && (msg.String() == "e" || msg.String() == "E") {
			m.engine = 1 - m.engine
		}
		if m.step == stepOptions && (msg.String() == "f" || msg.String() == "F") {
			m.fmtCur = (m.fmtCur + 1) % len(formatChoicesFor(m.platform))
		}
	case runFinishedMsg:
		if msg.err != nil {
			m.runErr = msg.err.Error()
		} else {
			m.result = msg.res
		}
		m.step = stepDone
		return m, nil
	case logMsg:
		m.logs = append(m.logs, msg.line)
		return m, nil
	}

	if m.step == stepProject {
		var cmd tea.Cmd
		m.pathIn, cmd = m.pathIn.Update(msg)
		return m, cmd
	}
	return m, nil
}

func clampQ(q int) int {
	if q < 0 {
		return 0
	}
	if q > 100 {
		return 100
	}
	return q
}

func (m *model) startBuild() tea.Cmd {
	cfg := config.Default()
	cfg.Avif.Folders["pictures"] = m.picQ
	platform := "linux"
	if m.platform == 1 {
		platform = "windows"
	}
	engine := "wry"
	if m.engine == 1 {
		engine = "cef"
	}
	cfg.Runtime.Engine = engine
	var formats []string
	for f, on := range m.formats {
		if on {
			formats = append(formats, f)
		}
	}
	if len(formats) == 0 {
		formats = []string{"portable"}
	}
	proj := m.proj
	return func() tea.Msg {
		res, err := pipeline.Run(context.Background(), pipeline.Options{
			ProjectPath: proj.Root,
			Cfg:         cfg,
			Platform:    platform,
			Formats:     formats,
			OutputDir:   "dist-cli",
			Report: func(e pipeline.Event) {
				line := "[" + e.Step + "] " + e.Detail
				if e.Level == "warn" {
					line = "[aviso] " + e.Detail
				}
				if prog != nil {
					prog.Send(logMsg{line: line})
				}
			},
		})
		pipeline.CleanupStaging(res)
		if err != nil {
			return runFinishedMsg{err: err}
		}
		return runFinishedMsg{res: res}
	}
}

func (m *model) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("mvforge " + version.Version + " — releases mejorados de RPG Maker MV"))
	b.WriteString("\n\n")

	switch m.step {
	case stepProject:
		b.WriteString("Ruta del proyecto:\n")
		b.WriteString(m.pathIn.View())
		b.WriteString("\n\n")
		if m.projErr != "" {
			b.WriteString(errStyle.Render("✗ "+m.projErr) + "\n")
		}
		b.WriteString(dimStyle.Render("Enter para continuar · Ctrl+C salir"))
	case stepOptions:
		p := m.proj
		b.WriteString(fmt.Sprintf("proyecto: %s (%q, %dx%d)\n\n", p.Root, p.Title, p.Width, p.Height))
		plat := "linux   "
		if m.platform == 1 {
			plat = "windows"
		}
		engine := "wry (WebView del sistema)"
		if m.engine == 1 {
			engine = "cef (Chromium embebido)"
		}
		b.WriteString(fmt.Sprintf("plataforma: [%s]  (Tab para cambiar)\n", plat))
		b.WriteString(fmt.Sprintf("runtime:    %s  (e para cambiar)\n", engine))
		b.WriteString(fmt.Sprintf("calidad img/pictures: %d%%  (+/- para ajustar)\n", m.picQ))
		var fs []string
		for f, on := range m.formats {
			if on {
				fs = append(fs, f)
			}
		}
		if len(fs) == 0 {
			fs = []string{"(ninguno: se usará portable)"}
		}
		b.WriteString("formatos: " + strings.Join(fs, ", ") + "\n")
		b.WriteString(dimStyle.Render(fmt.Sprintf("  formato activo: %s · F cambia · Espacio activa/desactiva (plataforma %s)", formatChoicesFor(m.platform)[m.fmtCur], plat)) + "\n\n")
		b.WriteString(dimStyle.Render("Enter para construir · Ctrl+C salir"))
	case stepRun:
		b.WriteString("construyendo… (esto puede tardar)\n")
		if len(m.logs) > 0 {
			tail := m.logs
			if len(tail) > 6 {
				tail = tail[len(tail)-6:]
			}
			for _, l := range tail {
				b.WriteString(dimStyle.Render(l) + "\n")
			}
		}
		b.WriteString(dimStyle.Render(m.spinner()))
	case stepDone:
		if m.runErr != "" {
			b.WriteString(errStyle.Render("✗ error: "+m.runErr) + "\n\n")
		} else {
			r := m.result
			b.WriteString(okStyle.Render("✓ build completado") + "\n\n")
			if r.Avif != nil {
				b.WriteString(fmt.Sprintf("avif: %d convertidas, %d fallos, %.1f → %.1f MB\n",
					r.Avif.Converted, r.Avif.Failed,
					float64(r.Avif.OrigBytes)/1048576, float64(r.Avif.AvifBytes)/1048576))
			}
			if r.Audio != nil {
				b.WriteString(fmt.Sprintf("audio: %d WAV → OGG Opus (%.1f → %.1f MB)\n",
					r.Audio.Converted, float64(r.Audio.OrigBytes)/1048576, float64(r.Audio.OpusBytes)/1048576))
			}
			if r.Prune != nil {
				b.WriteString("poda: " + r.Prune.Summary() + "\n")
			}
			if r.Rewrite != nil {
				b.WriteString(fmt.Sprintf("refs: %d archivos reescritos, %d literales\n",
					r.Rewrite.FilesChanged, r.Rewrite.Replacements))
			}
			if len(r.Patches) > 0 {
				b.WriteString("parches: " + strings.Join(r.Patches, ", ") + "\n")
			}
			if r.Core != nil {
				b.WriteString("core: " + r.Core.Text + "\n")
			}
			if r.Webview != nil {
				b.WriteString("webview: " + r.Webview.Summary() + "\n")
			}
			if r.RuntimeEngine != "" {
				if r.RuntimeEngine == taurinrt.EngineCef {
					b.WriteString("runtime: cef (Chromium embebido)\n")
				} else {
					b.WriteString("runtime: wry (WebView del sistema)\n")
				}
			}
			b.WriteString("\nartefactos (dist-cli/):\n")
			for _, a := range r.Artifacts {
				b.WriteString(fmt.Sprintf("  %-10s %s (%.2f MB)\n", a.Kind, a.Path, float64(a.Size)/1048576))
			}
		}
		b.WriteString("\n" + dimStyle.Render("Enter para salir"))
	}
	return b.String()
}

func (m *model) spinner() string {
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	return frames[len(m.logs)%len(frames)]
}
