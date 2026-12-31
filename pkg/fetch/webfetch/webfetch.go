package webfetch

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/errcode"
	fetchcontent "websearch/pkg/fetch"
	"websearch/pkg/fetch/llamaparse"
	"websearch/pkg/fetch/mineru"
	"websearch/pkg/fetch/pdfium"
	"websearch/pkg/fetch/pdfocr"
	"websearch/pkg/i18n"
	"websearch/pkg/log"

	webfetch "github.com/daidaiJ/go-webfetch"
)

// Result 封装 go-webfetch 的返回结果。
type Result struct {
	Title       string
	Mode        string // "inline" 或 "saved_to_file"
	Markdown    string
	FilePath    string
	TotalLines  int
	TotalChars  int
	AgentHint   string
	PageCount   int    // PDF 内容：文档总页数（非 PDF 为 0）
	Preamble    string // 页截断/选择说明，工具输出时置于正文前
	ParseEngine string // PDF：实际解析器（pdf-lib / pdfium / mineru-remote / mineru-ocr）
	ParsedPages int    // PDF：本次实际解析页数；0 表示解析器未返回页数
	Persistent  bool   // Local PDF packages outlive temporary reading references.

	// 来源与抓取元数据：SourceURL 为重定向后的最终 URL；RequestedURL 为用户传入
	// 的原始 URL。二者不同时工具输出会补一行最终地址，避免 agent 把跳转前的
	// 链接当成正文来源。
	RequestedURL string
	SourceURL    string
	StatusCode   int
	ContentType  string
	FetchedAt    time.Time

	// 网页正文元数据与抽取诊断（PDF 路径为零值）
	Byline               string
	PublishedTime        time.Time
	PreBlocksInput       int
	PreBlocksRestored    int
	PreBlocksLost        int
	TableHeadersPromoted int
	TitleInjected        bool
}

// fetchEngine 抽象 go-webfetch 抓取引擎，便于测试注入替身。
type fetchEngine interface {
	Fetch(ctx context.Context, rawURL string) (*webfetch.FetchResult, error)
	FetchWithOpts(ctx context.Context, rawURL string, opts webfetch.FetchOptions) (*webfetch.FetchResult, error)
	ParsePDFFile(ctx context.Context, filePath string, opts ...webfetch.PDFOption) (*webfetch.PDFResult, error)
	Close() error
}

// mineruParser 抽象 MinerU 客户端，便于测试注入替身。
type mineruParser interface {
	HasToken() bool
	PageLimit() int
	ParseURL(ctx context.Context, fileURL string) (string, error)
	ParseURLWithPages(ctx context.Context, fileURL string, pages []int, maxPages int) (string, error)
	ParseStandardFile(ctx context.Context, filePath string) (string, error)
	ResumeTask(ctx context.Context, taskRef string) (string, error)
	ParseFileWithPages(ctx context.Context, filePath string, pages []int, maxPages int) (string, error)
	ParseLocalArchive(ctx context.Context, source, output string, pages []int, batchSize, budget int) (*mineru.LocalResult, error)
	ResumeLocalArchive(ctx context.Context, taskRef string) (*mineru.LocalResult, error)
}

// pdfiumParser 抽象可选的 PDFium 动态库后端，便于测试注入替身。
type pdfiumParser interface {
	Extract(ctx context.Context, filePath string, pages []int, maxPages int) (*pdfium.Result, error)
	Path() string
}

// Fetcher 封装 go-webfetch Engine。
type Fetcher struct {
	engine           fetchEngine
	mineru           mineruParser
	ocr              *pdfocr.Manager
	ocrOrder         []string
	mineruOCR        bool // 本地 PDF 库读不到文本时是否回退 MinerU OCR
	mineruRemotePDF  bool // 远程 PDF URL 是否走 MinerU 精准 API（配置 pdf_parser.mineru_remote_pdf）
	mineruPageBatch  int
	mineruPageBudget int
	pdfiumBackend    pdfiumParser // 可选 PDFium 动态库（实验性）
	pdfiumMode       string       // pdfium.ModeFallback / pdfium.ModePrimary

	outputDir      string        // 大文本落盘目录（清理范围仅限此目录）
	fileTTL        time.Duration // 落盘文件保留时长
	maxInlineLines int
	maxInlineChars int

	cleanupStop  chan struct{} // 关闭以停止过期文件清理协程
	inflight     atomic.Int64  // 进行中的抓取数（空闲判定用）
	lastActivity atomic.Int64  // 最近一次抓取活动的 UnixNano 时间戳
}

// 文件清理只在空闲期执行：距上次抓取活动超过 idleThreshold 且无进行中抓取。
const (
	fileCleanupIdleThreshold = 1 * time.Minute
	fileCleanupCheckInterval = 1 * time.Minute
)

