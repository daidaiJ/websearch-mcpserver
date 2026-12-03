// Package doctor provides offline configuration validation and optional
// connectivity checks for the CLI. Both entry points are expected to run with
// a broken or missing config file: load errors become report entries instead
// of early exits.
package doctor

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/fetch/everything"
	"websearch/pkg/fetch/pdfium"
	"websearch/pkg/i18n"

	"go.yaml.in/yaml/v3"
)

// Level is the severity of one check result.
type Level string

const (
	OK      Level = "ok"
	Warning Level = "warn"
	Error   Level = "error"
)

// Result is one user-visible check result. Check is a stable machine-readable
// identifier; Message is localized and never contains credential values.
type Result struct {
	Check   string `json:"check"`
	Status  Level  `json:"status"`
	Message string `json:"message"`
}

// Report aggregates check results and severity counts.
type Report struct {
	Command  string   `json:"command,omitempty"`
	OK       int      `json:"ok"`
	Warnings int      `json:"warnings"`
	Errors   int      `json:"errors"`
	Results  []Result `json:"results"`
}

// Add appends a result and updates the counters.
func (r *Report) Add(check string, level Level, message string) {
	if r.Results == nil {
		r.Results = make([]Result, 0, 16)
	}
	r.Results = append(r.Results, Result{Check: check, Status: level, Message: message})
	switch level {
	case OK:
		r.OK++
	case Warning:
		r.Warnings++
	default:
		r.Errors++
	}
}

// Options controls optional network checks and test injection.
type Options struct {
	Online      bool
	Timeout     time.Duration
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)
}

func (o Options) timeout() time.Duration {
	if o.Timeout <= 0 {
		return 5 * time.Second
	}
	return o.Timeout
}

func (o Options) dial(ctx context.Context, network, address string) (net.Conn, error) {
	if o.DialContext != nil {
		return o.DialContext(ctx, network, address)
	}
	d := net.Dialer{Timeout: o.timeout()}
	return d.DialContext(ctx, network, address)
}

// Check validates conf and optionally probes local dependencies.
//
// configPath is the file that was actually loaded (empty when the process runs
// on in-memory defaults). loadErr is the error returned by config.Load; when it
// is non-nil the report contains that error and no config-dependent checks run.
func Check(conf *config.Config, configPath string, loadErr error, opts Options) Report {
	report := Report{Results: make([]Result, 0, 24)}
	if loadErr != nil {
		report.Add("config.load", Error, i18n.T("cli.check.config_load_error", "Err", loadErr.Error()))
		return report
	}
	if conf == nil {
		report.Add("config.load", Error, i18n.T("cli.check.config_missing"))
		return report
	}

	c := &checker{conf: *conf, report: &report, opts: opts}
	c.proxy = conf.Proxy.GetProxyEndpoint()
	c.checkFile(configPath)
	c.checkOverlay(configPath)
	c.checkMode()
	c.checkBasics()
	c.checkProxy()
	c.checkSources()
	c.checkStorage()
	c.checkPDF()
	c.checkDashboard()
	c.checkQuotas()
	if opts.Online {
		c.checkOnline()
	}
	return report
}

type checker struct {
	conf   config.Config
	report *Report
	opts   Options
	proxy  string
	mode   string
}

func (c *checker) add(check string, level Level, message string) {
	c.report.Add(check, level, message)
}

func (c *checker) checkFile(path string) {
	if strings.TrimSpace(path) == "" {
		c.add("config.file", Warning, i18n.T("cli.check.config_default"))
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		c.add("config.file", Error, i18n.T("cli.check.config_file_error", "Path", path, "Err", statErr(err)))
		return
	}
	c.add("config.file", OK, i18n.T("cli.check.config_file", "Path", path))

	keys, err := UnknownKeys(path)
	if err != nil {
		c.add("config.unknown_key", Warning, i18n.T("cli.check.config_unknown_scan_failed", "Err", err.Error()))
		return
	}
	if len(keys) > 0 {
		c.add("config.unknown_key", Warning, i18n.T("cli.check.config_unknown_keys", "Keys", strings.Join(keys, ", ")))
	}
}

