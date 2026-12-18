package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
)

func boolPtr(b bool) *bool { return &b }

func TestResolvePath(t *testing.T) {
	oldDir := configDir
	configDir = filepath.Join("root", "conf")
	t.Cleanup(func() { configDir = oldDir })

	if got, want := ResolvePath("data/blocklist.json"), filepath.Join("root", "conf", "data", "blocklist.json"); got != want {
		t.Errorf("relative path = %q, want %q", got, want)
	}
	abs := filepath.Join(t.TempDir(), "blocklist.json")
	if got := ResolvePath(abs); got != abs {
		t.Errorf("absolute path = %q, want %q", got, abs)
	}
	if got := ResolvePath("  "); got != "" {
		t.Errorf("blank path = %q, want empty", got)
	}
}

func TestDefault(t *testing.T) {
	conf := Default()
	if conf.GetMode() != ModeMCPHub {
		t.Errorf("Default mode = %q, want %s", conf.GetMode(), ModeMCPHub)
	}
	if !conf.Bing.Enabled {
		t.Error("Default Bing should be enabled")
	}
	if !conf.Academic.Enabled {
		t.Error("Default Academic should be enabled")
	}
	if conf.Port != 8338 {
		t.Errorf("Default Port = %d, want 8338", conf.Port)
	}
	if conf.CleanFetch.Enabled {
		t.Error("Default CleanFetch should be disabled")
	}
	if conf.PDFParser.Enabled {
		t.Error("Default PDFParser should be disabled")
	}
	if conf.Network != "china" {
		t.Errorf("Default Network = %q", conf.Network)
	}
	if conf.SmartSearch.Enhance == nil || !*conf.SmartSearch.Enhance {
		t.Error("Default smartsearch.enhance should be true")
	}
	if conf.SmartSearch.PrimarySourceBoost == nil || !*conf.SmartSearch.PrimarySourceBoost {
		t.Error("Default smartsearch.primary_source_boost should be true")
	}
	// 失效引擎（被反爬识别）默认禁用
	if conf.Google.Enabled {
		t.Error("Default Google should be disabled (anti-bot)")
	}
	if conf.Baidu.WebEnabled {
		t.Error("Default Baidu web engine should be disabled (anti-bot)")
	}
}