// NewFromConfig 根据配置创建 Fetcher。proxyURL 为代理地址，空字符串表示不使用代理（仍回退到环境变量）。
func NewFromConfig(cfg config.CleanFetchConfig, pdfCfg config.PDFParserConfig, proxyURL string) (*Fetcher, error) {
	outputDir := cfg.OutputDir()
	fileTTL := cfg.OutputTTL()

	maxInlineLines := cfg.MaxInlineLines
	if maxInlineLines <= 0 {
		maxInlineLines = 100
	}

	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	engine, err := webfetch.New(webfetch.Config{
		BlockPrivateIP: true,
		Timeout:        timeout,
		MaxInlineLines: maxInlineLines,
		MaxInlineChars: cfg.MaxInlineChars,
		FileOutputDir:  outputDir,
		FileTTL:        fileTTL,
		ProxyURL:       proxyURL,
		UseSystemProxy: cfg.UseSystemProxy,
		MaxRetries:     cfg.MaxRetries,
	})
	if err != nil {
		return nil, fmt.Errorf("webfetch engine init failed: %w", err)
	}

	log.InfoT("log.fetch.webfetch.webfetch_engine_enabled_output_dir_ttl", "outputDir", outputDir, "fileTTL", fileTTL, "maxInlineLines", maxInlineLines, "timeout", timeout)

	f := &Fetcher{
		engine:           engine,
		mineruOCR:        pdfCfg.MinerUOCREnabled(),
		mineruRemotePDF:  pdfCfg.MinerURemotePDF,
		outputDir:        outputDir,
		fileTTL:          fileTTL,
		maxInlineLines:   maxInlineLines,
		maxInlineChars:   cfg.MaxInlineChars,
		mineruPageBatch:  pdfCfg.GetMinerUPageBatchSize(),
		mineruPageBudget: pdfCfg.GetMinerUPageBudget(),
	}
	if pdfCfg.PDFium.IsEnabled() {
		backend := pdfium.New(pdfium.Config{
			Path:          pdfCfg.PDFium.Path,
			SearchDirs:    pdfium.SearchDirs(config.ExeBaseDir(), config.GetConfigDir()),
			WarnIfMissing: pdfCfg.PDFium.Explicit(),
		})
		f.pdfiumBackend = backend
		f.pdfiumMode = pdfCfg.PDFium.GetMode()
		if pdfCfg.PDFium.Explicit() {
			log.InfoT("log.fetch.webfetch.pdfium_enabled", "mode", f.pdfiumMode, "path", backend.Path())
		} else if info, statErr := os.Stat(backend.Path()); statErr == nil && !info.IsDir() {
			log.InfoT("log.fetch.webfetch.pdfium_enabled", "mode", f.pdfiumMode, "path", backend.Path())
		}
	}
	f.startFileJanitor(fileTTL)

	// 初始化 MinerU 客户端（有 Token 或开启 OCR 回退时）
	if pdfCfg.MinerUEnabled() {
		client := mineru.NewFromConfig(
			pdfCfg.MinerUToken,
			pdfCfg.GetMinerUModel(),
			pdfCfg.GetMinerULang(),
			pdfCfg.MinerUOcr,
			pdfCfg.GetMinerUFormula(),
			pdfCfg.GetMinerUTable(),
			proxyURL,
			pdfCfg.GetMinerUPageLimit(),
		)
		client.SetLocalTaskDir(filepath.Join(outputDir, "mineru-local-tasks"))
		f.mineru = client
		if pdfCfg.MinerUOcr {
			log.InfoT("log.fetch.webfetch.mineru_ocr_fallback_enabled_used_when", "minerUModel", pdfCfg.GetMinerUModel())
		} else if pdfCfg.MinerUToken != "" {
			log.InfoT("log.fetch.webfetch.mineru_precise_parsing_api_enabled_remote", "minerUModel", pdfCfg.GetMinerUModel(), "minerUPageLimit", pdfCfg.GetMinerUPageLimit())
		}
	}

	providers := make([]pdfocr.Provider, 0, 2)
	f.ocrOrder = pdfCfg.OCRProviderOrder()
	for _, name := range f.ocrOrder {
		switch name {
		case "mineru":
			if f.mineru == nil {
				continue
			}
			providers = append(providers, newMineruOCRProvider(f.mineru, pdfCfg.MinerUOCREnabled(), pdfCfg.MinerURemotePDF))
		case "llamaparse":
			token := pdfCfg.LlamaParse.EffectiveToken()
			if token == "" {
				continue
			}
			client := llamaparse.New(llamaparse.Config{
				Token:          token,
				Tier:           pdfCfg.LlamaParse.GetTier(),
				Version:        pdfCfg.LlamaParse.GetVersion(),
				ProxyURL:       proxyURL,
				RequestTimeout: pdfCfg.LlamaParse.GetTimeout(),
				PollInterval:   2 * time.Second,
				MaxWait:        pdfCfg.LlamaParse.GetMaxWait(),
				DisableCache:   pdfCfg.LlamaParse.DisableCache,
			})
			quota := pdfocr.NewMonthlyQuota(pdfCfg.LlamaParse.GetMonthlyCredits(), pdfCfg.LlamaParse.GetStatePath())
			providers = append(providers, llamaparse.NewProvider(
				client, quota,
				pdfCfg.LlamaParse.CreditsPerPage(),
				pdfCfg.LlamaParse.GetReserveCredits(),
				pdfCfg.LlamaParse.RemotePDFEnabled(),
			))
			log.InfoT("log.fetch.llamaparse.enabled",
				"tier", pdfCfg.LlamaParse.GetTier(),
				"monthlyCredits", pdfCfg.LlamaParse.GetMonthlyCredits(),
				"statePath", pdfCfg.LlamaParse.GetStatePath())
		}
	}
	if len(providers) > 0 {
		f.ocr = pdfocr.NewManager(providers...)
		log.InfoT("log.fetch.pdfocr.providers_configured", "providers", strings.Join(f.ocr.Providers(), ","))
	}

	return f, nil
}

