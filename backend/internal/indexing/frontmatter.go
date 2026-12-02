package indexing

import (
	"sort"
	"strings"
)

// FrontMatter is the subset of YAML front matter SEFIROT understands: flat keys
// whose values are scalars, inline lists ([a, b]) or block lists (- a).
type FrontMatter map[string][]string

// ParseFrontMatter splits a leading "---" block from a Markdown source.
// When there is no well-formed block the source is returned unchanged.
func ParseFrontMatter(source string) (FrontMatter, string) {
	if !strings.HasPrefix(source, "---\n") && !strings.HasPrefix(source, "---\r\n") {
		return nil, source
	}
	normalized := strings.ReplaceAll(source, "\r\n", "\n")
	rest := normalized[4:]
	end := -1
	offset := 0
	for offset <= len(rest) {
		nl := strings.IndexByte(rest[offset:], '\n')
		var line string
		var next int
		if nl < 0 {
			line = rest[offset:]
			next = len(rest) + 1
		} else {
			line = rest[offset : offset+nl]
			next = offset + nl + 1
		}
		if line == "---" {
			end = offset
			if nl < 0 {
				offset = len(rest)
			} else {
				offset = next
			}
			break
		}
		if nl < 0 {
			break
		}
		offset = next
	}
	if end < 0 {
		return nil, source
	}
	block, body := rest[:end], rest[offset:]
	meta := FrontMatter{}
	var key string
	for _, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && key != "" {
			meta[key] = append(meta[key], unquote(strings.TrimPrefix(trimmed, "- ")))
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			return nil, source
		}
		key = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch {
		case v == "":
			meta[key] = nil
		case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
			for _, item := range strings.Split(v[1:len(v)-1], ",") {
				if item = unquote(strings.TrimSpace(item)); item != "" {
					meta[key] = append(meta[key], item)
				}
			}
		default:
			meta[key] = []string{unquote(v)}
		}
	}
	return meta, body
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}

func normalizeTags(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	for _, v := range values {
		t := strings.ToLower(strings.TrimSpace(v))
		if t != "" {
			seen[t] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for t := range seen {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func dedupePreserveOrder(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		t := strings.TrimSpace(v)
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func (f FrontMatter) first(key string) string {
	if v := f[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func (f FrontMatter) list(key string) []string {
	var out []string
	for _, v := range f[key] {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' }) {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	if key == "tags" {
		return normalizeTags(out)
	}
	return out
}
