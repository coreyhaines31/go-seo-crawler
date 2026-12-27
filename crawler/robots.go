package crawler

import (
	"net/url"
	"strings"
)

// RobotsAgent is the name the crawler looks for in robots.txt User-agent lines, robots meta tags
// and X-Robots-Tag headers: the product token of [UserAgent].
const RobotsAgent = "go-seo-crawler"

// RobotsRule is one Allow or Disallow line.
type RobotsRule struct {
	Allow bool
	// Pattern is the path pattern, which may use * for any run of characters and end with $.
	Pattern string
}

// Robots holds the robots.txt rules (RFC 9309) that apply to the crawler. No rules means
// everything is allowed.
type Robots struct {
	Rules []RobotsRule
}

// DisallowAll returns rules that disallow every path, for a site whose robots.txt could not be
// read (RFC 9309 section 2.3.1.4).
func DisallowAll() Robots {
	return Robots{Rules: []RobotsRule{{Allow: false, Pattern: "/"}}}
}

// ParseRobots returns the rules in src for the crawler named agent (lowercase). Groups naming
// agent are combined and win; without one, groups for * apply. "User-agent: go-seo-crawler/0.1"
// names agent too.
func ParseRobots(src, agent string) Robots {
	var mine, star []RobotsRule
	named, inMine, inStar := false, false, false
	// Consecutive User-agent lines start one group; a rule line ends the list of agents.
	readingAgents := false
	for _, raw := range strings.Split(src, "\n") {
		line := raw
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		key := asciiLower(strings.TrimSpace(line[:colon]))
		value := strings.TrimSpace(line[colon+1:])
		if key == "user-agent" {
			if !readingAgents {
				inMine, inStar = false, false
			}
			readingAgents = true
			token := asciiLower(value)
			if i := strings.IndexByte(token, '/'); i >= 0 {
				token = token[:i]
			}
			token = strings.TrimSpace(token)
			if token == agent {
				inMine, named = true, true
			} else if token == "*" {
				inStar = true
			}
			continue
		}
		readingAgents = false
		if key != "allow" && key != "disallow" {
			continue
		}
		// An empty Disallow allows everything, which is what having no rule means.
		if value == "" {
			continue
		}
		rule := RobotsRule{Allow: key == "allow", Pattern: value}
		if inMine {
			mine = append(mine, rule)
		}
		if inStar {
			star = append(star, rule)
		}
	}
	if named {
		return Robots{Rules: mine}
	}
	return Robots{Rules: star}
}

// Allows reports whether the crawler may fetch rawURL. The rule with the longest matching pattern
// decides, and Allow wins a tie. /robots.txt itself is always allowed.
func (r Robots) Allows(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return true
	}
	target := u.EscapedPath()
	if target == "" {
		target = "/"
	}
	if u.RawQuery != "" || u.ForceQuery {
		target += "?" + u.RawQuery
	}
	if target == "/robots.txt" {
		return true
	}
	found, best, allowed := false, 0, true
	for _, rule := range r.Rules {
		if !patternMatches(rule.Pattern, target) {
			continue
		}
		n := len(rule.Pattern)
		if !found || n > best || (n == best && rule.Allow) {
			found, best, allowed = true, n, rule.Allow
		}
	}
	return allowed
}

// HasNoindex reports whether a comma-separated list of robots directives, such as
// "noindex, follow", contains noindex or none.
func HasNoindex(directives string) bool {
	for _, part := range strings.Split(asciiLower(directives), ",") {
		if d := strings.TrimSpace(part); d == "noindex" || d == "none" {
			return true
		}
	}
	return false
}

// HeaderNoindex reports whether any X-Robots-Tag header value marks the response noindex for the
// crawler named agent. A value such as "googlebot: noindex" applies only to the agent it names.
func HeaderNoindex(values []string, agent string) bool {
	for _, raw := range values {
		value := asciiLower(raw)
		colon := strings.IndexByte(value, ':')
		prefix := value
		if colon >= 0 {
			prefix = value[:colon]
		}
		prefix = strings.TrimSpace(prefix)
		// "unavailable_after: date" and "max-snippet: 0" are directives, not agent names.
		isDirective := prefix == "unavailable_after" || strings.HasPrefix(prefix, "max-")
		namesAgent := colon >= 0 && prefix != "" && !strings.Contains(prefix, ",") && !isDirective
		if namesAgent {
			if prefix == agent && HasNoindex(value[colon+1:]) {
				return true
			}
		} else if HasNoindex(value) {
			return true
		}
	}
	return false
}

// patternMatches reports whether pattern matches the start of path, where * matches any run of
// bytes and a final $ makes the pattern match the whole path.
func patternMatches(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	pLen := len(pattern)
	if anchored {
		pLen--
	}
	pi, si := 0, 0
	// The * to retry from, and how much of path it currently swallows up to.
	star, mark := -1, 0
	for {
		if pi < pLen && pattern[pi] == '*' {
			star, mark = pi, si
			pi++
			continue
		}
		if pi == pLen && (!anchored || si == len(path)) {
			return true
		}
		if pi < pLen && si < len(path) && pattern[pi] == path[si] {
			pi++
			si++
			continue
		}
		if star < 0 || mark >= len(path) {
			return false
		}
		mark++
		si = mark
		pi = star + 1
	}
}
