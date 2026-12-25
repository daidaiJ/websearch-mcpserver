package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	mcpserver "websearch/mcp"
	"websearch/pkg/cache"
	"websearch/pkg/config"
	"websearch/pkg/doctor"
	"websearch/pkg/i18n"
	"websearch/pkg/log"
	"websearch/pkg/quota"
	"websearch/pkg/telemetry"
)

var version = "dev"

func printUsage() {
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.title"))
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.commands"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd_default"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd_init"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd_validate"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd_doctor"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd_sitefetch"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd_version"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.cmd_help"))
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.flags"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.flag_config"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.flag_preset"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.flag_json"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.flag_timeout"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.flag_offline"))
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.examples"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.example_default"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.example_init"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.example_validate"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.example_doctor"))
	fmt.Fprintln(os.Stderr, i18n.T("cli.usage.example_sitefetch"))
}

// runCheck executes validate/doctor without letting a broken config abort the
// command: load errors are reported as check results, then the summary and the
// nonzero exit code make the failure visible.
func runCheck(out io.Writer, command, configPath string, opts doctor.Options, jsonOutput bool) int {
	i18n.Configure(i18n.Auto)
	conf, loadErr := config.LoadOrDefault(configPath)
	if loadErr == nil {
		i18n.Configure(conf.Language)
	}
	path := config.GetConfigFile()
	if explicit := explicitConfigPath(configPath); explicit != "" {
		path = explicit
	}
	report := doctor.Check(conf, path, loadErr, opts)
	report.Command = command
	if jsonOutput {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	} else {
		writeTextReport(out, report)
	}
	if report.Errors > 0 {
		return 1
	}
	return 0
}

func writeTextReport(out io.Writer, report doctor.Report) {
	heading := i18n.T("cli.heading.doctor")
	if report.Command == "validate" {
		heading = i18n.T("cli.heading.validate")
	}
	fmt.Fprintln(out, heading)
	for _, result := range report.Results {
		fmt.Fprintf(out, "[%s] %s: %s\n", statusLabel(result.Status), result.Check, result.Message)
	}
	fmt.Fprintln(out, i18n.T("cli.summary", "OK", report.OK, "Warnings", report.Warnings, "Errors", report.Errors))
}

func statusLabel(level doctor.Level) string {
	switch level {
	case doctor.OK:
		return i18n.T("cli.status.ok")
	case doctor.Warning:
		return i18n.T("cli.status.warn")
	default:
		return i18n.T("cli.status.error")
	}
}

func explicitConfigPath(flagPath string) string {
	if env := os.Getenv("WEBSEARCH_CONFIG"); env != "" {
		return env
	}
	return flagPath
}

func runInit(configPath string) error {
	return runInitWithPreset(configPath, "")
}

func runInitWithPreset(configPath, preset string) error {
	path := configPath
	if path == "" {
		path = "config.yaml"
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("cli.error.create_dir"), err)
		}
	}
	created, err := config.EnsurePresetFile(path, preset)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("cli.error.write_config"), err)
	}
	if created {
		fmt.Fprintln(os.Stderr, i18n.T("cli.init.written", "Path", path))
		if normalized := strings.TrimSpace(preset); normalized != "" {
			fmt.Fprintln(os.Stderr, i18n.T("cli.init.preset", "Preset", normalized))
		}
	} else {
		fmt.Fprintln(os.Stderr, i18n.T("cli.init.exists", "Path", path))
	}
	return nil
}

