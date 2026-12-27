package crawler

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// sample is a small report with one of each kind of finding.
func sample() Report {
	return Report{
		Start:    "https://example.com/",
		MaxPages: 2,
		Pages: []PageReport{
			{URL: "https://example.com/", Status: 200, IsHTML: true, Title: "Home", MissingDescription: true, MissingH1: true, Noindex: true, NoindexVia: "robots meta", Links: 3},
			{URL: "https://example.com/old", Status: 301, RedirectTo: "https://example.com/new"},
		},
		DuplicateTitles: []DuplicateTitle{{Title: "Home", URLs: []string{"https://example.com/", "https://example.com/home"}}},
		BrokenLinks: []BrokenLink{
			{URL: "https://partner.example/gone", Status: 0, Error: "connection refused", FoundOn: []string{"https://example.com/", "https://example.com/old"}},
		},
		NotCrawled:    5,
		ExternalLinks: 1,
		Sitemap: SitemapReport{
			URL:         "https://example.com/sitemap.xml",
			Found:       true,
			Status:      200,
			URLsListed:  2,
			URLsChecked: 2,
			Failing:     []SitemapFailure{{URL: "https://example.com/retired", Status: 410}},
		},
		Robots:  RobotsReport{URL: "https://example.com/robots.txt", Found: true, Status: 200, Rules: 2},
		Blocked: []BlockedURL{{URL: "https://example.com/admin", FoundOn: []string{"https://example.com/", "https://example.com/sitemap.xml"}}},
	}
}

// checkContains fails t for every part that text does not contain.
func checkContains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("report does not contain %q\n--- report ---\n%s", part, text)
		}
	}
}

func TestTheTextReportListsPagesBrokenLinksTheSitemapAndASummary(t *testing.T) {
	checkContains(t, sample().Text(),
		"Crawled 2 page(s), limit 2. 5 more linked page(s) were not crawled",
		"  200  https://example.com/\n       title: Home\n       description: MISSING\n       h1: MISSING\n       noindex: via robots meta\n",
		"  301  https://example.com/old -> https://example.com/new\n",
		"  ERR  https://partner.example/gone\n       error: connection refused\n",
		"       linked from: https://example.com/\n                    https://example.com/old\n",
		"https://example.com/sitemap.xml: 2 URL(s) listed, 2 checked, 1 failing\n  410  https://example.com/retired\n",
		"  missing title:        0\n  missing description:  1\n  missing h1:           1\n  noindex pages:        1\n  duplicate titles:     1\n  broken links:         1\n",
	)
}

func TestTheTextReportListsWhatRobotsTxtBlockedAndWhereItWasFound(t *testing.T) {
	checkContains(t, sample().Text(),
		"ROBOTS.TXT\n  https://example.com/robots.txt: 2 rule(s) apply to go-seo-crawler\n",
		"  1 URL(s) not requested because robots.txt disallows them\n  ---  https://example.com/admin\n",
		"       found on: https://example.com/\n                 https://example.com/sitemap.xml\n",
		"  robots.txt blocked:   1\n",
	)
}

func TestTheTextReportListsDuplicateTitlesWithTheirPages(t *testing.T) {
	checkContains(t, sample().Text(),
		"DUPLICATE TITLES (1)\n  \"Home\" on 2 pages\n       https://example.com/\n       https://example.com/home\n",
		"  duplicate titles:     1\n",
	)
	r := sample()
	r.DuplicateTitles = nil
	checkContains(t, r.Text(), "DUPLICATE TITLES (0)\n  none\n")

	r = sample()
	r.Blocked = nil
	r.Robots = RobotsReport{URL: "https://example.com/robots.txt", Status: 404}
	checkContains(t, r.Text(), "  none found at https://example.com/robots.txt, so every path is allowed\n  0 URL(s) not requested")
	r.Robots.Error = "robots.txt answered 503, so every path is treated as disallowed"
	checkContains(t, r.Text(), "  https://example.com/robots.txt: robots.txt answered 503")
}

func TestASiteWithoutASitemapSaysSo(t *testing.T) {
	r := sample()
	r.Sitemap = SitemapReport{URL: "https://example.com/sitemap.xml", Status: 404}
	checkContains(t, r.Text(), "  none found at https://example.com/sitemap.xml\n")
	r.Sitemap.Error = "sitemap is not valid XML"
	checkContains(t, r.Text(), "could not be read: sitemap is not valid XML")
}

func TestTheJSONReportRoundTripsEveryFinding(t *testing.T) {
	out := sample().JSON()
	if !strings.HasSuffix(out, "}\n") {
		t.Errorf("JSON should end with }\\n: %q", out[max(0, len(out)-10):])
	}
	var back Report
	if err := json.Unmarshal([]byte(out), &back); err != nil {
		t.Fatal(err)
	}
	p := back.Pages
	if len(p) != 2 || !p[0].MissingDescription || !p[0].MissingH1 || !p[0].Noindex || p[0].NoindexVia != "robots meta" || p[1].RedirectTo != "https://example.com/new" {
		t.Errorf("pages = %+v", p)
	}
	if !slices.Equal(back.BrokenLinks[0].FoundOn, []string{"https://example.com/", "https://example.com/old"}) {
		t.Errorf("broken_links = %+v", back.BrokenLinks)
	}
	if back.Sitemap.Failing[0].Status != 410 || back.NotCrawled != 5 {
		t.Errorf("sitemap = %+v, not_crawled = %d", back.Sitemap, back.NotCrawled)
	}
	if !back.Robots.Found || back.Robots.Rules != 2 {
		t.Errorf("robots = %+v", back.Robots)
	}
	if len(back.DuplicateTitles[0].URLs) != 2 {
		t.Errorf("duplicate_titles = %+v", back.DuplicateTitles)
	}
	if back.Blocked[0].URL != "https://example.com/admin" || len(back.Blocked[0].FoundOn) != 2 {
		t.Errorf("blocked = %+v", back.Blocked)
	}
	// Field names are the ones other tools read.
	checkContains(t, out, `"missing_h1": true`, `"noindex_via": "robots meta"`, `"found_on": [`, `"urls_checked": 2`, `"not_crawled": 5`)
}

func TestTheExitStatusIsOneOnlyWhenSomethingIsBroken(t *testing.T) {
	if got := sample().ExitStatus(); got != 1 {
		t.Errorf("sample exit = %d", got)
	}
	clean := sample()
	clean.BrokenLinks = nil
	clean.Sitemap.Failing = nil
	if got := clean.ExitStatus(); got != 0 {
		t.Errorf("clean exit = %d", got)
	}
	clean.Pages = []PageReport{{URL: "https://example.com/", Status: 0, Error: "connection refused"}}
	if got := clean.ExitStatus(); got != 1 {
		t.Errorf("unreachable start exit = %d", got)
	}
}
