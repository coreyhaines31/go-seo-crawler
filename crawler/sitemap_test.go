package crawler

import (
	"slices"
	"testing"
)

func TestReadsPageURLsFromAURLSet(t *testing.T) {
	m, err := ParseSitemap(`<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc> https://example.com/ </loc><lastmod>2026-01-01</lastmod></url>
  <url><loc>https://example.com/a?x=1&amp;y=2</loc></url>
  <url><loc><![CDATA[https://example.com/b]]></loc></url>
  <url><loc></loc></url>
</urlset>`)
	if err != nil {
		t.Fatal(err)
	}
	if m.IsIndex {
		t.Error("a urlset is not an index")
	}
	want := []string{"https://example.com/", "https://example.com/a?x=1&y=2", "https://example.com/b"}
	if !slices.Equal(m.Locs, want) {
		t.Errorf("locs = %q, want %q", m.Locs, want)
	}
}

func TestRecognizesASitemapIndex(t *testing.T) {
	m, err := ParseSitemap(`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <sitemap><loc>https://example.com/sitemap-posts.xml</loc></sitemap>
</sitemapindex>`)
	if err != nil {
		t.Fatal(err)
	}
	if !m.IsIndex || !slices.Equal(m.Locs, []string{"https://example.com/sitemap-posts.xml"}) {
		t.Errorf("got %+v", m)
	}
}

func TestRejectsTextThatIsNotXML(t *testing.T) {
	if _, err := ParseSitemap("<urlset><url><loc>x</loc></url"); err == nil {
		t.Error("truncated XML should fail")
	}
	if _, err := ParseSitemap("<urlset><url></urlset>"); err == nil {
		t.Error("mismatched tags should fail")
	}
}