func runStdio(conf *config.Config) {
	configDir := config.GetConfigDir()
	log.NewLoggerTo(os.Stderr, configDir, conf.Log)
	log.SetLoggerLevel(conf.LogLevel)

	var store *telemetry.Store
	if conf.Dashboard.Quotas.HasSearchEnforcement() {
		var err error
		store, err = telemetry.OpenWithMaxOpenConns(conf.GetDashboardStoragePath(), conf.Dashboard.RetentionDays, conf.Dashboard.GetMaxOpenConns())
		if err != nil {
			fmt.Fprintln(os.Stderr, i18n.T("dashboard.quota.search_usage_unavailable"))
			os.Exit(1)
		}
		defer func() { _ = store.Close() }()
	}
	if err := mcpserver.Init(*conf,
		mcpserver.WithSearchEngineQuota(*conf, quota.New(*conf, store)),
		mcpserver.WithSummarizer(*conf),
		mcpserver.WithCache(*conf),
		mcpserver.WithWebFetch(*conf),
		mcpserver.WithMCPHubFetch(*conf),
		mcpserver.WithJinaReader(*conf),
		mcpserver.WithEverything(*conf),
	); err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.init_runtime", "Err", err))
		os.Exit(1)
	}

	var cleanup *cache.CleanupScheduler
	if conf.CacheEnabled() && mcpserver.GetCache() != nil {
		cleanup = cache.NewCleanupScheduler(mcpserver.GetCache(), conf.GetCleanupInterval())
		cleanup.Start()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := mcpserver.RunStdio(ctx, *conf)

	if cleanup != nil {
		cleanup.Stop(context.Background())
	}
	if c := mcpserver.GetCache(); c != nil {
		c.Close()
	}
	if wf := mcpserver.GetWebFetch(); wf != nil {
		wf.Close()
	}

	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.stdio", "Err", err))
		os.Exit(1)
	}
	_ = log.CloseFile()
}

func main() {
	mcpserver.SetServerVersion(version)
	flag.Usage = printUsage
	var configPath string
	var preset string
	var showHelp bool
	var jsonOutput bool
	var checkTimeout time.Duration
	var offline bool
	flag.StringVar(&configPath, "c", "", "config file path")
	flag.StringVar(&configPath, "config", "", "config file path")
	flag.StringVar(&preset, "preset", "", i18n.T("cli.usage.flag_preset"))
	flag.BoolVar(&showHelp, "h", false, "show help")
	flag.BoolVar(&showHelp, "help", false, "show help")
	flag.BoolVar(&jsonOutput, "json", false, i18n.T("cli.usage.flag_json"))
	flag.DurationVar(&checkTimeout, "timeout", 5*time.Second, i18n.T("cli.usage.flag_timeout"))
	flag.BoolVar(&offline, "offline", false, i18n.T("cli.usage.flag_offline"))
	flag.Parse()

	// flag 包遇到首个非 flag 参数即停止，子命令后的 -c 需要二次解析；
	// 命令名取自首轮解析结果，二次解析只负责补充 flag
	firstArgs := flag.Args()
	if len(firstArgs) > 1 {
		_ = flag.CommandLine.Parse(firstArgs[1:])
	}

	if showHelp {
		printUsage()
		return
	}

	args := firstArgs
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}

	switch cmd {
	case "version":
		fmt.Println(version)
		return
	case "help":
		printUsage()
		return
	case "init":
		if err := runInitWithPreset(configPath, preset); err != nil {
			if errors.Is(err, config.ErrUnknownConfigPreset) {
				fmt.Fprintln(os.Stderr, i18n.T("cli.error.init_preset", "Preset", preset, "Presets", strings.Join(config.ConfigPresets, ", ")))
			} else {
				fmt.Fprintln(os.Stderr, i18n.T("cli.error.init", "Err", err))
			}
			os.Exit(1)
		}
		return
	case "validate":
		if code := runCheck(os.Stdout, "validate", configPath, doctor.Options{}, jsonOutput); code != 0 {
			os.Exit(code)
		}
		return
	case "doctor":
		opts := doctor.Options{Online: !offline, Timeout: checkTimeout}
		if code := runCheck(os.Stdout, "doctor", configPath, opts, jsonOutput); code != 0 {
			os.Exit(code)
		}
		return
	case "sitefetch":
		if code := runSitefetch(args[1:], configPath); code != 0 {
			os.Exit(code)
		}
		return
	case "":
		// default: stdio
	default:
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.unknown_command", "Cmd", cmd))
		fmt.Fprintln(os.Stderr)
		printUsage()
		os.Exit(1)
	}

	conf, err := config.LoadOrDefault(configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("cli.check.config_load_error", "Err", err))
		os.Exit(1)
	}
	// 语言模式须在 Init（工厂播报引擎启停日志）与日志渲染前注入：日志为进程级语言，
	// HTTP 面（控制中心）另有按 Accept-Language 的每请求协商。
	i18n.Configure(conf.Language)
	runStdio(conf)
}
