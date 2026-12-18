package mcpserver

import (
	"strings"
	"testing"
)

func TestTimeRangeNotAppliedNotice(t *testing.T) {
	if got := timeRangeNotAppliedNotice(true, 90, "mcphub", 3, false); !strings.Contains(got, "mcphub") || !strings.Contains(got, "3") {
		t.Fatalf("unsupported explicit range should produce a notice, got %q", got)
	}
	for _, tc := range []struct {
		name     string
		explicit bool
		lookback int
		applied  bool
	}{
		{"default range omitted", false, 90, false},
		{"backend applied", true, 90, true},
		{"unlimited", true, 0, false},
	} {
		if got := timeRangeNotAppliedNotice(tc.explicit, tc.lookback, "mcphub", 3, tc.applied); got != "" {
			t.Errorf("%s: got %q, want empty", tc.name, got)
		}
	}
}
