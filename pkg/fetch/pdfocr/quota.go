package pdfocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"websearch/pkg/log"
)

// MonthlyQuota is a persisted monthly credit ledger. A negative limit means
// unlimited; once the upstream reports quota exhaustion the provider stays
// unavailable until the next UTC month.
type MonthlyQuota struct {
	mu        sync.Mutex
	limit     int
	statePath string
	month     string
	used      int
	exhausted bool
}

type monthlyQuotaState struct {
	Month     string `json:"month"`
	Used      int    `json:"used"`
	Exhausted bool   `json:"exhausted,omitempty"`
}

var monthlyQuotas sync.Map

// NewMonthlyQuota loads or creates the ledger for statePath. The same path
// shares one in-process ledger so a reload cannot double-spend the budget.
func NewMonthlyQuota(limit int, statePath string) *MonthlyQuota {
	path := ""
	if statePath != "" {
		path = filepath.Clean(statePath)
		if existing, ok := monthlyQuotas.Load(path); ok {
			return existing.(*MonthlyQuota)
		}
	}
	q := &MonthlyQuota{limit: limit, statePath: path}
	q.load()
	q.roll(time.Now().UTC())
	if path != "" {
		existing, _ := monthlyQuotas.LoadOrStore(path, q)
		return existing.(*MonthlyQuota)
	}
	return q
}

// Available reports whether the ledger has any room left.
func (q *MonthlyQuota) Available() bool {
	if q == nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.rollLocked(time.Now().UTC())
	return q.availableLocked()
}

func (q *MonthlyQuota) availableLocked() bool {
	if q.exhausted {
		return false
	}
	return q.limit < 0 || q.used < q.limit
}

// Reserve books an estimated amount before an upstream request. The returned
// settle function must be called exactly once: billed=true keeps the actual
// charge, billed=false refunds the reservation. A nil settle means the budget
// has no room.
func (q *MonthlyQuota) Reserve(credits int) (func(actual int, billed bool), bool) {
	if q == nil {
		return nil, false
	}
	if credits <= 0 {
		credits = 1
	}
	q.mu.Lock()
	q.rollLocked(time.Now().UTC())
	if !q.availableLocked() || (q.limit >= 0 && q.used+credits > q.limit) {
		q.mu.Unlock()
		return nil, false
	}
	q.used += credits
	q.persistLocked()
	reservedMonth := q.month
	reserved := credits
	q.mu.Unlock()

	var once sync.Once
	return func(actual int, billed bool) {
		once.Do(func() {
			q.mu.Lock()
			defer q.mu.Unlock()
			q.rollLocked(time.Now().UTC())
			if q.month != reservedMonth {
				return
			}
			if billed {
				if actual < 0 {
					actual = 0
				}
				q.used += actual - reserved
			} else {
				q.used -= reserved
			}
			if q.used < 0 {
				q.used = 0
			}
			q.persistLocked()
		})
	}, true
}

// MarkExhausted disables the provider until the next UTC month.
func (q *MonthlyQuota) MarkExhausted() {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.rollLocked(time.Now().UTC())
	q.exhausted = true
	q.persistLocked()
}

// Snapshot returns a consistent view for diagnostics.
func (q *MonthlyQuota) Snapshot() QuotaStatus {
	if q == nil {
		return QuotaStatus{}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now().UTC()
	q.rollLocked(now)
	remaining := 0
	if q.limit >= 0 {
		remaining = q.limit - q.used
		if remaining < 0 {
			remaining = 0
		}
	}
	reset := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	return QuotaStatus{
		Used:      q.used,
		Limit:     q.limit,
		Remaining: remaining,
		ResetAt:   reset,
		Exhausted: q.exhausted,
	}
}

func (q *MonthlyQuota) roll(now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.rollLocked(now)
}

func (q *MonthlyQuota) rollLocked(now time.Time) {
	month := now.Format("2006-01")
	if q.month == month {
		return
	}
	q.month = month
	q.used = 0
	q.exhausted = false
	q.persistLocked()
}

func (q *MonthlyQuota) load() {
	if q.statePath == "" {
		return
	}
	data, err := os.ReadFile(q.statePath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.WarnT("log.fetch.pdfocr.quota_state_read_failed", "err", err)
		}
		return
	}
	var state monthlyQuotaState
	if err := json.Unmarshal(data, &state); err != nil {
		log.WarnT("log.fetch.pdfocr.quota_state_parse_failed", "err", err)
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.month = state.Month
	q.used = max(0, state.Used)
	q.exhausted = state.Exhausted
}

func (q *MonthlyQuota) persistLocked() {
	if q.statePath == "" {
		return
	}
	data, err := json.Marshal(monthlyQuotaState{Month: q.month, Used: q.used, Exhausted: q.exhausted})
	if err != nil {
		return
	}
	dir := filepath.Dir(q.statePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.WarnT("log.fetch.pdfocr.quota_state_write_failed", "err", err)
		return
	}
	tmp, err := os.CreateTemp(dir, ".pdfocr-quota-*")
	if err != nil {
		log.WarnT("log.fetch.pdfocr.quota_state_write_failed", "err", err)
		return
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		log.WarnT("log.fetch.pdfocr.quota_state_write_failed", "err", err)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		log.WarnT("log.fetch.pdfocr.quota_state_write_failed", "err", err)
		return
	}
	if err := os.Chmod(name, 0o600); err != nil {
		_ = os.Remove(name)
		log.WarnT("log.fetch.pdfocr.quota_state_write_failed", "err", err)
		return
	}
	if err := os.Rename(name, q.statePath); err != nil {
		_ = os.Remove(name)
		log.WarnT("log.fetch.pdfocr.quota_state_write_failed", "err", err)
	}
}
