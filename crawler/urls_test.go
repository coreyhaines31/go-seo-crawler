package crawler

import "testing"

func TestRelativeLinksResolveAgainstThePageAndLoseTheirFragment(t *testing.T) {
	base := "https://example.com/blog/post.html?x=1"
	cases := map[string]string{
		"other.html#top":      "https://example.com/blog/other.html",
		"../about":            "https://example.com/about",
		"/":                   "https://example.com/",
		"//cdn.example.net/a": "https://cdn.example.net/a",
		"?page=2":             "https://example.com/blog/post.html?page=2",
		"HTTP://EXAMPLE.COM":  "http://example.com/",
	}
	for href, want := range cases {
		got, ok := ResolveLink(base, href)
		if !ok || got != want {
			t.Errorf("ResolveLink(%q) = %q, %v; want %q", href, got, ok, want)
		}
	}
}

func TestAnchorsAndNonWebSchemesAreNotChecked(t *testing.T) {
	for _, href := range []string{
		"#section",
		"mailto:hi@example.com",
		"tel:+15555550100",
		"javascript:void(0)",
		"ftp://example.com/file",
		"http://[bad",
	} {
		if got, ok := ResolveLink("https://example.com/", href); ok {
			t.Errorf("ResolveLink(%q) = %q; want no link", href, got)
		}
	}
}

func TestHostComparisonKeepsThePortAndIgnoresTheScheme(t *testing.T) {
	if got := HostOf("https://Example.com/a"); got != "example.com" {
		t.Errorf("HostOf = %q", got)
	}
	if HostOf("http://example.com:80/") != HostOf("https://example.com/") {
		t.Error("a default port should not change the host")
	}
	if got := HostOf("http://localhost:8080/x"); got != "localhost:8080" {
		t.Errorf("HostOf = %q", got)
	}
	if HostOf("http://localhost:8080/x") == HostOf("http://127.0.0.1:8080/x") {
		t.Error("localhost and 127.0.0.1 should be different hosts")
	}
	if got := HostOf("not a url"); got != "" {
		t.Errorf("HostOf(not a url) = %q", got)
	}
}

func TestTheSitemapLivesAtTheSiteRoot(t *testing.T) {
	if got, _ := SitemapURL("https://example.com/deep/page?q=1"); got != "https://example.com/sitemap.xml" {
		t.Errorf("SitemapURL = %q", got)
	}
	if got, _ := SitemapURL("http://localhost:4000/"); got != "http://localhost:4000/sitemap.xml" {
		t.Errorf("SitemapURL = %q", got)
	}
	if got, _ := RobotsURL("http://localhost:4000/a/b"); got != "http://localhost:4000/robots.txt" {
		t.Errorf("RobotsURL = %q", got)
	}
}