// Fetch 抓取网页或解析 PDF（自动检测 file:// 路径）。
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (*Result, error) {
	f.beginActivity()
	defer f.endActivity()

	// 本地 PDF 文件：先本地 PDF 库抽文本，读不到再按需走 MinerU OCR
	if strings.HasPrefix(rawURL, "file://") {
		return f.parseLocalPDF(ctx, localPathFromFileURL(rawURL))
	}

	// 远程 PDF URL：按 ocr_providers 顺序尝试云端 OCR（额度耗尽的供应商直接跳过）
	if f.CanUseRemotePDFOCR(rawURL) {
		log.InfoT("log.fetch.pdfocr.remote_selected", "rawURL", rawURL)
		result, err := f.ParseRemotePDFOCRWithPages(ctx, rawURL, nil, 0)
		if err == nil {
			return result, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.InfoT("log.fetch.pdfocr.remote_failed_falling", "rawURL", rawURL, "err", err)
	}

	res, err := f.engine.Fetch(ctx, rawURL)
	if err != nil {
		return nil, wrapClassified(err)
	}
	if res.Mode == "inline" {
		if !fetchcontent.HasPageBody(res.Markdown, res.Title) {
			return nil, fmt.Errorf("%w: %w", errcode.New(errcode.Challenge, i18n.T("fetch.webfetch.empty_body_js")), &webfetch.EmptyContentError{URL: rawURL, Title: res.Title, CharCount: res.TotalChars})
		}
		if quality := fetchcontent.AssessContent(res.Markdown); quality.LowQuality() {
			return nil, lowQualityError(rawURL, quality)
		}
	}
	// 只有 go-webfetch 的 PDF 分支会带回页数；HTML/JSON/文本不能沿用
	// "pdf-lib" 标签，否则落盘结果会被误标为 PDF。
	parseEngine := ""
	if res.PageCount > 0 || len(res.Pages) > 0 {
		parseEngine = "pdf-lib"
	}
	out := &Result{
		Title:       res.Title,
		Mode:        res.Mode,
		Markdown:    res.Markdown,
		FilePath:    res.FilePath,
		TotalLines:  res.TotalLines,
		TotalChars:  res.TotalChars,
		AgentHint:   cleanAgentHint(res.AgentHint),
		PageCount:   res.PageCount,
		ParseEngine: parseEngine,

		RequestedURL: requestedURL(res, rawURL),
		SourceURL:    sourceURL(res, rawURL),
		StatusCode:   res.StatusCode,
		ContentType:  res.ContentType,
		FetchedAt:    res.FetchedAt,

		Byline:               res.Byline,
		PreBlocksInput:       res.PreBlocksInput,
		PreBlocksRestored:    res.PreBlocksRestored,
		PreBlocksLost:        res.PreBlocksLost,
		TableHeadersPromoted: res.TableHeadersPromoted,
		TitleInjected:        res.TitleInjected,
	}
	if res.PublishedTime != nil {
		out.PublishedTime = *res.PublishedTime
	}
	return out, nil
}

// requestedURL / sourceURL 统一 go-webfetch 的原始 URL 与重定向终点；
// 上游缺字段时回退到调用方传入的 rawURL。
func requestedURL(res *webfetch.FetchResult, fallback string) string {
	if res.URL != "" {
		return res.URL
	}
	return fallback
}

func sourceURL(res *webfetch.FetchResult, fallback string) string {
	if res.FinalURL != "" {
		return res.FinalURL
	}
	return requestedURL(res, fallback)
}

// lowQualityError 把质量门控结果转成带错误码的错误链；Error 仍保留
// LowQualityError 供 fetch_top_n 识别并选择“保留摘要”的提示。
func lowQualityError(rawURL string, quality fetchcontent.ContentQuality) error {
	kind := quality.Kind()
	msg := kind.Message()
	return fmt.Errorf("%w: %w", errcode.New(errcode.NoResult, msg),
		&fetchcontent.LowQualityError{
			Kind:          kind,
			URL:           rawURL,
			VisibleChars:  quality.VisibleChars,
			LinkTextShare: quality.LinkTextShare,
		})
}

// isPDFURL 判断远程 URL 是否指向 PDF 文件。
// Recognize .pdf paths and arXiv's canonical extensionless PDF endpoint.
var arxivPDFPath = regexp.MustCompile(`^/pdf/(?:[0-9]{4}\.[0-9]{4,5}|[a-zA-Z][a-zA-Z0-9.-]*/[0-9]{7})(?:v[1-9][0-9]*)?$`)

func isPDFURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Path), ".pdf") ||
		(strings.EqualFold(u.Hostname(), "arxiv.org") && arxivPDFPath.MatchString(u.Path))
}

