package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var (
	permalinkPattern = regexp.MustCompile(`^/info/[^/]+/[^/]+\.html?$`)
	datePattern      = regexp.MustCompile(`\b(\d{4})[-./年]\s*(\d{1,2})[-./月]\s*(\d{1,2})`)
	labelDatePattern = regexp.MustCompile(`(?:发布时间|发布日期|发稿时间|发布于)\s*[:：]?\s*(\d{4}[-./年]\s*\d{1,2}[-./月]\s*\d{1,2})`)
	emptyPattern     = regexp.MustCompile(`共\s*0\s*条|暂无(?:内容|数据|记录)`)
	pagePattern      = regexp.MustCompile(`^\d+\.html?$`)
	refreshPattern   = regexp.MustCompile(`(?i)url\s*=\s*['"]?([^'";\s]+)`)
	pdfImagesPattern = regexp.MustCompile(`vsb_pdf_image_data\s*=\s*(\[[^\]]+\])`)
	nextPageText     = regexp.MustCompile(`^(?:下一页|下页|next|›|»|>)$`)
	pageNumberText   = regexp.MustCompile(`^\d+$`)
)

type listing struct {
	items      []article
	pages      []string
	children   []string
	recognized bool
}

func parseListing(doc *html.Node, base string, scope *url.URL) listing {
	var out listing
	content := first(doc, func(n *html.Node) bool { return hasClass(n, "n_news_detail") })
	if content == nil {
		if pager := first(doc, func(n *html.Node) bool { return n.Data == "div" && hasClass(n, "xn-pager") && attr(n, "jp-htmlid") != "" }); pager != nil {
			targetID := "ulList_" + attr(pager, "jp-htmlid")
			content = first(doc, func(n *html.Node) bool { return attr(n, "id") == targetID })
		}
	}
	if content == nil {
		content = first(doc, func(n *html.Node) bool { return hasClass(n, "n_right", "contsub14_14_r") || n.Data == "main" })
	}
	if content == nil {
		content = doc
	}
	for _, a := range selectNodes(content, func(n *html.Node) bool { return n.Data == "a" }) {
		addr := resolveURL(base, attr(a, "href"))
		if addr == "" || addr == base {
			continue
		}
		if withinClass(a, "p_next", "p_pages") || attr(a, "rel") == "next" {
			continue
		}
		if scopedChild(addr, scope) {
			if !contains(out.children, addr) {
				out.children = append(out.children, addr)
			}
			out.recognized = true
			continue
		}
		if !withinClass(a, "list_box_21", "list_box_20", "list_box_12", "n_list", "ny_list") && (content == doc || !isPermalink(addr)) {
			continue
		}
		if sameHost(addr, scope) && withinClass(a, "pic22") {
			continue
		}
		titleNode := first(a, func(n *html.Node) bool {
			return (n.Data == "h5" || n.Data == "h4" || n.Data == "h3") && !withinClass(n, "time", "date")
		})
		title := choose(nodeText(titleNode), attr(a, "title"), nodeText(a))
		if title == "" {
			continue
		}
		date := listDate(a)
		item := article{URL: addr, Title: title, Date: date}
		if date != "" {
			item.DateSource = "listing"
		}
		out.items = append(out.items, item)
		out.recognized = true
	}
	var nextLinks, pageNumLinks []string
	for _, a := range selectNodes(doc, func(n *html.Node) bool {
		return n.Data == "a" && (withinClass(n, "p_next", "p_pages") || attr(n, "rel") == "next" || isGenericPageLink(n))
	}) {
		addr := resolveURL(base, attr(a, "href"))
		if addr == "" || addr == base || !sameHost(addr, scope) {
			continue
		}
		if withinClass(a, "p_next", "p_pages") || attr(a, "rel") == "next" || nextPageText.MatchString(strings.ToLower(strings.TrimSpace(nodeText(a)))) {
			if !contains(nextLinks, addr) {
				nextLinks = append(nextLinks, addr)
			}
		} else if !contains(pageNumLinks, addr) {
			pageNumLinks = append(pageNumLinks, addr)
		}
	}
	if len(nextLinks) > 0 {
		out.pages = append(out.pages, nextLinks...)
	} else {
		out.pages = append(out.pages, pageNumLinks...)
	}
	for _, addr := range parsePagingProp(doc, base, scope) {
		if !contains(out.pages, addr) {
			out.pages = append(out.pages, addr)
		}
	}
	if first(doc, func(n *html.Node) bool { return hasClass(n, "m-nodata") }) != nil {
		out.recognized = true
	} else {
		for _, addr := range parseWanwangPager(doc, base, scope) {
			if !contains(out.pages, addr) {
				out.pages = append(out.pages, addr)
			}
		}
	}
	if len(out.items) == 0 {
		out.items = parseGenericItems(content, base)
		if len(out.items) > 0 {
			out.recognized = true
		}
	}
	navigation := first(doc, func(n *html.Node) bool { return attr(n, "id") == "sub_nav_content" })
	for _, a := range selectNodes(navigation, func(n *html.Node) bool { return n.Data == "a" }) {
		addr := resolveURL(base, attr(a, "href"))
		if addr != base && scopedChild(addr, scope) {
			if !contains(out.children, addr) {
				out.children = append(out.children, addr)
			}
			out.recognized = true
		}
	}
	out.recognized = out.recognized || emptyPattern.MatchString(nodeText(content)) || first(doc, func(n *html.Node) bool { return hasClass(n, "p_list") }) != nil
	return out
}

