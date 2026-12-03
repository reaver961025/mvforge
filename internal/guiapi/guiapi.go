// Package guiapi is the shared HTTP+SSE backend used by the GUI in all its
// modes (Wails v3 window and browser fallback): it exposes the pipeline core
// as a small JSON API with Server-Sent Events for live progress.
package guiapi

import (
	"encoding/json"
	"fmt"
	"github.com/reaver961025/mvforge/pkg/assetaudit"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/mvproject"
	"github.com/reaver961025/mvforge/pkg/pipeline"
	"github.com/reaver961025/mvforge/pkg/webviewcheck"
	"net"
	"net/http"
	"sync"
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
		writeJSON(w, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/defaults", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, config.Default())
	})
	mux.HandleFunc("GET /api/webview", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, webviewcheck.Check())
	})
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
			Prune   *assetaudit.Report `json:"prune"`
		}
		out := checkOut{Project: proj}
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

type buildIn struct {
	Project  string         `json:"project"`
	Platform string         `json:"platform"`
	Formats  []string       `json:"formats"`
	Out      string         `json:"out"`
	Quality  map[string]int `json:"quality"`
}

func (s *Server) handleBuild(w http.ResponseWriter, r *http.Request) {
	var in buildIn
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
	job := &Job{ID: fmt.Sprintf("job-%d", now()), Running: true}
	s.job = job
	s.mu.Unlock()
	go func() {
		cfg := config.Default()
		if len(in.Quality) > 0 {
			cfg.Avif.Folders = in.Quality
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
		res, err := pipeline.Run(r.Context(), pipeline.Options{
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
		if err != nil {
			job.Error = err.Error()
		} else {
			job.Result = res
		}
		s.mu.Unlock()
	}()
	writeJSON(w, map[string]string{"id": job.ID})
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
