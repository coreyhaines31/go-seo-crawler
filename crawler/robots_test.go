package crawler

import "testing"

// checkAllows fails t for every URL whose verdict under r is not want.
func checkAllows(t *testing.T, r Robots, want bool, urls ...string) {
	t.Helper()
	for _, u := range urls {
		if got := r.Allows(u); got != want {
			t.Errorf("Allows(%q) = %v, want %v", u, got, want)
		}
	}
}

func TestTheCrawlersOwnGroupWinsOverTheStarGroup(t *testing.T) {
	r := ParseRobots(`# Everyone stays out of /private
User-agent: *
Disallow: /private

User-agent: Googlebot
User-agent: Go-SEO-Crawler/0.1
Disallow: /drafts/   # only us and Google
`, RobotsAgent)
	checkAllows(t, r, false, "https://example.com/drafts/one")
	// The * group does not apply once a group names the crawler.
	checkAllows(t, r, true, "https://example.com/private", "https://example.com/drafts")

	other := ParseRobots("User-agent: *\nDisallow: /private\n\nUser-agent: Googlebot\nDisallow: /drafts/\n", RobotsAgent)
	checkAllows(t, other, false, "https://example.com/private/x")
	checkAllows(t, other, true, "https://example.com/drafts/one")
}

func TestTheLongestMatchingRuleDecidesAndAllowWinsATie(t *testing.T) {
	r := ParseRobots("User-agent: *\r\nDisallow: /shop\r\nAllow: /shop/public\r\nDisallow: /a\r\nAllow: /a\r\n", RobotsAgent)
	checkAllows(t, r, false, "https://example.com/shop/cart", "https://example.com/shopping")
	checkAllows(t, r, true, "https://example.com/shop/public/item", "https://example.com/a/b", "https://example.com/")
}

func TestWildcardsEndAnchorsAndQueryStrings(t *testing.T) {
	r := ParseRobots(`user-agent: *
disallow: /*.pdf$
disallow: /search?
disallow: /*/edit
`, RobotsAgent)
	checkAllows(t, r, false,
		"https://example.com/files/report.pdf",
		"https://example.com/search?q=shoes",
		"https://example.com/posts/7/edit",
	)
	checkAllows(t, r, true,
		"https://example.com/files/report.pdf?download=1",
		"https://example.com/search",
		"https://example.com/edit",
	)
}

func TestAnEmptyDisallowAnUnknownFileAndRobotsTxtItselfAreAllowed(t *testing.T) {
	empty := ParseRobots("User-agent: *\nDisallow:\n", RobotsAgent)
	if len(empty.Rules) != 0 {
		t.Errorf("rules = %v", empty.Rules)
	}
	checkAllows(t, empty, true, "https://example.com/anything")
	checkAllows(t, ParseRobots("<html>not robots</html>", RobotsAgent), true, "https://example.com/x")

	all := DisallowAll()
	checkAllows(t, all, false, "https://example.com/")
	checkAllows(t, all, true, "https://example.com/robots.txt")
}

func TestXRobotsTagMarksANoindexUnlessItNamesAnotherCrawler(t *testing.T) {
	yes := [][]string{
		{"noindex"},
		{"nofollow", "NONE"},
		{"Go-SEO-Crawler: noindex"},
		{"noindex, unavailable_after: 2027-01-01"},
	}
	for _, v := range yes {
		if !HeaderNoindex(v, RobotsAgent) {
			t.Errorf("HeaderNoindex(%q) = false", v)
		}
	}
	no := [][]string{
		{"googlebot: noindex"},
		{"unavailable_after: 2027-01-01", "max-snippet: 0"},
		{"nofollow, noarchive"},
		nil,
	}
	for _, v := range no {
		if HeaderNoindex(v, RobotsAgent) {
			t.Errorf("HeaderNoindex(%q) = true", v)
		}
	}
}
