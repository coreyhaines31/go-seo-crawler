# go-seo-crawler

One small Go binary that crawls a website and reports the SEO basics.

This is the Go version of [blood-seo-crawler](https://github.com/coreyhaines31/blood-seo-crawler), with the same checks, options, report formats and exit codes. There is also a Rust version, [`rust-seo-crawler`](https://github.com/coreyhaines31/rust-seo-crawler).

Give it a starting URL. It crawls the pages on that host, following `robots.txt`, and reports:

- each page's status code, title, meta description and canonical URL, and whether the title, description or `<h1>` is missing
- pages marked `noindex`, by a robots meta tag or an `X-Robots-Tag` header
- titles that more than one page uses
- broken links (4xx, 5xx, or requests that failed) and the pages that link to them, including links to other hosts
- whether `/sitemap.xml` exists, and which URLs listed in it do not answer 2xx
- URLs it did not request because `robots.txt` disallows them, and where it found them

It prints a readable report, or JSON with `--json`. It has no accounts, no hosted service, no analytics and no tracking. It only sends requests to the site you point it at and the links that site makes.

## Build

You need Go 1.24 or newer. The crawler uses only the Go standard library, so there is nothing else to install.

```sh
git clone https://github.com/coreyhaines31/go-seo-crawler
cd go-seo-crawler
go build
```

`go build` writes the `go-seo-crawler` binary in the project directory. To install it into `$(go env GOPATH)/bin` instead:

```sh
go install github.com/coreyhaines31/go-seo-crawler@latest
```

## Run

```sh
./go-seo-crawler https://example.com/
./go-seo-crawler --max-pages 500 https://example.com/
./go-seo-crawler --json example.com > report.json
./go-seo-crawler --no-external --timeout-ms 3000 http://localhost:8080/
```

| Option | Default | What it does |
|---|---|---|
| `<URL>` | | Where to start. Without a scheme, `https://` is assumed. Only pages on this host (and port) are crawled. |
| `--max-pages N` | 100 | Stop after fetching this many pages on the host. |
| `--json` | off | Print the report as JSON instead of text. |
| `--no-external` | off | Do not request links to other hosts. |
| `--max-sitemap-urls N` | 500 | Check at most this many URLs from the sitemap. |
| `--timeout-ms N` | 10000 | Time limit for each phase of a request (connect, headers, body). `0` turns the limits off. |
| `-h`, `--help` | | Print the options. |
| `--version` | | Print the version. |

Options can come before or after the URL. The exit status is 0 when nothing is broken, 1 when a crawled page, a link or a sitemap URL fails, and 2 for bad arguments, so the crawler can gate a CI job.

A text report looks like this:

```text
SEO crawl of http://localhost:8765/
Crawled 4 page(s), limit 100.

PAGES
  200  http://localhost:8765/
       title: Demo site
       description: A demo
  200  http://localhost:8765/about.html
       title: About
       description: MISSING
       h1: MISSING
       noindex: via robots meta
  200  http://localhost:8765/team.html
       title: About
       description: The team
  404  http://localhost:8765/nope.html

DUPLICATE TITLES (1)
  "About" on 2 pages
       http://localhost:8765/about.html
       http://localhost:8765/team.html

BROKEN LINKS (2)
  404  http://localhost:8765/nope.html
       linked from: http://localhost:8765/
  ERR  http://127.0.0.1:9/
       error: robots.txt could not be fetched: Get "http://127.0.0.1:9/robots.txt": dial tcp 127.0.0.1:9: connect: connection refused
       linked from: http://localhost:8765/

SITEMAP
  http://localhost:8765/sitemap.xml: 3 URL(s) listed, 3 checked, 1 failing
  404  http://localhost:8765/gone.html

ROBOTS.TXT
  http://localhost:8765/robots.txt: 1 rule(s) apply to go-seo-crawler
  1 URL(s) not requested because robots.txt disallows them
  ---  http://localhost:8765/private/plans.html
       found on: http://localhost:8765/

SUMMARY
  pages crawled:        4
  missing title:        0
  missing description:  1
  missing h1:           1
  noindex pages:        1
  duplicate titles:     1
  broken links:         2
  failing sitemap URLs: 1
  robots.txt blocked:   1
```

The JSON report has the same content: `pages` (each with `missing_h1`, `noindex` and `noindex_via`), `duplicate_titles`, `broken_links` (each with `found_on`), `not_crawled`, `external_links`, `sitemap`, `robots` and `blocked` (each with `found_on`). Empty lists are `[]`, never `null`. Missing h1s, noindex pages, duplicate titles and blocked URLs are reported but do not change the exit status.

## How it decides

- **Same host** means the same host name and port. `http://` and `https://` on the same host count as one site; `www.example.com` and `example.com` do not.
- **Pages are crawled breadth-first**, one request at a time, starting from the URL you give. `#fragments` are dropped, and `mailto:`, `tel:` and `javascript:` links are skipped.
- **Redirects are followed, not reported as broken.** A page that answers 301 is listed with its target, and the target is crawled or checked like any other link. A redirect with no `Location` is broken.
- **Links to other hosts** are checked with `HEAD`, falling back to `GET` when the server refuses `HEAD`.
- **Sitemap URLs must answer 2xx.** A sitemap URL that redirects is listed as failing, because sitemaps should list final URLs. A sitemap index is followed one level down (up to 20 child sitemaps).
- **Pages over 5 MiB** and requests that time out are reported as failed.
- **Plain HTTP and private addresses are allowed**, so you can crawl `localhost` and staging servers.
- **`robots.txt` is read for every host before anything else on it is requested**, following [RFC 9309](https://www.rfc-editor.org/rfc/rfc9309). The crawler's name there is `go-seo-crawler`: a group naming it wins over `User-agent: *`, the longest matching `Allow` or `Disallow` decides (`Allow` wins a tie), and `*` and `$` work. Disallowed pages, links to other hosts and sitemap URLs are never requested. A `robots.txt` that answers 4xx allows everything; one that answers 5xx disallows everything. When `robots.txt` gets no response at all, links to that host are reported as broken without being requested.
- **A missing h1** means a successful HTML page with no `<h1>` element.
- **Noindex** means a successful page whose `<meta name="robots">` (or `<meta name="go-seo-crawler">`) or `X-Robots-Tag` header says `noindex` or `none`. An `X-Robots-Tag` such as `googlebot: noindex`, naming another crawler, does not count.
- **Duplicate titles** are exact matches, after whitespace is collapsed, between successful HTML pages.

Requests send the user agent `go-seo-crawler/0.1 (+https://github.com/coreyhaines31/go-seo-crawler)`, so site owners can recognize the crawler in their logs.

## Limits of v1

- It does not run JavaScript, so links that only appear after scripts run are not found.
- Links are read from `<a href>` only. Images, scripts, stylesheets, `<link rel="alternate">` and `hreflang` are not checked.
- It sends one request at a time and does not read `Crawl-delay`, so a large crawl is slow but gentle.
- It does not use `HTTP_PROXY` or `HTTPS_PROXY`; requests go straight to the sites being crawled.
- Only `/sitemap.xml` is read. `Sitemap:` lines in `robots.txt` and gzipped sitemaps are not.
- The report is text or JSON. There is no HTML or PDF report.
- Error messages for failed requests are Go's own, so they read differently from the Blood version's.

## Test

```sh
go test -race ./...
go vet ./...
go build ./...
```

The crawl tests start a real HTTP server on a loopback port (`127.0.0.1:0`), serve a small fixture site (good pages, a missing page, a 500, a redirect, noindex pages, a duplicate title, a sitemap and a `robots.txt`), and crawl it. They never touch the public internet. Other tests cover HTML extraction, `robots.txt` rules, URL resolution, sitemap parsing, the report formats, and the command's options and exit codes.

## Layout

| File | What it holds |
|---|---|
| `main.go` | Command-line arguments and the program entry |
| `crawler/crawl.go` | The crawl, link checks and sitemap checks |
| `crawler/extract.go` | Reading title, description, canonical, h1, robots meta and links from HTML |
| `crawler/robots.go` | Reading `robots.txt` rules and `noindex` directives |
| `crawler/sitemap.go` | Reading `<loc>` values from sitemap XML |
| `crawler/urls.go` | Resolving links and comparing hosts |
| `crawler/report.go` | The report types, the text and JSON reports and the exit status |

Each file has its tests next to it in `*_test.go`. The `crawler` package can also be imported: `crawler.Crawl(ctx, crawler.DefaultOptions("https://example.com/"))` returns the report.

## License

MIT. See [LICENSE](LICENSE).

## Related

This crawler reports SEO problems. For help acting on them, [Marketing Skills](https://marketing-skills.com) by Corey Haines includes SEO skills for agents. [Magister](https://magistermarketing.com/) is a marketing agent platform that gives AI agents marketing context and tools.

## Other Go primitives

Other small open-source tools in the same set of Go primitives:

- [go-analytics](https://github.com/coreyhaines31/go-analytics): a small self-hosted collector for pageviews and custom events
- [go-forms](https://github.com/coreyhaines31/go-forms): a single-binary endpoint that stores HTML form submissions
- [go-links](https://github.com/coreyhaines31/go-links): a short-link and UTM redirector with click reports
- [go-email-verifier](https://github.com/coreyhaines31/go-email-verifier): checks whether an email address can receive mail
- [go-sitemap](https://github.com/coreyhaines31/go-sitemap): checks sitemaps and robots.txt, and generates sitemaps
- [go-structured-data](https://github.com/coreyhaines31/go-structured-data): checks a page's JSON-LD structured data
- [go-og-image](https://github.com/coreyhaines31/go-og-image): writes 1200x630 Open Graph PNG images
- [go-link-preview](https://github.com/coreyhaines31/go-link-preview): reads a page's title, description, and Open Graph and Twitter tags
- [go-uptime](https://github.com/coreyhaines31/go-uptime): checks a site's status, response time, and TLS certificate expiry
- [go-webhooks](https://github.com/coreyhaines31/go-webhooks): stores incoming webhooks and forwards them with retries
- [go-invoice](https://github.com/coreyhaines31/go-invoice): renders an invoice PDF from JSON
- [go-email-auth](https://github.com/coreyhaines31/go-email-auth): checks a domain's SPF, DMARC, and DKIM records
- [go-llms-txt](https://github.com/coreyhaines31/go-llms-txt): checks that a site's llms.txt exists and has the usual shape
