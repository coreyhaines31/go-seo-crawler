package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreyhaines31/go-seo-crawler/crawler"
)

func TestArgumentsBecomeCrawlOptions(t *testing.T) {
	a, err := parseArgs([]string{"--max-pages", "7", "--no-external", "--json", "example.com/blog#x"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.json {
		t.Error("--json was not read")
	}
	opts, err := optionsFrom(a)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Start != "https://example.com/blog" || opts.MaxPages != 7 || opts.CheckExternal {
		t.Errorf("opts = %+v", opts)
	}
	if opts.MaxSitemapURLs != 500 || opts.Timeout != 10*time.Second {
		t.Errorf("opts = %+v", opts)
	}

	// Options may also follow the URL.
	a, err = parseArgs([]string{"http://localhost:8080", "--timeout-ms=250", "--max-sitemap-urls", "3"})
	if err != nil {
		t.Fatal(err)
	}
	opts, err = optionsFrom(a)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Start != "http://localhost:8080/" || opts.Timeout != 250*time.Millisecond || opts.MaxSitemapURLs != 3 || !opts.CheckExternal {
		t.Errorf("opts = %+v", opts)
	}
}

func TestUnusableArgumentsAreRefused(t *testing.T) {
	for _, argv := range [][]string{
		{"ftp://example.com/"},
		{"--max-pages", "0", "https://example.com/"},
	} {
		a, err := parseArgs(argv)
		if err != nil {
			t.Fatalf("%q: %v", argv, err)
		}
		if _, err := optionsFrom(a); err == nil {
			t.Errorf("%q was accepted", argv)
		}
	}
	for _, argv := range [][]string{
		{},
		{"a.example", "b.example"},
		{"--max-pages", "-1", "example.com"},
		{"--bogus", "example.com"},
	} {
		if _, err := parseArgs(argv); err == nil {
			t.Errorf("%q was accepted", argv)
		}
	}
	if a, err := parseArgs([]string{"--", "--json"}); err != nil || a.url != "--json" || a.json {
		t.Errorf("after --, got %+v, %v", a, err)
	}
}

// runCLI runs the command and returns its exit status, stdout and stderr.
func runCLI(argv ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(context.Background(), argv, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestHelpVersionAndBadArgumentsExitCodes(t *testing.T) {
	code, out, _ := runCLI("--help")
	if code != 0 || !strings.Contains(out, "Usage: go-seo-crawler [options] <URL>") || !strings.Contains(out, "--max-pages N") {
		t.Errorf("--help: %d %q", code, out)
	}
	if code, out, _ := runCLI("-h"); code != 0 || !strings.Contains(out, "Usage:") {
		t.Errorf("-h: %d %q", code, out)
	}
	if code, out, _ := runCLI("--version"); code != 0 || out != "go-seo-crawler "+crawler.Version+"\n" {
		t.Errorf("--version: %d %q", code, out)
	}
	code, out, errOut := runCLI("ftp://example.com/")
	if code != 2 || out != "" || errOut != "go-seo-crawler: not an http or https URL: ftp://example.com/\n" {
		t.Errorf("ftp: %d %q %q", code, out, errOut)
	}
	if code, _, errOut := runCLI(); code != 2 || !strings.Contains(errOut, "missing the <URL>") {
		t.Errorf("no args: %d %q", code, errOut)
	}
	if code, _, errOut := runCLI("--max-pages", "x", "example.com"); code != 2 || !strings.Contains(errOut, "--help") {
		t.Errorf("bad number: %d %q", code, errOut)
	}
}

// serveSite serves a small site on a loopback port: home links to a good page, a missing page,
// a redirect, and a link on another host (127.0.0.1) that is missing too.
func serveSite(t *testing.T, broken bool) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	other := "http://" + srv.Listener.Addr().String()
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			links := `<a href="/about">About</a> <a href="/moved">Moved</a>`
			if broken {
				links += `<a href="/nope">Nope</a> <a href="` + other + `/gone">Gone</a>`
			}
			fmt.Fprintf(w, `<title>Demo site</title><meta name="description" content="A demo"><h1>Hi</h1>%s`, links)
		case "/about":
			fmt.Fprint(w, `<title>About</title><meta name="robots" content="noindex">`)
		case "/moved":
			http.Redirect(w, r, "/about", http.StatusMovedPermanently)
		default:
			http.NotFound(w, r)
		}
	})
	srv.Start()
	t.Cleanup(srv.Close)
	return strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/"
}

func TestTheCommandPrintsATextReportAndExitsOneWhenLinksAreBroken(t *testing.T) {
	start := serveSite(t, true)
	code, out, errOut := runCLI("--timeout-ms", "5000", start)
	if code != 1 || errOut != "" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{
		"SEO crawl of " + start + "\nCrawled 4 page(s), limit 100.\n",
		"  200  " + start + "\n       title: Demo site\n       description: A demo\n",
		"  200  " + start + "about\n       title: About\n       description: MISSING\n       h1: MISSING\n       noindex: via robots meta\n",
		"  301  " + start + "moved -> " + start + "about\n",
		"BROKEN LINKS (2)\n  404  " + start + "nope\n       linked from: " + start + "\n",
		"/gone\n       linked from: " + start + "\n",
		"SITEMAP\n  none found at " + start + "sitemap.xml\n",
		"ROBOTS.TXT\n  none found at " + start + "robots.txt, so every path is allowed\n",
		"  broken links:         2\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q\n--- output ---\n%s", want, out)
		}
	}

	// Without external checks, only the missing page on the host is broken.
	code, out, _ = runCLI("--no-external", start)
	if code != 1 || !strings.Contains(out, "BROKEN LINKS (1)\n") || strings.Contains(out, "/gone") {
		t.Errorf("--no-external: exit %d\n%s", code, out)
	}
}

func TestTheCommandPrintsJSONAndExitsZeroWhenNothingIsBroken(t *testing.T) {
	start := serveSite(t, false)
	code, out, errOut := runCLI("--json", start)
	if code != 0 || errOut != "" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	var r crawler.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if r.Start != start || len(r.Pages) != 3 || len(r.BrokenLinks) != 0 || r.Robots.Status != 404 || r.Sitemap.Status != 404 {
		t.Errorf("report = %+v", r)
	}
	// Empty lists are [] rather than null, so other tools can iterate them.
	for _, want := range []string{`"broken_links": []`, `"duplicate_titles": []`, `"blocked": []`, `"failing": []`} {
		if !strings.Contains(out, want) {
			t.Errorf("JSON does not contain %s", want)
		}
	}
}

func TestAStartPageThatCannotBeReachedExitsOne(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()
	code, out, _ := runCLI("--timeout-ms", "2000", addr+"/")
	if code != 1 || !strings.Contains(out, "  ERR  "+addr+"/\n       error: robots.txt could not be fetched: ") {
		t.Errorf("exit %d\n%s", code, out)
	}
}