func statErr(err error) string {
	if err == nil {
		return i18n.T("cli.check.not_regular_file")
	}
	return err.Error()
}

func (c *checker) checkOverlay(mainPath string) {
	if strings.TrimSpace(mainPath) == "" {
		return
	}
	path := config.DashboardOverlayPath(&c.conf)
	if strings.TrimSpace(path) == "" {
		return
	}
	if _, err := os.Stat(path); err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		c.add("config.overlay", Error, i18n.T("cli.check.config_overlay_error", "Path", path, "Err", err.Error()))
		return
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		c.add("config.overlay", Error, i18n.T("cli.check.config_overlay_error", "Path", path, "Err", err.Error()))
		return
	}
	keys, err := unknownKeysFromMap(raw, reflect.TypeOf(config.Config{}))
	if err != nil {
		c.add("config.overlay", Warning, i18n.T("cli.check.config_unknown_scan_failed", "Err", err.Error()))
		return
	}
	if len(keys) > 0 {
		c.add("config.overlay", Warning, i18n.T("cli.check.config_unknown_keys", "Keys", strings.Join(keys, ", ")))
	}
}

func (c *checker) checkMode() {
	raw := strings.ToLower(strings.TrimSpace(c.conf.Mode))
	switch {
	case raw == "":
		c.mode = c.conf.GetMode()
		c.add("config.mode", Warning, i18n.T("cli.check.mode_empty", "Mode", c.mode))
	case knownMode(raw):
		c.mode = c.conf.GetMode()
		c.add("config.mode", OK, i18n.T("cli.check.mode", "Mode", c.mode))
	default:
		c.add("config.mode", Error, i18n.T("cli.check.mode_unknown", "Mode", c.conf.Mode))
	}
}

func knownMode(raw string) bool {
	switch raw {
	case config.ModeBaidu, config.ModeApipool, config.ModeTavily, config.ModeExa,
		config.ModeAnysearch, config.ModeDoubao, config.ModeYuanbao, config.ModeFirecrawl,
		config.ModeYoucom, config.ModeHybrid, "hybird", config.ModeEngine, config.ModeMCPHub:
		return true
	default:
		return false
	}
}

func (c *checker) checkBasics() {
	if c.conf.Port < 1 || c.conf.Port > 65535 {
		c.add("config.port", Error, i18n.T("cli.check.port_invalid", "Port", c.conf.Port))
	}
	host := strings.TrimSpace(c.conf.Host)
	if host == "" {
		c.add("config.host", Warning, i18n.T("cli.check.host_empty"))
	} else if net.ParseIP(strings.Trim(host, "[]")) == nil && !strings.EqualFold(host, "localhost") {
		c.add("config.host", Warning, i18n.T("cli.check.host_warn", "Host", host))
	}
	if isWildcardHost(host) && strings.TrimSpace(c.conf.AuthToken) == "" {
		c.add("config.auth", Warning, i18n.T("cli.check.auth_missing", "Host", host))
	}
	if c.conf.UpstreamTimeoutSec < 0 {
		c.add("config.timeout", Warning, i18n.T("cli.check.timeout_negative", "Value", c.conf.UpstreamTimeoutSec))
	}
	if c.conf.RateLimit.PerSec < 0 || c.conf.RateLimit.PerMin < 0 {
		c.add("config.rate_limit", Warning, i18n.T("cli.check.rate_limit_negative"))
	}
	if raw := strings.ToLower(strings.TrimSpace(c.conf.LogLevel)); raw != "" && !oneOf(raw, "debug", "info", "warn", "error") {
		c.add("config.log_level", Warning, i18n.T("cli.check.log_level_unknown", "Value", c.conf.LogLevel))
	}
	if raw := strings.ToLower(strings.TrimSpace(c.conf.Network)); raw != "" && !oneOf(raw, "china", "international", "intl") {
		c.add("config.network", Warning, i18n.T("cli.check.network_unknown", "Value", c.conf.Network))
	}
	if raw := strings.ToLower(strings.TrimSpace(c.conf.Memory.Mode)); raw != "" && !oneOf(raw, "off", "balanced", "aggressive") {
		c.add("config.memory", Warning, i18n.T("cli.check.memory_unknown", "Value", c.conf.Memory.Mode))
	}
	if c.conf.SmartSearch.MMR.Lambda < 0 || c.conf.SmartSearch.MMR.Lambda > 1 {
		c.add("config.mmr", Warning, i18n.T("cli.check.mmr_lambda", "Value", c.conf.SmartSearch.MMR.Lambda))
	}
	if c.conf.Cache.Enabled != nil && *c.conf.Cache.Enabled && c.conf.Cache.CleanupInterval > 360 {
		c.add("config.cache", Warning, i18n.T("cli.check.cache_cleanup", "Value", c.conf.Cache.CleanupInterval))
	}

	llmSet := c.conf.LLM.BaseURL != "" || c.conf.LLM.APIKey != "" || c.conf.LLM.ModelId != ""
	if llmSet && !c.conf.LLMEnabled() {
		c.add("config.llm", Warning, i18n.T("cli.check.llm_partial"))
	}
	checkURL := func(check, raw string) bool {
		if strings.TrimSpace(raw) == "" {
			return true
		}
		if err := parseHTTPURL(raw); err != nil {
			c.add(check, Error, i18n.T("cli.check.url_invalid", "URL", raw, "Err", err.Error()))
			return false
		}
		return true
	}
	checkURL("config.llm_url", c.conf.LLM.BaseURL)
	checkURL("config.jina_url", c.conf.Jina.BaseURL)
	checkURL("config.everything_url", c.conf.Everything.URL)
}

