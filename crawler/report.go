package crawler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// PageReport describes one crawled page on the start host.
type PageReport struct {
	URL        string `json:"url"`
	Status     int    `json:"status"`
	Error      string `json:"error"`
	RedirectTo string `json:"redirect_to"`
	// IsHTML is true for a successful HTML page, the only kind whose fields are read.
	IsHTML             bool   `json:"is_html"`
	Title              string `json:"title"`
	Description        string `json:"description"`
	Canonical          string `json:"canonical"`
	MissingTitle       bool   `json:"missing_title"`
	MissingDescription bool   `json:"missing_description"`
	// MissingH1 is true for a successful HTML page with no <h1>.
	MissingH1 bool `json:"missing_h1"`
	// Noindex is true for a successful page that asks search engines not to index it.
	Noindex bool `json:"noindex"`
	// NoindexVia says where Noindex came from: "robots meta", "X-Robots-Tag", or both joined by
	// "and".
	NoindexVia string `json:"noindex_via"`
	// Links is how many distinct crawlable links the page has.
	Links int `json:"links"`
}

// BrokenLink is a link target that answered 4xx or 5xx, failed, or redirected nowhere.
type BrokenLink struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
	Error  string `json:"error"`
	// FoundOn lists the crawled pages that link to URL (or redirect to it), in the order found.
	FoundOn []string `json:"found_on"`
}

// SitemapFailure is a URL listed in the sitemap that did not answer 2xx.
type SitemapFailure struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
	Error  string `json:"error"`
}

// SitemapReport says what happened when the crawler read /sitemap.xml.
type SitemapReport struct {
	URL string `json:"url"`
	// Found is true when a sitemap was fetched and parsed.
	Found  bool `json:"found"`
	Status int  `json:"status"`
	// Error says why the sitemap could not be read, if it exists but could not be.
	Error       string           `json:"error"`
	URLsListed  int              `json:"urls_listed"`
	URLsChecked int              `json:"urls_checked"`
	Failing     []SitemapFailure `json:"failing"`
}

// DuplicateTitle is a title that more than one crawled page uses.
type DuplicateTitle struct {
	Title string `json:"title"`
	// URLs lists the pages with this title, in the order they were crawled.
	URLs []string `json:"urls"`
}

// RobotsReport says what happened when the crawler read the start host's /robots.txt.
type RobotsReport struct {
	URL string `json:"url"`
	// Found is true when a robots.txt was fetched and read.
	Found  bool `json:"found"`
	Status int  `json:"status"`
	// Error says why robots.txt could not be read, when that changed what the crawler may fetch.
	Error string `json:"error"`
	// Rules is how many Allow and Disallow lines apply to the crawler.
	Rules int `json:"rules"`
}

// BlockedURL is a URL the crawler did not request because robots.txt disallows it.
type BlockedURL struct {
	URL string `json:"url"`
	// FoundOn lists the crawled pages that link to URL, and the sitemap when it lists URL.
	FoundOn []string `json:"found_on"`
}

// Report is everything one crawl found.
type Report struct {
	Start    string       `json:"start"`
	MaxPages int          `json:"max_pages"`
	Pages    []PageReport `json:"pages"`
	// DuplicateTitles lists titles shared by two or more successful HTML pages, in the order
	// first crawled.
	DuplicateTitles []DuplicateTitle `json:"duplicate_titles"`
	BrokenLinks     []BrokenLink     `json:"broken_links"`
	// NotCrawled counts pages on the host that were linked but not fetched because the page limit
	// was reached.
	NotCrawled int `json:"not_crawled"`
	// ExternalLinks counts links to other hosts that were found (and checked, unless that was
	// turned off).
	ExternalLinks int           `json:"external_links"`
	Sitemap       SitemapReport `json:"sitemap"`
	Robots        RobotsReport  `json:"robots"`
	// Blocked lists URLs on any host that robots.txt kept the crawler from requesting, in the
	// order found.
	Blocked []BlockedURL `json:"blocked"`
}

// JSON returns the report as indented JSON, ending with a newline.
func (r Report) JSON() string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	// Every field is a plain value, so encoding cannot fail.
	_ = enc.Encode(r)
	return buf.String()
}

