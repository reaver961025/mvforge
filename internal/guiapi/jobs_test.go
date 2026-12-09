package guiapi_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/internal/guiapi"
)

// postJSONRaw hace un POST y devuelve status + cuerpo crudo (string).
func postJSONRaw(t *testing.T, ts *httptest.Server, path string, body any) (int, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	rr := httptest.NewRecorder()
	ts.Config.Handler.ServeHTTP(rr, req)
	return rr.Code, rr.Body.String()
}

// getJSON hace un GET y devuelve status+ cuerpo crudo.
func getJSON(t *testing.T, ts *httptest.Server, path string) (int, string) {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	rr := httptest.NewRecorder()
	ts.Config.Handler.ServeHTTP(rr, req)
	return rr.Code, rr.Body.String()
}

// TestBuildJobContextSurvivesHandler reproduce el bug del contexto: antes,
// el build corría con r.Context() de la petición POST, que se cancela al
// responder → el pipeline moría con "context canceled" en cuanto el handler
// retornaba. Ahora el job lleva su propio contexto.
func TestBuildJobContextSurvivesHandler(t *testing.T) {
	setThirdPartyForBuild(t)
	m := fixture.New(t.TempDir())
	s := guiapi.New()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	code, body := postJSONRaw(t, ts, "/api/build", map[string]any{
		"project": m.Root,
		"formats": []string{"portable"},
		"out":     t.TempDir(),
	})
	if code != 200 {
		t.Fatalf("POST /api/build = %d: %s", code, body)
	}
	if !strings.Contains(body, "job-") {
		t.Fatalf("respuesta sin id de job: %s", body)
	}

	// esperar a que termine; si el contexto del handler lo mató, el job
	// termina enseguida con error "context canceled".
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		code, job := getJSON(t, ts, "/api/job")
		if code == 200 && strings.Contains(job, `"running":false`) {
			if strings.Contains(job, "context canceled") {
				t.Fatalf("el build murió con context canceled (bug del ctx del handler): %s", job)
			}
			if !strings.Contains(job, `"result"`) {
				t.Fatalf("job terminó sin resultado: %s", job)
			}
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatal("el build no terminó en 120s")
}

// TestCancelEndpoint verifica /api/cancel: 409 sin build en curso, y con
// build en curso responde 200 (cancelling) o 409 si el build ya acabó en
// ese instante (carrera legítima: el fixture es pequeño y compila rápido).
func TestCancelEndpoint(t *testing.T) {
	setThirdPartyForBuild(t)
	m := fixture.New(t.TempDir())
	s := guiapi.New()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	// sin build: 409
	code, _ := postJSONRaw(t, ts, "/api/cancel", nil)
	if code != 409 {
		t.Fatalf("cancel sin build = %d, esperaba 409", code)
	}

	// con build: 200 (cancelling) o 409 (ya terminó)
	code, body := postJSONRaw(t, ts, "/api/build", map[string]any{
		"project": m.Root,
		"formats": []string{"portable"},
		"out":     t.TempDir(),
	})
	if code != 200 {
		t.Fatalf("POST /api/build = %d", code)
	}
	code, body = postJSONRaw(t, ts, "/api/cancel", nil)
	if code != 200 && code != 409 {
		t.Fatalf("POST /api/cancel = %d: %s (200 cancelado en curso / 409 ya acabado)", code, body)
	}

	// esperar el desenlace del job
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		_, job := getJSON(t, ts, "/api/job")
		if strings.Contains(job, `"running":false`) {
			return // terminó: bien sea cancelado (error) o completado (carrera)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("el build no terminó")
}

// TestJobIDsUnique: dos builds seguidos no comparten id (el id por segundo
// colisionaba dentro del mismo segundo).
func TestJobIDsUnique(t *testing.T) {
	setThirdPartyForBuild(t)
	m := fixture.New(t.TempDir())
	s := guiapi.New()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	out := t.TempDir()
	ids := map[string]bool{}
	for i := 0; i < 2; i++ {
		code, body := postJSONRaw(t, ts, "/api/build", map[string]any{
			"project": m.Root,
			"formats": []string{"portable"},
			"out":     out,
		})
		if code != 200 {
			t.Fatalf("build %d: %s", i, body)
		}
		var resp struct{ ID string }
		decodeJSON(t, body, &resp)
		if ids[resp.ID] {
			t.Fatalf("id repetido: %s", resp.ID)
		}
		ids[resp.ID] = true
		// esperar a que termine antes del siguiente
		deadline := time.Now().Add(120 * time.Second)
		for time.Now().Before(deadline) {
			_, job := getJSON(t, ts, "/api/job")
			if strings.Contains(job, `"running":false`) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("esperaba 2 ids distintos, hubo %d", len(ids))
	}
}

// setThirdPartyForBuild apunta al repo para que el pipeline encuentre 7zz,
// avifenc y taurin.
func setThirdPartyForBuild(t *testing.T) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "third_party", "7zz", "7zz")); err != nil {
		t.Skipf("third_party del repo no disponible: %v", err)
	}
	t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
}

func decodeJSON(t *testing.T, raw string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		t.Fatal(err)
	}
}