func (c *checker) checkProxy() {
	setting := c.conf.Proxy.EnabledSetting()
	if setting != nil && !*setting {
		c.proxy = ""
		c.add("config.proxy", OK, i18n.T("cli.check.proxy_disabled"))
		return
	}
	if strings.TrimSpace(c.proxy) == "" {
		c.add("config.proxy", OK, i18n.T("cli.check.proxy_none"))
		return
	}
	u, err := parseProxyURL(c.proxy)
	if err != nil {
		c.add("config.proxy", Error, i18n.T("cli.check.proxy_invalid", "Endpoint", c.proxy, "Err", err.Error()))
		return
	}
	c.add("config.proxy", OK, i18n.T("cli.check.proxy_detected", "Endpoint", c.proxy))
	if !c.opts.Online {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.opts.timeout())
	defer cancel()
	conn, err := c.opts.dial(ctx, "tcp", proxyAddress(u))
	if err != nil {
		level := Warning
		if setting != nil && *setting {
			level = Error
		}
		c.add("config.proxy.online", level, i18n.T("cli.check.proxy_unreachable", "Endpoint", c.proxy, "Err", err.Error()))
		return
	}
	_ = conn.Close()
	c.add("config.proxy.online", OK, i18n.T("cli.check.proxy_reachable", "Endpoint", c.proxy))
}

func (c *checker) checkSources() {
	web := webSources(c.conf)
	api := activeAPISources(c.conf)

	switch c.mode {
	case config.ModeEngine:
		if len(web) == 0 {
			c.add("config.sources.web", Error, i18n.T("cli.check.web_sources_none"))
		} else {
			c.add("config.sources.web", OK, i18n.T("cli.check.web_sources", "Sources", strings.Join(web, ", ")))
		}
	case config.ModeHybrid:
		if len(web)+len(api) == 0 {
			c.add("config.sources", Error, i18n.T("cli.check.sources_none"))
		} else {
			c.add("config.sources", OK, i18n.T("cli.check.sources", "Web", joinOrDash(web), "API", joinOrDash(api)))
		}
	case config.ModeApipool:
		c.checkApipool()
	case config.ModeMCPHub:
		c.add("config.sources", OK, i18n.T("cli.check.mode_keyless", "Mode", config.ModeMCPHub))
	default:
		c.checkSingleMode()
	}

	c.checkProxyDependencies(web)
	c.checkAcademic()
}

