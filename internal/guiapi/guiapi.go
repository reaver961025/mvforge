// Package guiapi is the shared HTTP+SSE backend used by the GUI in all its
// modes (Wails v3 window and browser fallback): it exposes the pipeline core
// as a small JSON API with Server-Sent Events for live progress.
package guiapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/reaver961025/mvforge/pkg/assetaudit"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/corecheck"
	"github.com/reaver961025/mvforge/pkg/loc"
	"github.com/reaver961025/mvforge/pkg/mvproject"
	"github.com/reaver961025/mvforge/pkg/pipeline"
	"github.com/reaver961025/mvforge/pkg/taurinrt"
	"github.com/reaver961025/mvforge/pkg/webviewcheck"

	"github.com/reaver961025/mvforge/internal/version"
)

// Job is a running (or finished) build.
type Job struct {
	ID      string           `json:"id"`
	Running bool             `json:"running"`
	Events  []pipeline.Event `json:"events"`
	Result  *pipeline.Result `json:"result,omitempty"`
	Error   string           `json:"error,omitempty"`
}

// Server is the GUI API.
type Server struct {
	mu     sync.Mutex
	job    *Job
	subs   map[chan pipeline.Event]bool
	conseq chan pipeline.Event
	cancel context.CancelFunc
	seq    int64
}

// New creates the API server.
func New() *Server {
	s := &Server{subs: map[chan pipeline.Event]bool{}, conseq: make(chan pipeline.Event, 64)}
	go s.fanout()
	return s
}
func (s *Server) fanout() {
	for e := range s.conseq {
		s.mu.Lock()
		for ch := range s.subs {
			select {
			case ch <- e:
			default: // slow consumer: drop
			}
		}
		s.mu.Unlock()
	}
}

// Handler returns the mounted http.Handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"status": "ok", "version": version.Version})
	})
	mux.HandleFunc("GET /api/defaults", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, config.Default())
	})
	mux.HandleFunc("GET /api/webview", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, webviewcheck.Check())
	})
	mux.HandleFunc("POST /api/cancel", s.handleCancel)
	mux.HandleFunc("POST /api/check", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Path == "" {
			httpError(w, http.StatusBadRequest, "falta 'path'")
			return
		}
		proj, err := mvproject.Detect(in.Path)
		if err != nil {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
		type checkOut struct {
			Project *mvproject.Project `json:"project"`
			Images  int                `json:"images"`
			ImageMB float64            `json:"image_mb"`
			Audio   int                `json:"audio"`
			Core    *corecheck.Info    `json:"core"`
			Prune   *assetaudit.Report `json:"prune"`
		}
		out := checkOut{Project: proj, Core: corecheck.Detect(proj.Root)}
		for _, f := range proj.Images() {
			if fi, err := statOf(f); err == nil {
				out.ImageMB += float64(fi) / 1048576
				out.Images++
			}
		}
		out.Audio = len(proj.Audio())
		if rep, err := assetaudit.Audit(proj.Root, assetaudit.Options{KeepSystemImg: true}); err == nil {
			out.Prune = rep
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/build", s.handleBuild)
	mux.HandleFunc("POST /api/loc", s.handleLoc)
	mux.HandleFunc("GET /api/job", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.job == nil {
			writeJSON(w, map[string]string{"status": "idle"})
			return
		}
		writeJSON(w, s.job)
	})
	mux.HandleFunc("GET /api/events", s.handleEvents)
	return mux
}

type BuildIn struct {
	Project       string         `json:"project"`
	Platform      string         `json:"platform"`
	Formats       []string       `json:"formats"`
	Out           string         `json:"out"`
	Quality       map[string]int `json:"quality"`
	Patches       []string       `json:"patches"`
	ErrLog        *bool          `json:"errlog"`
	CoreDir       string         `json:"core_dir"`
	RuntimeEngine string         `json:"runtime_engine"`
	RuntimeCefDir string         `json:"runtime_cef_dir"`
}

// CfgFrom maps the API input onto the pipeline configuration.
func CfgFrom(in BuildIn) config.Config {
	cfg := config.Default()
	if len(in.Quality) > 0 {
		cfg.Avif.Folders = in.Quality
	}
	if in.ErrLog != nil {
		cfg.ErrorLog.Enabled = *in.ErrLog
	}
	cfg.Patches.Enabled = in.Patches
	cfg.Core.UpgradeDir = in.CoreDir
	if taurinrt.ValidEngine(in.RuntimeEngine) {
		cfg.Runtime.Engine = in.RuntimeEngine
	}
	cfg.Runtime.CefDir = in.RuntimeCefDir
	return cfg
}

func (s *Server) handleBuild(w http.ResponseWriter, r *http.Request) {
	var in BuildIn
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Project == "" {
		httpError(w, http.StatusBadRequest, "falta 'project'")
		return
	}
	s.mu.Lock()
	if s.job != nil && s.job.Running {
		s.mu.Unlock()
		httpError(w, http.StatusConflict, "ya hay un build en curso")
		return
	}
	s.seq++
	job := &Job{ID: fmt.Sprintf("job-%d-%d", now(), s.seq), Running: true}
	s.job = job
	// contexto propio del job: r.Context() muere al retornar el handler y
	// cancelaría el build nada más responder.
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()
	go func() {
		defer cancel()
		cfg := CfgFrom(in)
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
		res, err := pipeline.Run(ctx, pipeline.Options{
			ProjectPath: in.Project,
			Cfg:         cfg,
			Platform:    platform,
			Formats:     formats,
			OutputDir:   out,
			Report: func(e pipeline.Event) {
				s.mu.Lock()
				s.job.Events = append(s.job.Events, e)
				s.mu.Unlock()
				s.conseq <- e
			},
		})
		s.mu.Lock()
		job.Running = false
		s.cancel = nil
		if err != nil {
			job.Error = err.Error()
		} else {
			job.Result = res
		}
		s.mu.Unlock()
		pipeline.CleanupStaging(res)
	}()
	writeJSON(w, map[string]string{"id": job.ID})
}

// handleCancel aborts the running build (its pipeline context).
func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cancel := s.cancel
	running := s.job != nil && s.job.Running
	s.mu.Unlock()
	if cancel == nil || !running {
		httpError(w, http.StatusConflict, "no hay build en curso")
		return
	}
	cancel()
	writeJSON(w, map[string]string{"status": "cancelling"})
}

