package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var testBin string

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "ms-bin-")
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	testBin = filepath.Join(tmp, "leadforge-test.exe")
	cmd := exec.Command("go", "build", "-o", testBin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Println(string(out))
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}

func runCLI(t *testing.T, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(testBin, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestParseArgsPositionalDoesNotSwallowFlags(t *testing.T) {
	o := parseArgs([]string{
		"yoga studios Lyon",
		"--format", "csv,json",
		"--out", "custom",
		"--out-dir", "/tmp/out",
	})
	if o.Niche != "yoga studios Lyon" {
		t.Fatalf("positional niche not captured: %q", o.Niche)
	}
	if o.Format != "csv,json" || o.Out != "custom" || o.OutDir != "/tmp/out" {
		t.Fatalf("flags after positional were swallowed: format=%q out=%q outDir=%q", o.Format, o.Out, o.OutDir)
	}

	o = parseArgs([]string{
		"--buyers", "--niche", "coloring books", "--limit", "5", "--max-pages", "2",
		"--no-verify", "--delay", "0", "--format", "json,csv", "--out", "color-buyers",
		"--out-dir", "/tmp/live-color",
	})
	if o.DelayMs != 0 || o.Format != "json,csv" || o.Out != "color-buyers" || o.OutDir != "/tmp/live-color" || o.Verify || len(o.Names) != 0 {
		t.Fatalf("unexpected parse result: delay=%d format=%q out=%q outDir=%q verify=%v names=%v", o.DelayMs, o.Format, o.Out, o.OutDir, o.Verify, o.Names)
	}
}

func TestPathContainsDir(t *testing.T) {
	root := t.TempDir()
	d1 := filepath.Join(root, "one", "bin")
	d2 := filepath.Join(root, "two", "bin")
	pathEnv := d1 + string(os.PathListSeparator) + d2
	if !pathContainsDir(pathEnv, d2) {
		t.Errorf("expected %s to be on PATH %s", d2, pathEnv)
	}
	if !pathContainsDir(pathEnv, d2+string(os.PathSeparator)) {
		t.Errorf("trailing separator should still match")
	}
	if pathContainsDir(pathEnv, filepath.Join(root, "missing")) {
		t.Errorf("unexpected PATH match")
	}
}

func TestInstallCommandCopiesBinary(t *testing.T) {
	dir := t.TempDir()
	out, err := runCLI(t, nil, "install", "--dir", dir, "--no-modify-path")
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	target := filepath.Join(dir, installBinaryName())
	fi, err := os.Stat(target)
	if err != nil {
		t.Fatalf("installed binary missing at %s: %v\n%s", target, err, out)
	}
	if fi.Size() == 0 {
		t.Fatalf("installed binary is empty")
	}
	verOut, err := exec.Command(target, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("installed binary is not runnable: %v\n%s", err, verOut)
	}
	if strings.TrimSpace(string(verOut)) != version {
		t.Errorf("installed --version = %q, want %q", strings.TrimSpace(string(verOut)), version)
	}
}

func TestClassificationPersonalOnly(t *testing.T) {
	roles := []string{"info@acme.com", "contact@acme.com", "sales@acme.com", "support@acme.com", "hello@acme.com", "noreply@acme.com", "admin@acme.com"}
	for _, e := range roles {
		if info := classifyEmail(e); !info.IsRole || info.Kind != "role" {
			t.Errorf("%s should be role, got %+v", e, info)
		}
	}
	personals := []string{"john.smith@acme.com", "alice.martin@acme-books.fr", "jane@gmail.com", "marie@boutique.fr"}
	for _, e := range personals {
		if info := classifyEmail(e); info.Kind != "personal" || info.IsRole {
			t.Errorf("%s should be personal, got %+v", e, info)
		}
	}
}

func TestNicheBuyerHelpers(t *testing.T) {
	hq := buyerHeuristicQueries("coloring books", "Paris")
	if len(hq) < 4 {
		t.Fatalf("expected >=4 buyer queries, got %v", hq)
	}
	found := false
	for _, q := range hq {
		if strings.Contains(q, "coloring books") && strings.Contains(q, "Paris") {
			found = true
		}
	}
	if !found {
		t.Errorf("buyer queries should include product + location: %v", hq)
	}
}

func TestExtractAndOutputs(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<html><head><title>Acme Books — Bookstore</title>
<meta property="og:site_name" content="Acme Books">
<meta name="description" content="Independent bookstore in Paris.">
<script type="application/ld+json">{"@context":"https://schema.org","@type":"BookStore","name":"Acme Books","telephone":"+33 1 23 45 67 89","address":{"@type":"PostalAddress","streetAddress":"12 Rue des Livres","postalCode":"75001","addressLocality":"Paris","addressCountry":"FR"},"email":"info@acme-books.com"}</script>
</head><body><a href="/contact">Contact</a>
<a href="mailto:john.smith@acme-books.com">John Smith</a>
<p>info@acme-books.com</p><p>sales [at] acme-books.com</p>
</body></html>`)
		case "/contact":
			fmt.Fprint(w, `<html><body><h1>Contact</h1>
<p>Email us at <a href="mailto:info@acme-books.com">info@acme-books.com</a></p>
<p>Owner: <a href="mailto:alice.martin@acme-books.com">Alice Martin, CEO</a></p>
<p>Support: support@acme-books.com</p>
</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()

	outDir := t.TempDir()
	outBase := filepath.Join(outDir, "biz")
	o := parseArgs([]string{"--url", site.URL, "--keep-off-domain", "--no-ai", "--out", "biz", "--out-dir", outDir, "--layout", "business", "--preset", "crm", "--format", "all", "--max-pages", "3", "--no-sitemap", "--delay", "0"})
	runOptions(o)

	for _, ext := range []string{"csv", "tsv", "xlsx", "json", "jsonl", "html", "md", "txt"} {
		if _, err := os.Stat(outBase + "." + ext); err != nil {
			t.Errorf("missing output %s.%s", outBase, ext)
		}
	}
	csvBytes, _ := os.ReadFile(outBase + ".csv")
	csv := string(csvBytes)
	if !strings.HasPrefix(csv, "business_name,website,primary_email,contact_names,phone,address,city,country,socials,score,verified") {
		t.Errorf("unexpected business/crm header: %s", strings.SplitN(csv, "\n", 2)[0])
	}
	if !strings.Contains(csv, "Acme Books") || !strings.Contains(csv, "+33 1 23 45 67 89") {
		t.Errorf("csv missing business data: %s", csv)
	}
	// personal-only: business emails must be dropped
	jsonBytes, _ := os.ReadFile(outBase + ".json")
	var payload map[string]any
	if err := json.Unmarshal(jsonBytes, &payload); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	emails := map[string]bool{}
	for _, l := range payload["leads"].([]any) {
		m := l.(map[string]any)
		emails[m["email"].(string)] = true
	}
	if !emails["john.smith@acme-books.com"] || !emails["alice.martin@acme-books.com"] {
		t.Errorf("personal emails missing: %v", emails)
	}
	if emails["info@acme-books.com"] || emails["sales@acme-books.com"] || emails["support@acme-books.com"] {
		t.Errorf("role emails should be dropped by default: %v", emails)
	}
	txtBytes, _ := os.ReadFile(outBase + ".txt")
	txt := string(txtBytes)
	if !strings.Contains(txt, "john.smith@acme-books.com") || !strings.Contains(txt, "alice.martin@acme-books.com") || strings.Contains(txt, "info@") {
		t.Errorf("txt unexpected: %s", txt)
	}

	// validate xlsx is a valid zip with sheet data
	zr, err := zip.OpenReader(outBase + ".xlsx")
	if err != nil {
		t.Fatalf("xlsx not a valid zip: %v", err)
	}
	foundSheet := false
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			s := string(b)
			if !strings.Contains(s, "business_name") || !strings.Contains(s, "Acme Books") || !strings.Contains(s, "+33 1 23 45 67 89") {
				t.Errorf("xlsx sheet missing data")
			}
			foundSheet = true
		}
	}
	zr.Close()
	if !foundSheet {
		t.Errorf("xlsx sheet1.xml missing")
	}
}