func (c *checker) checkSingleMode() {
	switch c.mode {
	case config.ModeAnysearch, config.ModeFirecrawl:
		c.add("config.sources", OK, i18n.T("cli.check.mode_keyless", "Mode", c.mode))
	case config.ModeYoucom:
		if c.conf.YouCom.RequiresProxy() && strings.TrimSpace(c.proxy) == "" {
			c.add("config.sources", Error, i18n.T("cli.check.proxy_required", "Source", c.mode))
			return
		}
		c.add("config.sources", OK, i18n.T("cli.check.mode_keyless", "Mode", c.mode))
	case config.ModeBaidu:
		if len(c.conf.Baidu.EffectiveSKList()) > 0 {
			c.add("config.sources", OK, i18n.T("cli.check.mode_key_ready", "Mode", c.mode, "Provider", "baidu"))
			return
		}
		c.missingKey("baidu", config.ModeBaidu)
	case config.ModeTavily:
		c.keyOrFallback(config.ModeTavily, "tavily", c.conf.Tavily.EffectiveSKList())
	case config.ModeExa:
		c.keyOrFallback(config.ModeExa, "exa", c.conf.Exa.EffectiveSKList())
	case config.ModeDoubao:
		c.keyOrFallback(config.ModeDoubao, "doubao", c.conf.Doubao.EffectiveSKList())
	case config.ModeYuanbao:
		c.keyOrFallback(config.ModeYuanbao, "yuanbao", c.conf.Yuanbao.EffectiveSKList())
	}
}

func (c *checker) keyOrFallback(mode, provider string, keys []string) {
	if len(keys) > 0 {
		c.add("config.sources", OK, i18n.T("cli.check.mode_key_ready", "Mode", mode, "Provider", provider))
		return
	}
	c.missingKey(provider, mode)
}

func (c *checker) missingKey(provider, mode string) {
	if c.fallbackAvailable() {
		c.add("config.sources", Warning, i18n.T("cli.check.mode_fallback", "Mode", mode, "Provider", provider))
		return
	}
	c.add("config.sources", Error, i18n.T("cli.check.mode_key_missing", "Mode", mode, "Provider", provider))
}

func (c *checker) fallbackAvailable() bool {
	return c.conf.Bing.Enabled || c.conf.Baidu.WebEnabled
}

func (c *checker) checkApipool() {
	known := map[string]bool{
		"anysearch": true, "baidu": true, "tavily": true, "exa": true,
		"doubao": true, "yuanbao": true, "tinyfish": true, "keenable": true,
		"firecrawl": true, "youcom": true, "mcphub": true,
	}
	count := 0
	for _, name := range c.conf.Apipool.GetEngines() {
		if !known[name] {
			c.add("config.apipool", Error, i18n.T("cli.check.apipool_unknown", "Name", name))
			continue
		}
		if !c.conf.APISourceEnabled(name) {
			continue
		}
		if apipoolProviderAvailable(c.conf, name) {
			count++
		}
	}
	if c.conf.Baidu.WebEnabled {
		count++
	}
	if c.conf.Apipool.MCPHubFallback && c.conf.MCPHub.IsEnabled() {
		count++
	}
	if count == 0 {
		c.add("config.apipool", Error, i18n.T("cli.check.apipool_empty"))
	} else {
		c.add("config.apipool", OK, i18n.T("cli.check.apipool_ready", "Count", count))
	}
	if raw := strings.ToLower(strings.TrimSpace(c.conf.Apipool.Strategy)); raw != "" && !oneOf(raw, "round-robin", "priority", "weighted") {
		c.add("config.apipool_strategy", Warning, i18n.T("cli.check.apipool_strategy", "Value", c.conf.Apipool.Strategy))
	}
	for name, weight := range c.conf.Apipool.Weights {
		if weight < 0 {
			c.add("config.apipool_weight", Warning, i18n.T("cli.check.apipool_weight", "Name", name, "Value", weight))
		}
	}
}

