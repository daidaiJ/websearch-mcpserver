package sitefetch

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrNoProxyBlocked marks an automatic fetch_top_n skip. Callers keep the
// search snippet instead of annotating a fetch failure.
var ErrNoProxyBlocked = errors.New("sitefetch: host in no-proxy blocklist")

const defaultFailureTTL = 30 * time.Minute

// Entry is one persistent or runtime blocklist record.
type Entry struct {
	Host       string     `json:"host"`
	Reason     string     `json:"reason,omitempty"`
	AddedAt    time.Time  `json:"added_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	Source     string     `json:"source,omitempty"`
	ProxyState string     `json:"proxy_state,omitempty"` // direct / proxy:<hash> / any
}

type blocklistFile struct {
	Version int     `json:"version"`
	Hosts   []Entry `json:"hosts"`
}

type runtimeEntry struct {
	reason string
	until  time.Time
}

type blocklistState struct {
	mu            sync.Mutex
	path          string
	persistent    map[string]Entry
	runtime       map[string]runtimeEntry
	lastMod       time.Time
	failureTTL    time.Duration
	now           func() time.Time
	proxyState    func() string
	initialLoaded bool
}

var blocklist = newBlocklist()

func newBlocklist() *blocklistState {
	return &blocklistState{
		persistent: make(map[string]Entry),
		runtime:    make(map[string]runtimeEntry),
		failureTTL: defaultFailureTTL,
		now:        time.Now,
	}
}

// Configure loads the persistent blocklist and installs the initial hosts.
// proxyState reports the current proxy endpoint; an empty result means direct.
// A missing file is normal; a malformed file is reported to the caller.
func Configure(path string, initial []string, failureTTL time.Duration, proxyState func() string) error {
	return blocklist.configure(path, initial, failureTTL, proxyState)
}

func (b *blocklistState) configure(path string, initial []string, failureTTL time.Duration, proxyState func() string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.path = strings.TrimSpace(path)
	if failureTTL > 0 {
		b.failureTTL = failureTTL
	}
	if b.now == nil {
		b.now = time.Now
	}
	b.proxyState = proxyState
	b.persistent = make(map[string]Entry)
	b.runtime = make(map[string]runtimeEntry)
	b.lastMod = time.Time{}
	b.initialLoaded = false

	if err := b.loadLocked(); err != nil {
		return err
	}
	for _, raw := range initial {
		host := normalizePattern(raw)
		if host == "" {
			continue
		}
		if _, exists := b.persistent[host]; exists {
			continue
		}
		b.persistent[host] = Entry{
			Host:       host,
			Reason:     "configured no-proxy host",
			AddedAt:    b.now(),
			Source:     "config",
			ProxyState: "direct",
		}
	}
	b.initialLoaded = true
	return nil
}

// Blocked reports whether rawURL belongs to a persistent or runtime entry.
func Blocked(rawURL string) (reason string, blocked bool) {
	return blocklist.blocked(rawURL)
}

func (b *blocklistState) blocked(rawURL string) (string, bool) {
	host := hostFromURL(rawURL)
	if host == "" {
		return "", false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reloadLocked()
	now := b.now()
	state := b.currentProxyStateLocked()

	if entry, ok := b.matchLocked(host, state); ok {
		if entry.ExpiresAt != nil && !entry.ExpiresAt.After(now) {
			delete(b.persistent, entry.Host)
		} else {
			return entry.Reason, true
		}
	}
	if entry, ok := b.runtime[host]; ok {
		if entry.until.After(now) {
			return entry.reason, true
		}
		delete(b.runtime, host)
	}
	return "", false
}

// MarkFailure adds a short-lived runtime entry for network-level failures.
// HTTP 4xx/5xx, content-quality errors, SSRF rejections and parent context
// cancellations are ignored.
func MarkFailure(rawURL string, err error) bool {
	return blocklist.markFailure(rawURL, err)
}

func (b *blocklistState) markFailure(rawURL string, err error) bool {
	reason, ok := networkFailureReason(err)
	if !ok {
		return false
	}
	host := hostFromURL(rawURL)
	if host == "" {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reloadLocked()
	state := b.currentProxyStateLocked()
	if _, exists := b.matchLocked(host, state); exists {
		return true
	}
	if state == "direct" {
		// Direct unreachability is a property of the network path, not a
		// transient condition; keep it until the proxy state changes or an
		// operator removes it.
		b.persistent[host] = Entry{
			Host:       host,
			Reason:     reason,
			AddedAt:    b.now(),
			Source:     "auto",
			ProxyState: state,
		}
		_ = b.saveLocked()
		return true
	}
	ttl := b.failureTTL
	if ttl <= 0 {
		ttl = defaultFailureTTL
	}
	b.runtime[host] = runtimeEntry{reason: reason, until: b.now().Add(ttl)}
	return true
}

// ClearFailure removes the runtime entry after a successful fetch.
func ClearFailure(rawURL string) {
	blocklist.clearFailure(rawURL)
}

func (b *blocklistState) clearFailure(rawURL string) {
	host := hostFromURL(rawURL)
	if host == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.runtime, host)
}

// List returns persistent and live runtime entries, sorted by host.
func List() []Entry {
	return blocklist.list()
}

func (b *blocklistState) list() []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reloadLocked()
	now := b.now()
	out := make([]Entry, 0, len(b.persistent)+len(b.runtime))
	for _, entry := range b.persistent {
		if entry.ExpiresAt != nil && !entry.ExpiresAt.After(now) {
			continue
		}
		if entry.Source == "" {
			entry.Source = "file"
		}
		out = append(out, entry)
	}
	state := b.currentProxyStateLocked()
	for host, entry := range b.runtime {
		if !entry.until.After(now) {
			continue
		}
		expires := entry.until
		out = append(out, Entry{
			Host:       host,
			Reason:     entry.reason,
			ExpiresAt:  &expires,
			Source:     "runtime",
			ProxyState: state,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}

// Add inserts or replaces a persistent direct-only host entry.
func Add(host, reason string) error {
	return blocklist.add(host, reason)
}

func (b *blocklistState) add(host, reason string) error {
	return b.addWithState(host, reason, "direct")
}

func (b *blocklistState) addWithState(host, reason, state string) error {
	pattern := normalizePattern(host)
	if pattern == "" {
		return fmt.Errorf("invalid host %q", host)
	}
	if state == "" {
		state = "direct"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reloadLocked()
	b.persistent[pattern] = Entry{
		Host:       pattern,
		Reason:     strings.TrimSpace(reason),
		AddedAt:    b.now(),
		Source:     "file",
		ProxyState: state,
	}
	return b.saveLocked()
}

// Remove deletes a persistent host entry.
func Remove(host string) error {
	return blocklist.remove(host)
}

func (b *blocklistState) remove(host string) error {
	pattern := normalizePattern(host)
	if pattern == "" {
		return fmt.Errorf("invalid host %q", host)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reloadLocked()
	if _, ok := b.persistent[pattern]; !ok {
		return fmt.Errorf("host %q not found", pattern)
	}
	delete(b.persistent, pattern)
	return b.saveLocked()
}

// Import reads a JSON blocklist file or one host per line (blank lines and
// lines beginning with # are ignored). It saves once at the end.
func Import(r io.Reader) (int, error) {
	return blocklist.importEntries(r)
}

func (b *blocklistState) importEntries(r io.Reader) (int, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reloadLocked()

	var file blocklistFile
	if json.Unmarshal(data, &file) == nil && len(file.Hosts) > 0 {
		for _, entry := range file.Hosts {
			host := normalizePattern(entry.Host)
			if host == "" {
				continue
			}
			entry.Host = host
			if entry.AddedAt.IsZero() {
				entry.AddedAt = b.now()
			}
			entry.Source = "file"
			if entry.ProxyState == "" {
				entry.ProxyState = "direct"
			}
			b.persistent[host] = entry
		}
		return len(file.Hosts), b.saveLocked()
	}

	added := 0
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		host, reason := line, ""
		if i := strings.IndexAny(line, " \t"); i > 0 {
			host, reason = line[:i], strings.TrimSpace(line[i+1:])
		}
		pattern := normalizePattern(host)
		if pattern == "" {
			continue
		}
		b.persistent[pattern] = Entry{
			Host:       pattern,
			Reason:     reason,
			AddedAt:    b.now(),
			Source:     "file",
			ProxyState: "direct",
		}
		added++
	}
	if err := scanner.Err(); err != nil {
		return 0, err
	}
	return added, b.saveLocked()
}

func (b *blocklistState) loadLocked() error {
	if b.path == "" {
		return nil
	}
	info, err := os.Stat(b.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := os.ReadFile(b.path)
	if err != nil {
		return err
	}
	var file blocklistFile
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("parse %s: %w", b.path, err)
	}
	for _, entry := range file.Hosts {
		host := normalizePattern(entry.Host)
		if host == "" {
			continue
		}
		entry.Host = host
		entry.Source = "file"
		if entry.ProxyState == "" {
			entry.ProxyState = "direct"
		}
		b.persistent[host] = entry
	}
	b.lastMod = info.ModTime()
	return nil
}

func (b *blocklistState) reloadLocked() {
	if b.path == "" {
		return
	}
	info, err := os.Stat(b.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		return
	}
	if !info.ModTime().After(b.lastMod) {
		return
	}
	if err := b.loadLocked(); err != nil {
		return
	}
}

func (b *blocklistState) saveLocked() error {
	if b.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(b.path), 0o755); err != nil {
		return err
	}
	entries := make([]Entry, 0, len(b.persistent))
	for _, entry := range b.persistent {
		entry.Source = "file"
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Host < entries[j].Host })
	data, err := json.MarshalIndent(blocklistFile{Version: 1, Hosts: entries}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(b.path), ".sitefetch-blocklist-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, b.path); err != nil {
		return err
	}
	if info, err := os.Stat(b.path); err == nil {
		b.lastMod = info.ModTime()
	}
	return nil
}

func (b *blocklistState) currentProxyStateLocked() string {
	if b.proxyState == nil {
		return "direct"
	}
	endpoint := strings.TrimSpace(b.proxyState())
	if endpoint == "" {
		return "direct"
	}
	sum := sha256.Sum256([]byte(endpoint))
	return "proxy:" + hex.EncodeToString(sum[:6])
}

func (b *blocklistState) matchLocked(host, state string) (Entry, bool) {
	for pattern, entry := range b.persistent {
		if !entryMatchesProxyState(entry, state) {
			continue
		}
		if matchHost(host, pattern) {
			return entry, true
		}
	}
	return Entry{}, false
}

func entryMatchesProxyState(entry Entry, state string) bool {
	switch entry.ProxyState {
	case "", "any":
		return true
	default:
		return entry.ProxyState == state
	}
}

func matchHost(host, pattern string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	pattern = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(pattern), "*."), "."))
	if host == "" || pattern == "" {
		return false
	}
	if net.ParseIP(pattern) != nil {
		return host == pattern
	}
	return host == pattern || strings.HasSuffix(host, "."+pattern)
}

func hostFromURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		if strings.Contains(raw, "://") {
			return ""
		}
		u, err = url.Parse("//" + raw)
		if err != nil {
			return ""
		}
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

func normalizePattern(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = strings.TrimPrefix(raw, "*.")
	if strings.Contains(raw, "://") || strings.Contains(raw, "/") {
		raw = hostFromURL(raw)
	}
	raw = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if raw == "" || strings.ContainsAny(raw, " \t\r\n/\\?#@") {
		return ""
	}
	return raw
}

func networkFailureReason(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	if errors.Is(err, context.Canceled) {
		return "", false
	}
	msg := strings.ToLower(err.Error())
	// A bare parent budget expiry is not a host property.
	if errors.Is(err, context.DeadlineExceeded) &&
		!strings.Contains(msg, "tls handshake timeout") &&
		!strings.Contains(msg, "client.timeout") {
		return "", false
	}
	switch {
	case strings.Contains(msg, "tls handshake timeout"):
		return "TLS handshake timeout", true
	case strings.Contains(msg, "no route to host"):
		return "no route to host", true
	case strings.Contains(msg, "connection reset by peer"):
		return "connection reset", true
	case strings.Contains(msg, "i/o timeout"):
		return "i/o timeout", true
	case strings.Contains(msg, "client.timeout"):
		return "client timeout", true
	case strings.Contains(msg, "dial tcp"):
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return "dial timeout", true
		}
		return "dial failure", true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "network timeout", true
	}
	return "", false
}
