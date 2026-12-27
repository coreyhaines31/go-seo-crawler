package crawler

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Sitemap holds the <loc> values of one sitemap file (https://www.sitemaps.org/protocol.html).
type Sitemap struct {
	// IsIndex is true for a <sitemapindex>, whose Locs are other sitemaps rather than pages.
	IsIndex bool
	Locs    []string
}

// ParseSitemap parses src as sitemap XML. It fails when src is not well-formed XML.
func ParseSitemap(src string) (Sitemap, error) {
	var out Sitemap
	d := xml.NewDecoder(strings.NewReader(src))
	// Sitemaps must be UTF-8; read other declared encodings as-is rather than refusing them.
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	inLoc := false
	var loc strings.Builder
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return Sitemap{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "sitemapindex" {
				out.IsIndex = true
			}
			if t.Name.Local == "loc" {
				inLoc = true
				loc.Reset()
			}
		case xml.EndElement:
			if inLoc && t.Name.Local == "loc" {
				if s := strings.TrimSpace(loc.String()); s != "" {
					out.Locs = append(out.Locs, s)
				}
				inLoc = false
			}
		case xml.CharData:
			if inLoc {
				loc.Write(t)
			}
		}
	}
}
