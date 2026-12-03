package mcpserver

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"websearch/pkg/cache"
	"websearch/pkg/config"
	"websearch/pkg/i18n"
	"websearch/pkg/log"
)

var cacheNamespace string

// Only the hash is persisted; keys and proxy credentials never leave memory.
func searchCacheNamespace(conf config.Config) (string, error) {
	sources := config.Config{
		Mode: conf.GetMode(), Network: conf.Network, BlackListHost: conf.BlackListHost,
		RateLimit: conf.RateLimit, UpstreamTimeoutSec: conf.UpstreamTimeoutSec,
		Baidu: conf.Baidu, Tavily: conf.Tavily, Exa: conf.Exa, Anysearch: conf.Anysearch, Doubao: conf.Doubao,
		Yuanbao: conf.Yuanbao, TinyFish: conf.TinyFish, Keenable: conf.Keenable,
		Firecrawl: conf.Firecrawl, YouCom: conf.YouCom, GitHub: conf.GitHub,
		Bing: conf.Bing, So360: conf.So360, Sogou: conf.Sogou, Mojeek: conf.Mojeek, Wikipedia: conf.Wikipedia, GoogleNews: conf.GoogleNews,
		DuckDuckGo: conf.DuckDuckGo, Google: conf.Google, Academic: conf.Academic,
		Proxy: conf.Proxy, SmartSearch: conf.SmartSearch, Apipool: conf.Apipool, MCPHub: conf.MCPHub,
		LLM: conf.LLM, Jina: conf.Jina, CleanFetch: conf.CleanFetch, PDFParser: conf.PDFParser,
	}
	data, err := json.Marshal(struct {
		Sources      config.Config
		ProxyAllowed bool
	}{sources, conf.Proxy.ProxyResolver() != nil})
	if err != nil {
		return "", errors.New(i18n.T("tool.cache.config_serialize_failed"))
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func requestSearchCache() *cache.Cache {
	if cacheInst == nil {
		return nil
	}
	view, err := cacheInst.ForRequest(cacheNamespace)
	if err != nil {
		log.ErrorT("log.mcp.cache_generation_read_error_skipping_cache", "err", err)
		return nil
	}
	return view
}
