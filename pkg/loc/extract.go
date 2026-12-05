package loc

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// dbField is one translatable scalar of a database entry.
type dbField struct {
	key   string
	label string
}

// dbFields lists translatable scalar fields per database file. Notes and
// plugin metadata are deliberately excluded (translating them breaks
// plugins), as are editor-only names (Tilesets, MapInfos).
var dbFields = map[string][]dbField{
	"Actors.json":  {{"name", "nombre"}, {"nickname", "apodo"}, {"profile", "perfil"}},
	"Classes.json": {{"name", "nombre"}},
	"Skills.json":  {{"name", "nombre"}, {"description", "descripción"}, {"message1", "mensaje de uso"}, {"message2", "mensaje de uso"}},
	"Items.json":   {{"name", "nombre"}, {"description", "descripción"}},
	"Weapons.json": {{"name", "nombre"}, {"description", "descripción"}},
	"Armors.json":  {{"name", "nombre"}, {"description", "descripción"}},
	"Enemies.json": {{"name", "nombre"}},
	"States.json":  {{"name", "nombre"}, {"message1", "mensaje"}, {"message2", "mensaje"}, {"message3", "mensaje"}, {"message4", "mensaje"}},
}

var dbLabels = map[string]string{
	"Actors.json": "actor", "Classes.json": "clase", "Skills.json": "habilidad",
	"Items.json": "objeto", "Weapons.json": "arma", "Armors.json": "armadura",
	"Enemies.json": "enemigo", "States.json": "estado",
}

var mapFileRe = regexp.MustCompile(`^Map\d+\.json$`)

// Options for Extract.
type Options struct {
	// ProjectDir is the game root (reads ProjectDir/data/*.json).
	ProjectDir string
	// MergeFrom is an optional existing catalog whose translations are
	// carried over by id (when the original still matches) and by equal
	// original text.
	MergeFrom string
}

// Report summarizes an extraction.
type Report struct {
	Rows      []Row
	Total     int
	Files     map[string]int
	Prefilled int // translations auto-carried from equal originals
	Stale     int // merge entries whose original no longer matches
	Merged    int // translations carried by stable id
}

// Extract walks data/*.json and builds the catalog of translatable strings.
func Extract(o Options) (*Report, error) {
	dataDir := filepath.Join(o.ProjectDir, "data")
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, fmt.Errorf("loc: leyendo %s: %w", dataDir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Slice(names, func(i, j int) bool { return naturalLess(names[i], names[j]) })

	rep := &Report{Files: map[string]int{}}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dataDir, name))
		if err != nil {
			return nil, fmt.Errorf("loc: %w", err)
		}
		root, err := Decode(raw)
		if err != nil {
			return nil, fmt.Errorf("loc: %s: %w", name, err)
		}
		var rows []Row
		switch {
		case name == "System.json":
			rows = extractSystem(name, root)
		case mapFileRe.MatchString(name):
			rows = extractEventFile(name, root, "evento")
		case name == "CommonEvents.json":
			rows = extractEventFile(name, root, "evento común")
		case name == "Troops.json":
			rows = extractEventFile(name, root, "grupo")
		default:
			rows = extractDB(name, root)
		}
		for _, r := range rows {
			rep.Rows = append(rep.Rows, r)
			rep.Files[name]++
		}
	}

	if o.MergeFrom != "" {
		mergeFrom(o.MergeFrom, rep)
	}
	prefillDuplicates(rep.Rows, &rep.Prefilled)
	rep.Total = len(rep.Rows)
	return rep, nil
}

// extractDB pulls translatable scalar fields from an array-of-entries file.
func extractDB(file string, root *Node) []Row {
	label := dbLabels[file]
	var rows []Row
	if root.Kind != KindArray {
		return rows
	}
	for i, entry := range root.Arr {
		if entry.Kind != KindObject {
			continue
		}
		for _, f := range dbFields[file] {
			v, ok := entry.Obj[f.key]
			if !ok || v.Kind != KindString || strings.TrimSpace(v.Str) == "" {
				continue
			}
			rows = append(rows, Row{
				ID:   fmt.Sprintf("%s#/%d/%s", file, i, f.key),
				Orig: v.Str,
				Ref:  fmt.Sprintf("%s · %s %d · %s", file, label, i, f.label),
			})
		}
	}
	return rows
}

