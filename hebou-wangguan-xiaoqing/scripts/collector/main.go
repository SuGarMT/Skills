package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	htmlpkg "html"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("hebou-collector", flag.ContinueOnError)
	year := flags.Int("year", 0, "四位发布日期年份（与 --start/--end 二选一）")
	startDate := flags.String("start", "", "起始发布日期 YYYY-MM-DD（闭区间）")
	endDate := flags.String("end", "", "结束发布日期 YYYY-MM-DD（闭区间）")
	addr := flags.String("url", "", "一个栏目或原文的 HTTP(S) URL（单入口模式必填）")
	column := flags.String("column", "", "写入 JSON 的栏目名称，由调用方提供")
	output := flags.String("output", "", "JSON 文件路径，省略时写入标准输出")
	columnsDir := flags.String("columns-dir", "", "references/columns 目录路径（启用批量采集模式）")
	schools := flags.String("schools", "全部", "批量模式：学校编号/名称，逗号分隔，或「全部」")
	types := flags.String("types", "全部", "批量模式：新闻类型，逗号分隔，或「全部」")
	columns := flags.String("columns", "", "批量模式：栏目编号/名称，逗号分隔，或「全部」（可选）")
	outDir := flags.String("out-dir", "", "批量模式：输出目录（必填）")
	concurrency := flags.Int("concurrency", 4, "批量模式：学校维度并发数")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	from, to, resolvedYear, err := resolveDateRange(*year, *startDate, *endDate)
	if err != nil || flags.NArg() != 0 {
		if err != nil {
			return err
		}
		return fmt.Errorf("存在多余的位置参数，请检查命令行选项")
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	if strings.TrimSpace(*columnsDir) != "" {
		if strings.TrimSpace(*outDir) == "" {
			return fmt.Errorf("批量模式请传入 --out-dir 输出目录")
		}
		return runBatch(batchOptions{
			columnsDir:  *columnsDir,
			outDir:      *outDir,
			schools:     splitFilter(*schools),
			types:       splitFilter(*types),
			columns:     splitFilter(*columns),
			year:        resolvedYear,
			startDate:   from,
			endDate:     to,
			concurrency: *concurrency,
		}, client, stdout)
	}
	start := resolveURL("", *addr)
	if start == "" {
		return fmt.Errorf("请传入 --url HTTP(S)地址（单入口模式），或 --columns-dir 目录 --out-dir 输出目录（批量模式）")
	}
	c := collector{year: resolvedYear, startDate: from, endDate: to, fetch: func(addr string) (page, error) {
		return fetchPage(client, addr)
	}}
	result := c.collect(start)
	result.Column = *column
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if *output == "" {
		return encoder.Encode(result)
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*output, append(data, '\n'), 0644)
}

func resolveDateRange(year int, startRaw, endRaw string) (string, string, int, error) {
	s := strings.TrimSpace(startRaw)
	e := strings.TrimSpace(endRaw)
	if s != "" || e != "" {
		if year != 0 {
			return "", "", 0, fmt.Errorf("--year 与 --start/--end 不能同时传入")
		}
		if s == "" || e == "" {
			return "", "", 0, fmt.Errorf("请同时传入 --start 与 --end（格式 YYYY-MM-DD）")
		}
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return "", "", 0, fmt.Errorf("--start 日期格式错误，应为 YYYY-MM-DD：%s", s)
		}
		if _, err := time.Parse("2006-01-02", e); err != nil {
			return "", "", 0, fmt.Errorf("--end 日期格式错误，应为 YYYY-MM-DD：%s", e)
		}
		if s > e {
			return "", "", 0, fmt.Errorf("--start (%s) 不能晚于 --end (%s)", s, e)
		}
		resolvedYear := 0
		if len(s) == 10 && len(e) == 10 && s[:4] == e[:4] && s[4:] == "-01-01" && e[4:] == "-12-31" {
			t, _ := time.Parse("2006-01-02", s)
			resolvedYear = t.Year()
		}
		return s, e, resolvedYear, nil
	}
	if year < 1000 || year > 9999 {
		return "", "", 0, fmt.Errorf("请传入 --year 四位年份，或 --start YYYY-MM-DD --end YYYY-MM-DD")
	}
	return fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year), year, nil
}