func apipoolProviderAvailable(conf config.Config, name string) bool {
	switch name {
	case "anysearch", "keenable", "firecrawl", "youcom":
		return true
	case "baidu":
		return len(conf.Baidu.EffectiveSKList()) > 0
	case "tavily":
		return len(conf.Tavily.EffectiveSKList()) > 0
	case "exa":
		return len(conf.Exa.EffectiveSKList()) > 0
	case "doubao":
		return len(conf.Doubao.EffectiveSKList()) > 0
	case "yuanbao":
		return len(conf.Yuanbao.EffectiveSKList()) > 0
	case "tinyfish":
		return len(conf.TinyFish.EffectiveSKList()) > 0
	case "mcphub":
		return conf.MCPHub.IsEnabled()
	default:
		return false
	}
}

func (c *checker) checkProxyDependencies(web []string) {
	if strings.TrimSpace(c.proxy) != "" {
		return
	}
	need := make([]string, 0, 3)
	for _, name := range web {
		switch name {
		case "duckduckgo", "wikipedia", "googlenews":
			need = append(need, name)
		}
	}
	if c.mode == config.ModeHybrid && contains(activeAPISources(c.conf), "youcom") && c.conf.YouCom.RequiresProxy() {
		need = append(need, "youcom")
	}
	if c.mode == config.ModeApipool && contains(c.conf.Apipool.GetEngines(), "youcom") && c.conf.YouCom.RequiresProxy() {
		need = append(need, "youcom")
	}
	if len(need) > 0 {
		c.add("config.proxy_required", Warning, i18n.T("cli.check.proxy_required", "Source", strings.Join(need, ", ")))
	}
}

func (c *checker) checkAcademic() {
	if !c.conf.Academic.Enabled {
		return
	}
	count := 9 - countTrue(
		c.conf.Academic.DisableArxiv,
		c.conf.Academic.DisableCrossref,
		c.conf.Academic.DisableOpenAlex,
		c.conf.Academic.DisableSemanticScholar,
		c.conf.Academic.DisablePubMed,
		c.conf.Academic.DisableGoogleScholar,
		c.conf.Academic.DisableEuropePMC,
		c.conf.Academic.DisableDBLP,
		c.conf.Academic.DisableDOAJ,
	)
	if count == 0 {
		c.add("config.academic", Error, i18n.T("cli.check.academic_none"))
		return
	}
	c.add("config.academic", OK, i18n.T("cli.check.academic_ready", "Count", count))
}

func (c *checker) checkStorage() {
	if c.conf.CacheEnabled() {
		c.storage("cache", c.conf.GetCacheStoragePath())
	}
	if c.conf.SearchHistoryEnabled() {
		c.storage("history", c.conf.GetSearchHistoryStoragePath())
	}
	if c.conf.Dashboard.Enabled || c.conf.Dashboard.Quotas.HasSearchEnforcement() {
		c.storage("dashboard", c.conf.GetDashboardStoragePath())
	}
	if c.conf.PDFParser.LlamaParse.Enabled() {
		c.storage("llamaparse", c.conf.PDFParser.LlamaParse.GetStatePath())
	}
	if len(c.conf.Yuanbao.EffectiveSKList()) > 0 {
		c.storage("yuanbao", c.conf.GetYuanbaoStatePath())
	}
}

func (c *checker) storage(name, path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	check := "config.storage." + name
	dir := filepath.Dir(path)
	if err := writableDir(dir); err != nil {
		c.add(check, Error, i18n.T("cli.check.storage_unwritable", "Path", dir, "Err", err.Error()))
		return
	}
	c.add(check, OK, i18n.T("cli.check.storage_writable", "Path", dir))
}