func metaRefreshURL(doc *html.Node, base string) string {
	n := first(doc, func(n *html.Node) bool {
		return n.Data == "meta" && strings.EqualFold(attr(n, "http-equiv"), "refresh")
	})
	if n == nil {
		return ""
	}
	m := refreshPattern.FindStringSubmatch(attr(n, "content"))
	if m == nil {
		return ""
	}
	return resolveURL(base, m[1])
}

func parsePagingProp(doc *html.Node, base string, scope *url.URL) []string {
	var pages []string
	for _, input := range selectNodes(doc, func(n *html.Node) bool {
		return n.Data == "input" && strings.HasPrefix(attr(n, "id"), "pagingProp_")
	}) {
		blockID := strings.TrimPrefix(attr(input, "id"), "pagingProp_")
		var prop struct {
			AppURL     string `json:"AppUrl"`
			Page       int    `json:"page"`
			TotalPages int    `json:"totalPages"`
			ColID      string `json:"colid"`
			TID        string `json:"tid"`
			Fix        string `json:"fix"`
		}
		if err := json.Unmarshal([]byte(attr(input, "value")), &prop); err != nil {
			continue
		}
		if prop.Page < 1 || prop.Page >= prop.TotalPages || prop.ColID == "" || prop.TID == "" || blockID == "" {
			continue
		}
		fix := prop.Fix
		if fix == "" {
			fix = "0"
		}
		rel := fmt.Sprintf("%s/columns/%s/templates/%s/blocks/%s?page=%d&fix=%s", prop.AppURL, prop.ColID, prop.TID, blockID, prop.Page+1, fix)
		if addr := resolveURL(base, rel); addr != "" && addr != base && sameHost(addr, scope) {
			pages = append(pages, addr)
		}
	}
	return pages
}

func parseWanwangPager(doc *html.Node, base string, scope *url.URL) []string {
	var pages []string
	for _, div := range selectNodes(doc, func(n *html.Node) bool {
		return n.Data == "div" && hasClass(n, "xn-pager")
	}) {
		total, _ := strconv.Atoi(attr(div, "jp-totalpages"))
		cid := attr(div, "jp-cid")
		listType := attr(div, "jp-listtype")
		pageSize := attr(div, "jp-pagesize")
		if total <= 1 || cid == "" || listType == "" {
			continue
		}
		if pageSize == "" {
			pageSize = "15"
		}
		for p := 2; p <= total; p++ {
			q := url.Values{}
			q.Set("dataType", listType)
			q.Set("selectCategory", cid)
			q.Set("pageIndex", strconv.Itoa(p-1))
			q.Set("pageSize", pageSize)
			q.Set("dateFormater", "yyyy-MM-dd")
			q.Set("orderByField", choose(attr(div, "jp-orderbyfield"), "createtime"))
			q.Set("orderByType", choose(attr(div, "jp-orderbytype"), "desc"))
			q.Set("setTop", "true")
			rel := "/Designer/Common/GetData?" + q.Encode()
			if addr := resolveURL(base, rel); addr != "" && sameHost(addr, scope) {
				pages = append(pages, addr)
			}
		}
	}
	return pages
}

