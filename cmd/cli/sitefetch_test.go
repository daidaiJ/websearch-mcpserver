package main

import (
	"reflect"
	"testing"
)

func TestExtractSitefetchConfigArg(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		configPath string
		wantArgs   []string
		wantConfig string
	}{
		{
			name:       "config after reason",
			args:       []string{"add", "wikipedia.org", "direct timeout", "-c", "/etc/websearch.yaml"},
			wantArgs:   []string{"add", "wikipedia.org", "direct timeout"},
			wantConfig: "/etc/websearch.yaml",
		},
		{
			name:       "equals form",
			args:       []string{"list", "--config=/tmp/config.yaml"},
			wantArgs:   []string{"list"},
			wantConfig: "/tmp/config.yaml",
		},
		{
			name:       "keep existing",
			args:       []string{"list"},
			configPath: "/existing.yaml",
			wantArgs:   []string{"list"},
			wantConfig: "/existing.yaml",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotArgs, gotConfig := extractSitefetchConfigArg(tc.args, tc.configPath)
			if !reflect.DeepEqual(gotArgs, tc.wantArgs) {
				t.Fatalf("args = %v, want %v", gotArgs, tc.wantArgs)
			}
			if gotConfig != tc.wantConfig {
				t.Fatalf("config = %q, want %q", gotConfig, tc.wantConfig)
			}
		})
	}
}
