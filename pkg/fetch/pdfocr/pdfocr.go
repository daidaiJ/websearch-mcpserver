// Package pdfocr defines the PDF OCR provider contract and a priority-ordered
// manager. Providers are tried in order; unavailable or quota-exhausted
// providers are skipped before any upstream request is made.
package pdfocr

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"websearch/pkg/i18n"
	"websearch/pkg/log"
)

var (
	// ErrNoProvider means every configured provider was skipped or failed.
	ErrNoProvider = errors.New("pdfocr: no available provider")
	// ErrUnsupported means the provider does not support this input kind.
	ErrUnsupported = errors.New("pdfocr: unsupported input")
	// ErrQuotaExhausted means the local monthly budget has no room left.
	ErrQuotaExhausted = errors.New("pdfocr: monthly quota exhausted")
	// ErrUnavailable means the provider is not configured or has been disabled.
	ErrUnavailable = errors.New("pdfocr: provider unavailable")
	// ErrRateLimited means the upstream asked the caller to slow down.
	ErrRateLimited = errors.New("pdfocr: provider rate limited")
	// ErrTransient means the provider failed in a way likely to recover.
	ErrTransient = errors.New("pdfocr: transient provider failure")
	// ErrAuth means the provider rejected the credential.
	ErrAuth = errors.New("pdfocr: provider authentication failed")
)

const (
	rateLimitCooldown = time.Minute
	transientCooldown = 30 * time.Second
	authCooldown      = 10 * time.Minute
)

// Result is the provider-neutral PDF OCR result.
type Result struct {
	Markdown  string
	Engine    string
	Pages     int
	PageCount int
	Preamble  string
}

// QuotaStatus is a snapshot of a provider's local monthly budget.
type QuotaStatus struct {
	Used      int
	Limit     int
	Remaining int
	ResetAt   time.Time
	Exhausted bool
}

// Status describes one provider for diagnostics and logs.
type Status struct {
	Name          string
	Available     bool
	Reason        string
	SupportsFile  bool
	SupportsURL   bool
	Quota         *QuotaStatus
	CooldownUntil time.Time
}

// Provider is one PDF OCR upstream.
type Provider interface {
	Name() string
	// Available reports whether the provider is configured and not exhausted.
	Available() bool
	SupportsFile() bool
	SupportsURL() bool
	ParseFile(ctx context.Context, path string, pages []int, maxPages int) (*Result, error)
	ParseURL(ctx context.Context, rawURL string, pages []int, maxPages int) (*Result, error)
	Status() Status
}

// Manager tries providers in priority order and falls back on failures.
// Providers that rate-limit or fail transiently are cooled down briefly so a
// single unhealthy upstream does not receive every retry.
type Manager struct {
	providers []Provider
	mu        sync.Mutex
	cooldown  map[string]time.Time
}

// NewManager builds a manager from an ordered provider list. Nil providers are
// ignored so callers can append conditionally.
func NewManager(providers ...Provider) *Manager {
	out := make([]Provider, 0, len(providers))
	for _, p := range providers {
		if p != nil {
			out = append(out, p)
		}
	}
	return &Manager{providers: out, cooldown: make(map[string]time.Time)}
}

// Providers returns the configured provider names in priority order.
func (m *Manager) Providers() []string {
	if m == nil {
		return nil
	}
	names := make([]string, 0, len(m.providers))
	for _, p := range m.providers {
		names = append(names, p.Name())
	}
	return names
}

// Status returns a snapshot of every provider.
func (m *Manager) Status() []Status {
	if m == nil {
		return nil
	}
	out := make([]Status, 0, len(m.providers))
	now := time.Now()
	for _, p := range m.providers {
		status := p.Status()
		if until := m.cooldownUntil(p.Name()); until.After(now) {
			status.Available = false
			status.CooldownUntil = until
			if status.Reason == "" {
				status.Reason = i18n.T("fetch.pdfocr.cooling_down", "Until", until.Format(time.RFC3339))
			}
		}
		out = append(out, status)
	}
	return out
}

// AvailableFile reports whether at least one provider can parse local files.
func (m *Manager) AvailableFile() bool {
	if m == nil {
		return false
	}
	for _, p := range m.providers {
		if p.SupportsFile() && p.Available() && !m.coolingDown(p.Name()) {
			return true
		}
	}
	return false
}