func TestPDFiumConfigMode(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want string
	}{
		{"", "fallback"},
		{"fallback", "fallback"},
		{"PRIMARY", "primary"},
		{"primary", "primary"},
		{"unknown", "fallback"},
	} {
		if got := (PDFiumConfig{Mode: tt.in}).GetMode(); got != tt.want {
			t.Errorf("PDFiumConfig{Mode:%q}.GetMode() = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestPDFiumConfigEnabled(t *testing.T) {
	if !(PDFiumConfig{}).IsEnabled() || (PDFiumConfig{}).Explicit() {
		t.Error("zero value must auto-detect")
	}
	if !(PDFiumConfig{Enabled: boolPtr(true)}).IsEnabled() {
		t.Error("explicit true must enable")
	}
	if (PDFiumConfig{Enabled: boolPtr(false)}).IsEnabled() {
		t.Error("explicit false must disable")
	}
}

func TestLoad_PDFium(t *testing.T) {
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := "pdf_parser:\n  enabled: true\n  pdfium:\n    enabled: true\n    path: lib/pdfium.dll\n    mode: primary\n"
	if err := os.WriteFile(path, []byte(yaml), 0644); err != nil {
		t.Fatal(err)
	}
	conf, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.PDFParser.PDFium.Enabled == nil || !*conf.PDFParser.PDFium.Enabled || conf.PDFParser.PDFium.Path != "lib/pdfium.dll" || conf.PDFParser.PDFium.GetMode() != "primary" {
		t.Fatalf("PDFium config = %+v", conf.PDFParser.PDFium)
	}
}

func TestLoad_SmartSearchPrimarySourceBoost(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want bool
	}{
		{"omitted defaults on", "mode: engine\n", true},
		{"explicit off", "smartsearch:\n  primary_source_boost: false\n", false},
		{"explicit on", "smartsearch:\n  primary_source_boost: true\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			viper.Reset()
			t.Setenv("WEBSEARCH_CONFIG", "")
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0644); err != nil {
				t.Fatal(err)
			}
			conf, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := conf.SmartSearch.PrimarySourceBoostEnabled(); got != tc.want {
				t.Fatalf("PrimarySourceBoostEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDefault_AppliesEnv(t *testing.T) {
	t.Setenv("BAIDU_SK", "sk-test")
	t.Setenv("TAVILY_SK", "tv-test")
	t.Setenv("EXA_API_KEY", "exa-test")
	t.Setenv("LLM_BASE_URL", "http://llm.local")
	t.Setenv("LLM_API_KEY", "llm-key")
	t.Setenv("MINERU_TOKEN", "mu-test")

	conf := Default()
	if conf.Baidu.APIKey != "sk-test" {
		t.Errorf("Baidu.APIKey = %q", conf.Baidu.APIKey)
	}
	if conf.Tavily.APIKey != "tv-test" {
		t.Errorf("Tavily.APIKey = %q", conf.Tavily.APIKey)
	}
	if conf.Exa.APIKey != "exa-test" {
		t.Errorf("Exa.APIKey = %q", conf.Exa.APIKey)
	}
	if conf.LLM.BaseURL != "http://llm.local" || conf.LLM.APIKey != "llm-key" {
		t.Errorf("LLM = %+v", conf.LLM)
	}
	if conf.PDFParser.MinerUToken != "mu-test" {
		t.Errorf("MinerUToken = %q", conf.PDFParser.MinerUToken)
	}
	if conf.LLMEnabled() {
		t.Error("LLMEnabled should be false without model_id")
	}
}

func TestDefault_MCPStateless(t *testing.T) {
	if Default().MCPStateless {
		t.Error("Default MCPStateless should be false (session mode, backward compatible)")
	}
}

func TestLoadOrDefault_MCPStateless(t *testing.T) {
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("mode: engine\nmcp_stateless: true\n"), 0644); err != nil {
		t.Fatal(err)
	}
	conf, err := LoadOrDefault(path)
	if err != nil {
		t.Fatal(err)
	}
	if !conf.MCPStateless {
		t.Error("MCPStateless = false, want true (parsed from yaml)")
	}
}

func TestLoadOrDefault_MissingExplicitFile(t *testing.T) {
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	_, err := LoadOrDefault(filepath.Join(t.TempDir(), "missing.yaml"))
	if err == nil {
		t.Fatal("expected error for missing explicit config file")
	}
}

func TestLoadOrDefault_ReadsFile(t *testing.T) {
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("mode: engine\nport: 9001\n"), 0644); err != nil {
		t.Fatal(err)
	}
	conf, err := LoadOrDefault(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Port != 9001 {
		t.Errorf("Port = %d, want 9001", conf.Port)
	}
	if conf.GetMode() != ModeEngine {
		t.Errorf("mode = %q", conf.GetMode())
	}
}

func TestLoadOrDefault_WEBSEARCH_CONFIG(t *testing.T) {
	viper.Reset()
	path := filepath.Join(t.TempDir(), "from-env.yaml")
	if err := os.WriteFile(path, []byte("mode: engine\nport: 9002\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEBSEARCH_CONFIG", path)
	conf, err := LoadOrDefault(filepath.Join(t.TempDir(), "ignored.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if conf.Port != 9002 {
		t.Errorf("Port = %d, want 9002 (WEBSEARCH_CONFIG should win)", conf.Port)
	}
}

func TestLoadOrDefault_InvalidYAML(t *testing.T) {
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(":\n  - broken"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadOrDefault(path)
	if err == nil {
		t.Fatal("expected parse error, not Default()")
	}
}

func TestLoadOrDefault_LanguageNormalization(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"mode: engine\n", "auto"},                 // 零值 = 按系统语言适配
		{"mode: engine\nlanguage: en\n", "en"},     // 显式 en
		{"mode: engine\nlanguage: EN \n", "en"},    // 大小写与空白归一
		{"mode: engine\nlanguage: zh\n", "zh"},     // 显式 zh
		{"mode: engine\nlanguage: auto\n", "auto"}, // 显式 auto
		{"mode: engine\nlanguage: fr\n", "auto"},   // 未知值回退 auto
		{"mode: engine\nlanguage: \"\"\n", "auto"}, // 空值回退 auto
	}
	for _, tc := range cases {
		viper.Reset()
		t.Setenv("WEBSEARCH_CONFIG", "")
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(tc.in), 0644); err != nil {
			t.Fatal(err)
		}
		conf, err := LoadOrDefault(path)
		if err != nil {
			t.Fatalf("Load(%q): %v", tc.in, err)
		}
		if conf.Language != tc.want {
			t.Errorf("config %q: Language = %q, want %q", tc.in, conf.Language, tc.want)
		}
	}
	// 环境变量覆盖：WEBCRAWLER_LANGUAGE
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	t.Setenv("WEBCRAWLER_LANGUAGE", "en")
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("mode: engine\n"), 0644); err != nil {
		t.Fatal(err)
	}
	conf, err := LoadOrDefault(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Language != "en" {
		t.Errorf("WEBCRAWLER_LANGUAGE=en: Language = %q, want en", conf.Language)
	}
}

func TestLoadOrDefault_FallsBackToDefault(t *testing.T) {
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	t.Chdir(t.TempDir())
	conf, err := LoadOrDefault("")
	if err != nil {
		t.Fatal(err)
	}
	if conf.GetMode() != ModeMCPHub {
		t.Errorf("fallback mode = %q", conf.GetMode())
	}
}

func TestExplicitConfigPath(t *testing.T) {
	t.Setenv("WEBSEARCH_CONFIG", "")
	if got := explicitConfigPath("a.yaml"); got != "a.yaml" {
		t.Errorf("got %q", got)
	}
	t.Setenv("WEBSEARCH_CONFIG", "/env/config.yaml")
	if got := explicitConfigPath("a.yaml"); got != "/env/config.yaml" {
		t.Errorf("env should win, got %q", got)
	}
}

// TestGetCacheStoragePath 验证缓存路径默认值：未配置时落到 exe 同目录
// cache/websearch-cache.db，显式配置优先。
func TestGetCacheStoragePath(t *testing.T) {
	conf := Config{}
	got := conf.GetCacheStoragePath()
	if !strings.Contains(got, "cache") || !strings.HasSuffix(got, "websearch-cache.db") {
		t.Fatalf("default storage path should end with cache/websearch-cache.db, got %q", got)
	}
	conf.Cache.StoragePath = "D:/data/custom.db"
	if got := conf.GetCacheStoragePath(); got != "D:/data/custom.db" {
		t.Fatalf("explicit storage_path must win, got %q", got)
	}
}

func TestCacheEnabled(t *testing.T) {
	tests := []struct {
		name    string
		enabled *bool
		path    string
		want    bool
	}{
		{
			name:    "nil enabled, empty path -> disabled",
			enabled: nil,
			path:    "",
			want:    false,
		},
		{
			name:    "nil enabled, non-empty path -> disabled (v3.5.0 default off)",
			enabled: nil,
			path:    "/tmp/cache.db",
			want:    false,
		},
		{
			name:    "explicit true, non-empty path -> enabled",
			enabled: boolPtr(true),
			path:    "/tmp/cache.db",
			want:    true,
		},
		{
			name:    "explicit true, empty path -> enabled",
			enabled: boolPtr(true),
			path:    "",
			want:    true,
		},
		{
			name:    "explicit false, non-empty path -> disabled",
			enabled: boolPtr(false),
			path:    "/tmp/cache.db",
			want:    false,
		},
		{
			name:    "explicit false, empty path -> disabled",
			enabled: boolPtr(false),
			path:    "",
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conf := Config{
				Cache: CacheConfig{
					Enabled:     tt.enabled,
					StoragePath: tt.path,
				},
			}
			got := conf.CacheEnabled()
			if got != tt.want {
				t.Errorf("CacheEnabled() = %v, want %v (enabled=%v, path=%q)",
					got, tt.want, tt.enabled, tt.path)
			}
		})
	}
}

func TestMinerUEnabled(t *testing.T) {
	tests := []struct {
		name    string
		cfg     PDFParserConfig
		want    bool
		wantOCR bool
	}{
		{"disabled", PDFParserConfig{}, false, false},
		{"enabled only", PDFParserConfig{Enabled: true}, false, false},
		{"token only", PDFParserConfig{MinerUToken: "tok"}, true, false},
		{"ocr only", PDFParserConfig{MinerUOcr: true}, true, true},
		{"token and ocr", PDFParserConfig{MinerUToken: "tok", MinerUOcr: true}, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.MinerUEnabled(); got != tt.want {
				t.Errorf("MinerUEnabled() = %v, want %v", got, tt.want)
			}
			if got := tt.cfg.MinerUOCREnabled(); got != tt.wantOCR {
				t.Errorf("MinerUOCREnabled() = %v, want %v", got, tt.wantOCR)
			}
		})
	}
}

func TestMinerUPageScalingGetters(t *testing.T) {
	// 默认值：上限 600（对齐 MinerU 官方），不分批，预算=上限
	d := PDFParserConfig{}
	if got := d.GetMinerUPageLimit(); got != 600 {
		t.Errorf("GetMinerUPageLimit() = %d, want 600", got)
	}
	if got := d.GetMinerUPageBatchSize(); got != 0 {
		t.Errorf("GetMinerUPageBatchSize() = %d, want 0", got)
	}
	if got := d.GetMinerUPageBudget(); got != 600 {
		t.Errorf("GetMinerUPageBudget() = %d, want 600", got)
	}
	// 显式配置
	c := PDFParserConfig{MinerUPageLimit: 400, MinerUPageBatchSize: 120, MinerUPageBudget: 800}
	if got := c.GetMinerUPageLimit(); got != 400 {
		t.Errorf("limit = %d, want 400", got)
	}
	if got := c.GetMinerUPageBatchSize(); got != 120 {
		t.Errorf("batch = %d, want 120", got)
	}
	if got := c.GetMinerUPageBudget(); got != 800 {
		t.Errorf("budget = %d, want 800", got)
	}
	// 非法值收敛
	bad := PDFParserConfig{MinerUPageBatchSize: 5}
	if got := bad.GetMinerUPageBatchSize(); got != 0 {
		t.Errorf("batch=5 → %d, want 0", got)
	}
	bad.MinerUPageBatchSize = 500
	if got := bad.GetMinerUPageBatchSize(); got != 200 {
		t.Errorf("batch=500 → %d, want 200", got)
	}
}

func TestLlamaParseConfigGetters(t *testing.T) {
	d := LlamaParseConfig{}
	if got := d.GetTier(); got != "cost_effective" {
		t.Errorf("default tier = %q", got)
	}
	if got := d.CreditsPerPage(); got != 3 {
		t.Errorf("default credits/page = %d, want 3", got)
	}
	if got := d.GetMonthlyCredits(); got != 10000 {
		t.Errorf("default monthly credits = %d, want 10000", got)
	}
	if got := d.GetTimeout(); got != 180*time.Second {
		t.Errorf("default timeout = %v", got)
	}
	if got := d.GetMaxWait(); got != 600*time.Second {
		t.Errorf("default max wait = %v", got)
	}

	zero := 0
	unlimited := LlamaParseConfig{MonthlyCredits: &zero}
	if got := unlimited.GetMonthlyCredits(); got != -1 {
		t.Errorf("monthly_credits=0 → %d, want -1", got)
	}
	custom := 3456
	c := LlamaParseConfig{
		Tier:           "fast",
		MonthlyCredits: &custom,
		TimeoutSec:     30,
		MaxWaitSec:     90,
	}
	if got := c.CreditsPerPage(); got != 1 {
		t.Errorf("fast credits/page = %d, want 1", got)
	}
	if got := c.GetMonthlyCredits(); got != 3456 {
		t.Errorf("custom monthly credits = %d", got)
	}
	if got := c.GetTimeout(); got != 30*time.Second || c.GetMaxWait() != 90*time.Second {
		t.Errorf("custom timeouts = %v / %v", c.GetTimeout(), c.GetMaxWait())
	}
}

func TestLlamaParseConfigUnmarshal(t *testing.T) {
	v := viper.New()
	v.SetConfigType("yaml")
	if err := v.ReadConfig(strings.NewReader(`
llamaparse:
  token: test-key
  tier: fast
  monthly_credits: 0
  timeout_sec: 45
  max_wait_sec: 120
`)); err != nil {
		t.Fatal(err)
	}
	var cfg PDFParserConfig
	if err := v.Unmarshal(&cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.LlamaParse.Enabled() || cfg.LlamaParse.MonthlyCredits == nil {
		t.Fatalf("unmarshal lost fields: %+v", cfg.LlamaParse)
	}
	if got := cfg.LlamaParse.GetMonthlyCredits(); got != -1 {
		t.Errorf("monthly_credits=0 → %d, want -1 (unlimited)", got)
	}
	if got := cfg.LlamaParse.CreditsPerPage(); got != 1 {
		t.Errorf("tier fast → %d credits/page, want 1", got)
	}
	if got := cfg.LlamaParse.GetTimeout(); got != 45*time.Second || cfg.LlamaParse.GetMaxWait() != 120*time.Second {
		t.Errorf("timeouts = %v / %v", cfg.LlamaParse.GetTimeout(), cfg.LlamaParse.GetMaxWait())
	}
}

func TestOCRProviderOrder(t *testing.T) {
	t.Setenv("LLAMA_CLOUD_API_KEY", "")
	t.Setenv("LLAMAPARSE_TOKEN", "")
	none := PDFParserConfig{}
	if got := none.OCRProviderOrder(); len(got) != 0 {
		t.Errorf("empty config order = %v", got)
	}
	both := PDFParserConfig{
		MinerUToken: "token",
		LlamaParse:  LlamaParseConfig{Token: "llama"},
	}
	if got := both.OCRProviderOrder(); !slices.Equal(got, []string{"mineru", "llamaparse"}) {
		t.Errorf("default order = %v", got)
	}
	both.OCRProviders = []string{"llamaparse", "mineru", "llama-parse", "unknown"}
	if got := both.OCRProviderOrder(); !slices.Equal(got, []string{"llamaparse", "mineru", "unknown"}) {
		t.Errorf("explicit order = %v", got)
	}
}

// TestClampMaxResults 单页返回条数收敛：<=0 取默认 10，>20 收敛到硬上限 20。
func TestClampMaxResults(t *testing.T) {
	cases := []struct{ in, want int }{
		{0, EverythingMaxResultsDefault},
		{-5, EverythingMaxResultsDefault},
		{1, 1},
		{10, 10},
		{EverythingMaxResultsHardCap, EverythingMaxResultsHardCap},
		{21, EverythingMaxResultsHardCap},
		{200, EverythingMaxResultsHardCap},
	}
	for _, c := range cases {
		if got := ClampMaxResults(c.in); got != c.want {
			t.Errorf("ClampMaxResults(%d) = %d, want %d", c.in, got, c.want)
		}
	}
	if EverythingMaxResultsDefault != 10 {
		t.Errorf("默认单页条数 = %d, want 10", EverythingMaxResultsDefault)
	}
	if EverythingMaxResultsHardCap != 20 {
		t.Errorf("硬上限 = %d, want 20", EverythingMaxResultsHardCap)
	}
}

func TestExampleConfigIsYAML(t *testing.T) {
	if len(ExampleConfig) == 0 {
		t.Fatal("ExampleConfig is empty")
	}
	if !strings.Contains(string(ExampleConfig), "mode:") {
		t.Error("ExampleConfig should contain mode")
	}
}

func TestDefault_HostAndAuthToken(t *testing.T) {
	conf := Default()
	if conf.Host != "127.0.0.1" {
		t.Errorf("Default Host = %q, want 127.0.0.1", conf.Host)
	}
	if conf.AuthToken != "" {
		t.Errorf("Default AuthToken = %q, want empty", conf.AuthToken)
	}
}

func TestLoad_AppliesKnownEnv(t *testing.T) {
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	t.Setenv("TAVILY_SK", "tv-env")
	t.Setenv("BAIDU_SK", "bd-env")
	t.Setenv("MINERU_TOKEN", "mu-env")
	t.Setenv("WEBSEARCH_TOKEN", "ws-token")

	// 精简 yaml：缺 tavily.api_key 等字段，env 必须回填
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("port: 8338\nmode: engine\n"), 0644); err != nil {
		t.Fatal(err)
	}
	conf, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Tavily.APIKey != "tv-env" {
		t.Errorf("Tavily.APIKey = %q, want tv-env (env backfill)", conf.Tavily.APIKey)
	}
	if conf.Baidu.APIKey != "bd-env" {
		t.Errorf("Baidu.APIKey = %q, want bd-env", conf.Baidu.APIKey)
	}
	if conf.PDFParser.MinerUToken != "mu-env" {
		t.Errorf("MinerUToken = %q, want mu-env", conf.PDFParser.MinerUToken)
	}
	if conf.AuthToken != "ws-token" {
		t.Errorf("AuthToken = %q, want ws-token", conf.AuthToken)
	}
	if conf.Host != "127.0.0.1" {
		t.Errorf("Host = %q, want 127.0.0.1 default", conf.Host)
	}
}

func TestLoad_YAMLValueOverriddenByEnv(t *testing.T) {
	viper.Reset()
	t.Setenv("WEBSEARCH_CONFIG", "")
	t.Setenv("TAVILY_SK", "tv-env")

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("tavily:\n  api_key: tv-yaml\n"), 0644); err != nil {
		t.Fatal(err)
	}
	conf, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Tavily.APIKey != "tv-env" {
		t.Errorf("Tavily.APIKey = %q, want tv-env (env wins over yaml)", conf.Tavily.APIKey)
	}
}

func TestEnsureExampleFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	created, err := EnsureExampleFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Error("first call should create the file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "mode:") {
		t.Error("written file should contain mode:")
	}

	// 已存在 → 不覆盖
	modified := []byte("# user edited\nmode: engine\n")
	if err := os.WriteFile(path, modified, 0644); err != nil {
		t.Fatal(err)
	}
	created, err = EnsureExampleFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Error("second call should not create/overwrite")
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(modified) {
		t.Error("existing file content must not be overwritten")
	}
}

// ── apipool 配置：策略 / engines 顺序 / weights 默认值 ─────────────────────

func TestApipoolConfig_GetStrategy(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", "round-robin"},
		{"round-robin", "round-robin"},
		{"priority", "priority"},
		{"weighted", "weighted"},
		{"WEIGHTED", "weighted"},
		{"unknown", "round-robin"},
	}
	for _, tt := range tests {
		c := ApipoolConfig{Strategy: tt.in}
		if got := c.GetStrategy(); got != tt.want {
			t.Errorf("GetStrategy(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestApipoolConfig_GetEngines_DefaultIncludesAnysearch(t *testing.T) {
	got := (ApipoolConfig{}).GetEngines()
	want := []string{"anysearch", "baidu", "tavily", "exa"}
	if len(got) != len(want) {
		t.Fatalf("default engines = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("default engines = %v, want %v", got, want)
		}
	}
	// 显式配置优先
	if got := (ApipoolConfig{Engines: []string{"tavily"}}).GetEngines(); len(got) != 1 || got[0] != "tavily" {
		t.Errorf("explicit engines should win, got %v", got)
	}
}

func TestApipoolConfig_GetEngines_NormalizesWithoutMutatingConfiguration(t *testing.T) {
	original := []string{" TaViLy ", "EXA", " unknown ", "", "tavily"}
	c := ApipoolConfig{Engines: slices.Clone(original)}
	got := c.GetEngines()
	if want := []string{"tavily", "exa", "unknown", "", "tavily"}; !slices.Equal(got, want) {
		t.Fatalf("normalized engines = %v, want %v", got, want)
	}
	if !slices.Equal(c.Engines, original) {
		t.Fatalf("GetEngines mutated configuration: %v", c.Engines)
	}
	got[0] = "changed"
	if !slices.Equal(c.Engines, original) {
		t.Fatalf("GetEngines returned configuration storage: %v", c.Engines)
	}
}

func TestApipoolConfig_GetWeights(t *testing.T) {
	w := ApipoolConfig{}.GetWeights()
	for name, want := range map[string]int{
		"anysearch": 30000,
		"baidu":     1500,
		"tavily":    1200,
		"exa":       1200,
		"doubao":    500,
		"yuanbao":   0,
	} {
		if w[name] != want {
			t.Errorf("default weight[%s] = %d, want %d", name, w[name], want)
		}
	}

	// 用户配置覆盖默认值；未提到的保留默认
	w = ApipoolConfig{Weights: map[string]int{"tavily": 5}}.GetWeights()
	if w["tavily"] != 5 {
		t.Errorf("override weight[tavily] = %d, want 5", w["tavily"])
	}
	if w["anysearch"] != 30000 {
		t.Errorf("non-overridden weight[anysearch] = %d, want 30000", w["anysearch"])
	}
	// 显式 0 表示不参与加权起始选择
	w = ApipoolConfig{Weights: map[string]int{"exa": 0}}.GetWeights()
	if w["exa"] != 0 {
		t.Errorf("explicit zero weight[exa] = %d, want 0", w["exa"])
	}
}

func TestGetMode_Anysearch(t *testing.T) {
	conf := Config{Mode: ModeAnysearch}
	if conf.GetMode() != ModeAnysearch {
		t.Errorf("GetMode() = %q, want %q", conf.GetMode(), ModeAnysearch)
	}
	if !conf.NeedsAPIKey() {
		t.Error("mode=anysearch should require API key")
	}
}

func TestGetMode_Doubao(t *testing.T) {
	conf := Config{Mode: ModeDoubao}
	if conf.GetMode() != ModeDoubao {
		t.Errorf("GetMode() = %q, want %q", conf.GetMode(), ModeDoubao)
	}
	if !conf.NeedsAPIKey() {
		t.Error("mode=doubao should require API key")
	}
}

func TestGetMode_Yuanbao(t *testing.T) {
	conf := Config{Mode: ModeYuanbao}
	if conf.GetMode() != ModeYuanbao {
		t.Errorf("GetMode() = %q, want %q", conf.GetMode(), ModeYuanbao)
	}
	if !conf.NeedsAPIKey() {
		t.Error("mode=yuanbao should require API key")
	}
}

func TestYuanbaoConfig_MonthlyLimit(t *testing.T) {
	if got := (YuanbaoConfig{}).GetMonthlyLimit(); got != 2000 {
		t.Errorf("omitted monthly_limit = %d, want 2000", got)
	}
	zero := 0
	if got := (YuanbaoConfig{MonthlyLimit: &zero}).GetMonthlyLimit(); got != -1 {
		t.Errorf("explicit 0 monthly_limit = %d, want -1 (unlimited)", got)
	}
	custom := 500
	if got := (YuanbaoConfig{MonthlyLimit: &custom}).GetMonthlyLimit(); got != 500 {
		t.Errorf("custom monthly_limit = %d, want 500", got)
	}
	if got := (YuanbaoConfig{APIKey: "k1"}).EffectiveSKList(); len(got) != 1 || got[0] != "k1" {
		t.Errorf("single api_key should become sk_list, got %v", got)
	}
	if got := (YuanbaoConfig{SKList: []string{"k1", "k2"}, APIKey: "k3"}).EffectiveSKList(); len(got) != 2 {
		t.Errorf("sk_list should win over api_key, got %v", got)
	}
}

func TestCleanFetchTotalTimeout(t *testing.T) {
	cases := []struct {
		sec  int
		want time.Duration
	}{
		{0, 20 * time.Second},
		{-1, 20 * time.Second},
		{12, 12 * time.Second},
	}
	for _, tc := range cases {
		if got := (CleanFetchConfig{TotalTimeoutSec: tc.sec}).TotalTimeout(); got != tc.want {
			t.Errorf("TotalTimeoutSec=%d → %v, 期望 %v", tc.sec, got, tc.want)
		}
	}
}

func TestCleanFetchURLTimeout(t *testing.T) {
	cases := []struct {
		sec  int
		want time.Duration
	}{
		{0, 30 * time.Second},
		{-1, 30 * time.Second},
		{10, 10 * time.Second},
	}
	for _, tc := range cases {
		if got := (CleanFetchConfig{TimeoutSec: tc.sec}).URLTimeout(); got != tc.want {
			t.Errorf("TimeoutSec=%d → %v, 期望 %v", tc.sec, got, tc.want)
		}
	}
}

func TestCleanFetchAutoProxyEnabled(t *testing.T) {
	if !(CleanFetchConfig{}).AutoProxyEnabled() {
		t.Fatal("auto_proxy must default to true")
	}
	off := false
	if (CleanFetchConfig{AutoProxy: &off}).AutoProxyEnabled() {
		t.Fatal("explicit auto_proxy=false must disable proxy inheritance")
	}
	on := true
	if !(CleanFetchConfig{AutoProxy: &on}).AutoProxyEnabled() {
		t.Fatal("explicit auto_proxy=true must keep proxy inheritance")
	}
}

func TestDoubaoConfig_EffectiveSKListAndVersion(t *testing.T) {
	if got := (DoubaoConfig{APIKey: "k1"}).EffectiveSKList(); len(got) != 1 || got[0] != "k1" {
		t.Errorf("single api_key should become sk_list, got %v", got)
	}
	if got := (DoubaoConfig{Version: "CUSTOM"}).GetVersion(); got != "custom" {
		t.Errorf("GetVersion(CUSTOM) = %q, want custom", got)
	}
	if got := (DoubaoConfig{Version: "both"}).GetVersion(); got != "global" {
		t.Errorf("GetVersion(both) must fall back to global, got %q", got)
	}
}

func TestAnysearchConfig_EffectiveSKList(t *testing.T) {
	if got := (AnysearchConfig{APIKey: "k1"}).EffectiveSKList(); len(got) != 1 || got[0] != "k1" {
		t.Errorf("single api_key should become sk_list, got %v", got)
	}
	if got := (AnysearchConfig{SKList: []string{"k1", "k2"}}).EffectiveSKList(); len(got) != 2 {
		t.Errorf("sk_list should win over api_key, got %v", got)
	}
	if got := (AnysearchConfig{}).EffectiveSKList(); got != nil {
		t.Errorf("empty config should return nil, got %v", got)
	}
}

func TestDefault_AppliesYuanbaoEnv(t *testing.T) {
	t.Setenv("TENCENTCLOUD_WSA_APIKEY", "sk-test")
	conf := Default()
	if conf.Yuanbao.APIKey != "sk-test" {
		t.Errorf("Yuanbao.APIKey = %q, want sk-test", conf.Yuanbao.APIKey)
	}
}

func TestDefault_AppliesAnysearchEnv(t *testing.T) {
	t.Setenv("ANYSEARCH_API_KEY", "as-test")
	conf := Default()
	if conf.Anysearch.APIKey != "as-test" {
		t.Errorf("Anysearch.APIKey = %q, want as-test", conf.Anysearch.APIKey)
	}
}

func TestDefault_AppliesDoubaoEnv(t *testing.T) {
	t.Setenv("DOUBAO_SEARCH_API_KEY", "doubao-test")
	conf := Default()
	if conf.Doubao.APIKey != "doubao-test" {
		t.Errorf("Doubao.APIKey = %q, want doubao-test", conf.Doubao.APIKey)
	}

	t.Setenv("DOUBAO_SEARCH_API_KEY", "")
	t.Setenv("ASK_ECHO_SEARCH_INFINITY_API_KEY", "official-test")
	conf = Default()
	if conf.Doubao.APIKey != "official-test" {
		t.Errorf("Doubao.APIKey from official env = %q, want official-test", conf.Doubao.APIKey)
	}
}

func TestOffTopicGuardMode(t *testing.T) {
	// 零值（省略）与非法值 = shadow（P1-7 回查处置：默认只记录不丢弃）
	for _, in := range []string{"", "shadow", "Shadow", "wrong"} {
		if got := (SmartSearchConfig{OffTopicGuard: in}).OffTopicGuardMode(); got != OffTopicGuardShadow {
			t.Errorf("OffTopicGuardMode(%q) = %q, want shadow", in, got)
		}
	}
	if got := (SmartSearchConfig{OffTopicGuard: OffTopicGuardEnforce}).OffTopicGuardMode(); got != OffTopicGuardEnforce {
		t.Errorf("OffTopicGuardMode(enforce) = %q, want enforce", got)
	}
	if got := (SmartSearchConfig{OffTopicGuard: OffTopicGuardOff}).OffTopicGuardMode(); got != OffTopicGuardOff {
		t.Errorf("OffTopicGuardMode(off) = %q, want off", got)
	}
}

func TestInlineMaxCharsOrDefault(t *testing.T) {
	if limit, enabled := (SmartSearchConfig{}).InlineMaxCharsOrDefault(); !enabled || limit != defaultInlineMaxChars {
		t.Errorf("零值应取默认 %d，got limit=%d enabled=%v", defaultInlineMaxChars, limit, enabled)
	}
	if limit, enabled := (SmartSearchConfig{InlineMaxChars: 1024}).InlineMaxCharsOrDefault(); !enabled || limit != 1024 {
		t.Errorf("正数应原样生效，got limit=%d enabled=%v", limit, enabled)
	}
	if _, enabled := (SmartSearchConfig{InlineMaxChars: -1}).InlineMaxCharsOrDefault(); enabled {
		t.Error("负数应禁用落盘")
	}
}

// TestSQLiteMaxOpenConns 连接池上限：0/负值原样返回（由各库按自身默认解析），
// 超过硬顶按硬顶截断，中间值原样透传。
func TestSQLiteMaxOpenConns(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   int
		want int
	}{
		{"zero_keeps_package_default", 0, 0},
		{"negative_keeps_package_default", -5, 0},
		{"passthrough", 4, 4},
		{"clamped_to_ceiling", maxSQLiteOpenConns + 100, maxSQLiteOpenConns},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (CacheConfig{MaxOpenConns: tc.in}).GetMaxOpenConns(); got != tc.want {
				t.Errorf("cache: %d → %d, want %d", tc.in, got, tc.want)
			}
			if got := (SearchHistoryConfig{MaxOpenConns: tc.in}).GetMaxOpenConns(); got != tc.want {
				t.Errorf("search_history: %d → %d, want %d", tc.in, got, tc.want)
			}
			if got := (DashboardConfig{MaxOpenConns: tc.in}).GetMaxOpenConns(); got != tc.want {
				t.Errorf("dashboard: %d → %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestExampleConfigForPreset(t *testing.T) {
	free, err := ExampleConfigForPreset("")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ReplaceAll(string(free), "\r\n", "\n"), "\nmode: mcphub\n") {
		t.Fatal("default preset should use mcphub")
	}
	for _, tc := range []struct {
		preset   string
		contains []string
	}{
		{"cn-free", []string{"\nmode: mcphub\n"}},
		{"local", []string{"\nmode: engine\n"}},
		{"apipool", []string{"\nmode: apipool\n"}},
		{"academic", []string{"\nnetwork: international\n", "disable_semantic_scholar: false", "disable_google_scholar: false"}},
	} {
		got, err := ExampleConfigForPreset(tc.preset)
		if err != nil {
			t.Fatalf("preset %q: %v", tc.preset, err)
		}
		normalized := strings.ReplaceAll(string(got), "\r\n", "\n")
		for _, needle := range tc.contains {
			if !strings.Contains(normalized, needle) {
				t.Errorf("preset %q missing %q", tc.preset, needle)
			}
		}
	}
	if _, err := ExampleConfigForPreset("nope"); !errors.Is(err, ErrUnknownConfigPreset) {
		t.Fatalf("unknown preset error = %v", err)
	}
}

func TestEnsurePresetFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	created, err := EnsurePresetFile(path, "apipool")
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ReplaceAll(string(data), "\r\n", "\n"), "\nmode: apipool\n") {
		t.Fatal("preset content missing mode: apipool")
	}
}
