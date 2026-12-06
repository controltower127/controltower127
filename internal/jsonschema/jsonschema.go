// Package jsonschema is a small, strict validator for the subset of JSON Schema
// that schema/ct127-v1.json uses: $ref (local), type, const, enum, required,
// properties, additionalProperties, items, minLength, maxLength, minimum,
// maximum, pattern, allOf, anyOf, oneOf, not, if/then/else.
//
// It exists so the gate can validate real frames against the published schema
// without adding a dependency, and it is tested against known-bad documents so a
// silent pass is not possible: every keyword it claims also has a negative test.
package jsonschema

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// Schema is a compiled document.
type Schema struct {
	root map[string]any
}

// Compile parses a JSON Schema document.
func Compile(doc []byte) (*Schema, error) {
	var root map[string]any
	if err := json.Unmarshal(doc, &root); err != nil {
		return nil, fmt.Errorf("schema document: %w", err)
	}
	s := &Schema{root: root}
	// Fail early on an unresolvable reference rather than at the first frame.
	if err := checkRefs(root, root); err != nil {
		return nil, err
	}
	return s, nil
}

func checkRefs(node any, root map[string]any) error {
	switch n := node.(type) {
	case map[string]any:
		if ref, ok := n["$ref"].(string); ok {
			if _, err := resolve(root, ref); err != nil {
				return err
			}
		}
		for _, v := range n {
			if err := checkRefs(v, root); err != nil {
				return err
			}
		}
	case []any:
		for _, v := range n {
			if err := checkRefs(v, root); err != nil {
				return err
			}
		}
	}
	return nil
}

func resolve(root map[string]any, ref string) (any, error) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, fmt.Errorf("unsupported $ref %q (only local refs)", ref)
	}
	var cur any = root
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("$ref %q: %q is not an object", ref, part)
		}
		cur, ok = m[part]
		if !ok {
			return nil, fmt.Errorf("$ref %q: missing %q", ref, part)
		}
	}
	return cur, nil
}

// Validate returns nil when v conforms, otherwise an error naming every
// violation and its JSON path.
func (s *Schema) Validate(v any) error {
	errs := validate(s.root, v, s.root, "$")
	if len(errs) == 0 {
		return nil
	}
	sort.Strings(errs)
	return fmt.Errorf("%s", strings.Join(errs, "; "))
}

func validate(sch, v any, root map[string]any, path string) []string {
	m, ok := sch.(map[string]any)
	if !ok {
		// booleans are valid schemas: true accepts, false rejects
		if b, ok := sch.(bool); ok {
			if b {
				return nil
			}
			return []string{path + ": rejected by false schema"}
		}
		return nil
	}
	if ref, ok := m["$ref"].(string); ok {
		target, err := resolve(root, ref)
		if err != nil {
			return []string{path + ": " + err.Error()}
		}
		return validate(target, v, root, path)
	}

	var errs []string
	add := func(format string, args ...any) {
		errs = append(errs, path+": "+fmt.Sprintf(format, args...))
	}

	if c, ok := m["const"]; ok && !equal(c, v) {
		add("must equal %v", c)
	}
	if enum, ok := m["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if equal(e, v) {
				found = true
				break
			}
		}
		if !found {
			add("must be one of %v", enum)
		}
	}

	if t, ok := m["type"]; ok && !typeOK(t, v) {
		add("must be type %v", t)
		return errs // further keyword checks would only add noise
	}

	switch val := v.(type) {
	case string:
		if n, ok := m["minLength"].(float64); ok && float64(len([]rune(val))) < n {
			add("must be at least %v characters", n)
		}
		if n, ok := m["maxLength"].(float64); ok && float64(len([]rune(val))) > n {
			add("must be at most %v characters", n)
		}
		if p, ok := m["pattern"].(string); ok {
			re, err := regexp.Compile(p)
			if err != nil {
				add("schema pattern %q is invalid", p)
			} else if !re.MatchString(val) {
				add("must match %q", p)
			}
		}
	case float64:
		if n, ok := m["minimum"].(float64); ok && val < n {
			add("must be >= %v", n)
		}
		if n, ok := m["maximum"].(float64); ok && val > n {
			add("must be <= %v", n)
		}
	case map[string]any:
		if req, ok := m["required"].([]any); ok {
			for _, r := range req {
				name, _ := r.(string)
				if _, present := val[name]; !present {
					add("missing required property %q", name)
				}
			}
		}
		props, _ := m["properties"].(map[string]any)
		for name, sub := range props {
			if pv, present := val[name]; present {
				errs = append(errs, validate(sub, pv, root, path+"."+name)...)
			}
		}
		if ap, ok := m["additionalProperties"]; ok {
			if allow, isBool := ap.(bool); isBool && !allow {
				var extra []string
				for name := range val {
					if _, declared := props[name]; !declared {
						extra = append(extra, name)
					}
				}
				sort.Strings(extra)
				for _, name := range extra {
					add("property %q is not allowed", name)
				}
			} else if _, isSchema := ap.(map[string]any); isSchema {
				for name, pv := range val {
					if _, declared := props[name]; declared {
						continue
					}
					errs = append(errs, validate(ap, pv, root, path+"."+name)...)
				}
			}
		}
	case []any:
		if items, ok := m["items"]; ok {
			for i, iv := range val {
				errs = append(errs, validate(items, iv, root, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
	}

	if all, ok := m["allOf"].([]any); ok {
		for _, sub := range all {
			errs = append(errs, validate(sub, v, root, path)...)
		}
	}
	if anyOf, ok := m["anyOf"].([]any); ok {
		pass := false
		for _, sub := range anyOf {
			if len(validate(sub, v, root, path)) == 0 {
				pass = true
				break
			}
		}
		if !pass {
			add("must match at least one of anyOf")
		}
	}
	if oneOf, ok := m["oneOf"].([]any); ok {
		n := 0
		for _, sub := range oneOf {
			if len(validate(sub, v, root, path)) == 0 {
				n++
			}
		}
		if n != 1 {
			add("must match exactly one of oneOf (matched %d)", n)
		}
	}
	if not, ok := m["not"]; ok {
		if len(validate(not, v, root, path)) == 0 {
			add("must not match the 'not' schema")
		}
	}
	if cond, ok := m["if"]; ok {
		if len(validate(cond, v, root, path)) == 0 {
			if then, ok := m["then"]; ok {
				errs = append(errs, validate(then, v, root, path)...)
			}
		} else if els, ok := m["else"]; ok {
			errs = append(errs, validate(els, v, root, path)...)
		}
	}
	return errs
}

func typeOK(t any, v any) bool {
	one := func(name string) bool {
		switch name {
		case "object":
			_, ok := v.(map[string]any)
			return ok
		case "array":
			_, ok := v.([]any)
			return ok
		case "string":
			_, ok := v.(string)
			return ok
		case "boolean":
			_, ok := v.(bool)
			return ok
		case "number":
			_, ok := v.(float64)
			return ok
		case "integer":
			f, ok := v.(float64)
			return ok && f == math.Trunc(f)
		case "null":
			return v == nil
		}
		return false
	}
	switch tt := t.(type) {
	case string:
		return one(tt)
	case []any:
		for _, x := range tt {
			if s, ok := x.(string); ok && one(s) {
				return true
			}
		}
	}
	return false
}

func equal(a, b any) bool {
	switch av := a.(type) {
	case float64:
		bv, ok := b.(float64)
		return ok && av == bv
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case nil:
		return b == nil
	}
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(ab) == string(bb)
}