// CanUseMinerURemotePDF reports whether this URL takes the precise MinerU route.
func (f *Fetcher) CanUseMinerURemotePDF(rawURL string) bool {
	return f.mineru != nil && f.mineru.HasToken() && f.mineruRemotePDF && isPDFURL(rawURL)
}

// CanUseLocalPDFOCR reports whether at least one cloud OCR provider can take a local file.
func (f *Fetcher) CanUseLocalPDFOCR() bool {
	return f.ocr != nil && f.ocr.AvailableFile()
}

// CanUseRemotePDFOCR reports whether at least one cloud OCR provider can take a remote PDF URL.
func (f *Fetcher) CanUseRemotePDFOCR(rawURL string) bool {
	return f.ocr != nil && isPDFURL(rawURL) && f.ocr.AvailableURL()
}

// PrefersMinerUArchive reports whether the configured order puts MinerU first
// for local PDFs and a token is available for the archival route.
func (f *Fetcher) PrefersMinerUArchive() bool {
	if !f.CanUseMinerULocalPDF() {
		return false
	}
	if len(f.ocrOrder) == 0 {
		return true
	}
	return f.ocrOrder[0] == "mineru"
}

// PrimaryOCRProvider returns the first available file provider in configured order.
func (f *Fetcher) PrimaryOCRProvider() string {
	if f.ocr == nil {
		return ""
	}
	for _, status := range f.ocr.Status() {
		if status.Available && status.SupportsFile {
			return status.Name
		}
	}
	return ""
}

// OCRProviderStatus exposes provider availability and monthly quota for diagnostics.
func (f *Fetcher) OCRProviderStatus() []pdfocr.Status {
	if f.ocr == nil {
		return nil
	}
	return f.ocr.Status()
}

// RemotePDFMaxSizeMB returns the largest upload limit among available remote OCR providers.
func (f *Fetcher) RemotePDFMaxSizeMB() int {
	if f.ocr == nil {
		return 200
	}
	maxSize := 0
	for _, status := range f.ocr.Status() {
		if !status.Available || !status.SupportsURL {
			continue
		}
		switch status.Name {
		case "llamaparse":
			maxSize = max(maxSize, 512)
		default:
			maxSize = max(maxSize, 200)
		}
	}
	if maxSize == 0 {
		return 200
	}
	return maxSize
}

// ParseRemotePDFOCRWithPages attempts the configured cloud OCR chain for a remote PDF.
func (f *Fetcher) ParseRemotePDFOCRWithPages(ctx context.Context, rawURL string, pages []int, maxPages int) (*Result, error) {
	f.beginActivity()
	defer f.endActivity()
	if !f.CanUseRemotePDFOCR(rawURL) {
		return nil, errors.New(i18n.T("fetch.pdfocr.remote_not_available"))
	}
	res, err := f.ocr.ParseURL(ctx, rawURL, pages, maxPages)
	if err != nil {
		return nil, err
	}
	return &Result{
		Mode:         "inline",
		Markdown:     res.Markdown,
		ParseEngine:  res.Engine,
		ParsedPages:  res.Pages,
		Preamble:     res.Preamble,
		RequestedURL: rawURL,
		SourceURL:    rawURL,
		ContentType:  "application/pdf",
		FetchedAt:    time.Now(),
	}, nil
}

// ParseMinerUPDFWithPages attempts only the precise API, so callers can choose a local fallback.
func (f *Fetcher) ParseMinerUPDFWithPages(ctx context.Context, rawURL string, pages []int, maxPages int) (*Result, error) {
	f.beginActivity()
	defer f.endActivity()
	if !f.CanUseMinerURemotePDF(rawURL) {
		return nil, fmt.Errorf("MinerU precise PDF route is not enabled for this URL")
	}
	log.InfoT("log.fetch.webfetch.mineru_precise_api_matched_a_pdf", "rawURL", rawURL)
	md, err := f.mineru.ParseURLWithPages(ctx, rawURL, pages, maxPages)
	if err != nil {
		return nil, err
	}
	return &Result{Mode: "inline", Markdown: md, ParseEngine: "mineru-remote",
		Preamble:     mineruPageNote(pages, maxPages, false, f.mineru.PageLimit()),
		RequestedURL: rawURL,
		SourceURL:    rawURL,
		ContentType:  "application/pdf",
		FetchedAt:    time.Now()}, nil
}

// ParseCroppedPDF uploads a locally selected PDF through MinerU's precise API.
func (f *Fetcher) ParseCroppedPDF(ctx context.Context, path string) (*Result, error) {
	f.beginActivity()
	defer f.endActivity()
	if f.mineru == nil || !f.mineru.HasToken() {
		return nil, errors.New(i18n.T("fetch.webfetch.mineru_token_required"))
	}
	md, err := f.mineru.ParseStandardFile(ctx, path)
	if err != nil {
		return nil, err
	}
	return &Result{Mode: "inline", Markdown: md, ParseEngine: "mineru-remote"}, nil
}

