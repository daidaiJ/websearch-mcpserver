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

// AddFulltext accepts only public web link syntax. A link is not permission to fetch it.
func AddFulltext(links []FulltextLink, link FulltextLink) []FulltextLink {
	link.URL = strings.TrimSpace(link.URL)
	u, err := url.Parse(link.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.IndexFunc(link.URL, unicode.IsSpace) >= 0 || len(link.URL) > 2048 {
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
