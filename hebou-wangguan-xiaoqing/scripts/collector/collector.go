package main

import (
	"fmt"
	"io"
	"net/url"
	"sort"

	"golang.org/x/net/html"
)

type page struct {
	url  string
	body io.Reader
	pdf  bool
}

type collector struct {
	year      int
	startDate string
	endDate   string
	fetch     func(string) (page, error)
}

type article struct {
	URL          string   `json:"url"`
	Title        string   `json:"title"`
	Date         string   `json:"published_date,omitempty"`
	DateSource   string   `json:"date_source,omitempty"`
	Body         string   `json:"body,omitempty"`
	Images       []string `json:"images,omitempty"`
	Attachments  []string `json:"attachments,omitempty"`
	ListingURLs  []string `json:"listing_urls,omitempty"`
	dateConflict bool
}

type gap struct {
	Stage  string `json:"stage"`
	URL    string `json:"url"`
	Reason string `json:"reason"`
}

type result struct {
	Year         int       `json:"year,omitempty"`
	StartDate    string    `json:"start_date,omitempty"`
	EndDate      string    `json:"end_date,omitempty"`
	School       string    `json:"school,omitempty"`
	NewsType     string    `json:"news_type,omitempty"`
	Column       string    `json:"column,omitempty"`
	URL          string    `json:"url"`
	Status       string    `json:"status"`
	PagesChecked int       `json:"pages_checked"`
	Articles     []article `json:"articles"`
	Missing      []gap     `json:"missing"`
}

func (c collector) dateRange() (string, string, int) {
	from, to, y := c.startDate, c.endDate, c.year
	if from == "" && to == "" && y > 0 {
		from = fmt.Sprintf("%04d-01-01", y)
		to = fmt.Sprintf("%04d-12-31", y)
	}
	return from, to, y
}

func inDateRange(date, from, to string) bool {
	return date != "" && date >= from && date <= to
}

func (c collector) collect(start string) result {
	from, to, y := c.dateRange()
	r := result{Year: y, StartDate: from, EndDate: to, URL: start, Status: "complete", Articles: []article{}, Missing: []gap{}}
	queue := []string{start}
	visited := map[string]bool{}
	var candidates []article
	indices := map[string]int{}
	var scope *url.URL
	const maxListPages = 200

	add := func(item article, listing string) {
		index, found := indices[item.URL]
		if !found {
			index = len(candidates)
			indices[item.URL] = index
			candidates = append(candidates, item)
		}
		current := &candidates[index]
		if listing != "" && !contains(current.ListingURLs, listing) {
			current.ListingURLs = append(current.ListingURLs, listing)
		}
		if current.Date != "" && item.Date != "" && current.Date != item.Date {
			current.dateConflict = true
		}
		if item.Date != "" && (current.Date == "" || !inDateRange(current.Date, from, to) && inDateRange(item.Date, from, to)) {
			current.Date, current.DateSource = item.Date, item.DateSource
		}
	}

	for len(queue) > 0 && r.PagesChecked < maxListPages {
		addr := queue[0]
		queue = queue[1:]
		if visited[addr] {
			continue
		}
		visited[addr] = true
		p, doc, err := c.read(addr)
		if err != nil {
			r.Missing = append(r.Missing, gap{"list", addr, err.Error()})
			continue
		}
		r.PagesChecked++
		visited[p.url] = true
		if p.pdf {
			continue
		}
		if scope == nil {
			scope, _ = url.Parse(p.url)
		}
		if redirect := metaRefreshURL(doc, p.url); redirect != "" && !visited[redirect] {
			queue = append(queue, redirect)
			continue
		}
		if isPermalink(p.url) || articleBody(doc, true) != nil || addr == start && meta(doc, "og:title") != "" && articleBody(doc, false) != nil {
			item, reason := extractArticle(doc, article{URL: p.url}, p.url)
			r.addArticle(item, reason, from, to)
			continue
		}
		listing := parseListing(doc, p.url, scope)
		queue = append(queue, listing.children...)
		maxDate := ""
		for _, item := range listing.items {
			if item.Date != "" && item.Date > maxDate {
				maxDate = item.Date
			}
		}
		if addr == start || maxDate == "" || maxDate >= from {
			queue = append(queue, listing.pages...)
		}
		if !listing.recognized {
			r.Missing = append(r.Missing, gap{"list", p.url, "未识别栏目列表、有效子入口或明确的空列表"})
		}
		for _, item := range listing.items {
			add(item, p.url)
		}
	}

	for _, item := range candidates {
		if !item.dateConflict && item.Date != "" && !inDateRange(item.Date, from, to) {
			continue
		}
		p, doc, err := c.read(item.URL)
		if err != nil {
			if isPDFLink(item.URL) {
				item.Attachments = []string{item.URL}
			}
			r.addArticle(item, err.Error(), from, to)
			continue
		}
		if p.pdf {
			item.URL = p.url
			item.Attachments = []string{p.url}
			r.addArticle(item, "", from, to)
			continue
		}
		item, reason := extractArticle(doc, item, p.url)
		r.addArticle(item, reason, from, to)
	}
	r.Articles = mergeRedirects(r.Articles)
	sort.SliceStable(r.Articles, func(i, j int) bool {
		return r.Articles[i].Date > r.Articles[j].Date
	})
	if len(r.Missing) > 0 {
		r.Status = "partial"
		if r.PagesChecked == 0 {
			r.Status = "failed"
		}
	}
	return r
}

func mergeRedirects(items []article) []article {
	indices := map[string]int{}
	unique := items[:0]
	for _, item := range items {
		idx, exists := indices[item.URL]
		if !exists {
			indices[item.URL] = len(unique)
			unique = append(unique, item)
			continue
		}
		kept := &unique[idx]
		for _, listing := range item.ListingURLs {
			if !contains(kept.ListingURLs, listing) {
				kept.ListingURLs = append(kept.ListingURLs, listing)
			}
		}
		for _, image := range item.Images {
			if !contains(kept.Images, image) {
				kept.Images = append(kept.Images, image)
			}
		}
		if kept.Body == "" && item.Body != "" {
			kept.Title, kept.Body, kept.Attachments = item.Title, item.Body, item.Attachments
		}
	}
	return unique
}

func (c collector) read(addr string) (page, *html.Node, error) {
	p, err := c.fetch(addr)
	if err != nil {
		return p, nil, err
	}
	p.url = resolveURL("", p.url)
	if p.pdf {
		return p, nil, nil
	}
	doc, err := html.Parse(p.body)
	return p, doc, err
}

func (r *result) addArticle(item article, reason, from, to string) {
	if !inDateRange(item.Date, from, to) || (item.dateConflict && item.DateSource != "article") {
		return
	}
	if reason != "" {
		r.Missing = append(r.Missing, gap{"article", item.URL, reason})
	}
	r.Articles = append(r.Articles, item)
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
