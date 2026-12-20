package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func campaignTestLog(string, ...any) {}

func fixtureLead(email string) *Lead {
	info := classifyEmail(email)
	return &Lead{Email: email, Domain: info.Domain, Site: info.Domain, Local: info.Local, Kind: info.Kind, IsRole: info.IsRole, IsPersonal: info.IsPersonal, Confidence: info.Confidence, Sources: []string{"https://" + info.Domain + "/contact"}}
}

func TestCampaignReaches50AfterEmptyAndDuplicateRounds(t *testing.T) {
	o := defaultOptions()
	o.Target = 50
	o.NoAI = true
	rounds, waits, saved := 0, 0, 0
	h := campaignHooks{
		Log:  campaignTestLog,
		Next: func(round, remaining int) campaignBatch { return campaignBatch{} },
		Collect: func(campaignBatch) campaignResult {
			rounds++
			part := campaignResult{}
			if rounds == 1 {
				return part
			} // Empty search results are not completion.
			for i := 0; i < 25; i++ {
				part.Leads = append(part.Leads, fixtureLead(fmt.Sprintf("jane.smith@bookshop-%d.com", i)))
			}
			if rounds == 3 {
				for i := 25; i < 50; i++ {
					part.Leads = append(part.Leads, fixtureLead(fmt.Sprintf("jane.smith@bookshop-%d.com", i)))
				}
			}
			part.Leads = append(part.Leads, fixtureLead("contact@retail-books.com")) // filtered role
			invalid := fixtureLead("jane@closed-shop.com")
			invalid.VerificationStatus = "invalid"
			guessed := fixtureLead("jane@guessed-shop.com")
			guessed.PatternGuess = true
			part.Leads = append(part.Leads, invalid, guessed)
			if rounds > 3 {
				t.Fatal("failed to stop at goal")
			}
			return part
		},
		Qualify: func(raw map[string]*Lead) []*Lead { return qualifyLeads(o, AIConfig{}, raw, campaignTestLog) },
		Wait:    func(time.Duration) bool { waits++; return true },
		Save:    func(campaignResult) { saved++ },
	}
	r := executeCampaign(context.Background(), o, h)
	if r.StopReason != "target_reached" || targetLeadCount(r.Leads) != 50 || r.Rounds != 3 {
		t.Fatalf("result: %+v, count %d", r.Progress(o), targetLeadCount(r.Leads))
	}
	if len(r.Leads) != 51 {
		t.Fatalf("unconfirmed guess may be retained but not counted: %d", len(r.Leads))
	}
	if waits != 1 || saved != 4 {
		t.Fatalf("wait/save behavior: %d/%d", waits, saved)
	}
}

func TestCampaignDeadlineAndCancellationSavePartialResults(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(fmt.Sprintf("deadline_%v", deadline), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			if deadline {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 40*time.Millisecond)
			}
			defer cancel()
			o := defaultOptions()
			o.Target = 50
			rounds, saves := 0, 0
			r := executeCampaign(ctx, o, campaignHooks{
				Log:  campaignTestLog,
				Next: func(int, int) campaignBatch { return campaignBatch{} },
				Collect: func(campaignBatch) campaignResult {
					rounds++
					if rounds == 1 {
						return campaignResult{Leads: []*Lead{fixtureLead("jane@bookshop-one.com")}}
					}
					if !deadline {
						cancel()
					}
					return campaignResult{}
				},
				Qualify: func(m map[string]*Lead) []*Lead { return qualifyLeads(o, AIConfig{}, m, campaignTestLog) },
				Wait:    func(d time.Duration) bool { return waitContext(ctx, d) },
				Save:    func(campaignResult) { saves++ },
			})
			expected := "cancelled"
			if deadline {
				expected = "time_limit"
			}
			if r.StopReason != expected || len(r.Leads) != 1 || saves < 2 {
				t.Fatalf("partial result: %+v, saves %d", r.Progress(o), saves)
			}
		})
	}
}

func TestCampaignCheckpointCanBeReplacedAndImported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.progress.json")
	o := defaultOptions()
	o.Target = 50
	r := campaignResult{Leads: []*Lead{fixtureLead("jane@bookshop-one.com")}, Rounds: 1}
	if err := saveCampaignCheckpoint(path, o, r); err != nil {
		t.Fatal(err)
	}
	r.StopReason = "time_limit"
	r.Rounds = 2
	if err := saveCampaignCheckpoint(path, o, r); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Run struct {
			StopReason string `json:"stop_reason"`
		}
		Leads []map[string]any
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Run.StopReason != "time_limit" || len(payload.Leads) != 1 || payload.Leads[0]["email"] != "jane@bookshop-one.com" {
		t.Fatalf("bad checkpoint: %s", data)
	}
}

