package screensaver

import (
	"fmt"
	"regexp"
	"strings"
)

// schema checks a document against the parts of JSON Schema that the scene's
// schema uses (a copy of the blueprint examples' checker, with oneOf, minimum
// and maximum): written for the tests, so that the schema is tried without a
// dependency.
type schema struct{ root map[string]any }

func (s *schema) validate(doc any) error { return s.check(doc, s.root, "$") }

func (s *schema) resolve(ref string) map[string]any {
	node := any(s.root)
	for _, p := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		node = node.(map[string]any)[p]
	}
	return node.(map[string]any)
}

func typeOf(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		if x == float64(int64(x)) {
			return "integer"
		}
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "?"
}

func num(v any) int { f, _ := v.(float64); return int(f) }

func asList(v any) []any { l, _ := v.([]any); return l }

func (s *schema) check(v any, sc map[string]any, at string) error {
	if ref, ok := sc["$ref"].(string); ok {
		if err := s.check(v, s.resolve(ref), at); err != nil {
			return err
		}
	}
	if one, ok := sc["oneOf"].([]any); ok {
		n := 0
		for _, alt := range one {
			if s.check(v, alt.(map[string]any), at) == nil {
				n++
			}
		}
		if n != 1 {
			return fmt.Errorf("%s: matches %d of oneOf", at, n)
		}
	}
	if f, ok := v.(float64); ok {
		if m, ok := sc["minimum"].(float64); ok && f < m {
			return fmt.Errorf("%s: %v below %v", at, f, m)
		}
		if m, ok := sc["maximum"].(float64); ok && f > m {
			return fmt.Errorf("%s: %v above %v", at, f, m)
		}
	}
	if t, ok := sc["type"].(string); ok {
		if got := typeOf(v); got != t && !(t == "number" && got == "integer") {
			return fmt.Errorf("%s: %s, not %s", at, got, t)
		}
	}
	if c, ok := sc["const"]; ok && fmt.Sprint(c) != fmt.Sprint(v) {
		return fmt.Errorf("%s: %v, not %v", at, v, c)
	}
	if e, ok := sc["enum"].([]any); ok {
		found := false
		for _, x := range e {
			found = found || fmt.Sprint(x) == fmt.Sprint(v)
		}
		if !found {
			return fmt.Errorf("%s: %v is not allowed", at, v)
		}
	}
	if str, ok := v.(string); ok {
		if p, ok := sc["pattern"].(string); ok && !regexp.MustCompile(p).MatchString(str) {
			return fmt.Errorf("%s: %q does not match %s", at, str, p)
		}
		if m, ok := sc["maxLength"]; ok && len([]rune(str)) > num(m) {
			return fmt.Errorf("%s: too long", at)
		}
	}
	if arr, ok := v.([]any); ok {
		if m, ok := sc["maxItems"]; ok && len(arr) > num(m) {
			return fmt.Errorf("%s: too many items", at)
		}
		if m, ok := sc["minItems"]; ok && len(arr) < num(m) {
			return fmt.Errorf("%s: too few items", at)
		}
		prefix := asList(sc["prefixItems"])
		for i, x := range arr {
			var item map[string]any
			if i < len(prefix) {
				item = prefix[i].(map[string]any)
			} else if it, ok := sc["items"].(map[string]any); ok {
				item = it
			}
			if item != nil {
				if err := s.check(x, item, fmt.Sprintf("%s[%d]", at, i)); err != nil {
					return err
				}
			}
		}
	}
	if obj, ok := v.(map[string]any); ok {
		props, _ := sc["properties"].(map[string]any)
		for _, r := range asList(sc["required"]) {
			if _, ok := obj[r.(string)]; !ok {
				return fmt.Errorf("%s: %s is required", at, r)
			}
		}
		if m, ok := sc["maxProperties"]; ok && len(obj) > num(m) {
			return fmt.Errorf("%s: too many properties", at)
		}
		for k, x := range obj {
			if pn, ok := sc["propertyNames"].(map[string]any); ok {
				if err := s.check(k, pn, at+"."+k); err != nil {
					return err
				}
			}
			if p, ok := props[k].(map[string]any); ok {
				if err := s.check(x, p, at+"."+k); err != nil {
					return err
				}
				continue
			}
			if sc["additionalProperties"] == false {
				return fmt.Errorf("%s: %s is not allowed", at, k)
			}
		}
	}
	return nil
}
