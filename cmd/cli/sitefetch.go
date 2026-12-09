package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/fetch/sitefetch"
	"websearch/pkg/i18n"
)

func printSitefetchUsage() {
	_, _ = fmt.Fprintln(os.Stderr, i18n.T("cli.sitefetch.usage"))
}

// runSitefetch manages the persistent no-proxy blocklist used by fetch_top_n.
func runSitefetch(args []string, configPath string) int {
	args, configPath = extractSitefetchConfigArg(args, configPath)
	conf, err := config.LoadOrDefault(configPath)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, i18n.T("cli.check.config_load_error", "Err", err))
		return 1
	}
	path := config.ResolvePath(conf.SiteFetch.BlocklistFile)
	ttl := time.Duration(conf.SiteFetch.FailureTTLMin) * time.Minute
	if err := sitefetch.Configure(path, conf.SiteFetch.NoProxyHosts, ttl, func() string {
		return conf.Proxy.GetProxyEndpoint()
	}); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, i18n.T("cli.sitefetch.error", "Err", err))
		return 1
	}

	if len(args) == 0 {
		printSitefetchUsage()
		return 2
	}
	switch args[0] {
	case "list":
		entries := sitefetch.List()
		if len(entries) == 0 {
			_, _ = fmt.Fprintln(os.Stdout, i18n.T("cli.sitefetch.empty"))
			return 0
		}
		_, _ = fmt.Fprintln(os.Stdout, i18n.T("cli.sitefetch.list_header"))
		for _, entry := range entries {
			expires := "-"
			if entry.ExpiresAt != nil {
				expires = entry.ExpiresAt.Format(time.RFC3339)
			}
			_, _ = fmt.Fprintf(os.Stdout, "%-32s %-8s %-14s %-25s %s\n", entry.Host, entry.Source, entry.ProxyState, expires, entry.Reason)
		}
		return 0
	case "add":
		if len(args) < 2 {
			printSitefetchUsage()
			return 2
		}
		host := args[1]
		reason := strings.TrimSpace(strings.Join(args[2:], " "))
		if err := sitefetch.Add(host, reason); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, i18n.T("cli.sitefetch.error", "Err", err))
			return 1
		}
		_, _ = fmt.Fprintln(os.Stdout, i18n.T("cli.sitefetch.added", "Host", host))
		return 0
	case "remove":
		if len(args) < 2 {
			printSitefetchUsage()
			return 2
		}
		if err := sitefetch.Remove(args[1]); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, i18n.T("cli.sitefetch.error", "Err", err))
			return 1
		}
		_, _ = fmt.Fprintln(os.Stdout, i18n.T("cli.sitefetch.removed", "Host", args[1]))
		return 0
	case "import":
		if len(args) < 2 {
			printSitefetchUsage()
			return 2
		}
		f, err := os.Open(args[1])
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, i18n.T("cli.sitefetch.error", "Err", err))
			return 1
		}
		defer func() { _ = f.Close() }()
		n, err := sitefetch.Import(f)
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, i18n.T("cli.sitefetch.error", "Err", err))
			return 1
		}
		_, _ = fmt.Fprintln(os.Stdout, i18n.T("cli.sitefetch.imported", "Count", n))
		return 0
	default:
		printSitefetchUsage()
		return 2
	}
}

// extractSitefetchConfigArg accepts -c anywhere after the sitefetch command,
// including after positional arguments, so reasons are not polluted by flags.
func extractSitefetchConfigArg(args []string, configPath string) ([]string, string) {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-c" || arg == "--config":
			if i+1 < len(args) {
				configPath = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "-c="):
			configPath = strings.TrimPrefix(arg, "-c=")
		case strings.HasPrefix(arg, "--config="):
			configPath = strings.TrimPrefix(arg, "--config=")
		default:
			out = append(out, arg)
		}
	}
	return out, configPath
}
