package mcpserver

import (
	"errors"
	"testing"

	"websearch/pkg/config"
	"websearch/pkg/search"
)

func TestWithCustomSearchProviderInjectsPrimary(t *testing.T) {
	initTestLogger()
	restoreGlobals(t)

	old := &mockSearch{name: "builtin"}
	injected := &mockSearch{name: "custom"}
	searchGroup = &search.SearchGroup{Primary: old}

	conf := config.Config{}
	opt := WithCustomSearchProvider(conf, func(config.Config) (search.SearchInf, error) {
		return injected, nil
	})
	if err := Init(conf, opt); err != nil {
		t.Fatalf("Init with custom provider: %v", err)
	}
	if searchapi != injected {
		t.Fatalf("searchapi = %v, want injected provider", searchapi)
	}
	if searchGroup.Primary != injected {
		t.Fatalf("searchGroup.Primary = %v, want injected provider", searchGroup.Primary)
	}
}

func TestWithCustomSearchProviderErrors(t *testing.T) {
	conf := config.Config{}
	if err := WithCustomSearchProvider(conf, nil)(); err == nil {
		t.Fatal("nil factory must fail")
	}
	failed := errors.New("boom")
	if err := WithCustomSearchProvider(conf, func(config.Config) (search.SearchInf, error) {
		return nil, failed
	})(); !errors.Is(err, failed) {
		t.Fatalf("factory error should be wrapped, got %v", err)
	}
	if err := WithCustomSearchProvider(conf, func(config.Config) (search.SearchInf, error) {
		return nil, nil
	})(); err == nil {
		t.Fatal("nil provider instance must fail")
	}
}
