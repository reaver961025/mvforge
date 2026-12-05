package loc

import (
	"fmt"
	"os"
	"strings"
)

// Row is one translatable string in the CSV catalog.
type Row struct {
	ID   string `json:"id"` // "Map001.json#/events/0/pages/0/list/2/parameters/0"
	Orig string `json:"original"`
	Tran string `json:"translation"`
	Ref  string `json:"ref"` // human-readable context
}

// csvHeader is the first line of every catalog.
var csvHeader = []string{"id", "original", "translation", "ref"}

// WriteCatalog serializes rows to a CSV catalog file.
func WriteCatalog(path string, rows []Row) error { return writeCSV(path, rows) }

// ReadCatalog parses a catalog file into rows.
func ReadCatalog(path string) ([]Row, error) { return readCSV(path) }

// writeCSV serializes rows as UTF-8 CSV (RFC 4180 quoting, LF endings, BOM
// so Excel detects the encoding).
func writeCSV(path string, rows []Row) error {
	var b strings.Builder
	b.WriteByte(0xEF)
	b.WriteByte(0xBB)
	b.WriteByte(0xBF)
	writeRecord(&b, csvHeader)
	for _, r := range rows {
		writeRecord(&b, []string{r.ID, r.Orig, r.Tran, r.Ref})
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeRecord(b *strings.Builder, fields []string) {
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(csvQuote(f))
	}
	b.WriteByte('\n')
}

func csvQuote(s string) string {
	if strings.ContainsAny(s, ",\"\n\r") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// readCSV parses a catalog (BOM-tolerant). The first record is the header
// and is skipped; rows are not validated against the header order — the
// canonical column order is id,original,translation,ref.
func readCSV(path string) ([]Row, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := strings.TrimPrefix(string(raw), "\uFEFF")
	records, err := parseRecords(s)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("loc: %s: catálogo vacío", path)
	}
	records = records[1:] // header
	rows := make([]Row, 0, len(records))
	for i, rec := range records {
		if len(rec) < 4 {
			return nil, fmt.Errorf("loc: %s: fila %d con %d columnas (se esperaban 4)", path, i+2, len(rec))
		}
		rows = append(rows, Row{ID: rec[0], Orig: rec[1], Tran: rec[2], Ref: rec[3]})
	}
	return rows, nil
}

// parseRecords implements an RFC 4180 field parser (quotes, "" escapes,
// embedded newlines, CRLF or LF).
func parseRecords(s string) ([][]string, error) {
	var recs [][]string
	var field []byte
	var rec []string
	inQuotes := false
	i := 0
	flushField := func() {
		rec = append(rec, string(field))
		field = field[:0]
	}
	flushRecord := func() error {
		flushField()
		if len(rec) == 1 && rec[0] == "" {
			// línea en blanco fuera de comillas: ignorar
			rec = nil
			return nil
		}
		recs = append(recs, rec)
		rec = nil
		return nil
	}
	for i < len(s) {
		c := s[i]
		switch {
		case inQuotes:
			if c == '"' {
				if i+1 < len(s) && s[i+1] == '"' {
					field = append(field, '"')
					i += 2
					continue
				}
				inQuotes = false
				i++
				continue
			}
			field = append(field, c)
			i++
		case c == '"':
			if len(field) != 0 {
				return nil, fmt.Errorf("loc: comilla inesperada dentro de campo sin comillas")
			}
			inQuotes = true
			i++
		case c == ',':
			flushField()
			i++
		case c == '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			if err := flushRecord(); err != nil {
				return nil, err
			}
			i++
		case c == '\n':
			if err := flushRecord(); err != nil {
				return nil, err
			}
			i++
		default:
			field = append(field, c)
			i++
		}
	}
	if inQuotes {
		return nil, fmt.Errorf("loc: campo entre comillas sin cerrar")
	}
	if len(field) > 0 || len(rec) > 0 {
		if err := flushRecord(); err != nil {
			return nil, err
		}
	}
	return recs, nil
}
