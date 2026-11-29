// Package llamaparse implements the LlamaParse (LlamaCloud) PDF parsing
// provider. It uses the v2 Parse API: upload a local file or submit a
// source_url, poll the job, and read per-page Markdown.
package llamaparse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"websearch/pkg/fetch/pdfocr"
	"websearch/pkg/i18n"
	"websearch/pkg/log"
	"websearch/pkg/redact"

	"resty.dev/v3"
)

const (
	DefaultBaseURL = "https://api.cloud.llamaindex.ai"
	parsePath      = "/api/v2/parse"

	defaultPollInterval   = 2 * time.Second
	defaultMaxWait        = 10 * time.Minute
	defaultRequestTimeout = 180 * time.Second
)

var (
	ErrAuth           = fmt.Errorf("%w: authentication failed", pdfocr.ErrAuth)
	ErrQuotaExhausted = errors.New("llamaparse: credits exhausted")
	ErrRateLimited    = fmt.Errorf("%w: rate limited", pdfocr.ErrRateLimited)
	ErrFileTooLarge   = errors.New("llamaparse: file too large")
	ErrBadRequest     = errors.New("llamaparse: bad request")
	ErrService        = fmt.Errorf("%w: service error", pdfocr.ErrTransient)
	ErrUploadFailed   = errors.New("llamaparse: upload failed")
	ErrUploadTimeout  = errors.New("llamaparse: upload timed out")
	ErrPollFailed     = fmt.Errorf("%w: poll request failed", pdfocr.ErrTransient)
	ErrJobTimeout     = fmt.Errorf("%w: job wait timed out", pdfocr.ErrTransient)
)

// Config controls the LlamaParse HTTP client.
type Config struct {
	Token          string
	Tier           string
	Version        string
	BaseURL        string
	ProxyURL       string
	RequestTimeout time.Duration
	PollInterval   time.Duration
	MaxWait        time.Duration
	DisableCache   bool
}

// Client is a LlamaParse v2 REST client.
type Client struct {
	token          string
	tier           string
	version        string
	baseURL        string
	requestTimeout time.Duration
	pollInterval   time.Duration
	maxWait        time.Duration
	disableCache   bool
	http           *resty.Client
	disabled       atomic.Bool
}

// ParseResult is a completed LlamaParse job.
type ParseResult struct {
	Markdown string
	Pages    int
	Credits  int
}

func New(cfg Config) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	poll := cfg.PollInterval
	if poll <= 0 {
		poll = defaultPollInterval
	}
	maxWait := cfg.MaxWait
	if maxWait <= 0 {
		maxWait = defaultMaxWait
	}
	requestTimeout := cfg.RequestTimeout
	if requestTimeout <= 0 {
		requestTimeout = defaultRequestTimeout
	}
	rc := resty.New()
	if cfg.ProxyURL != "" {
		rc.SetProxy(cfg.ProxyURL)
	}
	rc.SetTimeout(requestTimeout)
	rc.SetHeader("Authorization", "Bearer "+cfg.Token)
	rc.SetHeader("Accept", "application/json")
	return &Client{
		token:          cfg.Token,
		tier:           cfg.Tier,
		version:        cfg.Version,
		baseURL:        base,
		requestTimeout: requestTimeout,
		pollInterval:   poll,
		maxWait:        maxWait,
		disableCache:   cfg.DisableCache,
		http:           rc,
	}
}

// Token reports whether a token is configured.
func (c *Client) Token() string {
	if c == nil {
		return ""
	}
	return c.token
}

// Disabled reports whether the client was disabled after a credential error.
func (c *Client) Disabled() bool {
	return c == nil || c.disabled.Load()
}

// Disable stops future calls after an authentication/configuration failure.
func (c *Client) Disable() {
	if c != nil {
		c.disabled.Store(true)
	}
}

type pageRanges struct {
	TargetPages string `json:"target_pages,omitempty"`
	MaxPages    int    `json:"max_pages,omitempty"`
}

