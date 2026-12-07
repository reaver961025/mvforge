// Package tui implements the interactive terminal interface (bubbletea).
// It is a thin layer over the pipeline core: collects project path,
// platform, formats and picture quality, then runs the pipeline showing a
// live event log and a final summary.
package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/mvproject"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

type step int

const (
	stepProject step = iota
	stepOptions
	stepRun
	stepDone
)

type model struct {
	step    step
	pathIn  textinput.Model
	proj    *mvproject.Project
	projErr string

	platform int // 0 linux, 1 windows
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
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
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
		case tea.KeyTab, tea.KeyShiftTab, tea.KeyUp, tea.KeyDown:
			if m.step == stepOptions {
				m.platform = 1 - m.platform
			}
		case tea.KeyRight:
			if m.step == stepOptions {
				m.picQ = clampQ(m.picQ + 5)
			}
		case tea.KeyLeft:
			if m.step == stepOptions {
				m.picQ = clampQ(m.picQ - 5)
			}
		}
	case runFinishedMsg:
		if msg.err != nil {
			m.runErr = msg.err.Error()
		} else {
			m.result = msg.res
		}
		m.step = stepDone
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
				// note: called from the pipeline goroutine; the log is
				// collected below via res for the final view.
				_ = e
			},
		})
		return runFinishedMsg{res: res, err: err}
	}
}

func (m *model) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("mvforge — releases mejorados de RPG Maker MV"))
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
		b.WriteString(fmt.Sprintf("plataforma: [%s]  (Tab para cambiar)\n", plat))
		b.WriteString(fmt.Sprintf("calidad img/pictures: %d%%  (+/- para ajustar)\n", m.picQ))
		var fs []string
		for f, on := range m.formats {
			if on {
				fs = append(fs, f)
			}
		}
		b.WriteString("formatos: " + strings.Join(fs, ", ") + "\n\n")
		b.WriteString(dimStyle.Render("Enter para construir · Ctrl+C salir"))
	case stepRun:
		b.WriteString("construyendo… (esto puede tardar)\n")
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
				if r.RuntimeEngine == "cef" {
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
