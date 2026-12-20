package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	version    = "7.1.0"
	appName    = "LeadForge"
	appCommand = "leadforge"
)

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

var schemeRe = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.\-]*://`)

// runContext is a Ctrl+C-aware context installed by beginRunContext. Keeping
// the default as Background makes package-level tests and embedded use safe.
var (
	runContext = context.Background()
	runCtxStop func()
	runCtxMu   sync.Mutex
)

// beginRunContext installs a fresh Ctrl+C-aware context. Interactive sessions
// call it before each action, so an interrupt during one run does not
// permanently cancel every later run.
func beginRunContext() {
	runCtxMu.Lock()
	defer runCtxMu.Unlock()
	if runCtxStop != nil {
		runCtxStop()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	runContext = ctx
	runCtxStop = stop
}

func endRunContext() {
	runCtxMu.Lock()
	defer runCtxMu.Unlock()
	if runCtxStop != nil {
		runCtxStop()
		runCtxStop = nil
	}
	runContext = context.Background()
}

func withRunContext(fn func()) {
	beginRunContext()
	defer endRunContext()
	fn()
}

// One shared client keeps connections warm across crawls, verification checks,
// search requests, and AI calls. The default transport only keeps two idle
// connections per host, which becomes a bottleneck when a site exposes several
// contact/team pages. Per-request contexts still own the actual timeout.
var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   32,
		MaxConnsPerHost:       48,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	},
}

func isTextContentType(ct string) bool {
	if ct == "" {
		return true
	}
	ct = strings.ToLower(ct)
	return strings.HasPrefix(ct, "text/") ||
		strings.Contains(ct, "json") ||
		strings.Contains(ct, "xml") ||
		strings.Contains(ct, "javascript") ||
		strings.Contains(ct, "xhtml") ||
		strings.Contains(ct, "rss") ||
		strings.Contains(ct, "atom")
}

func fetchText(rawurl string, timeout time.Duration, headers map[string]string) (status int, finalURL string, body string, err error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(runContext, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawurl, nil)
	if err != nil {
		return 0, rawurl, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,fr;q=0.8")
	req.Header.Set("Sec-Fetch-Dest", "document")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Site", "none")
	req.Header.Set("Sec-Fetch-User", "?1")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	if u, perr := url.Parse(rawurl); perr == nil && u.Scheme != "" && u.Host != "" {
		req.Header.Set("Referer", u.Scheme+"://"+u.Host+"/")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, rawurl, "", err
	}
	defer resp.Body.Close()
	final := resp.Request.URL.String()
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode >= 400 {
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, final, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if !isTextContentType(ct) {
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, final, "", fmt.Errorf("non-text content %s", ct)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return resp.StatusCode, final, "", err
	}
	return resp.StatusCode, final, string(b), nil
}

func httpPostJSON(rawurl string, headers map[string]string, payload any, timeout time.Duration) (int, string, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, "", err
	}
	ctx, cancel := context.WithTimeout(runContext, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawurl, bytes.NewReader(data))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(b), nil
}

func decodeHTML(s string) string {
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "&commat;", "@")
	s = strings.ReplaceAll(s, "&period;", ".")
	return s
}

func normalizeSeed(input string) (*url.URL, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return nil, fmt.Errorf("empty URL")
	}
	if !schemeRe.MatchString(s) {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL protocol: %s", input)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("invalid URL: %s", input)
	}
	u.Fragment = ""
	return u, nil
}

func hostKey(rawurl string) string {
	u, err := url.Parse(rawurl)
	if err != nil {
		return strings.ToLower(strings.TrimPrefix(rawurl, "www."))
	}
	h := strings.ToLower(u.Hostname())
	return strings.TrimPrefix(h, "www.")
}

func isSameSite(a, b string) bool {
	return hostKey(a) != "" && hostKey(a) == hostKey(b)
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sleepMs(ms int) {
	if ms > 0 {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
}

func waitContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func isCancelled() bool {
	return runContext.Err() != nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func resolveInputPath(cwd, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(cwd, path)
}

// mapPool runs fn concurrently over items using at most n workers.
func mapPool[T any](items []T, concurrency int, fn func(T)) {
	if len(items) == 0 {
		return
	}
	n := concurrency
	if n < 1 {
		n = 1
	}
	if n > len(items) {
		n = len(items)
	}
	var wg sync.WaitGroup
	ch := make(chan int)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range ch {
				if isCancelled() {
					continue
				}
				fn(items[idx])
			}
		}()
	}
sendItems:
	for i := range items {
		select {
		case ch <- i:
		case <-runContext.Done():
			break sendItems
		}
	}
	close(ch)
	wg.Wait()
}

// ---------------- colors ----------------

var colorEnabled = func() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	return err == nil && (fi.Mode()&os.ModeCharDevice) != 0
}()

func wrapColor(code, s string) string {
	if !colorEnabled {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func bold(s string) string    { return wrapColor("1", s) }
func dim(s string) string     { return wrapColor("2", s) }
func red(s string) string     { return wrapColor("31", s) }
func green(s string) string   { return wrapColor("32", s) }
func yellow(s string) string  { return wrapColor("33", s) }
func blue(s string) string    { return wrapColor("34", s) }
func magenta(s string) string { return wrapColor("35", s) }
func cyan(s string) string    { return wrapColor("36", s) }
func gray(s string) string    { return wrapColor("90", s) }

func csvEscape(v string) string {
	if strings.ContainsAny(v, ",\"\n\r") {
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return v
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func htmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	return s
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}
