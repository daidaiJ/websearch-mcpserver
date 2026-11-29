package pdfocr

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestMonthlyQuotaReserveSettleRefund(t *testing.T) {
	q := NewMonthlyQuota(10, "")
	if !q.Available() {
		t.Fatal("fresh quota should be available")
	}
	settle, ok := q.Reserve(6)
	if !ok {
		t.Fatal("first reservation should fit")
	}
	if snap := q.Snapshot(); snap.Used != 6 {
		t.Fatalf("used after reserve = %d, want 6", snap.Used)
	}
	if _, ok := q.Reserve(6); ok {
		t.Fatal("second reservation should exceed the monthly limit")
	}
	settle(3, true)
	if snap := q.Snapshot(); snap.Used != 3 {
		t.Fatalf("used after settle = %d, want 3", snap.Used)
	}
	settle(99, true) // once-only: must not double-charge
	if snap := q.Snapshot(); snap.Used != 3 {
		t.Fatalf("settle ran twice: used = %d", snap.Used)
	}
	settleRefund, ok := q.Reserve(4)
	if !ok {
		t.Fatal("reservation after refund should fit")
	}
	settleRefund(0, false)
	if snap := q.Snapshot(); snap.Used != 3 {
		t.Fatalf("failed request was not refunded: used = %d", snap.Used)
	}
}

func TestMonthlyQuotaExhaustedUntilReset(t *testing.T) {
	q := NewMonthlyQuota(10, "")
	q.MarkExhausted()
	if q.Available() {
		t.Fatal("marked quota should be unavailable")
	}
	if _, ok := q.Reserve(1); ok {
		t.Fatal("marked quota should reject reservations")
	}
	q.mu.Lock()
	q.month = "2000-01"
	q.used = 7
	q.mu.Unlock()
	if !q.Available() {
		t.Fatal("quota should recover on a new UTC month")
	}
	if snap := q.Snapshot(); snap.Used != 0 || snap.Exhausted {
		t.Fatalf("new month snapshot = %+v", snap)
	}
}

func TestMonthlyQuotaUnlimited(t *testing.T) {
	q := NewMonthlyQuota(-1, "")
	for i := 0; i < 100; i++ {
		settle, ok := q.Reserve(1000)
		if !ok {
			t.Fatalf("unlimited quota rejected reservation %d", i)
		}
		settle(1000, true)
	}
	if snap := q.Snapshot(); snap.Limit != -1 || snap.Remaining != 0 {
		t.Fatalf("unlimited snapshot = %+v", snap)
	}
}

func TestMonthlyQuotaSharedLedgerAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quota.json")
	q := NewMonthlyQuota(10, path)
	settle, ok := q.Reserve(4)
	if !ok {
		t.Fatal("reserve failed")
	}
	settle(4, true)
	if again := NewMonthlyQuota(10, path); again != q {
		t.Fatal("same state path should share the in-process ledger")
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("ledger file mode: info=%v err=%v", info, err)
		}
	}

	monthlyQuotas.Delete(path)
	reloaded := NewMonthlyQuota(10, path)
	if snap := reloaded.Snapshot(); snap.Used != 4 {
		t.Fatalf("reloaded used = %d, want 4", snap.Used)
	}
	if snap := reloaded.Snapshot(); !snap.ResetAt.After(time.Now().UTC()) {
		t.Fatalf("reset time not in the future: %+v", snap)
	}
}
