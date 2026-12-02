// Package importer converts inventories exported by other tools into the
// telecom-readiness inventory format.
//
// Converters map only what the source format actually contains. Anything the
// source cannot express (NIC capabilities, kernel settings, NUMA placement,
// ...) is left unset, so the rules engine reports it as "not reported"
// (Review) rather than guessing.
package importer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// decodeJSON decodes JSON keeping numbers as float64 / generic maps.
func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	return v, nil
}

// obj is a generic JSON/YAML object with case-insensitive lookup.
type obj map[string]any

func asObj(v any) (obj, bool) {
	switch m := v.(type) {
	case map[string]any:
		return obj(m), true
	case obj:
		return m, true
	}
	return nil, false
}

func asList(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

// get returns the first present key (exact match first, then case-insensitive).
func (o obj) get(keys ...string) (any, bool) {
	for _, k := range keys {
		if v, ok := o[k]; ok && v != nil {
			return v, true
		}
	}
	for _, k := range keys {
		for ok, v := range o {
			if strings.EqualFold(ok, k) && v != nil {
				return v, true
			}
		}
	}
	return nil, false
}

func (o obj) str(keys ...string) string {
	v, ok := o.get(keys...)
	if !ok {
		return ""
	}
	switch s := v.(type) {
	case string:
		return strings.TrimSpace(s)
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	case int:
		return strconv.Itoa(s)
	}
	return ""
}

func (o obj) num(keys ...string) (int, bool) {
	v, ok := o.get(keys...)
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(n), n >= 0
	case int:
		return n, n >= 0
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(n))
		return i, err == nil && i >= 0
	}
	return 0, false
}

func (o obj) child(keys ...string) obj {
	v, ok := o.get(keys...)
	if !ok {
		return nil
	}
	if s, isStr := v.(string); isStr { // e.g. cpu_info serialised as a JSON string
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) == nil {
			return obj(m)
		}
		return nil
	}
	c, _ := asObj(v)
	return c
}

func intPtr(v int) *int    { return &v }
func boolPtr(v bool) *bool { return &v }

// shortName strips the domain from a host name.
func shortName(h string) string {
	if i := strings.IndexByte(h, '.'); i > 0 {
		return h[:i]
	}
	return h
}
