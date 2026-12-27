package crawler

import (
	"net"
	"net/url"
	"strings"
)

// ResolveLink resolves href, found on the page at base, to an absolute http or https URL without
// its #fragment. It reports false for links the crawler does not check: in-page anchors, mailto:,
// tel:, javascript: and other non-web schemes, and references that do not parse.
func ResolveLink(base, href string) (string, bool) {
	if strings.HasPrefix(href, "#") {
		return "", false
	}
	b, err := url.Parse(base)
	if err != nil {
		return "", false
	}
	ref, err := url.Parse(href)
	if err != nil {
		return "", false
	}
	u := b.ResolveReference(ref)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	if u.Hostname() == "" {
		return "", false
	}
	u.Host = normalHost(u)
	if u.Path == "" {
		u.Path = "/"
		u.RawPath = ""
	}
	u.Fragment = ""
	u.RawFragment = ""
	u.User = nil
	return u.String(), true
}

// StripFragment returns url up to its first #.
func StripFragment(url string) string {
	if i := strings.IndexByte(url, '#'); i >= 0 {
		return url[:i]
	}
	return url
}

// HostOf returns the host and port of an absolute URL, such as example.com or localhost:8080. The
// scheme is left out, so http://example.com/ and https://example.com/ share a host, and a port
// that is the scheme's default is dropped. It is empty when url does not parse.
func HostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return normalHost(u)
}

// normalHost is u's host lowercased, without a port that is the default for u's scheme.
func normalHost(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if port == "" {
		if strings.Contains(host, ":") {
			return "[" + host + "]"
		}
		return host
	}
	return net.JoinHostPort(host, port)
}

// RobotsURL returns the /robots.txt URL at the root of url's site.
func RobotsURL(url string) (string, bool) {
	return ResolveLink(url, "/robots.txt")
}

// SitemapURL returns the /sitemap.xml URL at the root of start's site.
func SitemapURL(start string) (string, bool) {
	return ResolveLink(start, "/sitemap.xml")
}