func fetchPage(client *http.Client, addr string) (page, error) {
	req, err := http.NewRequest(http.MethodGet, addr, nil)
	if err != nil {
		return page{}, err
	}
	req.Header.Set("User-Agent", "HEBOU-News-Collector/1.0")
	if strings.Contains(addr, "/blocks/") || strings.Contains(addr, "/Designer/Common/GetData") {
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
	}
	resp, err := client.Do(req)
	if err != nil {
		return page{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return page{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	finalURL := resp.Request.URL.String()
	if strings.Contains(contentType, "application/pdf") || strings.HasPrefix(contentType, "video/") || isDirectMediaLink(finalURL) {
		return page{url: finalURL, pdf: true}, nil
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return page{}, err
	}
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		return page{url: finalURL, pdf: true}, nil
	}
	if len(data) > limit {
		return page{}, fmt.Errorf("页面超过 8 MB")
	}
	if strings.Contains(finalURL, "/Designer/Common/GetData") {
		if rendered, ok := renderWanwangJSON(data); ok {
			return page{url: finalURL, body: strings.NewReader(rendered)}, nil
		}
	}
	if bytes.Contains(data, []byte("smart-design-mode")) && bytes.Contains(data, []byte("Body.js")) {
		if decoded, ok := fetchWanwangBody(client, finalURL, data); ok {
			return page{url: finalURL, body: strings.NewReader(decoded)}, nil
		}
	}
	reader, err := charset.NewReader(bytes.NewReader(data), contentType)
	if err != nil {
		return page{}, err
	}
	return page{url: finalURL, body: reader}, nil
}

var (
	wanwangBodySrc = regexp.MustCompile(`src=['"]([^'"]+Body\.js[^'"]*)['"]`)
	wanwangDocWr   = regexp.MustCompile(`(?s)document\.write\('(.*)'\)\s*;?\s*$`)
	unescapedQuote = regexp.MustCompile(`(^|[^\\])"`)
)

func fetchWanwangBody(client *http.Client, pageURL string, shell []byte) (string, bool) {
	m := wanwangBodySrc.FindSubmatch(shell)
	if m == nil {
		return "", false
	}
	jsURL := resolveURL(pageURL, string(m[1]))
	if jsURL == "" {
		return "", false
	}
	req, err := http.NewRequest(http.MethodGet, jsURL, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", pageURL)
	resp, err := client.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	jsData, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", false
	}
	wm := wanwangDocWr.FindSubmatch(jsData)
	if wm == nil {
		return "", false
	}
	raw := strings.ReplaceAll(string(wm[1]), `\'`, `'`)
	raw = unescapedQuote.ReplaceAllString(raw, `${1}\"`)
	var decoded string
	if err := json.Unmarshal([]byte(`"`+raw+`"`), &decoded); err != nil {
		return "", false
	}
	return decoded, true
}

func renderWanwangJSON(data []byte) (string, bool) {
	var resp struct {
		IsSuccess bool `json:"IsSuccess"`
		Data      []struct {
			Name    string `json:"Name"`
			LinkURL string `json:"LinkUrl"`
			QTime   string `json:"QTime"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || !resp.IsSuccess {
		return "", false
	}
	var b strings.Builder
	b.WriteString("<ul>")
	for _, it := range resp.Data {
		if it.LinkURL == "" || it.Name == "" {
			continue
		}
		fmt.Fprintf(&b, `<li><a href="%s">%s</a><span>%s</span></li>`,
			htmlpkg.EscapeString(it.LinkURL), htmlpkg.EscapeString(it.Name), htmlpkg.EscapeString(it.QTime))
	}
	b.WriteString("</ul>")
	return b.String(), true
}