func (c *checker) checkPDF() {
	order := c.conf.PDFParser.OCRProviderOrder()
	for _, name := range order {
		if name != "mineru" && name != "llamaparse" {
			c.add("config.pdf.ocr", Warning, i18n.T("cli.check.ocr_unknown", "Name", name))
		}
	}
	llama := c.conf.PDFParser.LlamaParse
	if contains(order, "llamaparse") && !llama.Enabled() {
		c.add("config.pdf.llamaparse", Warning, i18n.T("cli.check.llamaparse_no_token"))
	}
	if llama.Enabled() {
		if llama.GetMonthlyCredits() < 0 {
			c.add("config.pdf.llamaparse", Warning, i18n.T("cli.check.llamaparse_unlimited"))
		}
		if raw := strings.ToLower(strings.TrimSpace(llama.Tier)); raw != "" && !oneOf(raw,
			"fast", "cost_effective", "cost-effective", "costeffective",
			"agentic", "agentic_plus", "agentic-plus", "agenticplus") {
			c.add("config.pdf.llamaparse_tier", Warning, i18n.T("cli.check.llamaparse_tier", "Tier", llama.Tier))
		}
	}

	pdfiumCfg := c.conf.PDFParser.PDFium
	if pdfiumCfg.Explicit() && pdfiumCfg.Enabled != nil && !*pdfiumCfg.Enabled {
		return
	}
	path := pdfium.ResolvePath(pdfiumCfg.Path, pdfium.SearchDirs(config.ExeBaseDir(), config.GetConfigDir()))
	info, err := os.Stat(path)
	present := err == nil && !info.IsDir()
	switch {
	case present:
		c.add("config.pdf.pdfium", OK, i18n.T("cli.check.pdfium_present", "Path", path))
	case pdfiumCfg.Explicit():
		c.add("config.pdf.pdfium", Error, i18n.T("cli.check.pdfium_missing", "Path", path))
	}
}

func (c *checker) checkDashboard() {
	if _, err := c.conf.Dashboard.ParseAllowedNetworks(); err != nil {
		c.add("config.dashboard.networks", Error, i18n.T("cli.check.dashboard_networks", "Err", err.Error()))
	}
	if _, err := c.conf.Dashboard.ParseWriteAllowedNetworks(); err != nil {
		c.add("config.dashboard.write_networks", Error, i18n.T("cli.check.dashboard_write_networks", "Err", err.Error()))
	}
	if c.conf.Dashboard.Enabled && !c.conf.Dashboard.AdminPasswordConfigured() {
		c.add("config.dashboard.password", Warning, i18n.T("cli.check.dashboard_password"))
	}
	if c.conf.Dashboard.UI.IsEnabled() {
		if dir := c.conf.GetDashboardUIDir(); dir != "" {
			info, err := os.Stat(dir)
			switch {
			case err != nil || !info.IsDir():
				c.add("config.dashboard.ui", Error, i18n.T("cli.check.dashboard_ui_dir", "Path", dir))
			case !fileExists(filepath.Join(dir, "index.html")):
				c.add("config.dashboard.ui", Error, i18n.T("cli.check.dashboard_ui_index", "Path", filepath.Join(dir, "index.html")))
			default:
				c.add("config.dashboard.ui", OK, i18n.T("cli.check.dashboard_ui_ready", "Path", dir))
			}
		}
	}
	c.checkBrandFile("config.dashboard.logo", c.conf.Dashboard.Brand.Logo)
	c.checkBrandFile("config.dashboard.icon", c.conf.Dashboard.Brand.Icon)
}

func (c *checker) checkBrandFile(check, raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		if err := parseHTTPURL(raw); err != nil {
			c.add(check, Warning, i18n.T("cli.check.url_invalid", "URL", raw, "Err", err.Error()))
		}
		return
	}
	path := raw
	if !filepath.IsAbs(path) {
		if file := config.GetConfigFile(); file != "" {
			path = filepath.Join(filepath.Dir(file), path)
		} else if dir := config.GetConfigDir(); dir != "" {
			path = filepath.Join(dir, path)
		}
	}
	if !fileExists(path) {
		c.add(check, Warning, i18n.T("cli.check.brand_file_missing", "Path", path))
	}
}

