package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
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
	year := flags.Int("year", 0, "四位发布日期年份（必填）")
	addr := flags.String("url", "", "一个栏目或原文的 HTTP(S) URL（必填）")
	column := flags.String("column", "", "写入 JSON 的栏目名称，由调用方提供")
	output := flags.String("output", "", "JSON 文件路径，省略时写入标准输出")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	start := resolveURL("", *addr)
	if *year < 1000 || *year > 9999 || start == "" || flags.NArg() != 0 {
		return fmt.Errorf("请传入 --year 四位年份 --url HTTP(S)地址，可选 --output 文件路径")
	}
	client := &http.Client{Timeout: 20 * time.Second}
	c := collector{year: *year, fetch: func(addr string) (page, error) {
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

func fetchPage(client *http.Client, addr string) (page, error) {
	req, err := http.NewRequest(http.MethodGet, addr, nil)
	if err != nil {
		return page{}, err
	}
	req.Header.Set("User-Agent", "HEBOU-News-Collector/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return page{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return page{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	contentType := resp.Header.Get("Content-Type")
	finalURL := resp.Request.URL.String()
	if strings.Contains(contentType, "application/pdf") {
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
	reader, err := charset.NewReader(bytes.NewReader(data), contentType)
	if err != nil {
		return page{}, err
	}
	return page{url: finalURL, body: reader}, nil
}
