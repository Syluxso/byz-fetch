package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-shiori/go-readability"
)

type FetchRequest struct {
	URL      string `json:"url"`
	MaxChars int    `json:"maxChars"`
	Format   string `json:"format"` // markdown | text (markdown preferred)
}

type FetchResponse struct {
	URL         string `json:"url"`
	FinalURL    string `json:"finalUrl"`
	Status      int    `json:"status"`
	ContentType string `json:"contentType,omitempty"`
	Title       string `json:"title,omitempty"`
	Content     string `json:"content"`
	Format      string `json:"format"`
	Truncated   bool   `json:"truncated"`
	BytesRead   int    `json:"bytesRead"`
}

type Fetcher struct {
	client     *http.Client
	maxBytes   int64
	userAgent  string
	timeout    time.Duration
	defaultMax int
}

func NewFetcher(timeoutSec, maxBytes, defaultMaxChars int, userAgent string) *Fetcher {
	if timeoutSec <= 0 {
		timeoutSec = 15
	}
	if maxBytes <= 0 {
		maxBytes = 2_000_000
	}
	if defaultMaxChars <= 0 {
		defaultMaxChars = 12000
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = "byz-fetch/1.0 (+https://byzantineapp.dev)"
	}
	return &Fetcher{
		client: &http.Client{
			Timeout: time.Duration(timeoutSec) * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return fmt.Errorf("too many redirects")
				}
				if _, err := validateFetchURL(req.URL.String()); err != nil {
					return err
				}
				return nil
			},
		},
		maxBytes:   int64(maxBytes),
		userAgent:  userAgent,
		timeout:    time.Duration(timeoutSec) * time.Second,
		defaultMax: defaultMaxChars,
	}
}

func (f *Fetcher) Fetch(ctx context.Context, req FetchRequest) (FetchResponse, error) {
	u, err := validateFetchURL(req.URL)
	if err != nil {
		return FetchResponse{}, err
	}
	maxChars := req.MaxChars
	if maxChars <= 0 {
		maxChars = f.defaultMax
	}
	if maxChars > 100_000 {
		maxChars = 100_000
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "markdown"
	}
	if format != "markdown" && format != "text" {
		return FetchResponse{}, fmt.Errorf("format must be markdown or text")
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return FetchResponse{}, err
	}
	httpReq.Header.Set("User-Agent", f.userAgent)
	httpReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,text/plain;q=0.8,*/*;q=0.5")

	resp, err := f.client.Do(httpReq)
	if err != nil {
		return FetchResponse{}, err
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, f.maxBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return FetchResponse{}, err
	}
	if int64(len(body)) > f.maxBytes {
		return FetchResponse{}, fmt.Errorf("response exceeds max bytes (%d)", f.maxBytes)
	}

	finalURL := u.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	ct := resp.Header.Get("Content-Type")

	out := FetchResponse{
		URL:         u.String(),
		FinalURL:    finalURL,
		Status:      resp.StatusCode,
		ContentType: ct,
		Format:      format,
		BytesRead:   len(body),
	}

	if resp.StatusCode >= 400 {
		msg := fmt.Sprintf("upstream status %d", resp.StatusCode)
		// Include a short snippet of body for block pages etc.
		snippet := strings.TrimSpace(string(body))
		if utf8.RuneCountInString(snippet) > 400 {
			r := []rune(snippet)
			snippet = string(r[:400]) + "…"
		}
		if snippet != "" {
			out.Content = msg + "\n\n" + snippet
		} else {
			out.Content = msg
		}
		out.Title = "Fetch error"
		return out, nil
	}

	title, content, err := extractContent(finalURL, ct, body, format)
	if err != nil {
		return FetchResponse{}, err
	}
	out.Title = title
	out.Content, out.Truncated = truncateRunes(content, maxChars)
	return out, nil
}

func extractContent(pageURL, contentType string, body []byte, format string) (title, content string, err error) {
	ct := strings.ToLower(contentType)
	if strings.HasPrefix(ct, "text/plain") {
		return "", string(body), nil
	}
	// Prefer readability for HTML; fall back to raw text.
	if strings.Contains(ct, "html") || looksLikeHTML(body) {
		page, err := url.Parse(pageURL)
		if err != nil {
			page = &url.URL{}
		}
		article, err := readability.FromReader(strings.NewReader(string(body)), page)
		if err == nil {
			title = strings.TrimSpace(article.Title)
			text := strings.TrimSpace(article.TextContent)
			if text == "" {
				text = strings.TrimSpace(stripTags(string(body)))
			}
			if format == "markdown" {
				// Lightweight markdown: title + body text (readability already denuded).
				if title != "" {
					return title, "# " + title + "\n\n" + text, nil
				}
				return title, text, nil
			}
			return title, text, nil
		}
		// Fall through to strip tags.
		text := strings.TrimSpace(stripTags(string(body)))
		return "", text, nil
	}
	if !utf8.Valid(body) {
		return "", "", fmt.Errorf("unsupported binary content-type %q", contentType)
	}
	return "", string(body), nil
}

func looksLikeHTML(b []byte) bool {
	s := strings.ToLower(string(b[:min(512, len(b))]))
	return strings.Contains(s, "<html") || strings.Contains(s, "<!doctype html") || strings.Contains(s, "<body")
}

func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
			b.WriteRune(' ')
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func truncateRunes(s string, max int) (string, bool) {
	if max <= 0 {
		return s, false
	}
	r := []rune(s)
	if len(r) <= max {
		return s, false
	}
	return string(r[:max]) + "…", true
}
