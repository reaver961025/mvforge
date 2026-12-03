package refrewrite

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestRealGameOracle compara el escáner con la regex original sobre los datos
// reales de un juego (si está disponible) y mide el tiempo del escáner.
func TestRealGameOracle(t *testing.T) {
	root := "/home/z/my-project/work/cq-test"
	if _, err := os.Stat(root); err != nil {
		t.Skip("cq-test no disponible")
	}
	names, err := collectAVIFNames(filepath.Join(root, "img"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("nombres AVIF: %d", len(names))

	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
	var sb strings.Builder
	sb.WriteString(`(?i)(["'/=,(\s:])(`)
	for i, n := range list {
		if i > 0 {
			sb.WriteString("|")
		}
		sb.WriteString(regexp.QuoteMeta(n))
	}
	sb.WriteString(`)\.(png|jpe?g)(["'\s)\]},;:]|$)`)
	re := regexp.MustCompile(sb.String())

	rw := newLiteralRewriter(names)
	targets := collectTargets(root)
	t.Logf("targets: %d", len(targets))

	// El escáner corre sobre TODOS los targets (rápido). La regex — inviable
	// sobre el corpus completo (era el motivo del reemplazo) — se compara solo
	// en los archivos que el escáner modificó y en una muestra de los intactos.
	var totalBytes int64
	changed := 0
	var unchanged, changedFiles []string
	inputs := map[string]string{}
	t0 := time.Now()
	for _, f := range targets {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		totalBytes += int64(len(b))
		got, _ := rw.rewrite(string(b))
		inputs[f] = got
		if got != string(b) {
			changed++
			changedFiles = append(changedFiles, f)
		} else {
			unchanged = append(unchanged, f)
		}
	}
	scanD := time.Since(t0)

	mismatch := 0
	// 1) todos los modificados: la regex debe coincidir exactamente
	i := 0
	for _, f := range changedFiles {
		b, _ := os.ReadFile(f)
		got := inputs[f]
		i++
		want := re.ReplaceAllStringFunc(string(b), func(m string) string {
			g := re.FindStringSubmatch(m)
			return g[1] + g[2] + ".avif" + g[4]
		})
		if got != want {
			mismatch++
			if mismatch <= 2 {
				t.Errorf("MISMATCH (modificado) en %s", f)
			}
		}
	}
	// 2) muestra de 15 intactos: la regex no debe cambiar nada
	step := len(unchanged) / 15
	if step < 1 {
		step = 1
	}
	for k := 0; k < len(unchanged); k += step {
		src := inputs[unchanged[k]]
		want := re.ReplaceAllStringFunc(src, func(m string) string {
			g := re.FindStringSubmatch(m)
			return g[1] + g[2] + ".avif" + g[4]
		})
		if src != want {
			mismatch++
			t.Errorf("MISMATCH (muestra intacta %d): la regex sí cambia algo", k)
		}
	}

	t.Logf("escáner: %d archivos, %.1f MB en %v (%.0f MB/s) · modificados=%d · verificados con regex: %d modificados + %d muestra",
		len(targets), float64(totalBytes)/1048576, scanD, float64(totalBytes)/1048576/scanD.Seconds(), changed, i, len(unchanged)/step)
	if mismatch > 0 {
		t.Fatalf("%d archivos con salida distinta", mismatch)
	}
}
