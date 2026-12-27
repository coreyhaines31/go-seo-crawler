// Package crawler crawls one website, respecting robots.txt, and reports each page's SEO basics,
// broken links, noindex pages, duplicate titles and sitemap problems.
//
// Pages on the start host are fetched breadth-first, one request at a time. Every link they make
// is checked, then /sitemap.xml is read and the URLs it lists are checked. The crawler never
// requests a URL that its host's robots.txt disallows.
package crawler

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Version is the crawler's version, sent in [UserAgent].
const Version = "0.1.0"

// UserAgent is sent with every request so site owners can recognize the crawler in their logs.
const UserAgent = "go-seo-crawler/0.1 (+https://github.com/coreyhaines31/go-seo-crawler)"

// MaxBodyBytes is the largest response body read. Larger pages fail instead of filling memory.
const MaxBodyBytes = 5 * 1024 * 1024

const (
	// maxChildSitemaps is how many child sitemaps of a sitemap index are read.
	maxChildSitemaps = 20
	// maxSitemapRedirects is how many redirects are followed to reach the sitemap file itself.
	maxSitemapRedirects = 3
	// maxRobotsRedirects is how many redirects are followed to reach robots.txt (RFC 9309 asks
	// for at least five).
	maxRobotsRedirects = 5
)

// Options says what to crawl and how far.
type Options struct {
	// Start is an absolute http or https URL. Only pages on its host are crawled.
	Start string
	// MaxPages stops the crawl after fetching this many pages on the host.
	MaxPages int
	// CheckExternal requests links to other hosts to see whether they work.
	CheckExternal bool
	// MaxSitemapURLs is how many URLs listed in the sitemap are checked at most.
	MaxSitemapURLs int
	// Timeout limits each phase of each request (connect, headers, body). Zero means no limit.
	Timeout time.Duration
}

// DefaultOptions returns the options the command line starts from for start.
func DefaultOptions(start string) Options {
	return Options{Start: start, MaxPages: 100, CheckExternal: true, MaxSitemapURLs: 500, Timeout: 10 * time.Second}
}

// Fetch is the outcome of requesting one URL.
type Fetch struct {
	// Status is the HTTP status, or 0 when the request failed before a response arrived.
	Status int
	// Error says why the request failed, when Status is 0.
	Error string
	// Location is the absolute Location of a redirect.
	Location string
}

// IsSuccess reports whether status is 2xx.
func IsSuccess(status int) bool {
	return status >= 200 && status < 300
}

// IsBroken reports whether a link to a URL with this outcome is broken: the request failed, the
// server answered 4xx or 5xx, or it redirected without saying where. Redirects with a target are
// followed, not reported.
func IsBroken(f Fetch) bool {
	if f.Status == 0 || f.Status >= 400 {
		return true
	}
	return f.Status >= 300 && f.Status < 400 && f.Location == ""
}

// fetched is a response with the parts the crawler reads.
type fetched struct {
	Fetch
	isHTML  bool
	body    string
	xRobots []string
}

// hostRules is what one host's robots.txt allows.
type hostRules struct {
	robots Robots
	report RobotsReport
	// unreachable is the failure every URL on the host gets instead of a request, when
	// robots.txt could not be fetched at all. Its Error is empty when the host answered.
	unreachable Fetch
}

// crawl holds the state of one crawl.
type crawl struct {
	ctx     context.Context
	client  *http.Client
	timeout time.Duration
	// hosts holds the robots.txt rules of each host asked about so far, keyed by HostOf.
	hosts     map[string]*hostRules
	results   map[string]Fetch
	referrers orderedLists
	blocked   []string
}

// orderedLists maps keys to lists and remembers the order keys were first added.
type orderedLists struct {
	keys  []string
	lists map[string][]string
}

