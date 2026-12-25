package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

type batchOptions struct {
	columnsDir  string
	outDir      string
	schools     []string
	types       []string
	columns     []string
	year        int
	startDate   string
	endDate     string
	concurrency int
}

type batchEntry struct {
	SchoolCode string
	School     string
	ColumnCode string
	Column     string
	NewsType   string
	Label      string
	URL        string
	RelFile    string
}

type batchEntrySummary struct {
	School        string `json:"school"`
	Column        string `json:"column"`
	NewsType      string `json:"news_type"`
	Label         string `json:"label,omitempty"`
	URL           string `json:"url"`
	File          string `json:"file"`
	Status        string `json:"status"`
	PagesChecked  int    `json:"pages_checked"`
	ArticlesCount int    `json:"articles_count"`
	MissingCount  int    `json:"missing_count"`
}

type batchSummary struct {
	StartDate      string              `json:"start_date"`
	EndDate        string              `json:"end_date"`
	Year           int                 `json:"year,omitempty"`
	TotalEntries   int                 `json:"total_entries"`
	TotalArticles  int                 `json:"total_articles"`
	TotalMissing   int                 `json:"total_missing"`
	SkippedSchools []string            `json:"skipped_schools,omitempty"`
	Entries        []batchEntrySummary `json:"entries"`
}

var (
	columnFilePattern = regexp.MustCompile(`^(\d+)-(.+)\.md$`)
	columnRowPattern  = regexp.MustCompile(`^\|\s*(\d+)\s*\|\s*([^|]+?)\s*\|\s*([^|]+?)\s*\|\s*(.+?)\s*\|$`)
	mdLinkPattern     = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
	unsafeFileChars   = regexp.MustCompile(`[\\/:*?"<>|\s]+`)
)

