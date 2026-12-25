package webfetch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	fetchcontent "websearch/pkg/fetch"

	engine "github.com/daidaiJ/go-webfetch"
	"github.com/daidaiJ/go-webfetch/parse"
)

func cleanFetchNoiseFixture() string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Cleanfetch Defuddle Noise Fixture</title></head><body><article>`)
	b.WriteString(`<h1>Cleanfetch Defuddle Noise Fixture</h1><h2>Table of Contents</h2><ul>`)
	for i := 1; i <= 45; i++ {
		fmt.Fprintf(&b, `<li><a href="#section-%d">Section %d</a></li>`, i, i)
	}
	b.WriteString(`</ul><hr>`)
	for i := 1; i <= 3; i++ {
		fmt.Fprintf(&b, `<h2 id="section-%d">Section %d</h2>`, i, i)
		b.WriteString(`<p>This paragraph supplies enough article prose to make the body substantial and clearly longer than five hundred characters. It explains the topic in detail so readability keeps the article container while the surrounding navigation noise is removed.</p>`)
	}
	b.WriteString(`<div class="newsletter-signup"><p>Subscribe to our newsletter for weekly updates.</p></div>`)
	b.WriteString(`<h2>Related posts</h2><ul>`)
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, `<li><a href="https://other.example/post-%d">Other post %d</a></li>`, i, i)
	}
	b.WriteString(`</ul><h2>Author</h2><div><p>Jane Doe is a writer covering software engineering topics.</p></div>`)
	b.WriteString(`</article></body></html>`)
	return b.String()
}

func TestCleanFetchRemovesDefuddleNoise(t *testing.T) {
	parsed, err := parse.ProcessHTML(context.Background(), cleanFetchNoiseFixture(), "https://example.com/post")
	if err != nil {
		t.Fatalf("ProcessHTML: %v", err)
	}
	if parsed.Markdown == "" {
		t.Fatal("empty markdown")
	}

	for _, noise := range []string{
		"Table of Contents",
		"Related posts",
		"Other post 1",
		"Subscribe to our newsletter",
		"Jane Doe is a writer",
	} {
		if strings.Contains(parsed.Markdown, noise) {
			t.Errorf("markdown still contains noise %q:\n%s", noise, parsed.Markdown)
		}
	}
	for _, keep := range []string{
		"Cleanfetch Defuddle Noise Fixture",
		"Section 1",
		"Section 3",
		"This paragraph supplies enough article prose",
	} {
		if !strings.Contains(parsed.Markdown, keep) {
			t.Errorf("markdown lost article content %q:\n%s", keep, parsed.Markdown)
		}
	}

	if !fetchcontent.HasPageBody(parsed.Markdown, parsed.Title) {
		t.Fatal("cleaned markdown rejected by HasPageBody")
	}
	if quality := fetchcontent.AssessContent(parsed.Markdown); quality.LowQuality() {
		t.Fatalf("cleaned markdown judged low quality: %+v", quality)
	}

	lines := strings.Count(parsed.Markdown, "\n") + 1
	f := &Fetcher{engine: &stubEngine{result: &engine.FetchResult{
		Title:      parsed.Title,
		Mode:       "inline",
		Markdown:   parsed.Markdown,
		TotalLines: lines,
		TotalChars: len(parsed.Markdown),
	}}}
	result, err := f.Fetch(context.Background(), "https://example.com/post")
	if err != nil {
		t.Fatalf("Fetch rejected cleaned content: %v", err)
	}
	if result.Mode != "inline" {
		t.Fatalf("Mode = %q, want inline", result.Mode)
	}
	// Fixture 中的目录与 related 列表合计 105 行；保留时输出会超过
	// cleanfetch 默认的 100 行 inline 阈值并落盘。
	const noiseLines = 45 + 60
	if result.TotalLines >= noiseLines {
		t.Fatalf("TotalLines = %d, want less than the %d noise lines", result.TotalLines, noiseLines)
	}
	if result.TotalLines >= 100 {
		t.Fatalf("TotalLines = %d, want inline result under 100 lines", result.TotalLines)
	}
}