func isGenericPageLink(a *html.Node) bool {
	txt := strings.ToLower(strings.TrimSpace(nodeText(a)))
	if nextPageText.MatchString(txt) {
		return true
	}
	if pageNumberText.MatchString(txt) && withinClassSubstring(a, "page", "pager", "pagination", "fenye") {
		return true
	}
	return false
}

func parseGenericItems(content *html.Node, base string) []article {
	var items []article
	seen := map[string]bool{}
	containers := selectNodes(content, func(n *html.Node) bool {
		return n.Data == "li" || n.Data == "article" || n.Data == "dl" || hasClass(n, "p_loopitem", "full-img-card")
	})
	for _, box := range containers {
		if withinTag(box, "nav", "header", "footer", "aside") || withinClassSubstring(box, "nav", "menu", "page", "pager", "pagination", "footer", "header", "sidebar") {
			continue
		}
		boxText := nodeText(box)
		date := parseDate(boxText)
		if date == "" && box.Data != "article" && !withinClass(box, "news_list", "ywkxCon", "full-img-card") {
			continue
		}
		var bestA *html.Node
		var bestTitle string
		for _, a := range selectNodes(box, func(n *html.Node) bool { return n.Data == "a" }) {
			addr := resolveURL(base, attr(a, "href"))
			if addr == "" || addr == base {
				continue
			}
			titleNode := first(a, func(n *html.Node) bool {
				return n.Data == "h1" || n.Data == "h2" || n.Data == "h3" || n.Data == "h4" || n.Data == "h5" || n.Data == "p" || n.Data == "em"
			})
			title := choose(nodeText(titleNode), attr(a, "title"), stripDate(nodeText(a)))
			if len([]rune(title)) < 4 {
				continue
			}
			if len([]rune(title)) > len([]rune(bestTitle)) {
				bestA, bestTitle = a, title
			}
		}
		if bestA == nil {
			continue
		}
		addr := resolveURL(base, attr(bestA, "href"))
		if seen[addr] {
			continue
		}
		seen[addr] = true
		if date == "" {
			date = parseDate(addr)
		}
		item := article{URL: addr, Title: bestTitle, Date: date}
		if date != "" {
			item.DateSource = "listing"
		}
		items = append(items, item)
	}
	return items
}

func stripDate(s string) string {
	cleaned := datePattern.ReplaceAllString(s, "")
	cleaned = strings.Trim(cleaned, "[]()【】 \t\r\n-:")
	return strings.Join(strings.Fields(cleaned), " ")
}

func listDate(a *html.Node) string {
	n := first(a, func(n *html.Node) bool { return hasClass(n, "time", "date") || n.Data == "time" })
	if n == nil && a.Parent != nil && a.Parent.Data == "li" {
		n = first(a.Parent, func(n *html.Node) bool { return hasClass(n, "time", "date") || n.Data == "time" })
	}
	if n == nil {
		if d := parseDate(nodeText(a)); d != "" {
			return d
		}
		if a.Parent != nil && a.Parent.Data == "li" {
			return parseDate(nodeText(a.Parent))
		}
		return ""
	}
	day := first(n, func(n *html.Node) bool { return n.Data == "h3" })
	month := first(n, func(n *html.Node) bool { return n.Data == "h6" })
	if day != nil && month != nil {
		return parseDate(nodeText(month) + "-" + nodeText(day))
	}
	return parseDate(choose(attr(n, "datetime"), nodeText(n)))
}