// ResumeMinerUTask retrieves the original task's selected pages without resubmission.
func (f *Fetcher) ResumeMinerUTask(ctx context.Context, taskRef string) (*Result, error) {
	f.beginActivity()
	defer f.endActivity()
	if f.mineru == nil {
		return nil, errors.New(i18n.T("fetch.webfetch.mineru_disabled"))
	}
	local, localErr := f.mineru.ResumeLocalArchive(ctx, taskRef)
	if local != nil {
		result, formatErr := localArchiveResult(local)
		return result, errors.Join(localErr, formatErr)
	}
	if localErr != nil {
		return nil, localErr
	}
	md, err := f.mineru.ResumeTask(ctx, taskRef)
	if err != nil {
		return nil, err
	}
	engine := "mineru-remote"
	if strings.HasPrefix(taskRef, "agent:") {
		engine = "mineru-ocr"
	}
	result := &Result{Mode: "inline", Markdown: md, ParseEngine: engine,
		Preamble: i18n.T("fetch.webfetch.mineru_task_resumed_preamble")}
	if err := f.StoreLargePDFResult(result, taskRef); err != nil {
		return nil, fmt.Errorf("%s: %w (task_ref=%q)", i18n.T("fetch.webfetch.mineru_result_save_failed"), err, taskRef)
	}
	return result, nil
}

// localPathFromFileURL 将 file:// URL 规范为本地文件路径（兼容 Windows 三斜杠格式）。
func localPathFromFileURL(rawURL string) string {
	localPath := strings.TrimPrefix(rawURL, "file://")
	// 处理 Windows 三斜杠格式 file:///C:/...
	if len(localPath) > 2 && localPath[0] == '/' && localPath[2] == ':' {
		localPath = localPath[1:]
	}
	return strings.ReplaceAll(localPath, "/", string(os.PathSeparator))
}

// FetchPDFWithPages 解析 PDF 的指定页（pdf_parser 专用）。
// pages 非空时按指定页（1-based）；为空且 maxPages>0 时只取前 maxPages 页，
// 发生截断时经 Result.Preamble 说明总页数与用 pages 继续的方式。
// MinerU 路径分别使用精准 API 的 page_ranges 和轻量 API 的 page_range。
// 无页约束时与 Fetch 的 PDF 分支行为一致。
func (f *Fetcher) FetchPDFWithPages(ctx context.Context, rawURL string, pages []int, maxPages int) (*Result, error) {
	f.beginActivity()
	defer f.endActivity()

	if strings.HasPrefix(rawURL, "file://") {
		return f.parseLocalPDFWithPages(ctx, localPathFromFileURL(rawURL), pages, maxPages)
	}

	// 远程 PDF：按 ocr_providers 顺序尝试云端 OCR（与 Fetch 一致）
	var ocrErr error
	if f.CanUseRemotePDFOCR(rawURL) {
		result, err := f.ParseRemotePDFOCRWithPages(ctx, rawURL, pages, maxPages)
		if err == nil {
			return result, nil
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w; %s: %w", i18n.T("fetch.pdfocr.cloud_parse_failed"), err, i18n.T("fetch.webfetch.context_ended"), ctx.Err())
		}
		// MinerU 页数/URL 限制需要上层下载裁切，不能只靠文本回退。
		if errors.Is(err, mineru.ErrPageLimit) || errors.Is(err, mineru.ErrRemoteURLRejected) {
			return nil, err
		}
		ocrErr = err
		log.InfoT("log.fetch.pdfocr.remote_failed_falling", "rawURL", rawURL, "err", err)
	}

	// 其余远程 URL：webfetch 管线按 Content-Type 分流到 PDF 解析，透传页选项
	opts := webfetch.FetchOptions{}
	constrained := false
	if len(pages) > 0 {
		opts.PDFPages = pages
		constrained = true
	} else if maxPages > 0 {
		n := maxPages
		opts.PDFMaxPages = &n
		constrained = true
	}

	var res *webfetch.FetchResult
	var err error
	if constrained {
		res, err = f.engine.FetchWithOpts(ctx, rawURL, opts)
	} else {
		res, err = f.engine.Fetch(ctx, rawURL)
	}
	if err != nil {
		if ocrErr != nil {
			return nil, fmt.Errorf("%s: %w; %s: %w", i18n.T("fetch.pdfocr.cloud_parse_failed"), ocrErr, i18n.T("fetch.webfetch.text_fallback_failed"), wrapClassified(err))
		}
		return nil, wrapClassified(err)
	}

	out := &Result{
		Title:       res.Title,
		Mode:        res.Mode,
		Markdown:    res.Markdown,
		FilePath:    res.FilePath,
		TotalLines:  res.TotalLines,
		TotalChars:  res.TotalChars,
		AgentHint:   cleanAgentHint(res.AgentHint),
		PageCount:   res.PageCount,
		ParseEngine: "pdf-lib",

		RequestedURL: requestedURL(res, rawURL),
		SourceURL:    sourceURL(res, rawURL),
		StatusCode:   res.StatusCode,
		ContentType:  res.ContentType,
		FetchedAt:    res.FetchedAt,
	}
	out.ParsedPages = parsedPDFPageCount(pages, maxPages, out.PageCount)
	out.Preamble = pdfPagesPreamble(out, pages, maxPages)
	if ocrErr != nil {
		out.Preamble = i18n.T("fetch.webfetch.cloud_ocr_imprecise_preamble", "Err", ocrErr) + "\n\n" + out.Preamble
	}
	return out, nil
}