// extractSystem pulls UI strings from System.json.
func extractSystem(file string, root *Node) []Row {
	var rows []Row
	scalar := func(pointer, ref string) {
		v, ok := root.Lookup(pointer)
		if !ok || v.Kind != KindString || strings.TrimSpace(v.Str) == "" {
			return
		}
		rows = append(rows, Row{ID: file + "#" + pointer, Orig: v.Str, Ref: file + " · " + ref})
	}
	scalar("/gameTitle", "título del juego")
	scalar("/currencyUnit", "moneda")
	for _, sub := range []struct{ key, label string }{
		{"basic", "términos básicos"}, {"commands", "órdenes del menú"}, {"messages", "mensajes del sistema"},
	} {
		terms, ok := root.Lookup("/terms/" + sub.key)
		if !ok || terms.Kind != KindObject {
			continue
		}
		for _, k := range terms.Keys {
			v := terms.Obj[k]
			if v.Kind != KindString || strings.TrimSpace(v.Str) == "" {
				continue
			}
			rows = append(rows, Row{
				ID:   fmt.Sprintf("%s#/terms/%s/%s", file, sub.key, k),
				Orig: v.Str,
				Ref:  fmt.Sprintf("%s · %s: %s", file, sub.label, k),
			})
		}
	}
	for _, arr := range []struct{ key, label string }{
		{"elements", "elementos"}, {"skillTypes", "tipos de habilidad"},
		{"weaponTypes", "tipos de arma"}, {"armorTypes", "tipos de armadura"},
		{"equipTypes", "tipos de equipo"},
	} {
		list, ok := root.Lookup("/" + arr.key)
		if !ok || list.Kind != KindArray {
			continue
		}
		for i, v := range list.Arr {
			if v.Kind != KindString || strings.TrimSpace(v.Str) == "" {
				continue
			}
			rows = append(rows, Row{
				ID:   fmt.Sprintf("%s#/%s/%d", file, arr.key, i),
				Orig: v.Str,
				Ref:  fmt.Sprintf("%s · %s %d", file, arr.label, i),
			})
		}
	}
	return rows
}

// extractEventFile walks event command lists (maps, common events, troops)
// collecting player-visible text. Comments (108/408), plugin commands and
// script calls are excluded on purpose.
func extractEventFile(file string, root *Node, unit string) []Row {
	var rows []Row
	addText := func(pointer, ref string, v *Node) {
		if v == nil || v.Kind != KindString || strings.TrimSpace(v.Str) == "" {
			return
		}
		rows = append(rows, Row{ID: file + "#" + pointer, Orig: v.Str, Ref: file + " · " + ref})
	}

	walkList := func(pointer string, list *Node) {
		if list == nil || list.Kind != KindArray {
			return
		}
		for ci, cmd := range list.Arr {
			if cmd.Kind != KindObject {
				continue
			}
			codeN, ok := cmd.Obj["code"]
			if !ok || codeN.Kind != KindNumber {
				continue
			}
			code, err := strconv.Atoi(codeN.Raw)
			if err != nil {
				continue
			}
			params, _ := cmd.Obj["parameters"]
			base := strings.TrimPrefix(pointer, "/") + "/" + strconv.Itoa(ci)
			switch code {
			case 401, 405: // dialogue / scrolling text line
				if params != nil && params.Kind == KindArray && len(params.Arr) > 0 {
					p := base + "/parameters/0"
					addText("/"+p, fmt.Sprintf("%s (línea %d)", refFor(code), ci), params.Arr[0])
				}
			case 102: // show choices: parameters[0] is an array of strings
				if params == nil || params.Kind != KindArray || len(params.Arr) == 0 ||
					params.Arr[0].Kind != KindArray {
					continue
				}
				for si, ch := range params.Arr[0].Arr {
					p := base + "/parameters/0/" + strconv.Itoa(si)
					addText("/"+p, fmt.Sprintf("opción %d", si+1), ch)
				}
			case 402: // conditional branch (choice): parameters[1] is the label
				if params != nil && params.Kind == KindArray && len(params.Arr) > 1 {
					p := base + "/parameters/1"
					addText("/"+p, "condición de opción", params.Arr[1])
				}
			case 320, 322: // change actor name / nickname+profile
				if params == nil || params.Kind != KindArray {
					continue
				}
				idxs := []int{1}
				if code == 322 {
					idxs = []int{1, 2}
				}
				for _, pi := range idxs {
					if pi < len(params.Arr) {
						p := base + "/parameters/" + strconv.Itoa(pi)
						addText("/"+p, refFor(code), params.Arr[pi])
					}
				}
			}
		}
	}

	walkPages := func(eventPrefix string, ev *Node) {
		if ev == nil || ev.Kind != KindObject {
			return
		}
		pages, ok := ev.Obj["pages"]
		if !ok || pages.Kind != KindArray {
			return
		}
		for pi, page := range pages.Arr {
			if page == nil || page.Kind != KindObject {
				continue
			}
			list, ok := page.Obj["list"]
			if !ok {
				continue
			}
			walkList(fmt.Sprintf("%s/pages/%d/list", eventPrefix, pi), list)
		}
	}

	switch {
	case mapFileRe.MatchString(file):
		if root.Kind != KindObject {
			return rows
		}
		if dn, ok := root.Obj["displayName"]; ok {
			addText("/displayName", "nombre visible del mapa", dn)
		}
		events, ok := root.Obj["events"]
		if !ok || events.Kind != KindArray {
			return rows
		}
		for ei, ev := range events.Arr {
			walkPages(fmt.Sprintf("/events/%d", ei), ev)
		}
	case file == "CommonEvents.json":
		if root.Kind != KindArray {
			return rows
		}
		for ei, ev := range root.Arr {
			if ev == nil || ev.Kind != KindObject {
				continue
			}
			list, ok := ev.Obj["list"]
			if !ok {
				continue
			}
			walkList(fmt.Sprintf("/%d/list", ei), list)
		}
	case file == "Troops.json":
		if root.Kind != KindArray {
			return rows
		}
		for ti, troop := range root.Arr {
			if troop == nil || troop.Kind != KindObject {
				continue
			}
			pages, ok := troop.Obj["pages"]
			if !ok || pages.Kind != KindArray {
				continue
			}
			for pi, page := range pages.Arr {
				if page == nil || page.Kind != KindObject {
					continue
				}
				list, ok := page.Obj["list"]
				if !ok {
					continue
				}
				walkList(fmt.Sprintf("/%d/pages/%d/list", ti, pi), list)
			}
		}
	}
	return rows
}