func TestAISetupAndRescue(t *testing.T) {
	var expandCalls, analyzeCalls, reviewCalls, outreachCalls, pingCalls int32

	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			System   string `json:"system"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		sys := req.System
		user := ""
		for _, m := range req.Messages {
			if m.Role == "user" {
				user = m.Content
			}
			if m.Role == "system" && sys == "" {
				sys = m.Content
			}
		}
		var content string
		switch {
		case strings.Contains(sys, "exactly one word: pong"):
			atomic.AddInt32(&pingCalls, 1)
			content = "pong"
		case strings.Contains(sys, "search strategist"):
			atomic.AddInt32(&expandCalls, 1)
			content = `["librairies Paris","bookstores Paris contact"]`
		case strings.Contains(sys, "lead-quality reviewer"):
			atomic.AddInt32(&reviewCalls, 1)
			var items []map[string]any
			_ = json.Unmarshal([]byte(user), &items)
			var out []map[string]any
			for _, it := range items {
				em, _ := it["email"].(string)
				verdict := "personal"
				if strings.Contains(em, "junk") || strings.Contains(em, "info@") {
					verdict = "junk"
				}
				out = append(out, map[string]any{"email": em, "verdict": verdict, "name": "Alice Martin", "role": "Owner", "confidence": 0.9, "reason": "personal contact"})
			}
			b, _ := json.Marshal(out)
			content = string(b)
		case strings.Contains(sys, "meticulous lead-generation"):
			atomic.AddInt32(&analyzeCalls, 1)
			content = `{"company":"Acme Books","description":"Independent bookstore in Paris","category":"Bookstore","phone":"+33 1 23 45 67 89","address":"12 Rue des Livres, Paris","emails":[{"email":"alice@acme-books.com","name":"Alice Martin","role":"Owner"}]}`
		case strings.Contains(sys, "cold-email copywriter"):
			atomic.AddInt32(&outreachCalls, 1)
			content = `{"subject":"Books for Acme Books","body":"Hello Alice, ..."}`
		default:
			content = "ok"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": content}}},
		})
	}))
	defer aiServer.Close()

	// unit test expandNicheQueries against mock
	p := getProvider("custom")
	ai := AIConfig{Provider: p, Key: "k", BaseURL: aiServer.URL + "/v1", Model: "mock-1"}
	queries := expandNicheQueries("bookstores Paris", ai)
	joined := strings.Join(queries, "|")
	if !strings.Contains(joined, "librairies Paris") || !strings.Contains(joined, "bookstores Paris") {
		t.Errorf("expandNicheQueries unexpected: %v", queries)
	}

	// setup saves config in temp config dir
	cfgDir := t.TempDir()
	env := []string{"LEADFORGE_CONFIG_DIR=" + cfgDir}
	out, err := runCLI(t, env, "setup", "--ai-provider", "custom", "--ai-base", aiServer.URL+"/v1", "--ai-model", "mock-1", "--ai-key", "test-key")
	if err != nil {
		t.Fatalf("setup failed: %v\n%s", err, out)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(cfgDir, "config.json"))
	if err != nil {
		t.Fatalf("config not written: %v", err)
	}
	var cfg Config
	if err := json.Unmarshal(cfgBytes, &cfg); err != nil || cfg.AI == nil || cfg.AI.Provider != "custom" || cfg.AI.Key != "test-key" {
		t.Errorf("config content wrong: %s", string(cfgBytes))
	}
	if atomic.LoadInt32(&pingCalls) == 0 {
		t.Errorf("setup did not test AI connection")
	}

	// website with no emails in HTML -> AI rescue path
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			fmt.Fprint(w, `<html><head><title>Books Corner — Bookstore</title></head><body><h1>Books Corner</h1><p>Independent bookshop. Contact us through the form.</p></body></html>`)
			return
		}
		http.NotFound(w, r)
	}))
	defer site.Close()

	outDir := t.TempDir()
	outBase := filepath.Join(outDir, "ai")
	out, err = runCLI(t, env,
		"--url", site.URL, "--keep-off-domain", "--pitch", "I sell handcrafted bookmarks",
		"--out", "ai", "--out-dir", outDir, "--max-pages", "2", "--no-sitemap", "--delay", "0")
	if err != nil {
		t.Fatalf("AI run failed: %v\n%s", err, out)
	}
	if atomic.LoadInt32(&analyzeCalls) == 0 {
		t.Errorf("AI site analysis not called")
	}
	if atomic.LoadInt32(&reviewCalls) == 0 {
		t.Errorf("AI lead review not called")
	}
	if atomic.LoadInt32(&outreachCalls) == 0 {
		t.Errorf("AI outreach not called")
	}
	jsonBytes, _ := os.ReadFile(outBase + ".json")
	var payload map[string]any
	if err := json.Unmarshal(jsonBytes, &payload); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	leadsAny := payload["leads"].([]any)
	if len(leadsAny) == 0 {
		t.Fatalf("expected rescued lead; output: %s", out)
	}
	foundAlice := false
	for _, l := range leadsAny {
		m := l.(map[string]any)
		if m["email"] == "alice@acme-books.com" && m["ai_verdict"] == "personal" {
			foundAlice = true
		}
	}
	if !foundAlice {
		t.Errorf("AI rescued lead missing or wrong verdict: %v", leadsAny)
	}
	js, _ := json.Marshal(payload["businesses"])
	if !strings.Contains(string(js), "Books for Acme Books") {
		t.Errorf("outreach missing from JSON businesses")
	}
	htmlBytes, _ := os.ReadFile(outBase + ".html")
	if !strings.Contains(string(htmlBytes), "Books for Acme Books") {
		t.Errorf("outreach missing from HTML")
	}

	// providers command lists free routers
	pout, err := runCLI(t, env, "providers")
	if err != nil {
		t.Fatalf("providers failed: %v", err)
	}
	for _, name := range []string{"tokenrouter", "freellm", "omnirouter", "9router"} {
		if !strings.Contains(pout, name) {
			t.Errorf("providers output missing %s", name)
		}
	}
}

func TestParseBingWeb(t *testing.T) {
	html := `<ol id="b_results"><li class="b_algo"><h2><a href="https://example.com/contact">Example Contact</a></h2><div class="b_caption"><p>Reach our team at Example.</p></div></li>` +
		`<li class="b_algo"><h2><a href="https://www.bing.com/ck/a?u=a1aHR0cHM6Ly9leGFtcGxlLm9yZy8">Example Org</a></h2><p>Another result.</p></li></ol>`
	res := parseBingWeb(html, 5)
	if len(res) != 2 {
		t.Fatalf("expected 2 results, got %d", len(res))
	}
	if res[0].URL != "https://example.com/contact" || res[0].Title != "Example Contact" {
		t.Errorf("unexpected first result: %+v", res[0])
	}
}

func TestAIProviderCompatibilityHelpers(t *testing.T) {
	if got := joinAPIEndpoint("https://gateway.example/v1/", "/chat/completions"); got != "https://gateway.example/v1/chat/completions" {
		t.Fatalf("unexpected endpoint: %s", got)
	}
	if got := joinAPIEndpoint("https://gateway.example/v1/chat/completions", "/chat/completions"); got != "https://gateway.example/v1/chat/completions" {
		t.Fatalf("endpoint was duplicated: %s", got)
	}
	cases := []struct {
		name string
		body string
		want string
	}{
		{"openai", `{"choices":[{"message":{"content":"pong"}}]}`, "pong"},
		{"content parts", `{"choices":[{"message":{"content":[{"type":"text","text":"po"},{"type":"text","text":"ng"}]}}]}`, "pong"},
		{"completion", `{"choices":[{"text":"pong"}]}`, "pong"},
		{"ollama", `{"message":{"content":"pong"}}`, "pong"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extractAIText(tc.body)
			if err != nil || got != tc.want {
				t.Fatalf("extractAIText() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestLeadForgeEnvironmentConfig(t *testing.T) {
	t.Setenv("LEADFORGE_CONFIG_DIR", t.TempDir())
	t.Setenv("LEADFORGE_AI_PROVIDER", "custom")
	t.Setenv("LEADFORGE_AI_KEY", "leadforge-test-key")
	t.Setenv("LEADFORGE_AI_BASE", "https://gateway.example/v1")
	t.Setenv("LEADFORGE_AI_MODEL", "test-model")
	t.Setenv("MAIL_SCRAPER_AI_PROVIDER", "")
	t.Setenv("MAIL_SCRAPER_AI_KEY", "")

	ai := resolveAIConfig(defaultOptions())
	if !ai.Available || ai.Provider == nil || ai.Provider.Key != "custom" || ai.BaseURL != "https://gateway.example/v1" || ai.Model != "test-model" {
		t.Fatalf("LEADFORGE environment was not applied: %+v", ai)
	}
}

func TestAIRetryOnTransientProviderFailure(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()

	status, body, err := aiPostJSONWithRetry(server.URL, nil, map[string]string{"ping": "pong"}, 5*time.Second)
	if err != nil || status != http.StatusOK || !strings.Contains(body, `"content":"ok"`) {
		t.Fatalf("retry request = status %d, body %q, err %v", status, body, err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("expected one retry, got %d calls", got)
	}
}

func TestCompactAgentMessages(t *testing.T) {
	msgs := []ChatMessage{
		{Role: "system", Content: "system"},
		{Role: "user", Content: "task"},
		{Role: "assistant", Content: strings.Repeat("a", 100)},
		{Role: "user", Content: strings.Repeat("b", 100)},
		{Role: "assistant", Content: "latest"},
	}
	got := compactAgentMessages(msgs, 130)
	if got[0].Content != "system" || got[1].Content != "task" || got[2].Content == "" || got[len(got)-1].Content != "latest" {
		t.Fatalf("messages were not compacted safely: %+v", got)
	}
}

func TestAgentMode(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<html><head><title>Atelier Papier — Boutique</title></head><body><h1>Atelier Papier</h1><p>Papeterie artisanale.</p><a href="/team">Notre équipe</a></body></html>`)
		case "/team":
			fmt.Fprint(w, `<html><head><title>Notre équipe — Atelier Papier</title></head><body>
<p>Alice Martin, gérante — <a href="mailto:alice.martin@atelier-papier.com">alice.martin@atelier-papier.com</a></p>
<p>Contact général : <a href="mailto:info@atelier-papier.com">info@atelier-papier.com</a></p>
</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()

	var crawlCalls, fetchCalls int32
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		last := ""
		for _, m := range req.Messages {
			last = m.Content
		}
		var content string
		switch {
		case strings.Contains(last, "TOOL RESULT (fetch_page)"):
			content = `{"action":"done","summary":"Found Alice Martin at Atelier Papier"}`
		case strings.Contains(last, "TOOL RESULT (crawl_site)"):
			atomic.AddInt32(&fetchCalls, 1)
			content = fmt.Sprintf(`{"action":"fetch_page","url":"%s/team"}`, site.URL)
		default:
			atomic.AddInt32(&crawlCalls, 1)
			content = fmt.Sprintf(`{"action":"crawl_site","url":"%s"}`, site.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": content}}},
		})
	}))
	defer aiServer.Close()

	outDir := t.TempDir()
	out, err := runCLI(t, []string{},
		"--agent", "--steps", "5", "--url", site.URL, "--keep-off-domain",
		"--ai-provider", "custom", "--ai-base", aiServer.URL+"/v1", "--ai-model", "mock-1", "--ai-key", "test-key",
		"--no-ai-qa",
		"--out", "agent", "--out-dir", outDir, "--max-pages", "4", "--no-sitemap", "--delay", "0")
	if err != nil {
		t.Fatalf("agent run failed: %v\n%s", err, out)
	}
	if atomic.LoadInt32(&crawlCalls) == 0 || atomic.LoadInt32(&fetchCalls) == 0 {
		t.Errorf("agent loop did not drive tools: crawl=%d fetch=%d\n%s", crawlCalls, fetchCalls, out)
	}
	if !strings.Contains(out, "AGENT") || !strings.Contains(out, "done") {
		t.Errorf("agent trace missing in output:\n%s", out)
	}
	jsonBytes, err := os.ReadFile(filepath.Join(outDir, "agent.json"))
	if err != nil {
		t.Fatalf("agent json output missing: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(jsonBytes, &payload); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	leadsAny, _ := payload["leads"].([]any)
	if len(leadsAny) == 0 {
		t.Fatalf("expected personal lead from agent crawl; output: %s", out)
	}
	foundAlice := false
	for _, l := range leadsAny {
		m := l.(map[string]any)
		if m["email"] == "alice.martin@atelier-papier.com" {
			foundAlice = true
		}
		if m["email"] == "info@atelier-papier.com" {
			t.Errorf("role email leaked into agent leads")
		}
	}
	if !foundAlice {
		t.Errorf("expected alice.martin lead; got %v", leadsAny)
	}
}

func TestNoAIOverrides(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><head><title>Test</title></head><body><a href="mailto:john@testshop.com">John</a></body></html>`)
	}))
	defer site.Close()
	outDir := t.TempDir()
	out, err := runCLI(t, []string{}, "--url", site.URL, "--keep-off-domain", "--no-ai", "--out", "x", "--out-dir", outDir, "--max-pages", "1", "--no-sitemap", "--delay", "0")
	if err != nil {
		t.Fatalf("no-ai run failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(outDir, "x.csv")); err != nil {
		t.Errorf("output missing: %v", err)
	}
	jsonOutDir := t.TempDir()
	jsonOut, err := runCLI(t, []string{}, "--url", site.URL, "--keep-off-domain", "--no-ai", "--json", "--out", "json", "--out-dir", jsonOutDir, "--max-pages", "1", "--no-sitemap", "--delay", "0")
	if err != nil {
		t.Fatalf("json run failed: %v\n%s", err, jsonOut)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &payload); err != nil {
		t.Fatalf("--json emitted non-JSON progress: %v\n%s", err, jsonOut)
	}
	if payload["leads"] == nil {
		t.Fatalf("--json payload missing leads: %s", jsonOut)
	}
}