// mineruPageNote 说明已提交的选页请求；MinerU 不保证返回原文件总页数。
// lightweight 区分轻量 API（20 页硬上限、无图片包）与精准 API 文案。
func mineruPageNote(pages []int, maxPages int, lightweight bool, limit int) string {
	if lightweight {
		if len(pages) > 0 {
			return i18n.T("fetch.webfetch.mineru_light_pages", "Count", len(pages))
		}
		if maxPages > 0 {
			if maxPages > limit {
				maxPages = limit
			}
			return i18n.T("fetch.webfetch.mineru_light_first_pages", "Count", maxPages)
		}
		return ""
	}
	if len(pages) > 0 {
		return i18n.T("fetch.webfetch.mineru_pages", "Count", len(pages), "Limit", limit)
	}
	if maxPages > 0 {
		if maxPages > limit {
			maxPages = limit
		}
		return i18n.T("fetch.webfetch.mineru_first_pages", "Count", maxPages, "Limit", limit)
	}
	return ""
}

// pdfPagesPreamble 截断说明：仅「未指定 pages 且按 max_pages 截断」时返回非空。
func pdfPagesPreamble(result *Result, pages []int, maxPages int) string {
	if len(pages) > 0 || maxPages <= 0 || result.PageCount <= 0 || result.PageCount <= maxPages {
		return ""
	}
	end := maxPages * 2
	if end > result.PageCount {
		end = result.PageCount
	}
	return i18n.T("fetch.webfetch.pdf_pages_truncated",
		"Total", result.PageCount, "Max", maxPages, "From", maxPages+1, "To", end)
}

// parseLocalPDF 本地 PDF：优先 ledongthuc/pdf 文本提取；无文本且开启 mineru_ocr 时回退 MinerU。
func (f *Fetcher) parseLocalPDF(ctx context.Context, localPath string) (*Result, error) {
	return f.parseLocalPDFWithPages(ctx, localPath, nil, 0)
}

// ExtractDownloadedPDFText runs only local text engines. A remote OCR request
// may still be pending, and local file OCR has separate permission settings.
func (f *Fetcher) ExtractDownloadedPDFText(ctx context.Context, path string, pages []int, maxPages int) (*Result, error) {
	f.beginActivity()
	defer f.endActivity()
	return f.extractLocalText(ctx, path, pages, maxPages)
}

// parseLocalPDFWithPages parseLocalPDF 的按页版本：pages 非空时按指定页提取，
// 否则 maxPages>0 时截前 N 页。扫描件回退 MinerU OCR 时传递选页范围。
func (f *Fetcher) extractLocalText(ctx context.Context, localPath string, pages []int, maxPages int) (*Result, error) {
	var engineOpts []webfetch.PDFOption
	if len(pages) > 0 {
		engineOpts = append(engineOpts, webfetch.WithPDFPages(pages))
	} else if maxPages > 0 {
		engineOpts = append(engineOpts, webfetch.WithPDFMaxPages(maxPages))
	}

	// 实验性 primary：先试 PDFium，失败后回到纯 Go 库与既有 guard/MinerU 链路。
	if f.pdfiumPrimary() {
		if result, pdfiumErr := f.parseWithPDFium(ctx, localPath, pages, maxPages); pdfiumErr == nil {
			return result, nil
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		} else if !errors.Is(pdfiumErr, pdfium.ErrUnavailable) {
			log.InfoT("log.fetch.webfetch.pdfium_primary_failed", "err", pdfiumErr)
		}
	}

	result, err := f.parsePDFFileOpts(ctx, localPath, engineOpts)
	if err == nil {
		result.Preamble = pdfPagesPreamble(result, pages, maxPages)
		return result, nil
	}

	// 实验性 fallback：本地库失败后先试一次 PDFium，再走 guard/MinerU 分支。
	if f.pdfiumFallback() && ctx.Err() == nil {
		if result, pdfiumErr := f.parseWithPDFium(ctx, localPath, pages, maxPages); pdfiumErr == nil {
			return result, nil
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		} else if !errors.Is(pdfiumErr, pdfium.ErrUnavailable) {
			log.InfoT("log.fetch.webfetch.pdfium_fallback_failed", "err", pdfiumErr)
		}
	}

	return nil, err
}

