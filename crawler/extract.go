package crawler

import (
	"html"
	"strings"
)

// PageMeta is what the crawler reads from one HTML page. Empty strings mean the page did not have
// the field.
type PageMeta struct {
	Title       string
	Description string
	Canonical   string
	// HasH1 reports whether the page has an <h1> element.
	HasH1 bool
	// Noindex reports whether a <meta name="robots"> (or one named for the crawler) says noindex
	// or none.
	Noindex bool
	// Links holds the href values of <a> elements in document order, entity-decoded and not yet
	// resolved.
	Links []string
}

type attr struct {
	name  string // lowercased
	value string // entity-decoded
}

// ParseHTML extracts the title, meta description, canonical URL, h1, robots meta and links from
// src.
//
// This is a tag scanner, not a full HTML parser: it finds <title>, <meta name="description">,
// <meta name="robots">, <link rel="canonical">, <h1> and <a href> the way browsers tokenize them,
// skips comments, <script> and <style> bodies, and ignores everything else.
func ParseHTML(src string) PageMeta {
	// ASCII lowercasing keeps byte offsets, so low finds tags and src supplies values.
	low := asciiLower(src)
	var meta PageMeta
	seenTitle, seenDescription, seenCanonical := false, false, false
	n := len(src)
	i := 0
	for i < n {
		if low[i] != '<' {
			i++
			continue
		}
		if strings.HasPrefix(low[i:], "<!--") {
			i = after(low, "-->", i+4)
			continue
		}
		nameEnd := scanName(low, i+1)
		if nameEnd == i+1 {
			i++
			continue
		}
		name := low[i+1 : nameEnd]
		tagEnd := tagClose(low, nameEnd)
		switch name {
		case "script", "style":
			i = after(low, "</"+name, tagEnd)
			continue
		case "title":
			textEnd := n
			if tagEnd < n {
				if k := strings.Index(low[tagEnd:], "</title"); k >= 0 {
					textEnd = tagEnd + k
				}
			}
			if !seenTitle && tagEnd < textEnd {
				meta.Title = collapseSpace(html.UnescapeString(src[tagEnd+1 : textEnd]))
				seenTitle = true
			}
			i = textEnd
			continue
		case "h1":
			meta.HasH1 = true
		case "a", "meta", "link":
			attrs := parseAttrs(src, low, nameEnd, tagEnd)
			switch name {
			case "a":
				if href, ok := attrValue(attrs, "href"); ok {
					if h := strings.TrimSpace(href); h != "" {
						meta.Links = append(meta.Links, h)
					}
				}
			case "meta":
				content, _ := attrValue(attrs, "content")
				metaName, _ := attrValue(attrs, "name")
				metaName = asciiLower(strings.TrimSpace(metaName))
				if metaName == "description" && !seenDescription {
					meta.Description = collapseSpace(content)
					seenDescription = true
				}
				if (metaName == "robots" || metaName == RobotsAgent) && HasNoindex(content) {
					meta.Noindex = true
				}
			case "link":
				rel, _ := attrValue(attrs, "rel")
				if !seenCanonical && hasToken(rel, "canonical") {
					if href, ok := attrValue(attrs, "href"); ok {
						meta.Canonical = strings.TrimSpace(href)
						seenCanonical = true
					}
				}
			}
		}
		i = tagEnd + 1
	}
	return meta
}

// after returns the offset just past the next needle at or after from, or the end of s.
func after(s, needle string, from int) int {
	if from >= len(s) {
		return len(s)
	}
	k := strings.Index(s[from:], needle)
	if k < 0 {
		return len(s)
	}
	return min(from+k+len(needle), len(s))
}

// scanName returns the end of a tag name that starts at from: an ASCII letter, then letters and
// digits. It returns from when there is no name there.
func scanName(s string, from int) int {
	if from >= len(s) || !isASCIIAlpha(s[from]) {
		return from
	}
	j := from
	for j < len(s) && (isASCIIAlpha(s[j]) || (s[j] >= '0' && s[j] <= '9')) {
		j++
	}
	return j
}

// tagClose returns the offset of the > that closes the tag, skipping > inside quoted values, or
// the end of s when the tag never closes.
func tagClose(s string, from int) int {
	var quote byte
	for j := from; j < len(s); j++ {
		c := s[j]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return j
		}
	}
	return len(s)
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// parseAttrs reads the attributes between the tag name (ending at from) and the closing > at end.
func parseAttrs(src, low string, from, end int) []attr {
	var attrs []attr
	j := from
	for j < end {
		c := low[j]
		if isSpace(c) || c == '/' {
			j++
			continue
		}
		nameStart := j
		for j < end && !isSpace(low[j]) && low[j] != '=' && low[j] != '/' {
			j++
		}
		name := low[nameStart:j]
		for j < end && isSpace(low[j]) {
			j++
		}
		if j >= end || low[j] != '=' {
			attrs = append(attrs, attr{name: name})
			continue
		}
		j++
		for j < end && isSpace(low[j]) {
			j++
		}
		valueStart, valueEnd := j, j
		if j < end && (low[j] == '"' || low[j] == '\'') {
			q := low[j]
			valueStart = j + 1
			valueEnd = valueStart
			for valueEnd < end && low[valueEnd] != q {
				valueEnd++
			}
			j = min(valueEnd+1, end)
		} else {
			for valueEnd < end && !isSpace(low[valueEnd]) {
				valueEnd++
			}
			j = valueEnd
		}
		attrs = append(attrs, attr{name: name, value: html.UnescapeString(src[valueStart:valueEnd])})
	}
	return attrs
}

// attrValue returns the value of the first attribute called name.
func attrValue(attrs []attr, name string) (string, bool) {
	for _, a := range attrs {
		if a.name == name {
			return a.value, true
		}
	}
	return "", false
}

// hasToken reports whether the space-separated list contains token, ignoring ASCII case.
func hasToken(list, token string) bool {
	for _, part := range strings.Fields(asciiLower(list)) {
		if part == token {
			return true
		}
	}
	return false
}

// collapseSpace trims s and collapses runs of ASCII whitespace into single spaces.
func collapseSpace(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < 0x80 && isSpace(byte(r)) }), " ")
}

// asciiLower lowercases ASCII letters only, so byte offsets stay the same.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
