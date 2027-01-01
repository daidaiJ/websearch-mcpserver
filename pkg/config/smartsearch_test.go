package config

import (
	"testing"
	"time"
)

// TestSmartSearchEngineTimeout 软超时零值取默认 10s，负值关闭，正值按秒生效。
func TestSmartSearchEngineTimeout(t *testing.T) {
	cases := []struct {
		sec  int
		want time.Duration
	}{
		{0, 10 * time.Second},
		{-1, 0},
		{3, 3 * time.Second},
		{60, time.Minute},
	}
	for _, tc := range cases {
		got := SmartSearchConfig{EngineTimeoutSec: tc.sec}.EngineTimeout()
		if got != tc.want {
			t.Errorf("EngineTimeoutSec=%d → %v, 期望 %v", tc.sec, got, tc.want)
		}
	}
}

// TestSmartSearchSuccessGrace 首个成功后宽限等待零值取默认 4s，负值关闭，正值按秒生效。
func TestSmartSearchSuccessGrace(t *testing.T) {
	cases := []struct {
		sec  int
		want time.Duration
	}{
		{0, 4 * time.Second},
		{-1, 0},
		{2, 2 * time.Second},
		{10, 10 * time.Second},
	}
	for _, tc := range cases {
		got := SmartSearchConfig{SuccessGraceSec: tc.sec}.SuccessGrace()
		if got != tc.want {
			t.Errorf("SuccessGraceSec=%d → %v, 期望 %v", tc.sec, got, tc.want)
		}
	}
}

// TestSmartSearchFetchTopNTimeout 正文补抓预算未配置时取默认 20s，正值按秒生效。
func TestSmartSearchFetchTopNTimeout(t *testing.T) {
	cases := []struct {
		sec  int
		want time.Duration
	}{
		{0, 20 * time.Second},
		{-1, 20 * time.Second},
		{8, 8 * time.Second},
		{20, 20 * time.Second},
		{45, 45 * time.Second},
	}
	for _, tc := range cases {
		got := SmartSearchConfig{FetchTopNBudgetSec: tc.sec}.FetchTopNTimeout()
		if got != tc.want {
			t.Errorf("FetchTopNBudgetSec=%d → %v, 期望 %v", tc.sec, got, tc.want)
		}
	}
}

// TestSmartSearchContentDedupEnabled 正文近重复过滤未配置时默认开启，显式 false 才关闭。
func TestSmartSearchContentDedupEnabled(t *testing.T) {
	off := false
	on := true
	cases := []struct {
		name string
		cfg  SmartSearchConfig
		want bool
	}{
		{"unset defaults on", SmartSearchConfig{}, true},
		{"explicit off", SmartSearchConfig{ContentDedup: &off}, false},
		{"explicit on", SmartSearchConfig{ContentDedup: &on}, true},
	}
	for _, tc := range cases {
		if got := tc.cfg.ContentDedupEnabled(); got != tc.want {
			t.Errorf("%s: ContentDedupEnabled() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestSmartSearchPrimarySourceBoostEnabled 一手源加分未配置时默认开启，显式 false 才关闭。
func TestSmartSearchPrimarySourceBoostEnabled(t *testing.T) {
	off := false
	on := true
	cases := []struct {
		name string
		cfg  SmartSearchConfig
		want bool
	}{
		{"unset defaults on", SmartSearchConfig{}, true},
		{"explicit off", SmartSearchConfig{PrimarySourceBoost: &off}, false},
		{"explicit on", SmartSearchConfig{PrimarySourceBoost: &on}, true},
	}
	for _, tc := range cases {
		if got := tc.cfg.PrimarySourceBoostEnabled(); got != tc.want {
			t.Errorf("%s: PrimarySourceBoostEnabled() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