func (f *Fetcher) parseLocalPDFWithPages(ctx context.Context, localPath string, pages []int, maxPages int) (*Result, error) {
	result, err := f.extractLocalText(ctx, localPath, pages, maxPages)
	if err == nil {
		return result, nil
	}

	if isPDFGuardFailure(err) {
		if upgraded, upgradeErr := f.upgradeMalformedLocalPDF(ctx, localPath, pages, err); upgradeErr == nil {
			return upgraded, nil
		} else if upgraded != nil {
			return upgraded, upgradeErr
		}
		return nil, err
	}

	if !needsOCRFallback(err) {
		return nil, err
	}

	if !f.CanUseLocalPDFOCR() {
		return nil, fmt.Errorf("%w%s", err, i18n.T("fetch.webfetch.scanned_pdf_hint"))
	}

	log.InfoT("log.fetch.pdfocr.local_selected", "localPath", localPath, "provider", f.PrimaryOCRProvider())
	res, ocrErr := f.ocr.ParseFile(ctx, localPath, pages, maxPages)
	if ocrErr == nil {
		return &Result{
			Title:       filepath.Base(localPath),
			Mode:        "inline",
			Markdown:    res.Markdown,
			ParseEngine: res.Engine,
			ParsedPages: res.Pages,
			Preamble:    res.Preamble,
		}, nil
	}
	if errors.Is(ocrErr, mineru.ErrFileTooLarge) {
		return nil, fmt.Errorf("%w%s", err, i18n.T("fetch.webfetch.ocr_fallback_too_large"))
	}
	return nil, fmt.Errorf("%w%s: %w", err, i18n.T("fetch.webfetch.ocr_fallback_failed"), ocrErr)
}

func (f *Fetcher) pdfiumPrimary() bool {
	return f.pdfiumBackend != nil && f.pdfiumMode == pdfium.ModePrimary
}

func (f *Fetcher) pdfiumFallback() bool {
	return f.pdfiumBackend != nil && f.pdfiumMode == pdfium.ModeFallback
}

func (f *Fetcher) parseWithPDFium(ctx context.Context, localPath string, pages []int, maxPages int) (*Result, error) {
	res, err := f.pdfiumBackend.Extract(ctx, localPath, pages, maxPages)
	if err != nil {
		return nil, err
	}
	result := &Result{
		Title:       res.Title,
		Mode:        "inline",
		Markdown:    res.Markdown,
		TotalLines:  res.TotalLines,
		TotalChars:  res.TotalChars,
		PageCount:   res.PageCount,
		ParseEngine: "pdfium",
		ParsedPages: len(res.Pages),
	}
	result.Preamble = pdfPagesPreamble(result, pages, maxPages)
	return result, nil
}

// upgradeMalformedLocalPDF sends a parser abort (panic, timeout, heap budget)
// through MinerU precise archival when a token is available.
func (f *Fetcher) upgradeMalformedLocalPDF(ctx context.Context, localPath string, pages []int, cause error) (*Result, error) {
	if !f.CanUseMinerULocalPDF() {
		return nil, cause
	}
	log.InfoT("log.fetch.webfetch.local_pdf_malformed_escalating", "localPath", localPath, "err", cause)
	local, err := f.mineru.ParseLocalArchive(ctx, localPath, "", pages, f.mineruPageBatch, f.mineruPageBudget)
	if local == nil {
		return nil, fmt.Errorf("%w; %s: %w", cause, i18n.T("fetch.webfetch.pdf_guard_mineru_failed"), err)
	}
	result, formatErr := localArchiveResult(local)
	if result != nil {
		result.Preamble = i18n.T("fetch.webfetch.pdf_guard_mineru_preamble", "Err", cause) + "\n" + result.Preamble
	}
	return result, errors.Join(err, formatErr)
}

// needsOCRFallback 判断本地解析失败是否因无文本层（扫描件等），适合 OCR 回退。
func needsOCRFallback(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, pdfium.ErrNoText) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "no text extracted") ||
		strings.Contains(msg, "scanned/image-based PDF")
}

// parsePDFFile 解析本地 PDF 文件（引擎默认选项）。
func (f *Fetcher) parsePDFFile(ctx context.Context, filePath string) (*Result, error) {
	return f.parsePDFFileOpts(ctx, filePath, nil)
}

// parsePDFFileOpts 解析本地 PDF 文件，opts 传递页选择/页上限给底层引擎。
func (f *Fetcher) parsePDFFileOpts(ctx context.Context, filePath string, opts []webfetch.PDFOption) (*Result, error) {
	return f.parsePDFFileGuarded(ctx, filePath, opts)
}

func (f *Fetcher) parsePDFFileDirect(ctx context.Context, filePath string, opts []webfetch.PDFOption) (*Result, error) {
	res, err := f.engine.ParsePDFFile(ctx, filePath, opts...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("fetch.webfetch.pdf_parse_failed"), err)
	}
	if res.Error != "" {
		return nil, fmt.Errorf("%s: %s", i18n.T("fetch.webfetch.pdf_parse_failed"), res.Error)
	}
	mode := res.Mode
	if mode == "" && res.Markdown != "" {
		mode = "inline"
	}
	return &Result{
		Title:       res.Title,
		Mode:        mode,
		Markdown:    res.Markdown,
		FilePath:    res.FilePath,
		TotalLines:  res.TotalLines,
		TotalChars:  res.TotalChars,
		AgentHint:   cleanAgentHint(res.AgentHint),
		PageCount:   res.PageCount,
		ParseEngine: "pdf-lib",
		ParsedPages: len(res.Pages),
	}, nil
}

