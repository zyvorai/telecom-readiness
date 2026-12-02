package importer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// table is a parsed CSV file with a header row.
type table struct {
	header []string
	col    map[string]int // normalised header -> index
	rows   [][]string
	line   []int // source line of each row
}

// normHeader lower-cases a header and collapses whitespace.
func normHeader(h string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(h))), " ")
}

// readCSV parses CSV with a header row. The delimiter (comma, semicolon or
// tab) is detected from the header line; a UTF-8 BOM is ignored.
func readCSV(data []byte) (*table, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("file is empty")
	}
	first := data
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		first = data[:i]
	}
	delim, best := ',', bytes.Count(first, []byte(","))
	for _, d := range []rune{';', '\t'} {
		if n := bytes.Count(first, []byte(string(d))); n > best {
			delim, best = d, n
		}
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	t := &table{col: map[string]int{}}
	for {
		rec, err := r.Read()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, fmt.Errorf("line %d: %v", pe.Line, pe.Err)
			}
			return nil, err
		}
		line, _ := r.FieldPos(0)
		if t.header == nil {
			t.header = rec
			for i, h := range rec {
				n := normHeader(h)
				if n == "" {
					continue
				}
				if _, dup := t.col[n]; dup {
					return nil, fmt.Errorf("line %d: duplicate column %q", line, h)
				}
				t.col[n] = i
			}
			continue
		}
		empty := true
		for _, f := range rec {
			if strings.TrimSpace(f) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		t.rows = append(t.rows, rec)
		t.line = append(t.line, line)
	}
	if t.header == nil {
		return nil, errors.New("no header row")
	}
	return t, nil
}

// has reports whether every named column exists.
func (t *table) has(cols ...string) bool {
	for _, c := range cols {
		if _, ok := t.col[c]; !ok {
			return false
		}
	}
	return true
}

// cell returns row r's first non-empty value among cols ("" if none).
func (t *table) cell(r int, cols ...string) string {
	for _, c := range cols {
		if i, ok := t.col[c]; ok && i < len(t.rows[r]) {
			if v := strings.TrimSpace(t.rows[r][i]); v != "" {
				return v
			}
		}
	}
	return ""
}

// cellErr formats a cell-level error.
func (t *table) cellErr(r int, col, msg string) error {
	return fmt.Errorf("line %d, column %q: %s", t.line[r], col, msg)
}

// parseBool accepts the usual spellings; ok is false for anything else.
func parseBool(s string) (v, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "yes", "y", "1", "on", "enabled":
		return true, true
	case "false", "no", "n", "0", "off", "disabled":
		return false, true
	}
	return false, false
}

// parseInt parses a non-negative integer, tolerating thousands separators
// ("1,024" / "1 024") and a trailing ".0".
func parseInt(s string) (int, bool) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer(",", "", " ", "", "\u00a0", "").Replace(s)
	s = strings.TrimSuffix(s, ".0")
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}
