// Command go-seo-crawler crawls one website, respecting robots.txt, and reports titles,
// descriptions, canonicals, h1s, noindex pages, broken links and sitemap problems.
//
// Usage:
//
//	go-seo-crawler [options] <URL>
//
// The exit status is 0 when nothing is broken, 1 when a crawled page, a link or a sitemap URL
// fails, and 2 for bad arguments.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/coreyhaines31/go-seo-crawler/crawler"
)

const name = "go-seo-crawler"

const usage = `Crawl one website, respecting robots.txt, and report titles, descriptions, canonicals, h1s,
noindex pages, broken links and sitemap problems.

Usage: go-seo-crawler [options] <URL>

Arguments:
  <URL>  Where to start, such as https://example.com/. Only pages on this host are crawled.

Options:
  --max-pages N         Stop after fetching this many pages (default 100)
  --json                Print the report as JSON
  --no-external         Do not request links to other hosts
  --max-sitemap-urls N  Check at most this many sitemap URLs (default 500)
  --timeout-ms N        Time limit for each phase of a request, in milliseconds (default 10000)
  -h, --help            Print this help
  --version             Print the version

Exit status: 0 when nothing is broken, 1 when links or sitemap URLs fail, 2 for bad arguments.
`

// args holds the parsed command line.
type args struct {
	url            string
	maxPages       uint64
	json           bool
	noExternal     bool
	maxSitemapURLs uint64
	timeoutMS      uint64
	help           bool
	version        bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run runs the command with argv (without the program name) and returns the exit status.
func run(ctx context.Context, argv []string, stdout, stderr io.Writer) int {
	a, err := parseArgs(argv)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\nRun %s --help for usage.\n", name, err, name)
		return 2
	}
	if a.help {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if a.version {
		fmt.Fprintf(stdout, "%s %s\n", name, crawler.Version)
		return 0
	}
	opts, err := optionsFrom(a)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 2
	}
	report := crawler.Crawl(ctx, opts)
	out := report.Text()
	if a.json {
		out = report.JSON()
	}
	if _, err := io.WriteString(stdout, out); err != nil {
		return 1
	}
	return report.ExitStatus()
}

// parseArgs reads options and the one URL from argv. Options may come before or after the URL,
// and everything after "--" is positional.
func parseArgs(argv []string) (args, error) {
	a := args{}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Uint64Var(&a.maxPages, "max-pages", 100, "")
	fs.BoolVar(&a.json, "json", false, "")
	fs.BoolVar(&a.noExternal, "no-external", false, "")
	fs.Uint64Var(&a.maxSitemapURLs, "max-sitemap-urls", 500, "")
	fs.Uint64Var(&a.timeoutMS, "timeout-ms", 10_000, "")
	fs.BoolVar(&a.help, "help", false, "")
	fs.BoolVar(&a.help, "h", false, "")
	fs.BoolVar(&a.version, "version", false, "")

	var positional []string
	rest := argv
	for {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				a.help = true
				return a, nil
			}
			return a, err
		}
		left := fs.Args()
		if len(left) == 0 {
			break
		}
		// flag stops at "--" or at the first argument that is not an option.
		if consumed := len(rest) - len(left); consumed > 0 && rest[consumed-1] == "--" {
			positional = append(positional, left...)
			break
		}
		positional = append(positional, left[0])
		rest = left[1:]
	}
	if a.help || a.version {
		return a, nil
	}
	switch len(positional) {
	case 0:
		return a, errors.New("missing the <URL> to crawl")
	case 1:
		a.url = positional[0]
	default:
		return a, fmt.Errorf("expected one URL, got %d: %s", len(positional), strings.Join(positional, " "))
	}
	return a, nil
}

// optionsFrom returns the crawl options for a, or why they are unusable. A URL without a scheme
// gets https://.
func optionsFrom(a args) (crawler.Options, error) {
	raw := strings.TrimSpace(a.url)
	u := raw
	if !strings.Contains(raw, "://") {
		u = "https://" + raw
	}
	start, ok := crawler.ResolveLink(u, u)
	if !ok {
		return crawler.Options{}, fmt.Errorf("not an http or https URL: %s", a.url)
	}
	if a.maxPages == 0 {
		return crawler.Options{}, errors.New("--max-pages must be at least 1")
	}
	opts := crawler.DefaultOptions(start)
	opts.MaxPages = clampInt(a.maxPages)
	opts.CheckExternal = !a.noExternal
	opts.MaxSitemapURLs = clampInt(a.maxSitemapURLs)
	// The whole-request limit is three times this, so keep that from overflowing.
	const maxMS = math.MaxInt64 / int64(time.Millisecond) / 3
	opts.Timeout = time.Duration(min(a.timeoutMS, uint64(maxMS))) * time.Millisecond
	return opts, nil
}

func clampInt(n uint64) int {
	return int(min(n, uint64(math.MaxInt)))
}