func TestDiscoveryKeepsBacklogAndSkipsVisitedSites(t *testing.T) {
	o := defaultOptions()
	o.Target = 50
	o.Niche = "coloring books"
	o.Location = "Paris"
	o.Buyers = true
	p := newDiscoveryPlanner(o, AIConfig{}, campaignTestLog)
	var calls atomic.Int32
	p.search = func(q string, n int, d time.Duration) ([]SearchResult, error) {
		calls.Add(1)
		if !strings.Contains(q, "Paris") || !strings.Contains(q, "coloring books") {
			t.Errorf("lost search scope: %s", q)
		}
		var results []SearchResult
		for i := 0; i < 9; i++ {
			results = append(results, SearchResult{URL: fmt.Sprintf("https://bookshop-%d.com/shop", i), Title: "Coloring books Paris bookstore"})
		}
		return results, nil
	}
	p.osm = func(string, string, time.Duration) []SearchResult { return nil }
	first := p.nextBatch(50)
	p.markAttempted(first.Seeds)
	before := calls.Load()
	second := p.nextBatch(46)
	p.markAttempted(second.Seeds)
	third := p.nextBatch(42)
	p.markAttempted(third.Seeds)
	if len(first.Seeds) != 4 || len(second.Seeds) != 4 || len(third.Seeds) != 1 {
		t.Fatalf("lost backlog: %d,%d,%d", len(first.Seeds), len(second.Seeds), len(third.Seeds))
	}
	if calls.Load() != before {
		t.Fatal("searched again while candidates were queued")
	}
	fourth := p.nextBatch(41)
	if fourth.Exhausted || len(fourth.Seeds) != 0 {
		t.Fatalf("repeated domains or stopped after duplicates: %+v", fourth)
	}
	// Further queries rotate intent, retain geography and exclude visited hosts.
	p.queryIndex = len(p.queries)
	q := p.nextQuery()
	if !strings.Contains(q, "-site:bookshop-") || !strings.Contains(q, "Paris") {
		t.Fatal(q)
	}
}

func TestExplicitURLsPreservePathsAndAreNotLimited(t *testing.T) {
	o := defaultOptions()
	o.Limit = 1
	o.Urls = []string{"https://bookshop-one.com/contact", "https://bookshop-one.com/team", "https://bookshop-two.com/"}
	p := newDiscoveryPlanner(o, AIConfig{}, campaignTestLog)
	batch := p.nextBatch(0)
	if len(batch.Seeds) != 3 {
		t.Fatalf("explicit URLs were lost: %v", batch.Seeds)
	}
	p.markAttempted(batch.Seeds)
	if !p.nextBatch(0).Exhausted {
		t.Fatal("finite explicit scope did not end")
	}
}

func TestTargetOptionsAndInvalidBudget(t *testing.T) {
	options := func(target, duration string) (*Options, error) {
		r := httptest.NewRequest("POST", "/", nil)
		r.Form = map[string][]string{"target": {target}, "duration": {duration}, "niche": {"books"}}
		return discoveryOptions(r, t.TempDir())
	}
	o, err := options("50", "20m")
	if err != nil || o.Target != 50 || o.Duration != 20*time.Minute {
		t.Fatalf("wrong options: %+v %v", o, err)
	}
	o, err = options("50", "")
	if err != nil || campaignDuration(o) != 30*time.Minute {
		t.Fatal("missing default bounded budget")
	}
	for _, pair := range [][2]string{{"50", "oops"}, {"50", "-1m"}, {"0", "10m"}, {"NaN", "10m"}} {
		if _, err := options(pair[0], pair[1]); err == nil {
			t.Fatalf("accepted invalid budget: %v", pair)
		}
	}
}

func campaignFixtureOptions(out, name string, duration time.Duration) *Options {
	o := defaultOptions()
	o.Target, o.Duration, o.NoAI = 50, duration, true
	o.SMTP, o.EmailSearch, o.Guess, o.Probe, o.JS, o.Sitemap, o.Reader = false, false, false, false, false, false, false
	o.MaxPages, o.DelayMs, o.Quiet = 1, 0, true
	o.OutDir, o.Out, o.Format = out, name, "json"
	return o
}

type campaignTransport func(*http.Request) (*http.Response, error)

