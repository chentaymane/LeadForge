package main

import (
	"sort"
	"strings"
	"time"
)

// Keep surplus candidates between rounds. Previously every result beyond
// --limit was discarded, even if the selected sites produced no emails.
type discoveryPlanner struct {
	o             *Options
	ai            AIConfig
	logf          func(string, ...any)
	search        func(string, int, time.Duration) ([]SearchResult, error)
	osm           func(string, string, time.Duration) []SearchResult
	explicit      []string
	attemptedURLs map[string]bool
	pending       []SearchResult
	queued        map[string]bool
	attempted     map[string]bool
	hostOrder     []string
	queries       []string
	queryIndex    int
	initialized   bool
	lastOSM       time.Time
}

func newDiscoveryPlanner(o *Options, ai AIConfig, logf func(string, ...any)) *discoveryPlanner {
	p := &discoveryPlanner{
		o: o, ai: ai, logf: logf, search: searchWeb, osm: osmBusinesses,
		queued: map[string]bool{}, attempted: map[string]bool{}, attemptedURLs: map[string]bool{},
	}
	// Preserve explicit paths, even when several belong to the same host.
	urls := append([]string{}, o.Urls...)
	if len(urls) == 0 && o.Domain != "" {
		urls = append(urls, o.Domain)
	}
	seenURLs := map[string]bool{}
	for _, raw := range urls {
		u, err := normalizeSeed(raw)
		if err != nil {
			logf("Skipping invalid URL %q: %s\n", raw, err)
			continue
		}
		if !seenURLs[u.String()] {
			seenURLs[u.String()] = true
			p.explicit = append(p.explicit, u.String())
		}
		p.queued[hostKey(u.String())] = true
	}
	return p
}

func (p *discoveryPlanner) markAttempted(seeds []string) {
	for _, s := range seeds {
		p.attemptedURLs[s] = true
		h := hostKey(s)
		if h != "" && !p.attempted[h] {
			p.attempted[h] = true
			p.hostOrder = append(p.hostOrder, h)
		}
	}
}

func (p *discoveryPlanner) initializeQueries() {
	if p.initialized {
		return
	}
	p.initialized = true
	o := p.o
	var queries []string
	if o.Buyers {
		queries = buyerHeuristicQueries(o.Niche, o.Location)
		if p.ai.Enabled && o.AIQueries {
			queries = append(expandBuyerQueries(o.Niche, o.Location, p.ai), queries...)
		}
	} else {
		queries = nicheHeuristicQueries(o.Niche)
		if p.ai.Enabled && o.AIQueries {
			queries = append(expandNicheQueries(o.Niche, p.ai), queries...)
		}
	}
	queries = filterQueriesForTerms(queries, meaningfulTerms(o.Niche))
	if len(queries) == 0 {
		queries = []string{o.Niche}
	}
	for i, q := range queries {
		// Keep the requested geography on every follow-up, including AI expansions.
		if o.Location != "" && !strings.Contains(strings.ToLower(q), strings.ToLower(o.Location)) {
			q += " " + o.Location
		}
		queries[i] = q
	}
	p.queries = dedupeStrings(queries)
}

func (p *discoveryPlanner) nextQuery() string {
	base := p.queries[p.queryIndex%len(p.queries)]
	cycle := p.queryIndex / len(p.queries)
	p.queryIndex++
	suffixes := []string{"", " contact email", " about team", " owner manager contact", " purchasing stockists", " independent local business"}
	q := base + suffixes[cycle%len(suffixes)]
	// Ask for alternatives to recently visited businesses rather than repeatedly
	// crawling the same top results. Bound query length for search engines.
	if cycle > 0 {
		start := maxInt(0, len(p.hostOrder)-10)
		for _, h := range p.hostOrder[start:] {
			q += " -site:" + h
		}
	}
	return strings.TrimSpace(q)
}

func siteRelevanceScore(r SearchResult, terms []string, buyers bool) int {
	score := 0
	text := strings.ToLower(r.Title + " " + r.Snippet)
	for _, term := range terms {
		for _, variant := range termVariants(term) {
			if strings.Contains(text, variant) {
				score += 3
			}
		}
	}
	for _, kw := range []string{"contact", "team", "about", "staff", "email"} {
		if strings.Contains(text, kw) {
			score += 2
		}
	}
	for _, kw := range []string{"owner", "founder", "manager", "director"} {
		if strings.Contains(text, kw) {
			score += 4
		}
	}
	if strings.Contains(text, "@") {
		score += 5
	}
	if buyers {
		score += buyerResultScore(r)
	}
	return score
}