// AvailableURL reports whether at least one provider can parse remote URLs.
func (m *Manager) AvailableURL() bool {
	if m == nil {
		return false
	}
	for _, p := range m.providers {
		if p.SupportsURL() && p.Available() && !m.coolingDown(p.Name()) {
			return true
		}
	}
	return false
}

func (m *Manager) cooldownUntil(name string) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cooldown[name]
}

func (m *Manager) coolingDown(name string) bool {
	until := m.cooldownUntil(name)
	if until.IsZero() {
		return false
	}
	if time.Now().After(until) {
		m.mu.Lock()
		delete(m.cooldown, name)
		m.mu.Unlock()
		return false
	}
	return true
}

func (m *Manager) markCooldown(name string, d time.Duration, err error) {
	until := time.Now().Add(d)
	m.mu.Lock()
	if m.cooldown == nil {
		m.cooldown = make(map[string]time.Time)
	}
	m.cooldown[name] = until
	m.mu.Unlock()
	log.WarnT("log.fetch.pdfocr.provider_cooldown", "provider", name, "cooldown", d, "until", until.Format(time.RFC3339), "err", err)
}

// ParseFile tries each file-capable provider in order.
func (m *Manager) ParseFile(ctx context.Context, path string, pages []int, maxPages int) (*Result, error) {
	return m.parse(ctx, false, path, pages, maxPages)
}

// ParseURL tries each URL-capable provider in order.
func (m *Manager) ParseURL(ctx context.Context, rawURL string, pages []int, maxPages int) (*Result, error) {
	return m.parse(ctx, true, rawURL, pages, maxPages)
}

func (m *Manager) parse(ctx context.Context, remote bool, source string, pages []int, maxPages int) (*Result, error) {
	if m == nil || len(m.providers) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoProvider, i18n.T("fetch.pdfocr.no_provider"))
	}
	var failures []error
	for _, p := range m.providers {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if remote && !p.SupportsURL() {
			continue
		}
		if !remote && !p.SupportsFile() {
			continue
		}
		if until := m.cooldownUntil(p.Name()); until.After(time.Now()) {
			reason := i18n.T("fetch.pdfocr.cooling_down", "Until", until.Format(time.RFC3339))
			log.InfoT("log.fetch.pdfocr.provider_skipped", "provider", p.Name(), "reason", reason)
			failures = append(failures, fmt.Errorf("%s: %w: %s", p.Name(), ErrUnavailable, reason))
			continue
		}
		if !p.Available() {
			reason := "unavailable"
			if status := p.Status(); status.Reason != "" {
				reason = status.Reason
			}
			log.InfoT("log.fetch.pdfocr.provider_skipped", "provider", p.Name(), "reason", reason)
			failures = append(failures, fmt.Errorf("%s: %w: %s", p.Name(), ErrUnavailable, reason))
			continue
		}
		log.InfoT("log.fetch.pdfocr.provider_selected", "provider", p.Name(), "remote", remote)
		var (
			res *Result
			err error
		)
		if remote {
			res, err = p.ParseURL(ctx, source, pages, maxPages)
		} else {
			res, err = p.ParseFile(ctx, source, pages, maxPages)
		}
		if err == nil && res != nil {
			return res, nil
		}
		if err == nil {
			err = errors.New("empty PDF OCR result")
		}
		if errors.Is(err, ErrUnsupported) {
			log.InfoT("log.fetch.pdfocr.provider_skipped", "provider", p.Name(), "reason", "unsupported")
			continue
		}
		log.WarnT("log.fetch.pdfocr.provider_failed", "provider", p.Name(), "err", err)
		switch {
		case errors.Is(err, ErrRateLimited):
			m.markCooldown(p.Name(), rateLimitCooldown, err)
		case errors.Is(err, ErrAuth):
			m.markCooldown(p.Name(), authCooldown, err)
		case errors.Is(err, ErrTransient):
			m.markCooldown(p.Name(), transientCooldown, err)
		}
		failures = append(failures, fmt.Errorf("%s: %w", p.Name(), err))
	}
	noProvider := fmt.Errorf("%w: %s", ErrNoProvider, i18n.T("fetch.pdfocr.no_provider"))
	return nil, errors.Join(append([]error{noProvider}, failures...)...)
}