func (f campaignTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func fixtureResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

// A full pipeline fixture: multiple searches, real HTML extraction, filtering,
// exports and progress checkpoints. All requests stay inside this transport.
func TestTarget50EndToEndAcrossMultipleSearches(t *testing.T) {
	oldClient := httpClient
	defer func() { httpClient = oldClient }()
	var searches, sites atomic.Int32
	httpClient = &http.Client{Transport: campaignTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "html.duckduckgo.com" {
			batch := int(searches.Add(1))
			var html strings.Builder
			for i := 0; i < 10; i++ {
				fmt.Fprintf(&html, `<a class="result__a" href="https://campaign-bookshop-%d.com/shop">Coloring books Paris shop</a><div class="result__snippet">Independent bookstore</div>`, batch*10+i)
			}
			return fixtureResponse(r, 200, html.String()), nil
		}
		if strings.HasPrefix(r.URL.Host, "campaign-bookshop-") {
			sites.Add(1)
			return fixtureResponse(r, 200, fmt.Sprintf(`<html><title>Coloring book shop</title><a href="mailto:jane.smith@%s">Jane Smith</a></html>`, r.URL.Host)), nil
		}
		return fixtureResponse(r, 404, ""), nil
	})}
	out := t.TempDir()
	o := campaignFixtureOptions(out, "fixture", 5*time.Second)
	o.Buyers, o.Niche, o.Location = true, "coloring books", "Paris"
	runOptions(o)
	data, err := os.ReadFile(filepath.Join(out, "fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Stats struct {
			Emails     int
			Rounds     int
			StopReason string `json:"stop_reason"`
		}
		Leads []map[string]any
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Stats.Emails != 50 || payload.Stats.StopReason != "target_reached" || payload.Stats.Rounds < 2 || searches.Load() < 4 {
		t.Fatalf("did not reach 50 across searches: %+v searches=%d sites=%d", payload.Stats, searches.Load(), sites.Load())
	}
	seen := map[string]bool{}
	for _, l := range payload.Leads {
		em := l["email"].(string)
		if seen[em] {
			t.Fatalf("duplicate export: %s", em)
		}
		seen[em] = true
	}
	if _, err := os.Stat(filepath.Join(out, "fixture.progress.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAgentDoneDoesNotStopTargetCampaign(t *testing.T) {
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"action":"done","summary":"No contacts found"}`}}}})
	}))
	defer aiServer.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><title>Book shop</title><a href="mailto:jane@fixture-bookstore.com">Jane</a></html>`)
	}))
	defer site.Close()
	o := defaultOptions()
	o.Agent = true
	o.Target = 1
	o.AgentSteps = 1
	o.Urls = []string{site.URL}
	o.KeepOffDomain = true
	o.EmailSearch = false
	o.Guess = false
	o.MaxPages = 1
	o.Probe = false
	o.Sitemap = false
	o.JS = false
	o.DelayMs = 0
	o.AIQa = false
	o.AIExtract = false
	o.AIQueries = false
	ai := AIConfig{Enabled: true, Provider: getProvider("custom"), Key: "fixture", BaseURL: aiServer.URL + "/v1", Model: "fixture"}
	r := runSearchCampaign(o, ai, t.TempDir(), campaignTestLog)
	if r.StopReason != "target_reached" || targetLeadCount(r.Leads) != 1 || r.Rounds != 2 {
		t.Fatalf("AI stopped campaign early: %+v", r.Progress(o))
	}
}

func TestRunDeadlineCancelsActiveHTTPAndExports(t *testing.T) {
	var requested atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested.Store(true)
		<-r.Context().Done()
	}))
	defer site.Close()
	out := t.TempDir()
	o := campaignFixtureOptions(out, "deadline", 100*time.Millisecond)
	o.Urls = []string{site.URL}
	before := time.Now()
	runOptions(o)
	if elapsed := time.Since(before); elapsed > time.Second {
		t.Fatalf("deadline did not cancel active HTTP promptly: %s", elapsed)
	}
	if !requested.Load() {
		t.Fatal("fixture request was never started")
	}
	if runContext.Err() != nil {
		t.Fatal("deadline leaked into the next menu run")
	}
	data, err := os.ReadFile(filepath.Join(out, "deadline.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Stats struct {
			Emails     int
			StopReason string `json:"stop_reason"`
		}
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Stats.StopReason != "time_limit" || payload.Stats.Emails != 0 {
		t.Fatalf("deadline export: %s", data)
	}
}

func TestInvalidBudgetCannotLaunchJob(t *testing.T) {
	ws := newBrowserWorkspace(t.TempDir(), "localhost")
	r := httptest.NewRequest("POST", "/", nil)
	r.Form = map[string][]string{"duration": {"not-a-time"}, "niche": {"books"}}
	if _, err := ws.prepareJob(&browserJob{Kind: "Discovery"}, r); err == nil {
		t.Fatal("invalid duration accepted")
	}
}
