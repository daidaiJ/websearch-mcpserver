package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectParamEnabled(t *testing.T) {
	off, on := false, true
	if !(Config{}).ProjectParamEnabled() {
		t.Fatal("zero value must keep the project schema parameter for compatibility")
	}
	if !(Config{MCPProjectParam: &on}).ProjectParamEnabled() {
		t.Fatal("explicit true must keep the project schema parameter")
	}
	if (Config{MCPProjectParam: &off}).ProjectParamEnabled() {
		t.Fatal("explicit false must hide the project schema parameter")
	}
}

func TestProjectParamConfigKeyLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("mcp_project_param: false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	conf, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.ProjectParamEnabled() {
		t.Fatal("mcp_project_param: false must be honored by Load")
	}
}