func (c *checker) checkQuotas() {
	raw := strings.ToLower(strings.TrimSpace(c.conf.Dashboard.Quotas.Reset))
	if raw != "" && !oneOf(raw, "monthly", "weekly", "daily", "none") {
		c.add("config.quotas", Warning, i18n.T("cli.check.quota_reset", "Value", c.conf.Dashboard.Quotas.Reset))
	}
	if c.conf.Dashboard.Quotas.ResetDay != 0 && (c.conf.Dashboard.Quotas.ResetDay < 1 || c.conf.Dashboard.Quotas.ResetDay > 28) {
		c.add("config.quotas", Warning, i18n.T("cli.check.quota_reset_day", "Value", c.conf.Dashboard.Quotas.ResetDay))
	}
	known := map[string]bool{}
	for _, name := range config.QuotaSearchProviders() {
		known[name] = true
	}
	for _, name := range c.conf.Dashboard.Quotas.EnforceProviders {
		if !known[strings.ToLower(strings.TrimSpace(name))] {
			c.add("config.quotas", Warning, i18n.T("cli.check.quota_provider", "Name", name))
		}
	}
	for name, limit := range c.conf.Dashboard.Quotas.Limits {
		if limit < 0 {
			c.add("config.quotas", Warning, i18n.T("cli.check.quota_limit", "Name", name, "Value", limit))
		}
	}
}

func (c *checker) checkOnline() {
	c.checkEverything()
	c.checkService()
}

func (c *checker) checkEverything() {
	raw := strings.TrimSpace(c.conf.Everything.URL)
	// The Windows default is injected by the loader; absent Everything is an
	// optional feature, not a configuration problem. Probe only explicit URLs.
	if raw == "" || raw == "http://127.0.0.1:4180" {
		return
	}
	if err := parseHTTPURL(raw); err != nil {
		return
	}
	client := everything.New(raw, c.conf.Everything.Username, c.conf.Everything.Password, c.opts.timeout())
	ctx, cancel := context.WithTimeout(context.Background(), c.opts.timeout())
	defer cancel()
	if err := client.Probe(ctx); err != nil {
		c.add("config.everything.online", Warning, i18n.T("cli.check.everything_unreachable", "URL", raw, "Err", err.Error()))
		return
	}
	c.add("config.everything.online", OK, i18n.T("cli.check.everything_reachable", "URL", raw))
}

func (c *checker) checkService() {
	if c.conf.Port < 1 || c.conf.Port > 65535 {
		return
	}
	host := strings.TrimSpace(c.conf.Host)
	if host == "" || isWildcardHost(host) {
		host = "127.0.0.1"
	}
	addr := net.JoinHostPort(host, strconv.Itoa(c.conf.Port))
	url := "http://" + addr + "/__admin/health"
	client := &http.Client{
		Timeout:   minDuration(c.opts.timeout(), 2*time.Second),
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Get(url)
	if err == nil {
		_ = resp.Body.Close()
		c.add("config.service", OK, i18n.T("cli.check.service_running", "URL", url))
		return
	}
	ln, listenErr := net.Listen("tcp", addr)
	if listenErr == nil {
		_ = ln.Close()
		c.add("config.service", OK, i18n.T("cli.check.service_port_free", "Port", c.conf.Port))
		return
	}
	c.add("config.service", Warning, i18n.T("cli.check.service_port_busy", "Port", c.conf.Port, "Err", listenErr.Error()))
}

// UnknownKeys returns configuration keys present in path but absent from the
// config schema. Map keys are treated as values, not schema keys.
func UnknownKeys(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return unknownKeysFromMap(raw, reflect.TypeOf(config.Config{}))
}

func unknownKeysFromMap(raw map[string]any, typ reflect.Type) ([]string, error) {
	out := make([]string, 0)
	walkSchema(typ, raw, "", &out)
	sort.Strings(out)
	return out, nil
}

func walkSchema(typ reflect.Type, value any, prefix string, out *[]string) {
	typ = derefType(typ)
	if typ == nil {
		return
	}
	switch typ.Kind() {
	case reflect.Struct:
		obj, ok := value.(map[string]any)
		if !ok {
			return
		}
		fields := make(map[string]reflect.Type, typ.NumField())
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			if field.PkgPath != "" {
				continue
			}
			tag := field.Tag.Get("mapstructure")
			if tag == "" || tag == "-" {
				continue
			}
			name := strings.ToLower(strings.Split(tag, ",")[0])
			if name != "" {
				fields[name] = field.Type
			}
		}
		for key, val := range obj {
			child, ok := fields[strings.ToLower(key)]
			if !ok {
				*out = append(*out, joinKey(prefix, key))
				continue
			}
			walkSchema(child, val, joinKey(prefix, key), out)
		}
	case reflect.Map:
		if typ.Key().Kind() != reflect.String {
			return
		}
		obj, ok := value.(map[string]any)
		if !ok {
			return
		}
		for key, val := range obj {
			walkSchema(typ.Elem(), val, joinKey(prefix, key), out)
		}
	case reflect.Slice, reflect.Array:
		list, ok := value.([]any)
		if !ok {
			return
		}
		for i, val := range list {
			walkSchema(typ.Elem(), val, fmt.Sprintf("%s[%d]", prefix, i), out)
		}
	}
}