// Text returns the report as plain text: pages, duplicate titles, broken links, sitemap,
// robots.txt, then a summary.
func (r Report) Text() string {
	var s strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&s, format, args...) }

	p("SEO crawl of %s\n", r.Start)
	p("Crawled %d page(s), limit %d.", len(r.Pages), r.MaxPages)
	if r.NotCrawled > 0 {
		p(" %d more linked page(s) were not crawled; raise --max-pages to include them.", r.NotCrawled)
	}
	p("\n\nPAGES\n")
	for _, pg := range r.Pages {
		p("  %s  %s", statusLabel(pg.Status), pg.URL)
		if pg.RedirectTo != "" {
			p(" -> %s", pg.RedirectTo)
		}
		p("\n")
		if pg.Error != "" {
			p("       error: %s\n", pg.Error)
		}
		if pg.IsHTML {
			p("       title: %s\n", orMissing(pg.Title))
			p("       description: %s\n", orMissing(pg.Description))
			if pg.Canonical != "" {
				p("       canonical: %s\n", pg.Canonical)
			}
			if pg.MissingH1 {
				p("       h1: MISSING\n")
			}
		}
		if pg.Noindex {
			p("       noindex: via %s\n", pg.NoindexVia)
		}
	}

	p("\nDUPLICATE TITLES (%d)\n", len(r.DuplicateTitles))
	if len(r.DuplicateTitles) == 0 {
		p("  none\n")
	}
	for _, d := range r.DuplicateTitles {
		p("  \"%s\" on %d pages\n", d.Title, len(d.URLs))
		for _, u := range d.URLs {
			p("       %s\n", u)
		}
	}

	p("\nBROKEN LINKS (%d)\n", len(r.BrokenLinks))
	if len(r.BrokenLinks) == 0 {
		p("  none\n")
	}
	for _, b := range r.BrokenLinks {
		p("  %s  %s\n", statusLabel(b.Status), b.URL)
		if b.Error != "" {
			p("       error: %s\n", b.Error)
		}
		writeList(&s, "linked from:", b.FoundOn)
	}

	p("\nSITEMAP\n")
	m := r.Sitemap
	switch {
	case m.Found:
		p("  %s: %d URL(s) listed, %d checked, %d failing\n", m.URL, m.URLsListed, m.URLsChecked, len(m.Failing))
		for _, f := range m.Failing {
			p("  %s  %s\n", statusLabel(f.Status), f.URL)
			if f.Error != "" {
				p("       error: %s\n", f.Error)
			}
		}
	case m.Error != "":
		p("  %s: could not be read: %s\n", m.URL, m.Error)
	default:
		p("  none found at %s\n", m.URL)
	}

	p("\nROBOTS.TXT\n")
	rb := r.Robots
	switch {
	case rb.Found:
		p("  %s: %d rule(s) apply to %s\n", rb.URL, rb.Rules, RobotsAgent)
	case rb.Error != "":
		p("  %s: %s\n", rb.URL, rb.Error)
	default:
		p("  none found at %s, so every path is allowed\n", rb.URL)
	}
	p("  %d URL(s) not requested because robots.txt disallows them\n", len(r.Blocked))
	for _, b := range r.Blocked {
		p("  ---  %s\n", b.URL)
		writeList(&s, "found on:", b.FoundOn)
	}

	var noTitle, noDescription, noH1, noindex int
	for _, pg := range r.Pages {
		if pg.MissingTitle {
			noTitle++
		}
		if pg.MissingDescription {
			noDescription++
		}
		if pg.MissingH1 {
			noH1++
		}
		if pg.Noindex {
			noindex++
		}
	}
	p("\nSUMMARY\n")
	p("  pages crawled:        %d\n", len(r.Pages))
	p("  missing title:        %d\n", noTitle)
	p("  missing description:  %d\n", noDescription)
	p("  missing h1:           %d\n", noH1)
	p("  noindex pages:        %d\n", noindex)
	p("  duplicate titles:     %d\n", len(r.DuplicateTitles))
	p("  broken links:         %d\n", len(r.BrokenLinks))
	p("  failing sitemap URLs: %d\n", len(m.Failing))
	p("  robots.txt blocked:   %d\n", len(r.Blocked))
	return s.String()
}

// ExitStatus returns 0 when nothing is broken, and 1 when there are broken links or failing
// sitemap URLs, or a crawled page failed (which covers a start page that nothing links to).
func (r Report) ExitStatus() int {
	for _, pg := range r.Pages {
		if IsBroken(Fetch{Status: pg.Status, Error: pg.Error, Location: pg.RedirectTo}) {
			return 1
		}
	}
	if len(r.BrokenLinks) == 0 && len(r.Sitemap.Failing) == 0 {
		return 0
	}
	return 1
}

// writeList writes items one per line under a label, aligning the later lines with the first.
func writeList(s *strings.Builder, label string, items []string) {
	for k, item := range items {
		l := label
		if k > 0 {
			l = strings.Repeat(" ", len(label))
		}
		fmt.Fprintf(s, "       %s %s\n", l, item)
	}
}

// statusLabel is a three-character status column: the code, or ERR when no response arrived.
func statusLabel(status int) string {
	if status == 0 {
		return "ERR"
	}
	return fmt.Sprint(status)
}

func orMissing(value string) string {
	if value == "" {
		return "MISSING"
	}
	return value
}