// handleLoc applies a translation catalog to a copy of the project (mirrors
// `mvforge loc apply`): copies the tree to out (default <project>-loc) unless
// dry_run, then rewrites data/*.json and returns the per-row report.
func (s *Server) handleLoc(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
		CSV     string `json:"csv"`
		Out     string `json:"out"`
		DryRun  bool   `json:"dry_run"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Project == "" || in.CSV == "" {
		httpError(w, http.StatusBadRequest, "falta 'project' o 'csv'")
		return
	}
	if _, err := mvproject.Detect(in.Project); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := os.Stat(in.CSV); err != nil {
		httpError(w, http.StatusBadRequest, "catálogo no encontrado: "+in.CSV)
		return
	}
	target := in.Project
	if !in.DryRun {
		if in.Out == "" {
			in.Out = in.Project + "-loc"
		}
		if abs, err := filepath.Abs(in.Out); err == nil {
			if absP, errP := filepath.Abs(in.Project); errP == nil && abs == absP {
				httpError(w, http.StatusBadRequest, "la salida no puede ser el proyecto original (se reescribiría)")
				return
			}
		}
		if err := os.RemoveAll(in.Out); err != nil {
			httpError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := loc.CopyTree(in.Project, in.Out); err != nil {
			httpError(w, http.StatusInternalServerError, err.Error())
			return
		}
		target = in.Out
	}
	rep, err := loc.Apply(loc.ApplyOptions{ProjectDir: target, CSVPath: in.CSV, DryRun: in.DryRun})
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{
		"summary": rep.Summary(),
		"total":   rep.Total,
		"applied": rep.Applied,
		"pending": rep.Pending,
		"stale":   rep.Stale,
		"missing": rep.Missing,
		"target":  target,
	}
	writeJSON(w, out)
}

// handleEvents streams progress events over SSE.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		httpError(w, http.StatusInternalServerError, "streaming no soportado")
		return
	}
	ch := make(chan pipeline.Event, 32)
	s.mu.Lock()
	s.subs[ch] = true
	if s.job != nil {
		// replay del estado actual
		for _, e := range s.job.Events {
			select {
			case ch <- e:
			default:
			}
		}
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-ch:
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
	}
}

// Serve starts the API on a random loopback port and returns the listener
// (used by the browser fallback and by the wails window to serve the API).
func (s *Server) Serve(ln net.Listener) error {
	srv := &http.Server{Handler: s.Handler()}
	return srv.Serve(ln)
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(v)
}
func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
func now() int64 { return timeNow().Unix() }
func statOf(p string) (int64, error) {
	fi, err := osStat(p)
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}