func derefType(typ reflect.Type) reflect.Type {
	for typ != nil && (typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Interface) {
		typ = typ.Elem()
	}
	return typ
}

func joinKey(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

func webSources(conf config.Config) []string {
	var out []string
	add := func(name string, enabled bool) {
		if enabled {
			out = append(out, name)
		}
	}
	add("baidu_web", conf.Baidu.WebEnabled)
	add("so360", conf.So360.Enabled)
	add("sogou", conf.Sogou.Enabled)
	add("mojeek", conf.Mojeek.Enabled)
	add("wikipedia", conf.Wikipedia.Enabled)
	add("googlenews", conf.GoogleNews.Enabled)
	add("github", conf.GitHub.Enabled)
	add("bing", conf.Bing.Enabled)
	add("google", conf.Google.Enabled)
	add("duckduckgo", conf.DuckDuckGo.Enabled)
	return out
}

func activeAPISources(conf config.Config) []string {
	var out []string
	add := func(name string, enabled bool) {
		if enabled && conf.APISourceEnabled(name) {
			out = append(out, name)
		}
	}
	add("anysearch", true)
	add("baidu", len(conf.Baidu.EffectiveSKList()) > 0)
	add("tavily", len(conf.Tavily.EffectiveSKList()) > 0)
	add("exa", len(conf.Exa.EffectiveSKList()) > 0)
	add("doubao", len(conf.Doubao.EffectiveSKList()) > 0)
	add("yuanbao", len(conf.Yuanbao.EffectiveSKList()) > 0)
	add("tinyfish", len(conf.TinyFish.EffectiveSKList()) > 0)
	add("keenable", len(conf.Keenable.EffectiveSKList()) > 0 || conf.Keenable.PublicTierOptedIn())
	add("firecrawl", len(conf.Firecrawl.EffectiveSKList()) > 0 || conf.Firecrawl.PublicTierOptedIn())
	add("youcom", len(conf.YouCom.EffectiveSKList()) > 0 || conf.YouCom.PublicTierOptedIn())
	return out
}

func parseProxyURL(raw string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("empty proxy endpoint")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, err
	}
	if u.Host == "" {
		return nil, fmt.Errorf("missing host")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u, nil
	default:
		return nil, fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
}

func proxyAddress(u *url.URL) string {
	if u.Port() != "" {
		return u.Host
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return net.JoinHostPort(u.Hostname(), "443")
	default:
		return net.JoinHostPort(u.Hostname(), "80")
	}
}

func parseHTTPURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	if u.Host == "" {
		return fmt.Errorf("missing host")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	return nil
}

func writableDir(dir string) error {
	dir = filepath.Clean(dir)
	for {
		info, err := os.Stat(dir)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("not a directory")
			}
			f, err := os.CreateTemp(dir, ".websearch-doctor-*")
			if err != nil {
				return err
			}
			name := f.Name()
			_ = f.Close()
			_ = os.Remove(name)
			return nil
		}
		if !os.IsNotExist(err) {
			return err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return err
		}
		dir = parent
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isWildcardHost(host string) bool {
	switch strings.Trim(host, "[]") {
	case "0.0.0.0", "::":
		return true
	default:
		return false
	}
}

func oneOf(value string, allowed ...string) bool {
	for _, item := range allowed {
		if value == item {
			return true
		}
	}
	return false
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func countTrue(values ...bool) int {
	n := 0
	for _, v := range values {
		if v {
			n++
		}
	}
	return n
}

func joinOrDash(items []string) string {
	if len(items) == 0 {
		return "-"
	}
	return strings.Join(items, ", ")
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