func (o *orderedLists) add(key, value string) {
	if o.lists == nil {
		o.lists = map[string][]string{}
	}
	if _, ok := o.lists[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.lists[key] = append(o.lists[key], value)
}

func (o *orderedLists) get(key string) []string {
	if l := o.lists[key]; l != nil {
		return l
	}
	return []string{}
}

// Crawl crawls the site at opts.Start and checks its links and sitemap. It never fails: requests
// that fail are reported in the Report. Canceling ctx makes the remaining requests fail quickly.
func Crawl(ctx context.Context, opts Options) Report {
	c := &crawl{
		ctx:     ctx,
		client:  newClient(opts.Timeout),
		timeout: opts.Timeout,
		hosts:   map[string]*hostRules{},
		results: map[string]Fetch{},
	}
	defer c.client.CloseIdleConnections()

	start := StripFragment(strings.TrimSpace(opts.Start))
	site := HostOf(start)
	queue := []string{}
	queued := map[string]bool{start: true}
	if c.mayFetch(start) {
		queue = append(queue, start)
	} else {
		c.blocked = append(c.blocked, start)
	}
	next := 0
	external := []string{}
	externalSeen := map[string]bool{}
	pages := []PageReport{}

	for next < len(queue) && len(pages) < opts.MaxPages {
		url := queue[next]
		next++
		got := c.fetch(url, false)
		page := PageReport{
			URL:        url,
			Status:     got.Status,
			Error:      got.Error,
			RedirectTo: got.Location,
			IsHTML:     got.isHTML && IsSuccess(got.Status),
		}
		var targets, via []string
		if page.IsHTML {
			meta := ParseHTML(got.body)
			page.MissingTitle = meta.Title == ""
			page.MissingDescription = meta.Description == ""
			page.MissingH1 = !meta.HasH1
			if meta.Noindex {
				via = append(via, "robots meta")
			}
			page.Title = meta.Title
			page.Description = meta.Description
			page.Canonical = meta.Canonical
			for _, href := range meta.Links {
				if t, ok := ResolveLink(url, href); ok {
					targets = appendUnique(targets, t)
				}
			}
			page.Links = len(targets)
		}
		if IsSuccess(got.Status) && HeaderNoindex(got.xRobots, RobotsAgent) {
			via = append(via, "X-Robots-Tag")
		}
		page.Noindex = len(via) > 0
		page.NoindexVia = strings.Join(via, " and ")
		if got.Location != "" {
			targets = appendUnique(targets, got.Location)
		}
		for _, t := range targets {
			c.referrers.add(t, url)
			if HostOf(t) == site {
				if !queued[t] {
					queued[t] = true
					if c.mayFetch(t) {
						queue = append(queue, t)
					} else {
						c.blocked = append(c.blocked, t)
					}
				}
			} else if !externalSeen[t] {
				externalSeen[t] = true
				external = append(external, t)
			}
		}
		c.results[url] = got.Fetch
		pages = append(pages, page)
	}

	if opts.CheckExternal {
		for _, t := range external {
			if c.mayFetch(t) {
				c.results[t] = c.fetch(t, true).Fetch
			} else {
				c.blocked = append(c.blocked, t)
			}
		}
	}

	broken := []BrokenLink{}
	for _, target := range c.referrers.keys {
		if f, ok := c.results[target]; ok && IsBroken(f) {
			broken = append(broken, BrokenLink{URL: target, Status: f.Status, Error: f.Error, FoundOn: c.referrers.get(target)})
		}
	}

	var byTitle orderedLists
	for _, p := range pages {
		if p.IsHTML && p.Title != "" {
			byTitle.add(p.Title, p.URL)
		}
	}
	duplicates := []DuplicateTitle{}
	for _, title := range byTitle.keys {
		if urls := byTitle.get(title); len(urls) > 1 {
			duplicates = append(duplicates, DuplicateTitle{Title: title, URLs: urls})
		}
	}

	sitemap := c.checkSitemap(start, opts.MaxSitemapURLs)
	robots := RobotsReport{}
	if rules, ok := c.hosts[site]; ok {
		robots = rules.report
	}
	blocked := []BlockedURL{}
	for _, b := range c.blocked {
		blocked = append(blocked, BlockedURL{URL: b, FoundOn: c.referrers.get(b)})
	}
	return Report{
		Start:           start,
		MaxPages:        opts.MaxPages,
		Pages:           pages,
		DuplicateTitles: duplicates,
		BrokenLinks:     broken,
		NotCrawled:      len(queue) - next,
		ExternalLinks:   len(external),
		Sitemap:         sitemap,
		Robots:          robots,
		Blocked:         blocked,
	}
}

// appendUnique appends item to items unless it is already there.
func appendUnique(items []string, item string) []string {
	for _, it := range items {
		if it == item {
			return items
		}
	}
	return append(items, item)
}

// rulesFor returns the robots.txt rules of url's host, fetched the first time the host comes up.
func (c *crawl) rulesFor(url string) *hostRules {
	host := HostOf(url)
	if known, ok := c.hosts[host]; ok {
		return known
	}
	rules := c.loadRobots(url)
	c.hosts[host] = rules
	return rules
}

// mayFetch reports whether robots.txt lets the crawler request url. A host whose robots.txt could
// not be reached counts as allowed here, and fetch reports that failure for the URL without a
// request.
func (c *crawl) mayFetch(url string) bool {
	rules := c.rulesFor(url)
	return rules.unreachable.Error != "" || rules.robots.Allows(url)
}

// fetch requests url with GET, or with the HEAD-then-GET link check when linkCheck. A host whose
// robots.txt could not be reached gets no request: the answer is that failure.
func (c *crawl) fetch(url string, linkCheck bool) fetched {
	rules := c.rulesFor(url)
	if rules.unreachable.Error != "" {
		return fetched{Fetch: rules.unreachable}
	}
	if linkCheck {
		return fetched{Fetch: c.check(url)}
	}
	return c.request(url, false)
}

// loadRobots fetches and reads the robots.txt of url's host (RFC 9309 section 2.3). 2xx gives its
// rules; 4xx, or redirects that never end, allow everything; 5xx disallows everything; no response
// at all makes the host unreachable.
func (c *crawl) loadRobots(url string) *hostRules {
	robotsAt, ok := RobotsURL(url)
	if !ok {
		return &hostRules{}
	}
	report := RobotsReport{URL: robotsAt}
	got := c.request(robotsAt, false)
	for hops := 0; hops < maxRobotsRedirects && got.Location != ""; hops++ {
		got = c.request(got.Location, false)
	}
	status := got.Status
	report.Status = status
	switch {
	case IsSuccess(status):
		robots := ParseRobots(got.body, RobotsAgent)
		report.Found = true
		report.Rules = len(robots.Rules)
		return &hostRules{robots: robots, report: report}
	case status == 0:
		report.Error = got.Error
		return &hostRules{report: report, unreachable: Fetch{Error: "robots.txt could not be fetched: " + got.Error}}
	case status >= 500:
		report.Error = fmt.Sprintf("robots.txt answered %d, so every path is treated as disallowed", status)
		return &hostRules{robots: DisallowAll(), report: report}
	}
	return &hostRules{report: report}
}

// check checks a link the crawler will not parse: HEAD, then GET when the server refuses HEAD or
// the HEAD request fails.
func (c *crawl) check(url string) Fetch {
	head := c.request(url, true)
	if s := head.Status; s == http.StatusMethodNotAllowed || s == http.StatusNotImplemented || s == 0 {
		return c.request(url, false).Fetch
	}
	return head.Fetch
}

// request requests url once, without following redirects. It never fails: a failed request is a
// Fetch with status 0 and its error.
func (c *crawl) request(url string, head bool) fetched {
	method := http.MethodGet
	if head {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(c.ctx, method, url, nil)
	if err != nil {
		return fetched{Fetch: Fetch{Error: "invalid request: " + err.Error()}}
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.client.Do(req)
	if err != nil {
		return fetched{Fetch: Fetch{Error: err.Error()}}
	}
	defer resp.Body.Close()
	var body string
	if !head {
		if resp.ContentLength > MaxBodyBytes {
			return fetched{Fetch: Fetch{Error: tooLarge(method, url)}}
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes+1))
		if err != nil {
			return fetched{Fetch: Fetch{Error: fmt.Sprintf("%s %s: reading the body: %v", method, url, err)}}
		}
		if len(b) > MaxBodyBytes {
			return fetched{Fetch: Fetch{Error: tooLarge(method, url)}}
		}
		body = strings.ToValidUTF8(string(b), "�")
	}
	f := Fetch{Status: resp.StatusCode}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if loc := resp.Header.Get("Location"); loc != "" {
			f.Location, _ = ResolveLink(url, strings.TrimSpace(loc))
		}
	}
	contentType := asciiLower(resp.Header.Get("Content-Type"))
	return fetched{
		Fetch:   f,
		isHTML:  strings.Contains(contentType, "text/html") || strings.Contains(contentType, "application/xhtml"),
		body:    body,
		xRobots: resp.Header.Values("X-Robots-Tag"),
	}
}

func tooLarge(method, url string) string {
	return fmt.Sprintf("%s %s: body too large: over %d bytes", method, url, MaxBodyBytes)
}

// newClient returns an HTTP client with the crawler's limits. It does not follow redirects, so the
// crawl sees and reports them, and it does not use a proxy, so requests go only to the sites
// being crawled.
func newClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Transport:     transport,
		Timeout:       3 * timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// checkSitemap reads /sitemap.xml (following a sitemap index one level down) and checks the URLs
// it lists, reusing what the crawl already learned about them. URLs robots.txt disallows are added
// to the blocked list, with the sitemap as a referrer, instead of being requested.
func (c *crawl) checkSitemap(start string, maxURLs int) SitemapReport {
	url, ok := SitemapURL(start)
	if !ok {
		return SitemapReport{Failing: []SitemapFailure{}}
	}
	report := SitemapReport{URL: url, Failing: []SitemapFailure{}}
	if !c.mayFetch(url) {
		c.block(url)
		report.Error = "robots.txt disallows the sitemap"
		return report
	}
	got := c.fetch(url, false)
	for hops := 0; hops < maxSitemapRedirects && got.Location != ""; hops++ {
		target := got.Location
		if !c.mayFetch(target) {
			c.block(target)
			report.Error = fmt.Sprintf("the sitemap redirects to %s, which robots.txt disallows", target)
			return report
		}
		got = c.fetch(target, false)
	}
	report.Status = got.Status
	if got.Status == http.StatusNotFound || got.Status == http.StatusGone {
		return report
	}
	if !IsSuccess(got.Status) {
		if got.Error != "" {
			report.Error = got.Error
		} else {
			report.Error = fmt.Sprintf("sitemap answered %d", got.Status)
		}
		return report
	}
	top, err := ParseSitemap(got.body)
	if err != nil {
		report.Error = "sitemap is not valid XML: " + err.Error()
		return report
	}
	report.Found = true
	var locs []string
	if top.IsIndex {
		for i, child := range top.Locs {
			if i >= maxChildSitemaps {
				break
			}
			if !c.mayFetch(child) {
				c.referrers.add(child, url)
				c.block(child)
				continue
			}
			sub := c.fetch(child, false)
			var parsed *Sitemap
			if IsSuccess(sub.Status) {
				if m, err := ParseSitemap(sub.body); err == nil {
					parsed = &m
				}
			}
			if parsed == nil {
				report.Failing = append(report.Failing, SitemapFailure{URL: child, Status: sub.Status, Error: "child sitemap could not be read"})
				continue
			}
			locs = append(locs, parsed.Locs...)
		}
	} else {
		locs = top.Locs
	}
	report.URLsListed = len(locs)
	for _, loc := range locs {
		if report.URLsChecked >= maxURLs {
			break
		}
		f, known := c.results[loc]
		if !known && !c.mayFetch(loc) {
			c.referrers.add(loc, url)
			c.block(loc)
			continue
		}
		report.URLsChecked++
		if !known {
			f = c.fetch(loc, true).Fetch
		}
		if !IsSuccess(f.Status) {
			report.Failing = append(report.Failing, SitemapFailure{URL: loc, Status: f.Status, Error: f.Error})
		}
		c.results[loc] = f
	}
	return report
}

// block adds url to the blocked list unless it is already there.
func (c *crawl) block(url string) {
	c.blocked = appendUnique(c.blocked, url)
}