func refFor(code int) string {
	switch code {
	case 401:
		return "diálogo"
	case 405:
		return "texto desplazable"
	case 402:
		return "condición de opción"
	case 320:
		return "cambiar nombre de actor"
	case 322:
		return "cambiar apodo/perfil de actor"
	}
	return "texto"
}

// mergeFrom carries translations from a previous catalog: by stable id when
// the original still matches (counted as Merged; mismatch counts as Stale),
// then by equal original text (counted as Prefilled).
func mergeFrom(path string, rep *Report) {
	old, err := readCSV(path)
	if err != nil {
		return // no previous catalog: nothing to merge
	}
	byID := make(map[string]Row, len(old))
	byOrig := make(map[string]string, len(old))
	for _, r := range old {
		byID[r.ID] = r
		if r.Tran != "" {
			if _, dup := byOrig[r.Orig]; !dup {
				byOrig[r.Orig] = r.Tran
			}
		}
	}
	for i := range rep.Rows {
		row := &rep.Rows[i]
		if prev, ok := byID[row.ID]; ok {
			if prev.Orig == row.Orig {
				if prev.Tran != "" {
					row.Tran = prev.Tran
					rep.Merged++
				}
				continue
			}
			rep.Stale++
		}
		if row.Tran == "" {
			if t, ok := byOrig[row.Orig]; ok {
				row.Tran = t
				rep.Prefilled++
			}
		}
	}
}

// prefillDuplicates copies translations between rows with the same original
// text (e.g. a choice and its conditional label stay in sync).
func prefillDuplicates(rows []Row, prefilled *int) {
	byOrig := make(map[string]string, len(rows))
	for i := range rows {
		if rows[i].Tran != "" {
			if _, dup := byOrig[rows[i].Orig]; !dup {
				byOrig[rows[i].Orig] = rows[i].Tran
			}
		}
	}
	for i := range rows {
		if rows[i].Tran != "" {
			continue
		}
		if t, ok := byOrig[rows[i].Orig]; ok {
			rows[i].Tran = t
			if prefilled != nil {
				*prefilled++
			}
		}
	}
}

// naturalLess compares filenames with embedded numbers numerically
// (Map2.json < Map10.json).
func naturalLess(a, b string) bool {
	return naturalCompare(a, b) < 0
}

func naturalCompare(a, b string) int {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		da, db := isDigit(a[i]), isDigit(b[j])
		switch {
		case da && db:
			// compare digit runs numerically
			si, sj := i, j
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			x, _ := strconv.Atoi(a[si:i])
			y, _ := strconv.Atoi(b[sj:j])
			if x != y {
				return x - y
			}
		case da != db:
			return int(a[i]) - int(b[j])
		default:
			if a[i] != b[j] {
				return int(a[i]) - int(b[j])
			}
			i++
			j++
		}
	}
	return len(a) - i - (len(b) - j)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
