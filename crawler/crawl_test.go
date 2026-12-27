package crawler

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// End-to-end crawls of a small site served by a real HTTP server on a loopback port.
//
// The crawl starts at http://localhost:PORT/. Links to http://127.0.0.1:PORT/ point at the same
// server but count as another host, so external-link checks never leave the machine.

// site is the fixture site's settings: whether it serves /sitemap.xml, the status /robots.txt
// answers with (200 serves rules), and a port where nothing listens.
type site struct {
	sitemap  bool
	robots   int
	deadPort int
}

func (s site) handler(port int) http.Handler {
	other := fmt.Sprintf("http://127.0.0.1:%d", port)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		switch r.URL.Path {
		case "/":
			page(w, fmt.Sprintf(`<html><head><title>Home</title>
<meta name="description" content="The home page">
<link rel="canonical" href="http://localhost:%[1]d/">
</head><body><h1>Welcome</h1>
<a href="/about">About</a> <a href="/about#team">Team</a>
<a href="/missing">Missing</a> <a href="/error">Error</a> <a href="/old">Old</a>
<a href="%[2]s/ext-ok">Partner</a> <a href="%[2]s/ext-gone">Gone partner</a>
<a href="mailto:hi@example.com">Mail</a> <a href="#top">Top</a>
<a href="bare">Bare</a>
<a href="/private/report">Private</a> <a href="%[2]s/private/partner">Private partner</a>
<a href="http://127.0.0.1:%[3]d/down">Down</a>
</body></html>`, port, other, s.deadPort))
		case "/about":
			h.Set("X-Robots-Tag", "googlebot: noindex")
			page(w, `<html><head><title>About us</title></head>
<body><a href="/">Home</a> <a href="missing">Missing again</a></body></html>`)
		case "/bare":
			h.Set("X-Robots-Tag", "go-seo-crawler: noindex")
			page(w, `<html><body><p>No head at all.</p><a href="/deep">Deeper</a></body></html>`)
		case "/old":
			h.Set("Location", "/about")
			w.WriteHeader(http.StatusMovedPermanently)
		case "/error":
			h.Set("X-Robots-Tag", "noindex")
			http.Error(w, "boom", http.StatusInternalServerError)
		case "/ext-ok":
			fmt.Fprint(w, "partner")
		case "/deep":
			h.Set("X-Robots-Tag", "noindex")
			page(w, `<title>About us</title><meta name=description content=Deep><meta name=robots content=noindex><h1>Deep</h1>`)
		case "/sitemap.xml":
			if !s.sitemap {
				http.Error(w, "no sitemap", http.StatusNotFound)
				return
			}
			h.Set("Content-Type", "application/xml")
			fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>http://localhost:%[1]d/</loc></url>
  <url><loc>http://localhost:%[1]d/about</loc></url>
  <url><loc>http://localhost:%[1]d/retired</loc></url>
  <url><loc>http://localhost:%[1]d/old</loc></url>
  <url><loc>http://localhost:%[1]d/private/listed</loc></url>
</urlset>`, port)
		case "/robots.txt":
			if s.robots != http.StatusOK {
				http.Error(w, "no robots.txt", s.robots)
				return
			}
			// The * group would block /about, but the crawler has its own group.
			fmt.Fprint(w, "User-agent: *\nDisallow: /about\n\nUser-agent: go-seo-crawler\nDisallow: /private/\n")
		default:
			http.NotFound(w, r)
		}
	})
}

// page writes a 200 HTML response.
func page(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, body)
}

// serve starts a loopback server whose handler is built once its port is known.
func serve(t *testing.T, handler func(port int) http.Handler) int {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	srv.Config.Handler = handler(port)
	srv.Start()
	t.Cleanup(srv.Close)
	return port
}

// deadPort returns a loopback port that was free a moment ago and has nothing listening on it now.
func deadPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

// crawlSite serves the fixture site on a fresh loopback port and crawls it with maxPages.
func crawlSite(t *testing.T, sitemap bool, robots, maxPages int) Report {
	t.Helper()
	s := site{sitemap: sitemap, robots: robots, deadPort: deadPort(t)}
	port := serve(t, s.handler)
	opts := DefaultOptions(fmt.Sprintf("http://localhost:%d/", port))
	opts.MaxPages = maxPages
	opts.Timeout = 5 * time.Second
	return Crawl(context.Background(), opts)
}

// pageAt returns the page with path on the fixture host, which must exist.
func pageAt(t *testing.T, r Report, path string) PageReport {
	t.Helper()
	for _, p := range r.Pages {
		if pathOf(p.URL) == path {
			return p
		}
	}
	t.Fatalf("no crawled page at %s", path)
	return PageReport{}
}

// brokenAt returns the broken link whose URL ends with path, if one was reported.
func brokenAt(r Report, path string) (BrokenLink, bool) {
	for _, b := range r.BrokenLinks {
		if strings.HasSuffix(b.URL, path) {
			return b, true
		}
	}
	return BrokenLink{}, false
}

func pathOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Path
}

// paths returns every URL in urls with its scheme and host removed.
func paths(urls []string) []string {
	out := []string{}
	for _, u := range urls {
		out = append(out, pathOf(u))
	}
	return out
}

func pageURLs(r Report) []string {
	var out []string
	for _, p := range r.Pages {
		out = append(out, p.URL)
	}
	return out
}

func blockedURLs(r Report) []string {
	var out []string
	for _, b := range r.Blocked {
		out = append(out, b.URL)
	}
	return out
}

func checkPaths(t *testing.T, what string, urls []string, want ...string) {
	t.Helper()
	if got := paths(urls); !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestACrawlReportsEveryPagesSEOFieldsAndStatus(t *testing.T) {
	r := crawlSite(t, true, 200, 100)
	// Breadth-first from the home page; the fragment link collapses into /about.
	checkPaths(t, "crawled", pageURLs(r), "/", "/about", "/missing", "/error", "/old", "/bare", "/deep")
	if r.NotCrawled != 0 {
		t.Errorf("not_crawled = %d", r.NotCrawled)
	}

	home := pageAt(t, r, "/")
	if home.Status != 200 || !home.IsHTML || home.Title != "Home" || home.Description != "The home page" {
		t.Errorf("home = %+v", home)
	}
	if !strings.HasPrefix(HostOf(home.Canonical), "localhost") || home.MissingTitle || home.MissingDescription {
		t.Errorf("home = %+v", home)
	}
	// About, missing, error, old, three partner links, bare, private and down. Mail and #top are
	// not links to check.
	if home.Links != 10 {
		t.Errorf("home links = %d, want 10", home.Links)
	}

	about := pageAt(t, r, "/about")
	if about.Title != "About us" || about.MissingTitle || !about.MissingDescription {
		t.Errorf("about = %+v", about)
	}
	bare := pageAt(t, r, "/bare")
	if !bare.MissingTitle || !bare.MissingDescription || bare.Canonical != "" {
		t.Errorf("bare = %+v", bare)
	}
	old := pageAt(t, r, "/old")
	if old.Status != 301 || !strings.HasSuffix(old.RedirectTo, "/about") || old.IsHTML || old.MissingTitle {
		t.Errorf("old = %+v", old)
	}
	if s := pageAt(t, r, "/missing").Status; s != 404 {
		t.Errorf("/missing status = %d", s)
	}
	if s := pageAt(t, r, "/error").Status; s != 500 {
		t.Errorf("/error status = %d", s)
	}
	if r.ExternalLinks != 4 {
		t.Errorf("external_links = %d, want 4", r.ExternalLinks)
	}
}

func TestPagesWithoutAnH1AndPagesMarkedNoindexAreFlagged(t *testing.T) {
	r := crawlSite(t, false, 200, 100)
	if pageAt(t, r, "/").MissingH1 || pageAt(t, r, "/deep").MissingH1 {
		t.Error("pages with an h1 are flagged")
	}
	if !pageAt(t, r, "/about").MissingH1 || !pageAt(t, r, "/bare").MissingH1 {
		t.Error("pages without an h1 are not flagged")
	}
	// Only successful HTML pages are checked for an h1.
	if pageAt(t, r, "/missing").MissingH1 || pageAt(t, r, "/old").MissingH1 {
		t.Error("failed pages and redirects are flagged for a missing h1")
	}

	if pageAt(t, r, "/").Noindex {
		t.Error("home is noindex")
	}
	// A header for another crawler does not count.
	if pageAt(t, r, "/about").Noindex {
		t.Error("a googlebot X-Robots-Tag marked /about noindex")
	}
	if bare := pageAt(t, r, "/bare"); !bare.Noindex || bare.NoindexVia != "X-Robots-Tag" {
		t.Errorf("bare = %+v", bare)
	}
	if deep := pageAt(t, r, "/deep"); !deep.Noindex || deep.NoindexVia != "robots meta and X-Robots-Tag" {
		t.Errorf("deep = %+v", deep)
	}
	// A failed page is not indexable anyway, so its header is not reported.
	if pageAt(t, r, "/error").Noindex {
		t.Error("a 500 page is reported noindex")
	}
}

func TestTitlesSharedBySeveralPagesAreListedOnceWithEveryPage(t *testing.T) {
	r := crawlSite(t, false, 200, 100)
	// Home is unique, and /bare has no title, so neither is a duplicate.
	if len(r.DuplicateTitles) != 1 || r.DuplicateTitles[0].Title != "About us" {
		t.Fatalf("duplicate_titles = %+v", r.DuplicateTitles)
	}
	checkPaths(t, "duplicate urls", r.DuplicateTitles[0].URLs, "/about", "/deep")
}

func TestBrokenLinksNameThePagesThatLinkToThem(t *testing.T) {
	r := crawlSite(t, true, 200, 100)
	if len(r.BrokenLinks) != 4 {
		t.Errorf("broken_links = %+v", r.BrokenLinks)
	}
	missing, ok := brokenAt(r, "/missing")
	if !ok || missing.Status != 404 {
		t.Errorf("/missing = %+v", missing)
	}
	checkPaths(t, "/missing found_on", missing.FoundOn, "/", "/about")

	broken, ok := brokenAt(r, "/error")
	if !ok || broken.Status != 500 {
		t.Errorf("/error = %+v", broken)
	}
	checkPaths(t, "/error found_on", broken.FoundOn, "/")

	gone, ok := brokenAt(r, "/ext-gone")
	if !ok || gone.Status != 404 || !strings.HasPrefix(HostOf(gone.URL), "127.0.0.1") {
		t.Errorf("/ext-gone = %+v", gone)
	}

	// A host whose robots.txt cannot be reached is broken, with no request for the link itself.
	down, ok := brokenAt(r, "/down")
	if !ok || down.Status != 0 || !strings.HasPrefix(down.Error, "robots.txt could not be fetched: ") {
		t.Errorf("/down = %+v", down)
	}

	// A redirect with a target is followed, and a working external link is not broken.
	if b, ok := brokenAt(r, "/old"); ok {
		t.Errorf("/old reported broken: %+v", b)
	}
	if b, ok := brokenAt(r, "/ext-ok"); ok {
		t.Errorf("/ext-ok reported broken: %+v", b)
	}
}

func TestTheSitemapIsReadAndItsFailingURLsAreListed(t *testing.T) {
	r := crawlSite(t, true, 200, 100)
	m := r.Sitemap
	if !m.Found || m.Status != 200 || m.Error != "" {
		t.Errorf("sitemap = %+v", m)
	}
	// /private/listed is disallowed, so it is listed but not checked.
	if m.URLsListed != 5 || m.URLsChecked != 4 {
		t.Errorf("listed %d, checked %d; want 5 and 4", m.URLsListed, m.URLsChecked)
	}
	var failing []string
	var statuses []int
	for _, f := range m.Failing {
		failing = append(failing, f.URL)
		statuses = append(statuses, f.Status)
	}
	checkPaths(t, "failing", failing, "/retired", "/old")
	if !slices.Equal(statuses, []int{404, 301}) {
		t.Errorf("failing statuses = %v", statuses)
	}

	without := crawlSite(t, false, 200, 100)
	if w := without.Sitemap; w.Found || w.Status != 404 || w.Error != "" || len(w.Failing) != 0 {
		t.Errorf("sitemap without one = %+v", w)
	}
}

func TestThePageLimitStopsTheCrawlAndCountsWhatWasLeft(t *testing.T) {
	r := crawlSite(t, false, 200, 2)
	checkPaths(t, "crawled", pageURLs(r), "/", "/about")
	// Queued from the home page but never fetched: /missing, /error, /old and /bare.
	if r.NotCrawled != 4 {
		t.Errorf("not_crawled = %d, want 4", r.NotCrawled)
	}
	// Unfetched pages are not reported as broken; the external link was still checked.
	if _, ok := brokenAt(r, "/missing"); ok {
		t.Error("an unfetched page is reported broken")
	}
	if _, ok := brokenAt(r, "/ext-gone"); !ok {
		t.Error("the external link was not checked")
	}
}

func TestRobotsTxtKeepsTheCrawlerAwayFromDisallowedURLsAndReportsThem(t *testing.T) {
	r := crawlSite(t, true, 200, 100)
	if rb := r.Robots; !rb.Found || rb.Status != 200 || rb.Rules != 1 || rb.Error != "" || pathOf(rb.URL) != "/robots.txt" {
		t.Errorf("robots = %+v", rb)
	}
	// The crawler's own group applies, so /about (blocked only for *) is crawled.
	if s := pageAt(t, r, "/about").Status; s != 200 {
		t.Errorf("/about status = %d", s)
	}
	// Blocked on this host, on the partner host (its own robots.txt), and in the sitemap.
	checkPaths(t, "blocked", blockedURLs(r), "/private/report", "/private/partner", "/private/listed")
	if len(r.Blocked) == 3 {
		if !strings.HasPrefix(HostOf(r.Blocked[1].URL), "127.0.0.1") {
			t.Errorf("blocked partner = %s", r.Blocked[1].URL)
		}
		checkPaths(t, "blocked found_on", r.Blocked[0].FoundOn, "/")
		checkPaths(t, "blocked found_on", r.Blocked[2].FoundOn, "/sitemap.xml")
	}
	// Never requested, so never reported as crawled or broken.
	for _, p := range r.Pages {
		if strings.Contains(p.URL, "/private/") {
			t.Errorf("crawled %s", p.URL)
		}
	}
	if _, ok := brokenAt(r, "/private/report"); ok {
		t.Error("/private/report reported broken")
	}
	if _, ok := brokenAt(r, "/private/partner"); ok {
		t.Error("/private/partner reported broken")
	}
}

func TestRobotsTxtThatAnswers404AllowsEverythingAnd503AllowsNothing(t *testing.T) {
	open := crawlSite(t, false, 404, 100)
	if rb := open.Robots; rb.Found || rb.Status != 404 || rb.Error != "" {
		t.Errorf("robots = %+v", rb)
	}
	if len(open.Blocked) != 0 {
		t.Errorf("blocked = %+v", open.Blocked)
	}
	if s := pageAt(t, open, "/private/report").Status; s != 404 {
		t.Errorf("/private/report status = %d", s)
	}

	closed := crawlSite(t, true, 503, 100)
	if rb := closed.Robots; rb.Status != 503 || !strings.Contains(rb.Error, "every path is treated as disallowed") {
		t.Errorf("robots = %+v", rb)
	}
	if len(closed.Pages) != 0 || closed.NotCrawled != 0 {
		t.Errorf("pages = %+v, not_crawled = %d", closed.Pages, closed.NotCrawled)
	}
	checkPaths(t, "blocked", blockedURLs(closed), "/", "/sitemap.xml")
	if closed.Sitemap.Error != "robots.txt disallows the sitemap" {
		t.Errorf("sitemap error = %q", closed.Sitemap.Error)
	}
}

func TestOversizedPagesRedirectsToNowhereAndSitemapIndexes(t *testing.T) {
	port := serve(t, func(port int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/":
				page(w, `<title>Home</title><h1>Hi</h1><a href="/huge">Huge</a> <a href="/nowhere">Nowhere</a>`)
			case "/huge":
				w.Header().Set("Content-Type", "text/html")
				// No Content-Length, so the limit is found while reading.
				w.(http.Flusher).Flush()
				chunk := strings.Repeat("x", 64*1024)
				for written := 0; written <= MaxBodyBytes; written += len(chunk) {
					fmt.Fprint(w, chunk)
				}
			case "/nowhere":
				w.WriteHeader(http.StatusFound)
			case "/sitemap.xml":
				fmt.Fprintf(w, `<sitemapindex><sitemap><loc>http://localhost:%[1]d/pages.xml</loc></sitemap><sitemap><loc>http://localhost:%[1]d/broken.xml</loc></sitemap></sitemapindex>`, port)
			case "/pages.xml":
				fmt.Fprintf(w, `<urlset><url><loc>http://localhost:%[1]d/</loc></url><url><loc>http://localhost:%[1]d/listed</loc></url></urlset>`, port)
			case "/broken.xml":
				fmt.Fprint(w, `<urlset><url>`)
			case "/listed":
				fmt.Fprint(w, "listed")
			default:
				http.NotFound(w, r)
			}
		})
	})
	opts := DefaultOptions(fmt.Sprintf("http://localhost:%d/", port))
	opts.Timeout = 5 * time.Second
	r := Crawl(context.Background(), opts)

	huge, ok := brokenAt(r, "/huge")
	if !ok || huge.Status != 0 || !strings.Contains(huge.Error, "body too large") {
		t.Errorf("/huge = %+v", huge)
	}
	if nowhere, ok := brokenAt(r, "/nowhere"); !ok || nowhere.Status != 302 {
		t.Errorf("/nowhere = %+v", nowhere)
	}
	m := r.Sitemap
	if !m.Found || m.URLsListed != 2 || m.URLsChecked != 2 {
		t.Errorf("sitemap = %+v", m)
	}
	if len(m.Failing) != 1 || pathOf(m.Failing[0].URL) != "/broken.xml" || m.Failing[0].Error != "child sitemap could not be read" {
		t.Errorf("failing = %+v", m.Failing)
	}
	if r.ExitStatus() != 1 {
		t.Errorf("exit = %d", r.ExitStatus())
	}
}
