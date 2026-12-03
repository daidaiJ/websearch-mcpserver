package config

import "strings"

// APISourceEnabled controls API providers independently of their stored keys.
// Omitted switches preserve existing behavior, including anonymous AnySearch.
func (c Config) APISourceEnabled(name string) bool {
	var enabled *bool
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "baidu":
		enabled = c.Baidu.Enabled
	case "tavily":
		enabled = c.Tavily.Enabled
	case "exa":
		enabled = c.Exa.Enabled
	case "anysearch":
		enabled = c.Anysearch.Enabled
	case "doubao":
		enabled = c.Doubao.Enabled
	case "yuanbao":
		enabled = c.Yuanbao.Enabled
	case "tinyfish":
		enabled = c.TinyFish.Enabled
	case "keenable":
		enabled = c.Keenable.Enabled
	case "firecrawl":
		enabled = c.Firecrawl.Enabled
	case "youcom":
		enabled = c.YouCom.Enabled
	case "mcphub":
		// mcphub 的开关是 mcp_hub.enabled（默认开启），没有独立 API Key 开关。
		v := c.MCPHub.IsEnabled()
		return v
	default:
		return false
	}
	return enabled == nil || *enabled
}
