package inventory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/suggest"
)

// LoadWithWarnings is Load plus lint warnings for fields the schema does not
// know (usually typos, which would otherwise silently read as "not
// reported"). Keys starting with "x_" are reserved for user extensions and
// never warned about.
func LoadWithWarnings(path string) (*Inventory, []string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxInventoryBytes+1))
	if err != nil {
		return nil, nil, err
	}
	inv, err := Parse(bytes.NewReader(data))
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return inv, UnknownFields(data), nil
}

// UnknownFields lists keys in an inventory document that the schema does
// not define, with a "did you mean" hint where one is close. Invalid JSON
// yields no warnings (Parse reports the error).
func UnknownFields(data []byte) []string {
	var v any
	dec := json.NewDecoder(bytes.NewReader(data))
	if dec.Decode(&v) != nil {
		return nil
	}
	var out []string
	lintValue(v, reflect.TypeOf(Inventory{}), "", &out)
	return out
}

var fieldCache = map[reflect.Type]map[string]reflect.Type{}

// jsonFields maps JSON names to field types for a struct type.
func jsonFields(t reflect.Type) map[string]reflect.Type {
	if m, ok := fieldCache[t]; ok {
		return m
	}
	m := map[string]reflect.Type{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" || !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		m[name] = f.Type
	}
	fieldCache[t] = m
	return m
}

func init() {
	// Warm the cache so lintValue is safe for concurrent use.
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return
		}
		if _, ok := fieldCache[t]; ok {
			return
		}
		for _, ft := range jsonFields(t) {
			walk(ft)
		}
	}
	walk(reflect.TypeOf(Inventory{}))
}

func lintValue(v any, t reflect.Type, path string, out *[]string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		m, ok := v.(map[string]any)
		if !ok {
			return
		}
		fields := fieldCache[t]
		if fields == nil {
			fields = jsonFields(t)
		}
		names := make([]string, 0, len(fields))
		for n := range fields {
			names = append(names, n)
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ft, ok := fields[k]
			if !ok {
				if strings.HasPrefix(k, "x_") {
					continue
				}
				where := path
				if where == "" {
					where = "top level"
				}
				*out = append(*out, fmt.Sprintf("%s: unknown field %q ignored%s", where, k, suggest.Hint(k, names)))
				continue
			}
			lintValue(m[k], ft, joinPath(path, k), out)
		}
	case reflect.Slice:
		l, ok := v.([]any)
		if !ok {
			return
		}
		for i, e := range l {
			p := fmt.Sprintf("%s[%d]", path, i)
			if m, ok := e.(map[string]any); ok {
				if n, ok := m["name"].(string); ok && n != "" {
					p = fmt.Sprintf("%s[%d] (%s)", path, i, n)
				}
			}
			lintValue(e, t.Elem(), p, out)
		}
	}
}

func joinPath(p, k string) string {
	if p == "" {
		return k
	}
	return p + "." + k
}
