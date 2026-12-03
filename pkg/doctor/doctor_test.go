package doctor

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"websearch/pkg/config"
)

func boolPtr(v bool) *bool { return &v }

func find(report Report, check string) (Result, bool) {
	for _, result := range report.Results {
		if result.Check == check {
			return result, true
		}
	}
	return Result{}, false
}

func TestUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	raw := `
mode: engine
typo_key: 1
smartsearch:
  unknown_nested: true
  mmr:
    lambda: 0.7
apipool:
  weights:
    tavily: 1
    custom-provider: 2
`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	keys, err := UnknownKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(keys, ",")
	if !strings.Contains(got, "typo_key") || !strings.Contains(got, "smartsearch.unknown_nested") {
		t.Fatalf("unknown keys not reported: %v", keys)
	}
	if strings.Contains(got, "custom-provider") {
		t.Fatalf("map keys must not be treated as schema keys: %v", keys)
	}
}

func TestCheckReportsLoadErrorAndKeepsRunning(t *testing.T) {
	report := Check(nil, "", errors.New("yaml: bad document"), Options{})
	if report.Errors != 1 {
		t.Fatalf("errors = %d, want 1", report.Errors)
	}
	got, ok := find(report, "config.load")
	if !ok || got.Status != Error {
		t.Fatalf("load error result missing: %+v", report.Results)
	}
}

func TestCheckValidConfigHasNoErrors(t *testing.T) {
	conf := config.Default()
	conf.DuckDuckGo.Enabled = false // keep the default test independent of system proxy detection
	report := Check(conf, "", nil, Options{})
	if report.Errors != 0 {
		t.Fatalf("unexpected errors: %+v", report.Results)
	}
	if _, ok := find(report, "config.mode"); !ok {
		t.Fatal("mode check missing")
	}
}

func TestCheckUnknownMode(t *testing.T) {
	conf := config.Default()
	conf.Mode = "engin"
	report := Check(conf, "", nil, Options{})
	got, ok := find(report, "config.mode")
	if !ok || got.Status != Error {
		t.Fatalf("unknown mode not flagged: %+v", report.Results)
	}
}

func TestCheckMissingKeyWithoutFallback(t *testing.T) {
	conf := config.Default()
	conf.Mode = config.ModeTavily
	conf.Bing.Enabled = false
	conf.DuckDuckGo.Enabled = false
	report := Check(conf, "", nil, Options{})
	got, ok := find(report, "config.sources")
	if !ok || got.Status != Error {
		t.Fatalf("missing key not flagged: %+v", report.Results)
	}
}

func TestCheckUnknownApipoolEngine(t *testing.T) {
	conf := config.Default()
	conf.Mode = config.ModeApipool
	conf.Apipool.Engines = []string{"typo-provider"}
	report := Check(conf, "", nil, Options{})
	got, ok := find(report, "config.apipool")
	if !ok || got.Status != Error {
		t.Fatalf("unknown apipool engine not flagged: %+v", report.Results)
	}
}

func TestCheckInvalidDashboardNetworks(t *testing.T) {
	conf := config.Default()
	conf.Dashboard.AllowedNetworks = []string{"not-a-cidr"}
	conf.Dashboard.WriteAllowedNetworks = []string{"999.1.1.1/33"}
	report := Check(conf, "", nil, Options{})
	for _, check := range []string{"config.dashboard.networks", "config.dashboard.write_networks"} {
		got, ok := find(report, check)
		if !ok || got.Status != Error {
			t.Fatalf("%s not flagged: %+v", check, report.Results)
		}
	}
}

func TestCheckOnlineProxyUnreachable(t *testing.T) {
	conf := config.Default()
	conf.Proxy.SetEnabled(boolPtr(true))
	conf.Proxy.Endpoint = "http://127.0.0.1:1"
	report := Check(conf, "", nil, Options{
		Online:  true,
		Timeout: 50 * time.Millisecond,
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("dial refused")
		},
	})
	got, ok := find(report, "config.proxy.online")
	if !ok || got.Status != Error {
		t.Fatalf("unreachable explicit proxy not flagged: %+v", report.Results)
	}
}

func TestCheckOnlineServiceRunning(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	conf := config.Default()
	conf.Host = u.Hostname()
	conf.Port = port
	conf.DuckDuckGo.Enabled = false
	report := Check(conf, "", nil, Options{Online: true, Timeout: time.Second})
	got, ok := find(report, "config.service")
	if !ok || got.Status != OK {
		t.Fatalf("running service not detected: %+v", report.Results)
	}
}

func TestWritableDir(t *testing.T) {
	dir := t.TempDir()
	if err := writableDir(filepath.Join(dir, "missing", "child")); err != nil {
		t.Fatalf("writable ancestor should pass: %v", err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writableDir(file); err == nil {
		t.Fatal("a regular file must not be accepted as a directory")
	}
}