func (p *discoveryPlanner) addResults(results []SearchResult) {
	terms := meaningfulTerms(p.o.Niche)
	type scored struct {
		result SearchResult
		score  int
	}
	var candidates []scored
	for _, r := range results {
		if !p.o.IncludeDirectories && isNonBusinessResult(r) {
			continue
		}
		if !resultMatchesTerms(r, terms) {
			continue
		}
		u, err := normalizeSeed(r.URL)
		if err != nil {
			continue
		}
		r.URL = u.String()
		h := hostKey(r.URL)
		if h == "" || p.queued[h] || p.attempted[h] {
			continue
		}
		candidates = append(candidates, scored{result: r, score: siteRelevanceScore(r, terms, p.o.Buyers)})
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].score > candidates[j].score })
	for _, c := range candidates {
		h := hostKey(c.result.URL)
		if p.queued[h] {
			continue
		}
		p.queued[h] = true
		p.pending = append(p.pending, c.result)
	}
}

func (p *discoveryPlanner) takePending(n int) campaignBatch {
	var batch campaignBatch
	for len(p.pending) > 0 && len(batch.Seeds) < n {
		r := p.pending[0]
		p.pending = p.pending[1:]
		h := hostKey(r.URL)
		if p.attempted[h] {
			continue
		}
		batch.Seeds = append(batch.Seeds, r.URL)
		for _, em := range extractEmailsFromText(r.Title + " " + r.Snippet) {
			batch.Snippets = append(batch.Snippets, snippetEvidence{Email: em, Source: r.URL, Host: h})
		}
	}
	return batch
}

func (p *discoveryPlanner) nextBatch(remaining int) campaignBatch {
	size := maxInt(1, p.o.Limit)
	persistent := campaignDuration(p.o) > 0
	if persistent {
		// Small batches let us verify/filter and report actual goal progress sooner.
		size = minInt(size, 4)
		if remaining > 0 {
			size = minInt(size, remaining)
		}
	}
	batch := campaignBatch{}
	for len(p.explicit) > 0 && (!persistent || len(batch.Seeds) < size) {
		seed := p.explicit[0]
		p.explicit = p.explicit[1:]
		if !p.attemptedURLs[seed] {
			batch.Seeds = append(batch.Seeds, seed)
		}
	}
	if persistent && len(batch.Seeds) > 0 {
		return batch
	}
	queued := p.takePending(size)
	batch.Seeds = append(batch.Seeds, queued.Seeds...)
	batch.Snippets = append(batch.Snippets, queued.Snippets...)
	if len(queued.Seeds) > 0 {
		return batch
	}
	if p.o.Niche == "" {
		batch.Exhausted = len(batch.Seeds) == 0
		return batch
	}
	p.initializeQueries()
	if isCancelled() {
		return campaignBatch{}
	}
	n := len(p.queries)
	if persistent {
		n = minInt(n, 3)
	}
	queries := make([]string, n)
	for i := range queries {
		queries[i] = p.nextQuery()
	}
	collected := make([][]SearchResult, len(queries))
	indices := make([]int, len(queries))
	for i, q := range queries {
		indices[i] = i
		p.logf("  %s %s\n", "query:", q)
	}
	timeout := time.Duration(p.o.TimeoutSec * float64(time.Second))
	searchLimit := maxInt(10, minInt(30, p.o.Limit))
	mapPool(indices, 3, func(i int) {
		res, err := p.search(queries[i], searchLimit, timeout)
		if err != nil {
			p.logf("  Search failed: %s\n", err)
			return
		}
		collected[i] = res
	})
	var merged []SearchResult
	for rank := 0; rank < searchLimit; rank++ {
		for _, results := range collected {
			if rank < len(results) {
				merged = append(merged, results[rank])
			}
		}
	}
	if !isCancelled() && (p.lastOSM.IsZero() || time.Since(p.lastOSM) >= 5*time.Minute) {
		p.lastOSM = time.Now()
		if results := p.osm(p.o.Niche, p.o.Location, timeout); len(results) > 0 {
			p.logf("  %s %d candidate(s) from OpenStreetMap\n", "OSM:", len(results))
			merged = append(merged, results...)
		}
	}
	p.addResults(merged)
	queued = p.takePending(size)
	batch.Seeds = append(batch.Seeds, queued.Seeds...)
	batch.Snippets = append(batch.Snippets, queued.Snippets...)
	if len(batch.Seeds) == 0 {
		p.logf("  %s\n", "No new business sites in this round.")
	}
	return batch
}