func buildPageRanges(pages []int, maxPages int) *pageRanges {
	if len(pages) > 0 {
		return &pageRanges{TargetPages: compactPages(pages)}
	}
	if maxPages > 0 {
		return &pageRanges{MaxPages: maxPages}
	}
	return nil
}

// compactPages turns sorted 1-based pages into "1,3,5-10".
func compactPages(pages []int) string {
	var parts []string
	for i := 0; i < len(pages); {
		start, end := pages[i], pages[i]
		for i+1 < len(pages) && pages[i+1] == end+1 {
			i++
			end = pages[i]
		}
		if start == end {
			parts = append(parts, fmt.Sprint(start))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", start, end))
		}
		i++
	}
	return strings.Join(parts, ",")
}

func (c *Client) configuration(pages []int, maxPages int) map[string]any {
	cfg := map[string]any{
		"tier":    c.tier,
		"version": c.version,
	}
	if pr := buildPageRanges(pages, maxPages); pr != nil {
		cfg["page_ranges"] = pr
	}
	if c.disableCache {
		cfg["disable_cache"] = true
	}
	return cfg
}

type createResponse struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	ErrorMessage string `json:"error_message"`
	Job          *struct {
		ID           string `json:"id"`
		Status       string `json:"status"`
		ErrorMessage string `json:"error_message"`
	} `json:"job"`
}

func (r createResponse) jobID() string {
	if r.ID != "" {
		return r.ID
	}
	if r.Job != nil {
		return r.Job.ID
	}
	return ""
}

// ParseFile uploads a local file and waits for the result.
func (c *Client) ParseFile(ctx context.Context, path string, pages []int, maxPages int) (*ParseResult, error) {
	if c == nil || c.token == "" {
		return nil, errors.New(i18n.T("fetch.llamaparse.token_required"))
	}
	if c.Disabled() {
		return nil, ErrAuth
	}
	size := fileSize(path)
	cfgJSON, err := json.Marshal(c.configuration(pages, maxPages))
	if err != nil {
		return nil, err
	}
	log.InfoT("log.fetch.llamaparse.upload_started", "path", path, "size", formatSize(size), "timeout", c.requestTimeout)
	res, err := c.http.R().
		SetContext(ctx).
		SetFile("file", path).
		SetFormData(map[string]string{"configuration": string(cfgJSON)}).
		Post(c.baseURL + parsePath + "/upload")
	if err != nil {
		return nil, c.uploadError(ctx, err, size)
	}
	return c.handleCreate(ctx, res, path, size)
}

// ParseURL submits a public PDF URL and waits for the result.
func (c *Client) ParseURL(ctx context.Context, rawURL string, pages []int, maxPages int) (*ParseResult, error) {
	if c == nil || c.token == "" {
		return nil, errors.New(i18n.T("fetch.llamaparse.token_required"))
	}
	if c.Disabled() {
		return nil, ErrAuth
	}
	body := c.configuration(pages, maxPages)
	body["source_url"] = rawURL
	res, err := c.http.R().
		SetContext(ctx).
		SetBody(body).
		Post(c.baseURL + parsePath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("fetch.llamaparse.create_failed"), err)
	}
	return c.handleCreate(ctx, res, rawURL, 0)
}

func (c *Client) handleCreate(ctx context.Context, res *resty.Response, source string, size int64) (*ParseResult, error) {
	if res.StatusCode() >= 400 {
		return nil, c.classifyHTTP(res, size)
	}
	var created createResponse
	if err := json.Unmarshal(res.Bytes(), &created); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("fetch.llamaparse.bad_response"), err)
	}
	status := created.Status
	msg := strings.TrimSpace(created.ErrorMessage)
	if created.Job != nil {
		if status == "" {
			status = created.Job.Status
		}
		if msg == "" {
			msg = strings.TrimSpace(created.Job.ErrorMessage)
		}
	}
	if strings.EqualFold(status, "FAILED") || strings.EqualFold(status, "CANCELLED") {
		log.WarnT("log.fetch.llamaparse.task_failed", "taskID", created.jobID(), "err", msg)
		return nil, classifyJobFailure(status, msg)
	}
	id := created.jobID()
	if id == "" {
		return nil, errors.New(i18n.T("fetch.llamaparse.no_job_id"))
	}
	log.InfoT("log.fetch.llamaparse.task_created", "taskID", id, "source", source)
	return c.wait(ctx, id)
}

