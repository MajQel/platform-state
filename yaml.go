package main

// A small YAML subset parser (standard library only): block maps, block lists, lists of maps,
// flow lists [a, b], flow maps {a: 1, b: 2}, quoted and plain scalars, # comments.
// No anchors, aliases, tags or multi-line scalars — enough for a config file.

import (
	"fmt"
	"strings"
)

type yline struct {
	n      int // 1-based line number
	indent int
	text   string // without indent and comment
}

func yamlParse(src string) (any, error) {
	var lines []yline
	for i, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		if strings.ContainsRune(raw, '\t') && strings.TrimLeft(raw, " ") != strings.TrimLeft(raw, " \t") {
			return nil, fmt.Errorf("line %d: tabs are not allowed for indentation", i+1)
		}
		t := stripComment(raw)
		if strings.TrimSpace(t) == "" || strings.TrimSpace(t) == "---" {
			continue
		}
		ind := len(t) - len(strings.TrimLeft(t, " "))
		lines = append(lines, yline{i + 1, ind, strings.TrimRight(t[ind:], " ")})
	}
	if len(lines) == 0 {
		return map[string]any{}, nil
	}
	p := &yparser{lines: lines}
	v, err := p.block(lines[0].indent)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.lines) {
		return nil, fmt.Errorf("line %d: unexpected indentation", p.lines[p.pos].n)
	}
	return v, nil
}

// stripComment removes a # comment that is not inside quotes and starts the line or follows a space.
func stripComment(s string) string {
	inS, inD := false, false
	for i, r := range s {
		switch {
		case r == '\'' && !inD:
			inS = !inS
		case r == '"' && !inS:
			inD = !inD
		case r == '#' && !inS && !inD && (i == 0 || s[i-1] == ' '):
			return s[:i]
		}
	}
	return s
}

type yparser struct {
	lines []yline
	pos   int
}

func (p *yparser) block(indent int) (any, error) {
	if p.pos >= len(p.lines) {
		return nil, nil
	}
	if strings.HasPrefix(p.lines[p.pos].text, "- ") || p.lines[p.pos].text == "-" {
		return p.list(indent)
	}
	return p.mapping(indent)
}

func (p *yparser) list(indent int) (any, error) {
	var out []any
	for p.pos < len(p.lines) {
		l := p.lines[p.pos]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, fmt.Errorf("line %d: unexpected indentation", l.n)
		}
		if !(strings.HasPrefix(l.text, "- ") || l.text == "-") {
			return nil, fmt.Errorf("line %d: expected a list item (- ...)", l.n)
		}
		rest := strings.TrimSpace(strings.TrimPrefix(l.text, "-"))
		p.pos++
		switch {
		case rest == "":
			if p.pos < len(p.lines) && p.lines[p.pos].indent > indent {
				v, err := p.block(p.lines[p.pos].indent)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			} else {
				out = append(out, nil)
			}
		case isMapStart(rest):
			// "- key: value" starts a map whose further keys are indented to the key's column
			col := indent + (len(l.text) - len(strings.TrimLeft(strings.TrimPrefix(l.text, "-"), " ")))
			p.pos--
			p.lines[p.pos] = yline{l.n, col, rest}
			v, err := p.mapping(col)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		default:
			v, err := scalarOrFlow(rest, l.n)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
	}
	return out, nil
}

func (p *yparser) mapping(indent int) (any, error) {
	out := map[string]any{}
	order := []string{}
	for p.pos < len(p.lines) {
		l := p.lines[p.pos]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, fmt.Errorf("line %d: unexpected indentation", l.n)
		}
		k, v, ok := splitKey(l.text)
		if !ok {
			return nil, fmt.Errorf("line %d: expected 'key: value'", l.n)
		}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("line %d: duplicate key %q", l.n, k)
		}
		p.pos++
		if v == "" {
			if p.pos < len(p.lines) && (p.lines[p.pos].indent > indent ||
				(p.lines[p.pos].indent == indent && strings.HasPrefix(p.lines[p.pos].text, "- "))) {
				child, err := p.block(p.lines[p.pos].indent)
				if err != nil {
					return nil, err
				}
				out[k] = child
			} else {
				out[k] = nil
			}
		} else {
			sv, err := scalarOrFlow(v, l.n)
			if err != nil {
				return nil, err
			}
			out[k] = sv
		}
		order = append(order, k)
	}
	out[orderKey] = order
	return out, nil
}

// orderKey keeps the key order of a map (hosts are shown in config order).
const orderKey = "\x00order"

func isMapStart(s string) bool {
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") || strings.HasPrefix(s, "\"") || strings.HasPrefix(s, "'") {
		return false
	}
	_, _, ok := splitKey(s)
	return ok
}

// splitKey splits "key: value" (value may be empty). The key may be quoted.
func splitKey(s string) (string, string, bool) {
	if strings.HasPrefix(s, "\"") || strings.HasPrefix(s, "'") {
		q := s[:1]
		j := strings.Index(s[1:], q)
		if j < 0 {
			return "", "", false
		}
		k, rest := s[1:1+j], s[2+j:]
		if !strings.HasPrefix(rest, ":") {
			return "", "", false
		}
		return k, strings.TrimSpace(rest[1:]), true
	}
	i := strings.Index(s, ": ")
	if i < 0 {
		if strings.HasSuffix(s, ":") {
			i = len(s) - 1
		} else {
			return "", "", false
		}
	}
	k := strings.TrimSpace(s[:i])
	if k == "" || strings.ContainsAny(k, "{}[],") {
		return "", "", false
	}
	return k, strings.TrimSpace(s[i+1:]), true
}

func scalarOrFlow(s string, n int) (any, error) {
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "["):
		if !strings.HasSuffix(s, "]") {
			return nil, fmt.Errorf("line %d: unterminated [ list", n)
		}
		var out []any
		for _, part := range splitFlow(s[1 : len(s)-1]) {
			if part == "" {
				continue
			}
			v, err := scalarOrFlow(part, n)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		if out == nil {
			out = []any{}
		}
		return out, nil
	case strings.HasPrefix(s, "{"):
		if !strings.HasSuffix(s, "}") {
			return nil, fmt.Errorf("line %d: unterminated { map", n)
		}
		out := map[string]any{}
		var order []string
		for _, part := range splitFlow(s[1 : len(s)-1]) {
			if part == "" {
				continue
			}
			k, v, ok := splitKey(part)
			if !ok {
				return nil, fmt.Errorf("line %d: expected key: value in { }", n)
			}
			sv, err := scalarOrFlow(v, n)
			if err != nil {
				return nil, err
			}
			out[k] = sv
			order = append(order, k)
		}
		out[orderKey] = order
		return out, nil
	case len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"'):
		return strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n", `\t`, "\t").Replace(s[1 : len(s)-1]), nil
	case len(s) >= 2 && (s[0] == '\'' && s[len(s)-1] == '\''):
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), nil
	case s == "~" || s == "null":
		return nil, nil
	}
	return s, nil
}

// splitFlow splits on commas at depth 0, outside quotes.
func splitFlow(s string) []string {
	var out []string
	depth, start := 0, 0
	inS, inD := false, false
	for i, r := range s {
		switch {
		case r == '\'' && !inD:
			inS = !inS
		case r == '"' && !inS:
			inD = !inD
		case inS || inD:
		case r == '[' || r == '{':
			depth++
		case r == ']' || r == '}':
			depth--
		case r == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}