func extractArticle(doc *html.Node, item article, finalURL string) (article, string) {
	if strings.Contains(finalURL, "wappoc_appmsgcaptcha") {
		return item, "微信公众号外链触发人机验证"
	}
	item.URL = finalURL
	root := first(doc, func(n *html.Node) bool { return hasClass(n, "ar_article_box") })
	if root == nil {
		root = first(doc, func(n *html.Node) bool { return hasClass(n, "n_news_detail") || strings.HasPrefix(attr(n, "id"), "c_extend_detail_") })
	}
	if root == nil {
		root = doc
	}
	official := articleBody(doc, true) != nil || isPermalink(finalURL) && root != doc
	content := articleBody(doc, official)
	title := articleTitle(root, content, official)
	item.Title = strings.Join(strings.Fields(choose(nodeText(title), meta(doc, "og:title"), item.Title, nodeText(first(doc, func(n *html.Node) bool { return n.Data == "title" })))), " ")
	if date := articleDate(doc, root); date != "" {
		item.Date, item.DateSource = date, "article"
	}
	if content == nil {
		return item, "未识别新闻正文区域"
	}
	item.Body = nodeText(content)
	for _, img := range selectNodes(content, func(n *html.Node) bool { return n.Data == "img" }) {
		addr := choose(resolveURL(finalURL, attr(img, "data-src")), resolveURL(finalURL, attr(img, "data-original")), resolveURL(finalURL, attr(img, "src")))
		if addr != "" && !contains(item.Images, addr) {
			item.Images = append(item.Images, addr)
		}
	}
	for _, sc := range selectNodes(content, func(n *html.Node) bool { return n.Data == "script" }) {
		if sc.FirstChild == nil {
			continue
		}
		if m := pdfImagesPattern.FindStringSubmatch(sc.FirstChild.Data); m != nil {
			var list []string
			if err := json.Unmarshal([]byte(m[1]), &list); err == nil {
				for _, raw := range list {
					if addr := resolveURL(finalURL, raw); addr != "" && !contains(item.Images, addr) {
						item.Images = append(item.Images, addr)
					}
				}
			}
		}
	}
	for _, a := range selectNodes(content, func(n *html.Node) bool {
		return n.Data == "a" || n.Data == "iframe" || n.Data == "embed" || n.Data == "object" || n.Data == "video" || n.Data == "source" || n.Data == "script" && attr(n, "name") == "_videourl"
	}) {
		addr := resolveURL(finalURL, choose(attr(a, "href"), attr(a, "src"), attr(a, "data"), attr(a, "vurl")))
		if addr != "" && (a.Data != "a" || isAttachment(addr)) && !contains(item.Attachments, addr) {
			item.Attachments = append(item.Attachments, addr)
		}
	}
	if item.Body == "" && len(item.Images) == 0 && len(item.Attachments) == 0 {
		return item, "未取得正文文字、图片或附件链接"
	}
	return item, ""
}