func classifyJobFailure(status, msg string) error {
	if looksLikeQuota(msg) {
		return fmt.Errorf("%w: %s", ErrQuotaExhausted, msg)
	}
	if looksLikeRateLimit(msg) {
		return fmt.Errorf("%w: %s", ErrRateLimited, msg)
	}
	if msg == "" {
		msg = status
	}
	return fmt.Errorf("%s: %s", i18n.T("fetch.llamaparse.task_failed_message"), msg)
}

func (c *Client) uploadError(ctx context.Context, err error, size int64) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
		return fmt.Errorf("%w: %s", ErrUploadTimeout,
			i18n.T("fetch.llamaparse.upload_timeout", "Size", formatSize(size), "Timeout", c.requestTimeout))
	}
	return fmt.Errorf("%w: %s", ErrUploadFailed,
		i18n.T("fetch.llamaparse.upload_failed", "Size", formatSize(size), "Err", err))
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func formatSize(size int64) string {
	if size <= 0 {
		return "unknown"
	}
	return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
}

type pollResponse struct {
	Job struct {
		ID           string `json:"id"`
		Status       string `json:"status"`
		ErrorMessage string `json:"error_message"`
		Usage        struct {
			Credits *float64 `json:"credits"`
		} `json:"usage"`
	} `json:"job"`
	Markdown struct {
		Pages []struct {
			PageNumber int    `json:"page_number"`
			Markdown   string `json:"markdown"`
		} `json:"pages"`
	} `json:"markdown"`
	MarkdownFull string `json:"markdown_full"`
}

func (c *Client) wait(ctx context.Context, jobID string) (*ParseResult, error) {
	deadline := time.Now().Add(c.maxWait)
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: %s", ErrJobTimeout,
				i18n.T("fetch.llamaparse.job_timeout", "JobID", jobID, "Wait", c.maxWait))
		}
		res, err := c.http.R().
			SetContext(ctx).
			SetQueryParams(map[string]string{"expand": "markdown,usage"}).
			Get(c.baseURL + parsePath + "/" + jobID)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
				return nil, fmt.Errorf("%w: %s", ErrPollFailed,
					i18n.T("fetch.llamaparse.poll_timeout", "JobID", jobID, "Timeout", c.requestTimeout))
			}
			return nil, fmt.Errorf("%w: %s", ErrPollFailed,
				i18n.T("fetch.llamaparse.poll_failed", "JobID", jobID, "Err", err))
		}
		if res.StatusCode() >= 400 {
			return nil, c.classifyHTTP(res, 0)
		}
		var body pollResponse
		if err := json.Unmarshal(res.Bytes(), &body); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("fetch.llamaparse.bad_response"), err)
		}
		switch body.Job.Status {
		case "COMPLETED":
			result, err := parseCompleted(body)
			if err != nil {
				return nil, err
			}
			log.InfoT("log.fetch.llamaparse.task_completed", "taskID", jobID, "pages", result.Pages, "credits", result.Credits)
			return result, nil
		case "FAILED", "CANCELLED":
			msg := strings.TrimSpace(body.Job.ErrorMessage)
			log.WarnT("log.fetch.llamaparse.task_failed", "taskID", jobID, "err", msg)
			return nil, classifyJobFailure(body.Job.Status, msg)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(c.pollInterval):
		}
	}
}

func parseCompleted(body pollResponse) (*ParseResult, error) {
	var parts []string
	if strings.TrimSpace(body.MarkdownFull) != "" {
		parts = append(parts, body.MarkdownFull)
	} else {
		for _, page := range body.Markdown.Pages {
			if strings.TrimSpace(page.Markdown) != "" {
				parts = append(parts, page.Markdown)
			}
		}
	}
	md := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if md == "" {
		return nil, errors.New(i18n.T("fetch.llamaparse.no_markdown"))
	}
	credits := 0
	if body.Job.Usage.Credits != nil && *body.Job.Usage.Credits > 0 {
		credits = int(math.Ceil(*body.Job.Usage.Credits))
	}
	pages := len(body.Markdown.Pages)
	return &ParseResult{Markdown: md, Pages: pages, Credits: credits}, nil
}