func splitFilter(raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == '、'
	}) {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func isAllFilter(values []string) bool {
	if len(values) == 0 {
		return true
	}
	for _, v := range values {
		if v == "全部" || strings.EqualFold(v, "all") {
			return true
		}
	}
	return false
}

func loadBatchEntries(opts batchOptions) ([]batchEntry, []string, error) {
	files, err := filepath.Glob(filepath.Join(opts.columnsDir, "*.md"))
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(files)
	var entries []batchEntry
	var skipped []string
	allSchools := isAllFilter(opts.schools)
	allTypes := isAllFilter(opts.types)
	allCols := isAllFilter(opts.columns)

	for _, file := range files {
		base := filepath.Base(file)
		fm := columnFilePattern.FindStringSubmatch(base)
		if fm == nil {
			continue
		}
		schoolCode, schoolName := fm[1], strings.TrimSpace(fm[2])
		if !allSchools && !matchAny(opts.schools, schoolCode, schoolName) {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		schoolCount := 0
		for _, line := range strings.Split(string(data), "\n") {
			rm := columnRowPattern.FindStringSubmatch(strings.TrimSpace(line))
			if rm == nil {
				continue
			}
			colCode, colName, newsType, loc := rm[1], strings.TrimSpace(rm[2]), strings.TrimSpace(rm[3]), rm[4]
			if !allTypes && !contains(opts.types, newsType) {
				continue
			}
			if !allCols && !matchAny(opts.columns, colCode, colName) {
				continue
			}
			links := mdLinkPattern.FindAllStringSubmatch(loc, -1)
			for i, lm := range links {
				label, rawURL := strings.TrimSpace(lm[1]), strings.TrimSpace(lm[2])
				resolved := resolveURL("", rawURL)
				if resolved == "" {
					continue
				}
				schoolCount++
				fileName := fmt.Sprintf("%s-%s.json", colCode, sanitizeFileName(colName))
				if len(links) > 1 {
					fileName = fmt.Sprintf("%s-%s-%02d-%s.json", colCode, sanitizeFileName(colName), i+1, sanitizeFileName(label))
				}
				relFile := filepath.ToSlash(filepath.Join(fmt.Sprintf("%s-%s", schoolCode, sanitizeFileName(schoolName)), fileName))
				entries = append(entries, batchEntry{
					SchoolCode: schoolCode,
					School:     schoolName,
					ColumnCode: colCode,
					Column:     colName,
					NewsType:   newsType,
					Label:      label,
					URL:        resolved,
					RelFile:    relFile,
				})
			}
		}
		if schoolCount == 0 && (allCols && allTypes) {
			skipped = append(skipped, schoolName)
		}
	}
	return entries, skipped, nil
}

func matchAny(filters []string, code, name string) bool {
	for _, f := range filters {
		if f == code || f == name {
			return true
		}
	}
	return false
}

func sanitizeFileName(s string) string {
	s = unsafeFileChars.ReplaceAllString(strings.TrimSpace(s), "_")
	s = strings.Trim(s, "._")
	if s == "" {
		return "item"
	}
	return s
}

func runBatch(opts batchOptions, client *http.Client, stdout io.Writer) error {
	return runBatchWithFetch(opts, func(addr string) (page, error) {
		return fetchPage(client, addr)
	}, stdout)
}

func runBatchWithFetch(opts batchOptions, fetch func(string) (page, error), stdout io.Writer) error {
	entries, skipped, err := loadBatchEntries(opts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(opts.outDir, 0755); err != nil {
		return err
	}

	// 按学校分组，组间并发、组内串行，避免压垮单个高校网站。
	groups := map[string][]int{}
	var schoolOrder []string
	for i, e := range entries {
		if _, ok := groups[e.SchoolCode]; !ok {
			schoolOrder = append(schoolOrder, e.SchoolCode)
		}
		groups[e.SchoolCode] = append(groups[e.SchoolCode], i)
	}

	results := make([]batchEntrySummary, len(entries))
	workers := opts.concurrency
	if workers < 1 {
		workers = 1
	}
	if workers > len(schoolOrder) && len(schoolOrder) > 0 {
		workers = len(schoolOrder)
	}

	jobs := make(chan string, len(schoolOrder))
	for _, code := range schoolOrder {
		jobs <- code
	}
	close(jobs)

	var wg sync.WaitGroup
	var writeErrMu sync.Mutex
	var firstWriteErr error
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for code := range jobs {
				for _, idx := range groups[code] {
					e := entries[idx]
					c := collector{year: opts.year, startDate: opts.startDate, endDate: opts.endDate, fetch: fetch}
					r := c.collect(e.URL)
					r.School = e.School
					r.NewsType = e.NewsType
					r.Column = e.Column

					fullPath := filepath.Join(opts.outDir, filepath.FromSlash(e.RelFile))
					if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
						writeErrMu.Lock()
						if firstWriteErr == nil {
							firstWriteErr = err
						}
						writeErrMu.Unlock()
						continue
					}
					data, err := json.MarshalIndent(r, "", "  ")
					if err == nil {
						err = os.WriteFile(fullPath, append(data, '\n'), 0644)
					}
					if err != nil {
						writeErrMu.Lock()
						if firstWriteErr == nil {
							firstWriteErr = err
						}
						writeErrMu.Unlock()
						continue
					}
					results[idx] = batchEntrySummary{
						School:        e.School,
						Column:        e.Column,
						NewsType:      e.NewsType,
						Label:         e.Label,
						URL:           e.URL,
						File:          e.RelFile,
						Status:        r.Status,
						PagesChecked:  r.PagesChecked,
						ArticlesCount: len(r.Articles),
						MissingCount:  len(r.Missing),
					}
				}
			}
		}()
	}
	wg.Wait()
	if firstWriteErr != nil {
		return firstWriteErr
	}

	summary := batchSummary{
		StartDate:      opts.startDate,
		EndDate:        opts.endDate,
		Year:           opts.year,
		TotalEntries:   len(results),
		SkippedSchools: skipped,
		Entries:        results,
	}
	for _, s := range results {
		summary.TotalArticles += s.ArticlesCount
		summary.TotalMissing += s.MissingCount
	}
	sumData, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(opts.outDir, "summary.json"), append(sumData, '\n'), 0644); err != nil {
		return err
	}
	_, err = stdout.Write(append(sumData, '\n'))
	return err
}
