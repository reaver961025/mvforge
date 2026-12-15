package loc

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ApplyOptions for Apply.
type ApplyOptions struct {
	// ProjectDir is the game root (rewrites ProjectDir/data/*.json).
	ProjectDir string
	// CSVPath is the translation catalog.
	CSVPath string
	// DryRun reports without writing anything.
	DryRun bool
}

// ApplyReport summarizes an injection pass.
type ApplyReport struct {
	Total        int      // rows in the catalog
	Applied      int      // translations written
	Pending      int      // rows with empty translation
	FilesChanged int      // data files rewritten
	Stale        []string // ids whose current text != recorded original
	Missing      []string // ids whose path no longer exists / is not text
}

// Summary renders a one-line report.
func (r *ApplyReport) Summary() string {
	return fmt.Sprintf("%d aplicados, %d pendientes, %d desfasados, %d sin destino",
		r.Applied, r.Pending, len(r.Stale), len(r.Missing))
}

// Apply injects translations from a catalog into ProjectDir/data. A file is
// rewritten only when at least one translation applies to it; untouched
// files remain byte-identical. A row is applied only when the current text
// still equals the recorded original (otherwise it is reported stale).
func Apply(o ApplyOptions) (*ApplyReport, error) {
	rows, err := readCSV(o.CSVPath)
	if err != nil {
		return nil, err
	}
	rep := &ApplyReport{Total: len(rows)}
	for _, r := range rows {
		if r.Tran == "" {
			rep.Pending++
		}
	}

	byFile := make(map[string][]Row)
	for _, r := range rows {
		if r.Tran == "" {
			continue
		}
		idx := strings.IndexByte(r.ID, '#')
		if idx <= 0 || !strings.HasPrefix(r.ID[idx+1:], "/") {
			return nil, fmt.Errorf("loc: id inválido %q (formato Archivo.json#/ruta)", r.ID)
		}
		byFile[r.ID[:idx]] = append(byFile[r.ID[:idx]], r)
	}

	dataDir := filepath.Join(o.ProjectDir, "data")
	names := make([]string, 0, len(byFile))
	for n := range byFile {
		names = append(names, n)
	}
	sort.Strings(names)

	for _, name := range names {
		path := filepath.Join(dataDir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("loc: %w", err)
		}
		root, err := Decode(raw)
		if err != nil {
			return nil, fmt.Errorf("loc: %s: %w", name, err)
		}
		applied := 0
		for _, r := range byFile[name] {
			pointer := r.ID[idx2(r.ID)+1:] // tras '#': la ruta relativa al archivo
			node, ok := root.Lookup(pointer)
			if !ok || node.Kind != KindString {
				rep.Missing = append(rep.Missing, r.ID)
				continue
			}
			if node.Str != r.Orig {
				rep.Stale = append(rep.Stale, r.ID)
				continue
			}
			node.Str = r.Tran
			applied++
		}
		if applied == 0 {
			continue
		}
		out, err := root.Encode()
		if err != nil {
			return nil, fmt.Errorf("loc: %s: %w", name, err)
		}
		if !o.DryRun {
			if err := os.WriteFile(path, out, 0o644); err != nil {
				return nil, fmt.Errorf("loc: %s: %w", name, err)
			}
		}
		rep.FilesChanged++
		rep.Applied += applied
	}
	return rep, nil
}

// idx2 returns the position of '#' in the id.
func idx2(id string) int { return strings.IndexByte(id, '#') }

// CopyTree copies a directory tree (used by `loc apply -out` to produce a
// translated copy of the project without touching the original).
//
// Los árboles img/ y audio/ (los de GBs) se enlazan en duro cuando es posible:
// el pipeline nunca muta esos ficheros en sitio dentro del staging — la
// conversión REEMPLAZA (crea el .avif y desvincula el original), así que el
// enlace duro es seguro y evita duplicar GBs en /tmp. El resto (js/, data/,
// index.html…) sí se reescribe in situ durante rewrite/patch, y por eso se
// copia byte a byte.
func CopyTree(src, dst string) error {
	linkable := func(rel string) bool {
		return rel == "img" || strings.HasPrefix(rel, "img/") ||
			rel == "audio" || strings.HasPrefix(rel, "audio/")
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if linkable(rel) {
			if os.Link(p, target) == nil {
				return nil
			}
			// filesystem lleno o cross-device: copia byte a byte
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}