func articleTitle(root, body *html.Node, official bool) *html.Node {
	isIgnored := func(n *html.Node) bool {
		if body != nil && withinNode(n, body) {
			return true
		}
		if withinTag(n, "header", "nav", "footer", "aside") || withinClassSubstring(n, "header", "logo", "banner", "foot", "prev", "next", "pagedetail", "post-navigation", "time", "date") {
			return true
		}
		txt := strings.TrimSpace(nodeText(n))
		if len([]rune(txt)) < 4 {
			return true
		}
		for _, prefix := range []string{"上一篇", "下一篇", "上一条", "下一条"} {
			if strings.HasPrefix(txt, prefix) {
				return true
			}
		}
		switch txt {
		case "相关链接", "相关文章", "友情链接", "新闻中心", "通知公告", "快捷入口", "联系我们":
			return true
		}
		return false
	}
	// 按文档顺序查找正文之前出现的第一个有效 h1/h2/h3 标题
	var beforeBody []*html.Node
	var afterBody []*html.Node
	seenBody := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n == nil {
			return
		}
		if body != nil && n == body {
			seenBody = true
			return
		}
		if n.Type == html.ElementNode && (n.Data == "h1" || n.Data == "h2" || n.Data == "h3") {
			if !isIgnored(n) {
				if seenBody {
					afterBody = append(afterBody, n)
				} else {
					beforeBody = append(beforeBody, n)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	if len(beforeBody) > 0 {
		// 优先取最靠近正文的标题（跳过顶部栏目标题如「新闻中心」）
		return beforeBody[len(beforeBody)-1]
	}
	if len(afterBody) > 0 {
		return afterBody[0]
	}
	return nil
}

func withinNode(n, ancestor *html.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p == ancestor {
			return true
		}
	}
	return false
}

func articleBody(doc *html.Node, strict bool) *html.Node {
	for _, match := range []func(*html.Node) bool{
		func(n *html.Node) bool { return hasClass(n, "v_news_content") },
		func(n *html.Node) bool {
			return strings.HasPrefix(attr(n, "id"), "vsb_content") || hasClass(n, "ar_article")
		},
	} {
		if n := first(doc, match); n != nil {
			return n
		}
	}
	if strict {
		return nil
	}
	for _, n := range selectNodes(doc, func(n *html.Node) bool {
		return n.Data == "article" || attr(n, "itemprop") == "articleBody" ||
			hasClass(n, "article-content", "article-body", "articleContent", "TRS_Editor", "content_article", "min_con_text",
				"entry-content", "entry", "post-content", "news_content", "news-content", "newscontent", "detail_content", "detail-content",
				"article_con", "content_box", "show_content", "news_con", "con_txt", "news-detail", "content-body", "cont", "con",
				"op-x-texts", "op-content", "content", "w-detailcontent") ||
			hasClassSubstring(n, "news_content", "article_content", "detail_content", "entry-content", "post-content", "content_txt") ||
			(hasClassSubstring(n, "e_richtext") && withinClassSubstring(n, "c_extend_detail_"))
	}) {
		if first(n, func(n *html.Node) bool {
			return n.Data == "p" || n.Data == "img" || n.Data == "iframe" || n.Data == "embed" || n.Data == "object" || n.Data == "video" || n.Data == "a" && isAttachment(attr(n, "href"))
		}) != nil || len([]rune(nodeText(n))) >= 40 {
			return n
		}
	}
	return nil
}

func articleDate(doc, root *html.Node) string {
	if m := labelDatePattern.FindStringSubmatch(nodeText(root)); m != nil {
		return parseDate(m[1])
	}
	for _, key := range []string{"article:published_time", "pubdate", "publishdate", "datePublished"} {
		if date := parseDate(meta(doc, key)); date != "" {
			return date
		}
	}
	stamp := first(root, func(n *html.Node) bool { return n.Data == "time" && attr(n, "datetime") != "" })
	if date := parseDate(attr(stamp, "datetime")); date != "" {
		return date
	}
	if stamp := first(root, func(n *html.Node) bool { return n.Data == "time" || hasClassSubstring(n, "e_timeformat") }); stamp != nil {
		if date := parseDate(nodeText(stamp)); date != "" {
			return date
		}
	}
	return ""
}

func parseDate(raw string) string {
	m := datePattern.FindStringSubmatch(raw)
	if m == nil {
		return ""
	}
	year, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	day, _ := strconv.Atoi(m[3])
	date := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return ""
	}
	return date
}

func resolveURL(base, href string) string {
	if strings.TrimSpace(href) == "" || strings.HasPrefix(href, "#") {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	if base != "" {
		origin, _ := url.Parse(base)
		u = origin.ResolveReference(u)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	u.Host, u.Fragment = strings.ToLower(u.Host), ""
	return u.String()
}

func sameHost(addr string, scope *url.URL) bool {
	u, err := url.Parse(addr)
	return err == nil && u.Host == scope.Host
}

func scopedChild(addr string, scope *url.URL) bool {
	u, err := url.Parse(addr)
	if err != nil || u.Host != scope.Host || !(strings.HasSuffix(u.Path, ".htm") || strings.HasSuffix(u.Path, ".html")) {
		return false
	}
	prefix := strings.TrimSuffix(strings.TrimSuffix(scope.Path, ".html"), ".htm") + "/"
	return strings.HasPrefix(u.Path, prefix) && !pagePattern.MatchString(u.Path[strings.LastIndex(u.Path, "/")+1:])
}

func isPermalink(addr string) bool {
	u, err := url.Parse(addr)
	return err == nil && permalinkPattern.MatchString(u.Path)
}

func isAttachment(addr string) bool {
	u, _ := url.Parse(addr)
	p := strings.ToLower(u.Path)
	return strings.HasSuffix(p, ".pdf") || strings.HasSuffix(p, ".doc") || strings.HasSuffix(p, ".docx") || strings.HasSuffix(p, ".xlsx") || strings.Contains(p, "/system/_content/download.jsp") || strings.Contains(p, "/filedownload/")
}

func isPDFLink(addr string) bool {
	u, err := url.Parse(addr)
	return err == nil && strings.HasSuffix(strings.ToLower(u.Path), ".pdf")
}

func isDirectMediaLink(addr string) bool {
	u, err := url.Parse(addr)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	for _, ext := range []string{".pdf", ".mp4", ".webm", ".mov", ".doc", ".docx", ".xls", ".xlsx"} {
		if strings.HasSuffix(p, ext) {
			return true
		}
	}
	return false
}

func choose(values ...string) string {
	for _, s := range values {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func attr(n *html.Node, key string) string {
	if n != nil {
		for _, a := range n.Attr {
			if a.Key == key {
				return a.Val
			}
		}
	}
	return ""
}

func meta(doc *html.Node, key string) string {
	n := first(doc, func(n *html.Node) bool {
		return n.Data == "meta" && (attr(n, "name") == key || attr(n, "property") == key || attr(n, "itemprop") == key)
	})
	return attr(n, "content")
}

func hasClass(n *html.Node, classes ...string) bool {
	for _, class := range strings.Fields(attr(n, "class")) {
		if contains(classes, class) {
			return true
		}
	}
	return false
}

func withinClass(n *html.Node, classes ...string) bool {
	for ; n != nil; n = n.Parent {
		if hasClass(n, classes...) {
			return true
		}
	}
	return false
}

func hasClassSubstring(n *html.Node, subs ...string) bool {
	cls := strings.ToLower(attr(n, "class") + " " + attr(n, "id"))
	for _, sub := range subs {
		if strings.Contains(cls, sub) {
			return true
		}
	}
	return false
}

func withinClassSubstring(n *html.Node, subs ...string) bool {
	for ; n != nil; n = n.Parent {
		if n.Type == html.ElementNode && (n.Data == "body" || n.Data == "html") {
			break
		}
		if hasClassSubstring(n, subs...) {
			return true
		}
	}
	return false
}

func withinTag(n *html.Node, tags ...string) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && contains(tags, p.Data) {
			return true
		}
	}
	return false
}

func first(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if hit := first(child, match); hit != nil {
			return hit
		}
	}
	return nil
}

func selectNodes(n *html.Node, match func(*html.Node) bool) []*html.Node {
	var found []*html.Node
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && match(n) {
			found = append(found, n)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	if n != nil {
		visit(n)
	}
	return found
}

func nodeText(n *html.Node) string {
	var raw strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		switch n.Data {
		case "script", "style", "noscript", "nav", "footer", "figcaption":
			if n.Type == html.ElementNode {
				return
			}
		}
		if n.Type == html.TextNode {
			raw.WriteString(n.Data)
			return
		}
		block := contains([]string{"p", "br", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6", "tr"}, n.Data)
		if block {
			raw.WriteByte('\n')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
		if block {
			raw.WriteByte('\n')
		}
	}
	if n != nil {
		visit(n)
	}
	var lines []string
	for _, line := range strings.Split(raw.String(), "\n") {
		if trimmed := strings.Join(strings.Fields(line), " "); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return strings.Join(lines, "\n")
}