func (c *Client) classifyHTTP(res *resty.Response, size int64) error {
	status := res.StatusCode()
	msg := extractErrorMessage(res.String())
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		c.Disable()
		return fmt.Errorf("%w: HTTP %d: %s（%s）", ErrAuth, status, msg, i18n.T("fetch.llamaparse.token_hint"))
	case http.StatusPaymentRequired:
		return fmt.Errorf("%w: %s", ErrQuotaExhausted,
			i18n.T("fetch.llamaparse.upstream_quota", "Detail", msg))
	case http.StatusRequestEntityTooLarge:
		return fmt.Errorf("%w: %s", ErrFileTooLarge,
			i18n.T("fetch.llamaparse.file_too_large", "Size", formatSize(size), "Detail", msg))
	case http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: HTTP %d: %s", ErrBadRequest, status, msg)
	case http.StatusTooManyRequests:
		retryAfter := strings.TrimSpace(res.Header().Get("Retry-After"))
		return fmt.Errorf("%w: %s", ErrRateLimited,
			i18n.T("fetch.llamaparse.rate_limited", "Detail", msg, "RetryAfter", retryAfter))
	}
	if status >= 500 {
		return fmt.Errorf("%w: HTTP %d: %s", ErrService, status, msg)
	}
	return fmt.Errorf("%s: HTTP %d: %s", i18n.T("fetch.llamaparse.request_failed"), status, msg)
}

func extractErrorMessage(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "empty response"
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err == nil {
		for _, key := range []string{"detail", "message", "error", "error_message"} {
			if v, ok := payload[key]; ok {
				switch typed := v.(type) {
				case string:
					if strings.TrimSpace(typed) != "" {
						return redact.Credentials(typed)
					}
				case map[string]any:
					if m, ok := typed["message"].(string); ok && strings.TrimSpace(m) != "" {
						return redact.Credentials(m)
					}
				}
			}
		}
	}
	if len(raw) > 400 {
		raw = raw[:400]
	}
	return redact.Credentials(raw)
}

