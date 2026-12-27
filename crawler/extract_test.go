package crawler

import (
	"slices"
	"testing"
)

func TestReadsTitleDescriptionCanonicalAndLinksFromATypicalPage(t *testing.T) {
	page := ParseHTML(`<!doctype html>
<html><head>
  <TITLE>  Pricing &amp;
    Plans </TITLE>
  <meta content='Simple &quot;fair&quot; pricing' NAME="Description">
  <link href="https://example.com/pricing" rel="alternate canonical">
</head><body>
  <a class="nav" href="/about">About</a>
  <A HREF=/contact>Contact</A>
  <a href="/docs?a=1&amp;b=2" title="x > y">Docs</a>
</body></html>`)
	if page.Title != "Pricing & Plans" {
		t.Errorf("title = %q", page.Title)
	}
	if page.Description != `Simple "fair" pricing` {
		t.Errorf("description = %q", page.Description)
	}
	if page.Canonical != "https://example.com/pricing" {
		t.Errorf("canonical = %q", page.Canonical)
	}
	if want := []string{"/about", "/contact", "/docs?a=1&b=2"}; !slices.Equal(page.Links, want) {
		t.Errorf("links = %q, want %q", page.Links, want)
	}
}

func TestIgnoresLinksInsideCommentsScriptsAndStyles(t *testing.T) {
	page := ParseHTML(`<!-- <a href="/commented">old</a> <title>Old</title> -->
<script>var s = '<a href="/from-script">'; if (a < b) {}</script>
<style>a[href="/from-style"] { color: red }</style>
<a href="/real">Real</a>`)
	if want := []string{"/real"}; !slices.Equal(page.Links, want) {
		t.Errorf("links = %q, want %q", page.Links, want)
	}
	if page.Title != "" {
		t.Errorf("title = %q", page.Title)
	}
}

func TestMissingFieldsStayEmptyAndTheFirstTitleAndDescriptionWin(t *testing.T) {
	page := ParseHTML(`<title></title><title>Second</title>
<meta name="description" content="">
<meta name="description" content="Later">
<link rel="stylesheet" href="/site.css">
<a name="anchor-only">no href</a><a href="">empty</a><a href="  /spaced  ">s</a>`)
	if page.Title != "" || page.Description != "" || page.Canonical != "" {
		t.Errorf("got title %q, description %q, canonical %q", page.Title, page.Description, page.Canonical)
	}
	if want := []string{"/spaced"}; !slices.Equal(page.Links, want) {
		t.Errorf("links = %q, want %q", page.Links, want)
	}
}

func TestSurvivesTruncatedMarkup(t *testing.T) {
	if got := ParseHTML("<title>Cut off").Title; got != "Cut off" {
		t.Errorf("title = %q", got)
	}
	if got := ParseHTML(`<a href="/x`).Links; !slices.Equal(got, []string{"/x"}) {
		t.Errorf("links = %q", got)
	}
	if got := ParseHTML("<").Links; len(got) != 0 {
		t.Errorf("links = %q", got)
	}
	if got := ParseHTML(`<!-- never closed <a href="/x">`).Links; len(got) != 0 {
		t.Errorf("links = %q", got)
	}
}

func TestFindsAnH1AnywhereButNotInCommentsOrScripts(t *testing.T) {
	if !ParseHTML(`<body><header><H1 class="hero">Hi</H1></header></body>`).HasH1 {
		t.Error("an uppercase h1 in a header should count")
	}
	if ParseHTML(`<h2>Only h2</h2><!-- <h1>old</h1> --><script>'<h1>'</script><h10>`).HasH1 {
		t.Error("h1s in comments and scripts, and <h10>, should not count")
	}
}

func TestRobotsMetaTagsThatSayNoindexOrNoneMarkThePageNoindex(t *testing.T) {
	for _, src := range []string{
		`<meta name="robots" content="index, NoIndex , follow">`,
		`<meta name=ROBOTS content=none>`,
		`<meta name="go-seo-crawler" content="noindex">`,
	} {
		if !ParseHTML(src).Noindex {
			t.Errorf("%s should be noindex", src)
		}
	}
	// Tags for other crawlers, other directives and other meta names do not count.
	for _, src := range []string{
		`<meta name="googlebot" content="noindex">`,
		`<meta name="robots" content="nofollow, noarchive">`,
		`<meta name="description" content="noindex">`,
	} {
		if ParseHTML(src).Noindex {
			t.Errorf("%s should not be noindex", src)
		}
	}
}