// parsedPDFPageCount reports how many pages the PDF pipeline actually read.
// Explicit page selections are authoritative; maxPages truncation is capped by
// the document's own page count. MinerU-only results leave this at zero because
// that path does not report a reliable parsed-page count.
func parsedPDFPageCount(pages []int, maxPages, pageCount int) int {
	if len(pages) > 0 {
		if pageCount <= 0 {
			return len(pages)
		}
		n := 0
		for _, p := range pages {
			if p >= 1 && p <= pageCount {
				n++
			}
		}
		return n
	}
	if maxPages <= 0 || pageCount <= 0 {
		return pageCount
	}
	if pageCount < maxPages {
		return pageCount
	}
	return maxPages
}

// cleanAgentHint 去掉 AgentHint 中的预览部分（空白行和分隔线污染）。
func cleanAgentHint(hint string) string {
	if idx := strings.Index(hint, "预览（"); idx != -1 {
		return strings.TrimRight(hint[:idx], "\n")
	}
	return hint
}

// Close 停止过期文件清理协程并关闭引擎。
func (f *Fetcher) Close() error {
	if f.cleanupStop != nil {
		close(f.cleanupStop)
		f.cleanupStop = nil
	}
	return f.engine.Close()
}

// beginActivity / endActivity 记录抓取活动，供清理协程判定空闲。
func (f *Fetcher) beginActivity() {
	f.inflight.Add(1)
	f.lastActivity.Store(time.Now().UnixNano())
}

func (f *Fetcher) endActivity() {
	f.inflight.Add(-1)
	f.lastActivity.Store(time.Now().UnixNano())
}

// idleForCleanup 判定当前是否处于可清理的空闲态：无进行中抓取，
// 且距上次抓取活动超过 fileCleanupIdleThreshold（lastActivity 零值视为长期空闲）。
func (f *Fetcher) idleForCleanup() bool {
	return f.inflight.Load() == 0 &&
		time.Since(time.Unix(0, f.lastActivity.Load())) >= fileCleanupIdleThreshold
}

// startFileJanitor 启动空闲期过期文件清理协程。上游引擎从不自行清理，
// TTL 若无人驱动就形同虚设：本协程按固定节奏检查，仅在空闲态
// （idleForCleanup）时执行清理，避免与正常抓取抢磁盘 I/O。
func (f *Fetcher) startFileJanitor(ttl time.Duration) {
	f.cleanupStop = make(chan struct{})
	stop := f.cleanupStop
	go func() {
		ticker := time.NewTicker(fileCleanupCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if !f.idleForCleanup() {
					continue
				}
				n, err := f.CleanExpiredFiles()
				if err != nil {
					log.WarnT("log.fetch.webfetch.webfetch_expired_file_cleanup_failed", "err", err)
				} else if n > 0 {
					log.InfoT("log.fetch.webfetch.webfetch_idle_cleanup_finished_deleted_expired", "n", n, "ttl", ttl)
				}
			}
		}
	}()
}

// CleanExpiredFiles 立即清理输出目录中超过 TTL 的落盘文件，返回清理数量。
// 只删除文件名匹配本程序保存模式的 .md 文件；
// 目录、子目录、其它名字或扩展名的文件一律不动，防止误伤。
func (f *Fetcher) CleanExpiredFiles() (int, error) {
	entries, err := os.ReadDir(f.outputDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	deadline := time.Now().Add(-f.fileTTL)
	count := 0
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !fetchcontent.IsWebOutputName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(deadline) {
			continue
		}
		if rmErr := os.Remove(filepath.Join(f.outputDir, entry.Name())); rmErr == nil {
			count++
		} else {
			log.WarnT("log.fetch.webfetch.webfetch_expired_file_deletion_failed", "name", entry.Name(), "rmErr", rmErr)
		}
	}
	return count, nil
}

// classifyError 将 go-webfetch 的错误分类为面向用户的错误信息（按当前语言渲染）
// 并给出稳定错误码；文案随语言变化，错误码保持不变。
func classifyError(err error) (string, errcode.Code) {
	var notFound *webfetch.NotFoundError
	var waf *webfetch.WAFError
	var empty *webfetch.EmptyContentError
	var ssrf *webfetch.SSRFError
	var timeout *webfetch.TimeoutError

	switch {
	case errors.As(err, &notFound):
		return i18n.T("fetch.webfetch.err_page_not_found", "Status", notFound.StatusCode), errcode.NoResult
	case errors.As(err, &waf):
		return i18n.T("fetch.webfetch.err_waf"), errcode.Challenge
	case errors.As(err, &empty):
		return i18n.T("fetch.webfetch.err_empty_maybe_antibot"), errcode.Challenge
	case errors.As(err, &ssrf):
		return i18n.T("fetch.webfetch.err_private_address"), errcode.Blocked
	case errors.As(err, &timeout):
		return i18n.T("fetch.webfetch.err_timeout"), errcode.Timeout
	default:
		return i18n.T("fetch.webfetch.err_fetch_failed", "Err", err), errcode.Unknown
	}
}

// wrapClassified 在保留原有「本地化描述: 原始错误」文本的同时附上错误码。
// Unknown 不附加错误码，留给调用方的关键词兜底。
func wrapClassified(err error) error {
	prefix, code := classifyError(err)
	if code == "" || code == errcode.Unknown {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	return fmt.Errorf("%w: %w", errcode.New(code, prefix), err)
}