func looksLikeQuota(msg string) bool {
	lower := strings.ToLower(msg)
	for _, marker := range []string{"credit", "quota", "exceeded", "insufficient"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func looksLikeRateLimit(msg string) bool {
	lower := strings.ToLower(msg)
	for _, marker := range []string{"rate limit", "too many requests", "429"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// Provider adapts Client + a monthly credit ledger to pdfocr.Provider.
type Provider struct {
	client         *Client
	quota          *pdfocr.MonthlyQuota
	creditsPerPage int
	reserveCredits int
	remote         bool
}

func NewProvider(client *Client, quota *pdfocr.MonthlyQuota, creditsPerPage, reserveCredits int, remote bool) *Provider {
	if creditsPerPage <= 0 {
		creditsPerPage = 3
	}
	if reserveCredits < 0 {
		reserveCredits = 0
	}
	return &Provider{client: client, quota: quota, creditsPerPage: creditsPerPage, reserveCredits: reserveCredits, remote: remote}
}

func (p *Provider) Name() string { return "llamaparse" }

func (p *Provider) Available() bool {
	return p != nil && p.client != nil && p.client.Token() != "" && !p.client.Disabled() && p.quota != nil && p.quota.Available()
}

func (p *Provider) SupportsFile() bool { return p != nil && p.client != nil && p.client.Token() != "" }

func (p *Provider) SupportsURL() bool {
	return p != nil && p.remote && p.client != nil && p.client.Token() != ""
}

func (p *Provider) Status() pdfocr.Status {
	status := pdfocr.Status{Name: p.Name(), SupportsFile: p.SupportsFile(), SupportsURL: p.SupportsURL()}
	status.Available = p.Available()
	if p.client != nil && p.client.Token() == "" {
		status.Reason = "token missing"
	}
	if p.client != nil && p.client.Disabled() {
		status.Reason = "disabled after auth error"
	}
	if p.quota != nil {
		snap := p.quota.Snapshot()
		status.Quota = &snap
		if snap.Exhausted {
			status.Reason = quotaExhaustedMessage(snap, true)
		}
	}
	return status
}

func (p *Provider) ParseFile(ctx context.Context, path string, pages []int, maxPages int) (*pdfocr.Result, error) {
	if !p.SupportsFile() {
		return nil, pdfocr.ErrUnsupported
	}
	return p.parse(ctx, false, path, pages, maxPages)
}

func (p *Provider) ParseURL(ctx context.Context, rawURL string, pages []int, maxPages int) (*pdfocr.Result, error) {
	if !p.SupportsURL() {
		return nil, pdfocr.ErrUnsupported
	}
	return p.parse(ctx, true, rawURL, pages, maxPages)
}

func (p *Provider) parse(ctx context.Context, remote bool, source string, pages []int, maxPages int) (*pdfocr.Result, error) {
	estimatedPages := estimatePages(pages, maxPages)
	reserved := estimatedPages*p.creditsPerPage + p.reserveCredits
	settle, ok := p.quota.Reserve(reserved)
	if !ok {
		snap := p.quota.Snapshot()
		return nil, fmt.Errorf("%w: %s", pdfocr.ErrQuotaExhausted, quotaExhaustedMessage(snap, false))
	}
	var (
		res *ParseResult
		err error
	)
	if remote {
		res, err = p.client.ParseURL(ctx, source, pages, maxPages)
	} else {
		res, err = p.client.ParseFile(ctx, source, pages, maxPages)
	}
	if err != nil {
		if errors.Is(err, ErrQuotaExhausted) {
			p.quota.MarkExhausted()
			log.WarnT("log.fetch.llamaparse.quota_exhausted", "err", err)
		}
		settle(0, false)
		if errors.Is(err, pdfocr.ErrQuotaExhausted) {
			return nil, err
		}
		if errors.Is(err, ErrQuotaExhausted) {
			return nil, fmt.Errorf("%w: %w", pdfocr.ErrQuotaExhausted, err)
		}
		if errors.Is(err, ErrRateLimited) {
			log.WarnT("log.fetch.llamaparse.rate_limited", "err", err)
		}
		return nil, err
	}
	actual := res.Credits
	if actual <= 0 {
		actual = max(1, res.Pages) * p.creditsPerPage
	}
	settle(actual, true)
	engine := "llamaparse-ocr"
	if remote {
		engine = "llamaparse-remote"
	}
	return &pdfocr.Result{
		Markdown: res.Markdown,
		Engine:   engine,
		Pages:    res.Pages,
		Preamble: pageNote(pages, maxPages),
	}, nil
}

func pageNote(pages []int, maxPages int) string {
	if len(pages) > 0 {
		return i18n.T("fetch.llamaparse.pages_note", "Count", len(pages))
	}
	if maxPages > 0 {
		return i18n.T("fetch.llamaparse.first_pages_note", "Count", maxPages)
	}
	return ""
}

func quotaExhaustedMessage(snap pdfocr.QuotaStatus, status bool) string {
	reset := snap.ResetAt.Format("2006-01-02")
	if snap.Limit < 0 {
		if status {
			return i18n.T("fetch.llamaparse.status_quota_exhausted_unlimited", "Used", snap.Used, "Reset", reset)
		}
		return i18n.T("fetch.llamaparse.local_quota_exhausted_unlimited", "Used", snap.Used, "Reset", reset)
	}
	if status {
		return i18n.T("fetch.llamaparse.status_quota_exhausted", "Used", snap.Used, "Limit", snap.Limit, "Reset", reset)
	}
	return i18n.T("fetch.llamaparse.local_quota_exhausted", "Used", snap.Used, "Limit", snap.Limit, "Reset", reset)
}

func estimatePages(pages []int, maxPages int) int {
	if len(pages) > 0 {
		return len(pages)
	}
	if maxPages > 0 {
		return maxPages
	}
	return 20
}
