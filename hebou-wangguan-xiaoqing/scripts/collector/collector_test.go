package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRunUsesProvidedColumnName(t *testing.T) {
	const addr = "http://127.0.0.1:1/index/xskd.htm"
	for _, column := range []string{"专题聚焦", ""} {
		args := []string{"--year", "2026", "--url", addr}
		if column != "" {
			args = append(args, "--column", column)
		}
		var output bytes.Buffer
		if err := run(args, &output); err != nil {
			t.Fatal(err)
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(output.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if column == "" {
			if _, ok := raw["column"]; ok {
				t.Fatalf("兼容旧调用失败：%s", output.String())
			}
			continue
		}
		if string(raw["column"]) != `"`+column+`"` || string(raw["url"]) != `"`+addr+`"` {
			t.Fatalf("栏目名称或入口错误：%s", output.String())
		}
	}
}

func TestCollectMovedParent(t *testing.T) {
	const base = "https://www.hebnetu.edu.cn"
	const root = base + "/moved.htm"
	list := func(content string) string {
		return `<section class="n_news_detail"><ul class="list_box_21">` + content + `</ul></section>`
	}
	item := func(href, date string) string {
		return `<li><a href="` + href + `"><div class="time">` + date + `</div><h5>列表标题</h5></a></li>`
	}
	article := `<section class="n_news_detail"><h3>正文标题</h3><span>发布时间：2026年1月1日</span><div class="v_news_content"><p>第一段。</p><p>第二段。</p></div></section>`
	pages := map[string]string{
		root:                    `<div id="sub_nav_content"><a href="moved/sub.htm">子栏目</a><a href="https://xuebao.hebnetu.edu.cn/">学报</a></div>` + list(item("info/10/2.htm", "<h3>31</h3><h6>2025-12</h6>")) + `<span class="p_next"><a href="moved/2.htm">下页</a></span>`,
		base + "/moved/2.htm":   list(item("../info/10/1.htm", "2026-01-01") + item("../info/10/3.htm", "2026-02-02")),
		base + "/moved/sub.htm": list(item("../info/10/1.htm", "2026-01-01")),
		base + "/info/10/1.htm": article,
	}
	requests := map[string]int{}
	c := collector{year: 2026, fetch: func(addr string) (page, error) {
		requests[addr]++
		body, ok := pages[addr]
		if !ok {
			return page{}, fmt.Errorf("HTTP 404")
		}
		return page{url: addr, body: strings.NewReader(body)}, nil
	}}
	r := c.collect(root)
	if len(r.Articles) != 2 || r.Articles[1].Title != "正文标题" || r.Articles[1].Body != "第一段。\n第二段。" || len(r.Articles[1].ListingURLs) != 2 {
		t.Fatalf("条目、正文或来源有误：%+v", r.Articles)
	}
	if len(r.Missing) != 1 || r.Missing[0].Stage != "article" || r.Missing[0].URL != base+"/info/10/3.htm" {
		t.Fatalf("正文缺项有误：%+v", r.Missing)
	}
	if requests[base+"/info/10/2.htm"] != 0 || requests[base+"/info/10/1.htm"] != 1 || requests["https://xuebao.hebnetu.edu.cn/"] != 0 {
		t.Fatalf("跨年、重复或站外栏目请求有误：%v", requests)
	}
}

func TestCollectReportsLayoutAndPaginationGaps(t *testing.T) {
	const root = "https://www.hebnetu.edu.cn/empty.htm"
	for _, tc := range []struct{ markup, missing string }{
		{`<section class="n_news_detail"><ul class="list_box_21"></ul>共0条</section>`, ""},
		{`<html><title>访问提示</title></html>`, "list"},
		{`<section class="n_news_detail"><ul class="list_box_21"></ul><span class="p_next"><a href="empty/2.htm">下页</a></span></section>`, "list"},
	} {
		c := collector{year: 2026, fetch: func(addr string) (page, error) {
			if addr != root {
				return page{}, fmt.Errorf("HTTP 503")
			}
			return page{url: addr, body: strings.NewReader(tc.markup)}, nil
		}}
		r := c.collect(root)
		if tc.missing == "" && len(r.Missing) != 0 || tc.missing != "" && (len(r.Missing) == 0 || r.Missing[0].Stage != tc.missing) {
			t.Fatalf("缺项结果异常：%+v，输入 %s", r.Missing, tc.markup)
		}
	}
}

func TestCollectBypassesMissingPageAndChecksConflictingDates(t *testing.T) {
	const root = "https://www.hebnetu.edu.cn/changed.htm"
	const story = "https://www.hebnetu.edu.cn/info/1/1.htm"
	pages := map[string]string{
		root: `<section class="n_news_detail"><ul class="list_box_21"><li><a href="` + story + `"><time>2025-12-31</time><h5>标题</h5></a></li></ul><span class="p_pages"><a href="changed/2.htm">下页</a><a href="changed/3.htm">3</a></span></section>`,
		"https://www.hebnetu.edu.cn/changed/3.htm": `<section class="n_news_detail"><ul class="list_box_21"><li><a href="` + story + `"><time>2026-01-01</time><h5>标题</h5></a></li></ul></section>`,
		story: `<section class="n_news_detail"><h3>文章标题</h3><span>发布时间：2026年1月2日</span><div class="v_news_content"><p>正文</p></div></section>`,
	}
	c := collector{year: 2026, fetch: func(addr string) (page, error) {
		if body, ok := pages[addr]; ok {
			return page{url: addr, body: strings.NewReader(body)}, nil
		}
		return page{}, fmt.Errorf("HTTP 404")
	}}
	r := c.collect(root)
	if len(r.Missing) != 1 || r.Missing[0].URL != "https://www.hebnetu.edu.cn/changed/2.htm" || len(r.Articles) != 1 || r.Articles[0].Date != "2026-01-02" {
		t.Fatalf("分页恢复或日期核对失败：%+v", r)
	}
}

func TestUndatedArticlesAreOutsideScope(t *testing.T) {
	r := result{Articles: []article{}, Missing: []gap{}}
	r.addArticle(article{URL: "https://example.test/a", Body: "有正文，无日期"}, "", "2026-01-01", "2026-12-31")
	r.addArticle(article{URL: "https://example.test/b"}, "HTTP 404", "2026-01-01", "2026-12-31")
	r.addArticle(article{URL: "https://example.test/c", Date: "2026-03-01", DateSource: "listing", dateConflict: true}, "", "2026-01-01", "2026-12-31")
	r.addArticle(article{URL: "https://example.test/d", Date: "2026-03-01", DateSource: "listing"}, "正文未取得", "2026-01-01", "2026-12-31")
	if len(r.Articles) != 1 || len(r.Missing) != 1 || r.Articles[0].URL != r.Missing[0].URL || r.Missing[0].Stage != "article" {
		t.Fatalf("日期过滤或正文缺项有误：%+v", r)
	}
}

func TestCollectExactDateRange(t *testing.T) {
	const base = "https://city.example.edu.cn"
	const root = base + "/news.html"
	pages := map[string]string{
		root: `<ul>
			<li><a href="/show?id=1"><p>早于区间的新闻标题</p></a><span>2026-02-28</span></li>
			<li><a href="/show?id=2"><p>区间起始日新闻标题</p></a><span>2026-03-01</span></li>
			<li><a href="/show?id=3"><p>区间内新闻标题示例</p></a><span>2026-04-15</span></li>
			<li><a href="/show?id=4"><p>晚于区间的新闻标题</p></a><span>2026-05-01</span></li>
		</ul><div class="pagination"><a href="/news.html?page=2">下一页</a></div>`,
		base + "/news.html?page=2": `<ul>
			<li><a href="/show?id=5"><p>第二页区间结束日新闻</p></a><span>2026-04-30</span></li>
		</ul>`,
		base + "/show?id=2": `<div class="news_content"><p>起日正文内容。</p></div>`,
		base + "/show?id=3": `<div class="news_content"><p>中段正文内容。</p></div>`,
		base + "/show?id=5": `<div class="news_content"><p>末日正文内容。</p></div>`,
	}
	requests := map[string]int{}
	c := collector{startDate: "2026-03-01", endDate: "2026-04-30", fetch: func(addr string) (page, error) {
		requests[addr]++
		if body, ok := pages[addr]; ok {
			return page{url: addr, body: strings.NewReader(body)}, nil
		}
		return page{}, fmt.Errorf("HTTP 404")
	}}
	r := c.collect(root)
	if r.StartDate != "2026-03-01" || r.EndDate != "2026-04-30" || r.Year != 0 {
		t.Fatalf("日期区间元数据有误：%+v", r)
	}
	if len(r.Articles) != 3 || len(r.Missing) != 0 {
		t.Fatalf("精确日期区间采集结果有误：articles=%+v missing=%+v", r.Articles, r.Missing)
	}
	if requests[base+"/show?id=1"] != 0 || requests[base+"/show?id=4"] != 0 {
		t.Fatalf("区间外文章不应被请求：%v", requests)
	}
}

func TestResolveDateRangeValidation(t *testing.T) {
	if from, to, y, err := resolveDateRange(2025, "", ""); err != nil || from != "2025-01-01" || to != "2025-12-31" || y != 2025 {
		t.Fatalf("年份展开失败：%s %s %d %v", from, to, y, err)
	}
	if from, to, y, err := resolveDateRange(0, "2025-03-01", "2025-06-30"); err != nil || from != "2025-03-01" || to != "2025-06-30" || y != 0 {
		t.Fatalf("起止日期解析失败：%s %s %d %v", from, to, y, err)
	}
	if _, _, _, err := resolveDateRange(0, "2025-06-30", "2025-03-01"); err == nil {
		t.Fatal("start > end 应报错")
	}
	if _, _, _, err := resolveDateRange(2025, "2025-01-01", "2025-06-30"); err == nil {
		t.Fatal("同时传 year 和 start/end 应报错")
	}
}

func TestLoadBatchEntriesFromRealColumns(t *testing.T) {
	dir := "../../references/columns"
	entries, skipped, err := loadBatchEntries(batchOptions{
		columnsDir: dir,
		schools:    []string{"全部"},
		types:      []string{"全部"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 120 {
		t.Fatalf("展开入口数过少：%d", len(entries))
	}
	if !contains(skipped, "唐山开放大学") {
		t.Fatalf("预期跳过唐山开放大学，实际：%v", skipped)
	}
	filtered, _, err := loadBatchEntries(batchOptions{
		columnsDir: dir,
		schools:    []string{"00", "06"},
		types:      []string{"媒体关注"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 2 || filtered[0].School != "河北开放大学" || filtered[1].School != "保定开放大学" {
		t.Fatalf("按学校与新闻类型筛选结果有误：%+v", filtered)
	}
}

func TestArticleTitleSkipsPrevNextHeading(t *testing.T) {
	const addr = "https://www.hebnetu.edu.cn/info/1023/17706.htm"
	markup := `<section class="n_news_detail"><h3>真实新闻标题示例</h3><span>发布时间：2026年12月24日</span><div class="v_news_content"><p>正文内容。</p></div><h1 class="highlight next">下一篇：错误导航标题</h1></section>`
	c := collector{year: 2026, fetch: func(a string) (page, error) {
		return page{url: a, body: strings.NewReader(markup)}, nil
	}}
	r := c.collect(addr)
	if len(r.Articles) != 1 || r.Articles[0].Title != "真实新闻标题示例" {
		t.Fatalf("标题提取错误：%+v", r.Articles)
	}
}

func TestCollectKeepsOnlyBodyImageLinks(t *testing.T) {
	const addr = "https://www.hebnetu.edu.cn/info/1023/1.htm"
	markup := `<img src="/logo.jpg"><section class="n_news_detail"><h3>图文报道</h3><span>发布时间：2026年1月1日</span><div class="v_news_content"><p>第一段</p><img src="/photo.jpg"><img src="/photo.jpg#duplicate"><img src="/placeholder.gif" data-src="second.jpg"><img src="data:image/png;base64,eA=="></div></section>`
	c := collector{year: 2026, fetch: func(addr string) (page, error) {
		return page{url: addr, body: strings.NewReader(markup)}, nil
	}}
	r := c.collect(addr)
	if len(r.Articles) != 1 || len(r.Missing) != 0 {
		t.Fatalf("正文结果异常：%+v", r)
	}
	got := strings.Join(r.Articles[0].Images, ",")
	want := "https://www.hebnetu.edu.cn/photo.jpg,https://www.hebnetu.edu.cn/info/1023/second.jpg"
	if got != want {
		t.Fatalf("正文图片错误：得到 %q，希望 %q", got, want)
	}
}

func TestCollectRecordsMediaOnlyArticles(t *testing.T) {
	const root = "https://www.hebnetu.edu.cn/policies.htm"
	const pdf = "https://www.hebnetu.edu.cn/policy.pdf"
	const imageStory = "https://www.hebnetu.edu.cn/info/1023/1.htm"
	const embeddedPDFStory = "https://www.hebnetu.edu.cn/info/1023/2.htm"
	const unavailablePDF = "https://www.hebnetu.edu.cn/unavailable.pdf"
	const emptyStory = "https://www.hebnetu.edu.cn/info/1023/3.htm"
	pages := map[string]string{root: `<section class="n_news_detail"><ul class="list_box_21">`}
	contents := map[string]string{imageStory: `<img src="/photo.jpg">`, embeddedPDFStory: `<iframe src="/attachment.pdf"></iframe>`, emptyStory: ""}
	for _, addr := range []string{pdf, imageStory, embeddedPDFStory, unavailablePDF, emptyStory} {
		pages[root] += `<li><a href="` + addr + `"><time>2026-01-01</time><h5>列表标题</h5></a></li>`
		if body, ok := contents[addr]; ok {
			pages[addr] = `<section class="n_news_detail"><h3>原文标题</h3><div class="v_news_content">` + body + `</div></section>`
		}
	}
	pages[root] += `</ul></section>`
	c := collector{year: 2026, fetch: func(addr string) (page, error) {
		if addr == pdf {
			return page{url: pdf, pdf: true}, nil
		}
		if body, ok := pages[addr]; ok {
			return page{url: addr, body: strings.NewReader(body)}, nil
		}
		return page{}, fmt.Errorf("HTTP 404")
	}}
	r := c.collect(root)
	if len(r.Articles) != 5 || len(r.Missing) != 2 || r.Missing[0].URL != unavailablePDF || r.Missing[1].URL != emptyStory {
		t.Fatalf("收录或缺项错误：%+v", r)
	}
	if !contains(r.Articles[0].Attachments, pdf) || len(r.Articles[1].Images) != 1 || !contains(r.Articles[2].Attachments, "https://www.hebnetu.edu.cn/attachment.pdf") || !contains(r.Articles[3].Attachments, unavailablePDF) {
		t.Fatalf("媒体地址错误：%+v", r.Articles)
	}
}
