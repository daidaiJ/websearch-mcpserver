package antirobot

import (
	"net/url"
	"strings"
	"unicode"
)

type FulltextLink struct {
	URL    string `json:"url"`
	Source string `json:"source"`
	Kind   string `json:"kind"`
}

// validFulltextURL accepts only public web link syntax. Typical links are
// validated without allocating; unusual forms fall back to net/url.
func validFulltextURL(raw string) bool {
	if raw == "" || len(raw) > 2048 {
		return false
	}
	sep := strings.Index(raw, "://")
	if sep <= 0 {
		return false
	}
	if !strings.EqualFold(raw[:sep], "http") && !strings.EqualFold(raw[:sep], "https") {
		return false
	}
	rest := raw[sep+3:]
	authorityEnd := len(rest)
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if c <= ' ' || c == 0x7f {
			return false
		}
		if c >= 0x80 || c == '%' {
			return validFulltextURLSlow(raw)
		}
		if authorityEnd == len(rest) && (c == '/' || c == '?' || c == '#') {
			authorityEnd = i
		}
	}
	authority := rest[:authorityEnd]
	if authority == "" {
		return false
	}
	for i := 0; i < len(authority); i++ {
		c := authority[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '_') {
			return validFulltextURLSlow(raw)
		}
	}
	return true
}

func validFulltextURLSlow(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && strings.IndexFunc(raw, unicode.IsSpace) < 0 && len(raw) <= 2048
}

// AddFulltext accepts only public web link syntax. A link is not permission to fetch it.
func AddFulltext(links []FulltextLink, link FulltextLink) []FulltextLink {
	link.URL = strings.TrimSpace(link.URL)
	if !validFulltextURL(link.URL) {
		return links
	}
	for i, v := range links {
		if v.URL == link.URL {
			if v.Kind == "landing" && link.Kind == "pdf" {
				links[i] = link
			}
			return links
		}
	}
	return append(links, link)
}
