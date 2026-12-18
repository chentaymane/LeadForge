package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var regexpURLStart = regexp.MustCompile(`(?i)^(https?://|www\.)`)
var regexpHostOnly = regexp.MustCompile(`(?i)^[a-z0-9-]+(\.[a-z0-9-]+)+(/\S*)?$`)

func helpText() string {
	return bold(appName) + " v" + version + " — open-source AI lead discovery and outreach toolkit\n\n" +
		bold("USAGE") + `
  leadforge                              Open the interactive menu (default)
  leadforge --niche "bookstores in Paris"       Find businesses in a niche, scrape personal emails
  leadforge --buyers --niche "coloring books" --location "Paris"
                                                   Find businesses that could BUY/RESELL your product
  leadforge --url https://bookshop.com          Scrape one business website
  leadforge setup                        Configure your AI provider/API key
  leadforge install                      Install the binary onto PATH so "leadforge" works anywhere
  leadforge providers                    List all supported AI providers & their key env vars
  leadforge config                       Show current configuration
  leadforge doctor                       Check local configuration and AI connectivity
  leadforge menu                         Open the interactive menu
  leadforge verify --file leads.csv       Verify an existing email list
  leadforge verify --file leads.json --smtp  Also check recipient acceptance

` + bold("AI (optional — makes scraping smarter)") + `
  --ai                    Enable AI assistance (auto-enabled when a key is configured).
  --no-ai                 Disable AI even if configured.
  --ai-key <key>          API key (or env LEADFORGE_AI_KEY / provider key env vars).
  --ai-provider <name>    tokenrouter | freellm | omnirouter | 9router | omniroute | openai | anthropic
                          gemini | openrouter | groq | mistral | deepseek | xai | together | fireworks
                          perplexity | cerebras | sambanova | nvidia | huggingface | github | moonshot
                          qwen | azure | ollama | lmstudio | custom
  --ai-model <name>       Model override.
  --ai-base <url>         Base URL override (OpenAI-compatible endpoint).
  --no-ai-queries         Don't expand the niche query with AI.
  --no-ai-extract         Don't ask AI to rescue/extract emails from pages.
  --no-ai-qa              Don't ask AI to review personal-email lead quality.
  --pitch "<text>"        What you sell — AI writes a personalized outreach draft per business.

` + bold("AI AGENT MODE (autonomous deep email hunting)") + `
  --agent                 Let the AI agent decide each step: search, deep-crawl contact/team
                          pages, look up named people, generate + verify email patterns (verified
                          via mail routing / SMTP acceptance), and keep hunting until it has personal emails.
  --steps <n>             Max agent steps (default 14).

` + bold("INPUT") + `
  --url, -u <url>         Business website(s); comma-separated or repeated. Protocol optional.
  --file, -f <path>       File with URLs or domains, one per line.
  --niche, -n <query>     Search the web for businesses in this niche.
  --buyers                Treat --niche as YOUR product: find businesses that could buy/resell it.
  --location <place>      Location for --buyers queries (e.g. "Paris", "Lyon, France").
  --limit <n>             Max business sites for --niche/--buyers (default 12).
  --include-directories   Keep directory/social/article sites in niche results.

` + bold("CRAWL / CONCURRENCY") + `
  --max-pages <n>         Max pages per business (default 14).
  --concurrency <n>       Businesses crawled in parallel (default 6; each site fetches 5 pages in parallel).
  --no-probe              Disable common contact/about/team path probing.
  --no-sitemap            Disable sitemap discovery.
  --no-js                 Don't scan linked JS bundles for emails.
  --no-reader             Don't fall back to the r.jina.ai text proxy for blocked sites.
  --respect-robots        Obey robots.txt disallow rules fully.
  --delay <ms>            Delay between request batches per site (default 150).

` + bold("PERSONAL EMAILS ONLY") + `
  By default only PERSONAL emails are kept (john.smith@..., jane@...); role/business
  mailboxes (info@, contact@, sales@, support@, hello@, noreply@ ...) are dropped.
  --include-role          Also keep role/business mailboxes (default: dropped).
  --keep-off-domain       Keep emails found on other domains (default: off-domain dropped).
  --strict                Only keep emails on the business domain or free-mail providers.

` + bold("EXTRA DISCOVERY") + `
  --no-email-search       Don't search the web for published addresses per site.
  --no-guess              Don't generate name patterns for people found on a site.
  --guess-unverified      Keep the most likely pattern per person even when the mail
                          server refuses SMTP verification (marked guess; may bounce).
  --no-smtp               Don't confirm pattern guesses via SMTP RCPT (default: on with --verify).
                          Confirmed guesses are only kept when the mailbox is proven.

` + bold("VERIFICATION") + `
  --verify                Mail routing + SMTP acceptance; --no-smtp checks routing only.
  --min-score <n>         Only output leads with score >= n (0-100).

` + bold("OUTPUT") + `
  --out <name>            Output basename (default "leads") in current folder.
  --out-dir <dir>         Write output files into this folder.
  --format <list>         csv,xlsx,json,jsonl,html,md,txt,tsv or "all" (default all).
  --layout <type>         "lead" (one row per email) or "business" (one row per business).
  --preset <name>         What you want in the output: full | crm | emails | outreach.
  --fields <list>         Custom columns, e.g. "business_name,email,phone,website".
  --timeout <sec>         Request timeout seconds (default 15).
  --quiet                 Less console output.
  --json                  Print JSON result to stdout.
  -h, --help              Show help.
  -V, --version           Show version.

` + bold("EXAMPLES") + `
  leadforge setup --ai-provider tokenrouter --ai-key sk-...
  leadforge --niche "bookstores in Lyon" --limit 15 --verify
  leadforge --buyers --niche "coloring books" --location "Paris" --verify --pitch "I publish adult coloring books"
  leadforge --niche "bookstores in Paris" --layout business --preset crm --format csv,xlsx
  leadforge --url bookstore.com --format csv,txt
  leadforge --agent --buyers --niche "coloring books" --location "Paris" --verify
  leadforge --agent --niche "bookstores in Paris" --steps 20 --verify
`
}

var boolFlags = map[string]bool{
	"--no-probe": true, "--no-sitemap": true, "--no-js": true, "--respect-robots": true,
	"--verify": true, "--no-verify": true, "--strict": true, "--keep-off-domain": true, "--include-role": true,
	"--include-directories": true, "--ai": true, "--no-ai": true, "--no-ai-queries": true,
	"--no-ai-extract": true, "--no-ai-qa": true, "--buyers": true, "--menu": true,
	"--interactive": true, "--quiet": true, "-q": true, "--json": true,
	"-h": true, "--help": true, "-V": true, "--version": true, "--agent": true,
	"--no-guess": true, "--no-email-search": true, "--no-reader": true, "--no-smtp": true,
	"--guess": true, "--email-search": true, "--reader": true, "--smtp": true,
	"--guess-unverified": true,
}

func splitComma(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func looksLikeURL(s string) bool {
	if regexpURLStart.MatchString(s) {
		return true
	}
	if strings.Contains(s, " ") {
		return false
	}
	return regexpHostOnly.MatchString(s)
}

func parseArgs(args []string) *Options {
	o := defaultOptions()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			o.Urls = append(o.Urls, args[i+1:]...)
			break
		}
		key := arg
		val := ""
		hasVal := false
		if strings.HasPrefix(arg, "--") && strings.Contains(arg, "=") {
			idx := strings.Index(arg, "=")
			key = arg[:idx]
			val = arg[idx+1:]
			hasVal = true
		} else if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && len(arg) > 2 && !boolFlags[arg] {
			short := arg[:2]
			key = short
			val = arg[2:]
			hasVal = true
		}
		isBool := boolFlags[key]
		if isBool {
			if !hasVal {
				val = ""
			}
		} else if strings.HasPrefix(key, "-") && !hasVal {
			if i+1 < len(args) {
				i++
				val = args[i]
			} else {
				val = ""
			}
		}
		switch key {
		case "--url", "-u":
			o.Urls = append(o.Urls, splitComma(val)...)
		case "--file", "-f":
			o.Files = append(o.Files, val)
		case "--niche", "-n":
			o.Niche = val
		case "--buyers":
			o.Buyers = true
		case "--location", "--city":
			o.Location = val
		case "--limit":
			if n, err := strconv.Atoi(val); err == nil && n > 0 {
				o.Limit = n
			}
		case "--max-pages":
			if n, err := strconv.Atoi(val); err == nil && n > 0 {
				o.MaxPages = n
			}
		case "--no-probe":
			o.Probe = false
		case "--no-sitemap":
			o.Sitemap = false
		case "--no-js":
			o.JS = false
		case "--no-guess":
			o.Guess = false
		case "--guess":
			o.Guess = true
		case "--guess-unverified":
			o.GuessUnverified = true
		case "--no-email-search":
			o.EmailSearch = false
		case "--email-search":
			o.EmailSearch = true
		case "--no-reader":
			o.Reader = false
		case "--reader":
			o.Reader = true
		case "--no-smtp":
			o.SMTP = false
		case "--smtp":
			o.SMTP = true
		case "--respect-robots":
			o.RespectRobots = true
		case "--delay":
			if n, err := strconv.Atoi(val); err == nil && n >= 0 {
				o.DelayMs = n
			}
		case "--timeout":
			if f, err := strconv.ParseFloat(val, 64); err == nil && f >= 1 {
				o.TimeoutSec = f
			}
		case "--out":
			o.Out = val
		case "--out-dir":
			o.OutDir = val
		case "--layout":
			if strings.ToLower(val) == "business" || strings.ToLower(val) == "businesses" {
				o.Layout = "business"
			} else {
				o.Layout = "lead"
			}
		case "--preset":
			o.Preset = strings.ToLower(strings.TrimSpace(val))
		case "--fields", "--columns":
			o.Fields = splitComma(val)
		case "--format":
			o.Format = strings.ToLower(strings.TrimSpace(val))
		case "--concurrency":
			if n, err := strconv.Atoi(val); err == nil && n > 0 {
				o.Concurrency = n
			}
		case "--verify":
			o.Verify = true
		case "--no-verify":
			o.Verify = false
		case "--strict":
			o.Strict = true
		case "--keep-off-domain":
			o.KeepOffDomain = true
		case "--include-role":
			o.IncludeRole = true
		case "--min-score":
			if n, err := strconv.Atoi(val); err == nil {
				if n < 0 {
					n = 0
				}
				if n > 100 {
					n = 100
				}
				o.MinScore = n
			}
		case "--include-directories":
			o.IncludeDirectories = true
		case "--ai":
			o.AI = true
		case "--no-ai":
			o.NoAI = true
		case "--ai-key":
			o.AIKey = val
		case "--ai-provider":
			o.AIProvider = val
		case "--ai-model":
			o.AIModel = val
		case "--ai-base":
			o.AIBase = val
		case "--no-ai-queries":
			o.AIQueries = false
		case "--no-ai-extract":
			o.AIExtract = false
		case "--no-ai-qa":
			o.AIQa = false
		case "--pitch":
			o.Pitch = val
		case "--agent":
			o.Agent = true
		case "--steps", "--agent-steps":
			if n, err := strconv.Atoi(val); err == nil && n > 0 {
				if n > 40 {
					n = 40
				}
				o.AgentSteps = n
			}
		case "--name":
			o.Names = append(o.Names, splitComma(val)...)
		case "--names":
			o.NameFiles = append(o.NameFiles, val)
		case "--domain":
			o.Domain = val
		case "--menu", "--interactive":
			o.Menu = true
		case "--quiet", "-q":
			o.Quiet = true
		case "--json":
			o.PrintJSON = true
		case "--help", "-h":
			o.Help = true
		case "--version", "-V":
			o.Version = true
		default:
			if !strings.HasPrefix(arg, "-") {
				if looksLikeURL(arg) {
					o.Urls = append(o.Urls, arg)
				} else if o.Niche == "" {
					o.Niche = arg
				} else {
					o.Names = append(o.Names, arg)
				}
			}
		}
	}
	return o
}

func verificationBadge(l *Lead) string {
	switch l.VerificationStatus {
	case "valid":
		return " " + green("✓ valid")
	case "domain_valid":
		return " " + cyan("✓ mx-ok")
	case "catchall":
		return " " + yellow("catch-all")
	case "unknown":
		return " " + dim("unverified")
	case "invalid":
		return " " + red("invalid")
	}
	if l.Verified != nil && *l.Verified {
		return " " + green("✓")
	}
	return ""
}

func printBusiness(b *Business) {
	tel := ""
	if b.Phone != "" {
		tel = "  " + dim("tel:") + " " + b.Phone
	}
	fmt.Printf("\n  %s %s%s\n", bold(firstNonEmpty(b.Name, b.Site)), dim("("+b.Site+")"), tel)
	if b.Address != "" {
		fmt.Printf("    %s %s\n", dim("addr:"), b.Address)
	}
	if b.Email != "" {
		ver := ""
		if b.Leads != nil && len(b.Leads) > 0 {
			ver = verificationBadge(b.Leads[0])
		} else if b.Verified {
			ver = " " + green("verified")
		}
		fmt.Printf("    %s %s  %s%s\n", green("✉"), bold(b.Email), dim(fmt.Sprintf("score %d", b.Score)), ver)
	}
	for i, l := range b.Leads {
		if i == 0 {
			continue
		}
		name := ""
		if l.PersonName != "" {
			name = l.PersonName + " — "
		}
		role := ""
		if l.PersonRole != "" {
			role = " " + dim("("+l.PersonRole+")")
		}
		fmt.Printf("    · %s%s%s%s\n", name, l.Email, role, verificationBadge(l))
	}
	if len(b.Socials) > 0 {
		var parts []string
		for _, k := range []string{"linkedin", "facebook", "instagram", "x", "youtube"} {
			if u := b.Socials[k]; u != "" {
				parts = append(parts, k+": "+u)
			}
		}
		if len(parts) > 0 {
			fmt.Printf("    %s\n", dim(strings.Join(parts, "  ")))
		}
	}
	if b.Outreach != nil {
		fmt.Printf("    %s %s\n", magenta("✎ outreach:"), bold(b.Outreach.Subject))
	}
}

func runOptions(o *Options) {
	cwd, _ := os.Getwd()
	timeout := time.Duration(o.TimeoutSec * float64(time.Second))
	startedAt := time.Now()
	var logMu sync.Mutex
	logf := func(format string, a ...any) {
		// --json is a machine-readable mode: keep stdout reserved for the
		// final payload so it can be piped directly to jq or another tool.
		if o.Quiet || o.PrintJSON {
			return
		}
		logMu.Lock()
		defer logMu.Unlock()
		fmt.Printf(format, a...)
	}

	// Decide where outputs will go *before* the (potentially long) crawl, so a
	// read-only working directory (e.g. C:\Program Files\Git under Git Bash)
	// falls back to a writable folder instead of failing at the very end.
	outDir, outNote := resolveOutputDir(cwd, o.OutDir)
	if outNote != "" {
		logf("%s\n", yellow(outNote))
	}

	for _, f := range o.Files {
		b, err := os.ReadFile(resolveInputPath(cwd, f))
		if err != nil {
			fmt.Fprintln(os.Stderr, red("Cannot read URL file "+f+": "+err.Error()))
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			s := strings.TrimSpace(line)
			if s == "" || strings.HasPrefix(s, "#") {
				continue
			}
			o.Urls = append(o.Urls, s)
		}
	}
	for _, f := range o.NameFiles {
		b, err := os.ReadFile(resolveInputPath(cwd, f))
		if err != nil {
			fmt.Fprintln(os.Stderr, red("Cannot read names file "+f+": "+err.Error()))
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			s := strings.TrimSpace(line)
			if s == "" || strings.HasPrefix(s, "#") {
				continue
			}
			o.Names = append(o.Names, s)
		}
	}

	ai := resolveAIConfig(o)
	if ai.Enabled {
		logf("%s %s %s\n", magenta("AI"), dim(describeAI(ai)), dim(fmt.Sprintf("(queries: %v, extract: %v, qa: %v)", o.AIQueries, o.AIExtract, o.AIQa)))
	}
	if o.Pitch != "" && !ai.Enabled {
		logf("%s\n", yellow(fmt.Sprintf("Note: --pitch requires AI — run \"%s setup\" to add an API key.", appCommand)))
	}
	if len(o.Urls) == 0 && o.Niche == "" && len(o.Names) == 0 && o.Domain == "" {
		fmt.Println(helpText())
		return
	}

	seeds := append([]string{}, o.Urls...)
	emailsByAddr := map[string]*Lead{}
	businesses := map[string]*Business{}
	peopleBySite := map[string][]PersonCandidate{}
	var failures []SiteFailure
	type snippetEvidence struct{ Email, Source, Host string }
	var snippetEmails []snippetEvidence
	var dataMu sync.Mutex
	var failMu sync.Mutex
	var peopleMu sync.Mutex

	if o.Agent && !ai.Enabled {
		logf("%s\n", yellow(fmt.Sprintf("Note: --agent requires AI — run \"%s setup\" to add an API key. Running standard pipeline.", appCommand)))
	}
	if o.Agent && ai.Enabled {
		logf("%s %s\n", cyan("Agent"), dim("autonomous AI email hunting — the agent chooses search/crawl/deep-lookup steps"))
		seeds, emailsByAddr, businesses, failures = runAgentMode(o, ai)
	} else {
		if o.Niche != "" {
			if o.Buyers {
				logf("%s — finding businesses that could buy/resell %s%s ...\n", cyan("Buyer mode"), bold(o.Niche), locPart(o.Location))
			} else {
				logf("%s for: %s ...\n", cyan("Searching businesses"), bold(o.Niche))
			}
			coreTerms := meaningfulTerms(o.Niche)
			var queries []string
			if o.Buyers {
				if ai.Enabled && o.AIQueries {
					logf("  %s thinking of buyer business types & queries ...\n", magenta("AI"))
					queries = expandBuyerQueries(o.Niche, o.Location, ai)
				} else {
					queries = buyerHeuristicQueries(o.Niche, o.Location)
				}
			} else {
				queries = []string{o.Niche}
				if ai.Enabled && o.AIQueries {
					logf("  %s expanding search queries ...\n", magenta("AI"))
					queries = expandNicheQueries(o.Niche, ai)
				} else {
					queries = nicheHeuristicQueries(o.Niche)
				}
			}
			queries = filterQueriesForTerms(queries, coreTerms)
			if len(queries) == 0 {
				queries = []string{o.Niche}
			}
			for _, q := range queries {
				logf("  %s %s\n", dim("query:"), q)
			}
			var mu sync.Mutex
			searchLimit := maxInt(o.Limit, 10)
			collected := make([][]SearchResult, len(queries))
			indices := make([]int, len(queries))
			for i := range indices {
				indices[i] = i
			}
			mapPool(indices, 3, func(idx int) {
				q := queries[idx]
				if len(queries) > 1 {
					time.Sleep(150 * time.Millisecond)
				}
				res, err := searchWeb(q, searchLimit, timeout)
				if err != nil {
					mu.Lock()
					logf("%s\n", dim(fmt.Sprintf("  search %q failed: %s", q, err.Error())))
					mu.Unlock()
					return
				}
				collected[idx] = res
			})
			// Preserve each engine's relevance order and interleave the queries
			// round-robin: sorting alphabetically used to pick results at random.
			var merged []SearchResult
			for rank := 0; rank < searchLimit; rank++ {
				for qi := range collected {
					if rank < len(collected[qi]) {
						merged = append(merged, collected[qi][rank])
					}
				}
			}
			// OpenStreetMap is a directory with direct website/email tags and
			// often works even when search engines throttle or block.
			if osmRes := osmBusinesses(o.Niche, o.Location, timeout); len(osmRes) > 0 {
				logf("  %s %d business(es) from OpenStreetMap\n", dim("OSM:"), len(osmRes))
				merged = append(osmRes, merged...)
			}
			if o.Buyers {
				sort.SliceStable(merged, func(i, j int) bool { return buyerResultScore(merged[i]) > buyerResultScore(merged[j]) })
			}
			kept := 0
			skippedDirs := 0
			skippedIrrelevant := 0
			seenHosts := map[string]bool{}
			seenURLs := map[string]bool{}
			for _, r := range merged {
				if kept >= o.Limit {
					break
				}
				if !o.IncludeDirectories && isNonBusinessResult(r) {
					skippedDirs++
					continue
				}
				if !resultMatchesTerms(r, coreTerms) {
					skippedIrrelevant++
					continue
				}
				key := strings.TrimRight(r.URL, "/")
				if seenURLs[key] {
					continue
				}
				seenURLs[key] = true
				h := hostKey(r.URL)
				if h == "" || seenHosts[h] {
					continue
				}
				seenHosts[h] = true
				kept++
				title := ""
				if r.Title != "" {
					title = "  " + dim("("+truncateRunes(r.Title, 70)+")")
				}
				logf("  %s %s%s\n", dim("-"), r.URL, title)
				seeds = append(seeds, r.URL)
				// Search snippets sometimes expose a personal address directly
				// (press pages, directories, profiles) without visiting the page.
				for _, em := range extractEmailsFromText(r.Title + " " + r.Snippet) {
					snippetEmails = append(snippetEmails, snippetEvidence{Email: em, Source: r.URL, Host: h})
				}
			}
			if skippedDirs > 0 {
				logf("%s\n", dim(fmt.Sprintf("  (filtered out %d directory/social/article result(s))", skippedDirs)))
			}
			if skippedIrrelevant > 0 {
				logf("%s\n", dim(fmt.Sprintf("  (filtered out %d result(s) unrelated to the niche)", skippedIrrelevant)))
			}
			if kept == 0 {
				logf("%s\n", yellow("  No business websites found; try a more specific niche query."))
			}
		}

		// dedupe seeds
		seedMap := map[string]string{}
		var seedOrder []string
		for _, s := range seeds {
			u, err := normalizeSeed(s)
			if err != nil {
				fmt.Fprintln(os.Stderr, red("Skipping invalid URL: "+s+" ("+err.Error()+")"))
				continue
			}
			key := u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/")
			if _, ok := seedMap[key]; !ok {
				seedMap[key] = u.String()
				seedOrder = append(seedOrder, u.String())
			}
		}
		seeds = seedOrder

		crawlOpts := CrawlOpts{
			Timeout:       timeout,
			MaxPages:      o.MaxPages,
			DelayMs:       o.DelayMs,
			Concurrency:   5,
			Probe:         o.Probe,
			Sitemap:       o.Sitemap,
			JS:            o.JS,
			RespectRobots: o.RespectRobots,
			Reader:        o.Reader,
		}

		addLeadEmail := func(email, host, sourceURL string, aiExtracted bool) (isNew bool, info EmailInfo) {
			email = strings.ToLower(strings.TrimSpace(email))
			if !isValidEmail(email) {
				return false, EmailInfo{}
			}
			if isDisposableEmail(email) {
				return false, EmailInfo{}
			}
			info = classifyEmail(email)
			dataMu.Lock()
			defer dataMu.Unlock()
			if existing, ok := emailsByAddr[email]; ok {
				if sourceURL != "" && !containsString(existing.Sources, sourceURL) {
					existing.Sources = append(existing.Sources, sourceURL)
				}
				return false, info
			}
			personName := ""
			if info.IsPersonal {
				personName = personNameFromEmail(email)
			}
			l := &Lead{
				Email:        email,
				Local:        info.Local,
				Domain:       info.Domain,
				Kind:         info.Kind,
				IsRole:       info.IsRole,
				IsPersonal:   info.IsPersonal,
				IsFreeMail:   info.IsFreeMail,
				Confidence:   info.Confidence,
				Site:         host,
				PersonName:   personName,
				AIExtracted:  aiExtracted,
				PatternGuess: false,
			}
			if sourceURL != "" {
				l.Sources = append(l.Sources, sourceURL)
			}
			emailsByAddr[email] = l
			return true, info
		}

		for _, se := range snippetEmails {
			if isNew, info := addLeadEmail(se.Email, se.Host, se.Source, false); isNew {
				dataMu.Lock()
				if l := emailsByAddr[se.Email]; l != nil {
					l.Context = append(l.Context, "found in web search results")
				}
				dataMu.Unlock()
				if info.Kind == "personal" {
					logf("  %s %s %s\n", dim("["+se.Host+"]"), bold(se.Email), dim("(search snippet)"))
				}
			}
		}

		if len(seeds) > 0 {
			logf("\n%s %d business website(s) (max %d pages each, concurrency %d) ...\n", cyan("Crawling"), len(seeds), o.MaxPages, o.Concurrency)
			mapPool(seeds, o.Concurrency, func(seed string) {
				host := hostKey(seed)
				site, err := crawlSite(seed, crawlOpts)
				if err != nil {
					failMu.Lock()
					failures = append(failures, SiteFailure{Seed: seed, Error: err.Error()})
					failMu.Unlock()
					logf("  %s %s\n", red("["+host+"] error:"), err.Error())
					return
				}
				if site.PagesFetched == 0 {
					reason := "no pages fetched (site blocks automated requests or is unreachable)"
					if site.LastErr != "" {
						reason = "no pages fetched: " + site.LastErr
					}
					failMu.Lock()
					failures = append(failures, SiteFailure{Seed: seed, Error: reason})
					failMu.Unlock()
					logf("  %s %s\n", red("["+host+"] error:"), reason)
				}
				biz := &Business{Site: host, Socials: map[string]string{}}
				for _, page := range site.Pages {
					info := extractBusinessInfo(page.HTML)
					mergeBusinessInfo(biz, info)
				}

				siteEmails := 0
				sitePersonal := 0
				var sitePeople []PersonCandidate
				seenPeople := map[string]bool{}
				addPerson := func(pc PersonCandidate) {
					name := strings.TrimSpace(pc.Name)
					if name == "" || !plausiblePersonName(name) {
						return
					}
					key := strings.ToLower(name)
					if seenPeople[key] {
						return
					}
					seenPeople[key] = true
					sitePeople = append(sitePeople, PersonCandidate{Name: name, Role: pc.Role, Email: pc.Email})
				}
				for _, page := range site.Pages {
					emails := extractEmailsFromHTML(page.HTML)
					for _, email := range emails {
						if o.Strict {
							dom := email[strings.LastIndex(email, "@")+1:]
							match := dom == host || strings.HasSuffix(dom, "."+host) || strings.HasSuffix(host, "."+dom)
							if !match && !freeMailDomains[dom] {
								continue
							}
						}
						isNew, info := addLeadEmail(email, host, page.URL, false)
						if isNew {
							siteEmails++
							if info.Kind == "personal" {
								sitePersonal++
							}
						}
					}
					for _, pc := range extractPersonCandidates(page.HTML) {
						addPerson(pc)
						if pc.Email == "" {
							continue
						}
						dataMu.Lock()
						lead := emailsByAddr[pc.Email]
						if lead != nil {
							if pc.Name != "" && lead.PersonName == "" {
								lead.PersonName = pc.Name
							}
							if pc.Role != "" && lead.PersonRole == "" {
								lead.PersonRole = pc.Role
							}
							if pc.Label != "" && !strings.Contains(pc.Label, "@") && len(pc.Label) < 60 && lead.PersonName == "" {
								label := strings.TrimSpace(pc.Label)
								comma := strings.Index(label, ",")
								namePart := label
								rolePart := ""
								if comma > 0 {
									namePart = strings.TrimSpace(label[:comma])
									rolePart = strings.TrimSpace(label[comma+1:])
								}
								if nameLabelRe.MatchString(namePart) {
									lead.PersonName = namePart
									if rolePart != "" && lead.PersonRole == "" {
										lead.PersonRole = rolePart
									}
								} else if lead.PersonRole == "" && label != "" {
									lead.PersonRole = label
								}
							}
						}
						dataMu.Unlock()
					}
					for _, name := range extractBylineNames(page.HTML) {
						addPerson(PersonCandidate{Name: name})
					}
					for _, pc := range extractNameRolePairs(page.HTML) {
						addPerson(pc)
					}
					for _, pc := range extractCardPeople(page.HTML) {
						addPerson(pc)
					}
				}

				// Extra address/people sources that do not spend the page budget:
				// security.txt, WordPress REST users, author metadata.
				extraEmails, extraPeople := enrichSite(host, minDuration(timeout, 10*time.Second))
				for _, se := range extraEmails {
					if isNew, info := addLeadEmail(se.Email, host, se.Source, false); isNew {
						siteEmails++
						if info.Kind == "personal" {
							sitePersonal++
						}
					}
				}
				for _, p := range extraPeople {
					addPerson(p)
				}
				peopleMu.Lock()
				peopleBySite[host] = append(peopleBySite[host], sitePeople...)
				peopleMu.Unlock()

				if ai.Enabled && o.AIExtract && (siteEmails == 0 || biz.Name == "") {
					dataMu.Lock()
					var existing []string
					for _, l := range emailsByAddr {
						if l.Site == host {
							existing = append(existing, l.Email)
						}
					}
					dataMu.Unlock()
					analysis, aerr := aiAnalyzeSite(host, site.Pages, existing, ai)
					if aerr == nil && analysis != nil {
						if analysis.Company != "" && biz.Name == "" {
							biz.Name = truncateRunes(analysis.Company, 120)
						}
						if analysis.Description != "" && biz.Description == "" {
							biz.Description = truncateRunes(analysis.Description, 240)
						}
						if analysis.Category != "" && biz.Category == "" {
							biz.Category = truncateRunes(analysis.Category, 60)
						}
						if analysis.Phone != "" && biz.Phone == "" {
							biz.Phone = analysis.Phone
						}
						if analysis.Address != "" && biz.Address == "" {
							biz.Address = analysis.Address
						}
						src := seed
						if len(site.Pages) > 0 {
							src = site.Pages[0].URL
						}
						rescued := 0
						for _, ae := range analysis.Emails {
							em := strings.ToLower(strings.TrimSpace(ae.Email))
							if !isValidEmail(em) {
								continue
							}
							isNew, info := addLeadEmail(em, host, src, true)
							if isNew {
								rescued++
								siteEmails++
								if info.Kind == "personal" {
									sitePersonal++
								}
								dataMu.Lock()
								if l := emailsByAddr[em]; l != nil {
									if ae.Name != "" {
										l.PersonName = ae.Name
									}
									if ae.Role != "" {
										l.PersonRole = ae.Role
									}
									if !containsString(l.Context, "AI-extracted from page text") {
										l.Context = append(l.Context, "AI-extracted from page text")
									}
								}
								dataMu.Unlock()
							}
						}
						if rescued > 0 {
							logf("  %s %s\n", magenta("AI"), dim(fmt.Sprintf("[%s] rescued %d email(s)", host, rescued)))
						}
					}
				}

				dataMu.Lock()
				businesses[host] = biz
				dataMu.Unlock()
				logf("  %s %s — %d page(s), %s email(s) (%d personal)\n", dim("["+host+"]"), bold(firstNonEmpty(biz.Name, host)), site.PagesFetched, bold(fmt.Sprintf("%d", siteEmails)), sitePersonal)
			})
		}

		// Web-search harvesting: when a site hides its inbox, addresses often
		// surface in snippets from directories, press pages and profiles.
		if o.EmailSearch && len(seeds) > 0 {
			var searchSeeds []string
			for _, s := range seeds {
				if isSearchableHost(hostKey(s)) {
					searchSeeds = append(searchSeeds, s)
				}
			}
			if len(searchSeeds) > 0 {
				logf("\n%s for published addresses ...\n", cyan("Web search"))
				mapPool(searchSeeds, 2, func(seed string) {
					host := hostKey(seed)
					dataMu.Lock()
					personal := 0
					for _, l := range emailsByAddr {
						if l.Site == host && l.Kind == "personal" {
							personal++
						}
					}
					dataMu.Unlock()
					if personal >= 2 {
						return
					}
					for _, se := range webEmailsForDomain(host, timeout) {
						if isNew, _ := addLeadEmail(se.Email, host, se.Source, false); isNew {
							dataMu.Lock()
							if l := emailsByAddr[se.Email]; l != nil {
								l.Context = append(l.Context, "found via web search")
							}
							dataMu.Unlock()
							logf("  %s %s %s\n", dim("["+host+"]"), bold(se.Email), dim("via search"))
						}
					}
					// Named people on the site get a focused lookup for their
					// own address when the site is still sparse.
					peopleMu.Lock()
					sitePeople := append([]PersonCandidate{}, peopleBySite[host]...)
					peopleMu.Unlock()
					sort.SliceStable(sitePeople, func(i, j int) bool {
						return personRolePriority(sitePeople[i].Role) > personRolePriority(sitePeople[j].Role)
					})
					looked := 0
					for _, pc := range sitePeople {
						if looked >= 2 {
							break
						}
						if strings.TrimSpace(pc.Name) == "" {
							continue
						}
						looked++
						for _, se := range personEmailsFromWeb(pc.Name, pc.Role, host, timeout) {
							isNew, info := addLeadEmail(se.Email, host, se.Source, false)
							dataMu.Lock()
							if l := emailsByAddr[se.Email]; l != nil {
								if l.PersonName == "" {
									l.PersonName = pc.Name
								}
								if l.PersonRole == "" {
									l.PersonRole = pc.Role
								}
								if !containsString(l.Context, "found via person web search") {
									l.Context = append(l.Context, "found via person web search")
								}
							}
							dataMu.Unlock()
							if isNew && info.Kind == "personal" {
								logf("  %s %s %s\n", dim("["+host+"]"), bold(se.Email), dim("for "+pc.Name))
							}
						}
					}
				})
			}
		}

		// Pattern guessing + SMTP RCPT verification: names discovered on the
		// site become candidate business addresses; only mailboxes the mail
		// server itself confirms are kept (no guessing without proof).
		peopleMu.Lock()
		allPeople := make(map[string][]PersonCandidate, len(peopleBySite))
		for k, v := range peopleBySite {
			allPeople[k] = append([]PersonCandidate{}, v...)
		}
		peopleMu.Unlock()
		if len(allPeople) > 0 {
			dataMu.Lock()
			for host, people := range allPeople {
				var siteLeads []*Lead
				for _, l := range emailsByAddr {
					if l.Site == host {
						siteLeads = append(siteLeads, l)
					}
				}
				attachPeopleToLeads(people, siteLeads)
			}
			dataMu.Unlock()
		}
		if o.Verify && o.Guess && o.SMTP && len(allPeople) > 0 {
			dataMu.Lock()
			currentLeads := make([]*Lead, 0, len(emailsByAddr))
			for _, l := range emailsByAddr {
				currentLeads = append(currentLeads, l)
			}
			dataMu.Unlock()
			hints := patternHintsFromLeads(currentLeads)
			addGuess := func(email, host, source, name, role, proof string) bool {
				dataMu.Lock()
				_, exists := emailsByAddr[email]
				dataMu.Unlock()
				if exists {
					return false
				}
				isNew, _ := addLeadEmail(email, host, source, false)
				if !isNew {
					return false
				}
				dataMu.Lock()
				if l := emailsByAddr[email]; l != nil {
					l.PatternGuess = true
					switch proof {
					case "smtp":
						l.SMTP = "valid"
					case "gravatar":
						l.SMTP = "gravatar"
					default:
						l.SMTP = "unknown"
					}
					l.PersonName = name
					l.PersonRole = role
					note := "pattern guess"
					switch proof {
					case "smtp":
						note += " confirmed by SMTP RCPT"
					case "gravatar":
						note += " matched to a Gravatar profile"
					default:
						note += " (unverified — verify before outreach)"
					}
					l.Context = append(l.Context, note)
				}
				dataMu.Unlock()
				return true
			}
			confirmed, unverified := guessVerifiedPatterns(allPeople, addGuess, 120, o.GuessUnverified, hints, logf)
			if confirmed > 0 || unverified > 0 {
				logf("  %s %d confirmed, %d unverified pattern lead(s)\n", magenta("Guess"), confirmed, unverified)
			}
		}

		// Optional name-based lookups
		if len(o.Names) > 0 {
			domain := o.Domain
			if domain == "" && len(seeds) > 0 {
				domain = hostKey(seeds[0])
			}
			logf("\n%s %d person(s) ...\n", cyan("Name search"), len(o.Names))
			for _, name := range o.Names {
				var qs []string
				if domain != "" {
					qs = []string{fmt.Sprintf("\"%s\" \"%s\"", name, domain), fmt.Sprintf("\"%s\" email OR contact \"%s\"", name, domain)}
				} else {
					qs = []string{fmt.Sprintf("\"%s\" email OR contact", name)}
				}
				for _, q := range qs {
					res, err := searchWeb(q, 8, timeout)
					if err != nil {
						continue
					}
					for _, r := range res {
						blob := r.Title + " " + r.Snippet + " " + r.URL
						for _, email := range extractEmailsFromText(blob) {
							host := domain
							if host == "" {
								host = email[strings.LastIndex(email, "@")+1:]
							}
							addLeadEmail(email, host, r.URL, false)
							dataMu.Lock()
							if l := emailsByAddr[email]; l != nil && l.PersonName == "" {
								l.PersonName = name
							}
							dataMu.Unlock()
						}
					}
				}
			}
		}
	}

	// Collect leads
	dataMu.Lock()
	leads := make([]*Lead, 0, len(emailsByAddr))
	for _, l := range emailsByAddr {
		leads = append(leads, l)
	}
	dataMu.Unlock()

	// PERSONAL-ONLY filter (default)
	if !o.IncludeRole {
		filtered := leads[:0]
		for _, l := range leads {
			if l.Kind == "personal" {
				filtered = append(filtered, l)
			}
		}
		leads = filtered
	}
	if !o.KeepOffDomain {
		filtered := leads[:0]
		for _, l := range leads {
			if l.Site == "" || l.IsFreeMail {
				filtered = append(filtered, l)
				continue
			}
			dom := l.Domain
			site := l.Site
			if dom == site || strings.HasSuffix(dom, "."+site) || strings.HasSuffix(site, "."+dom) {
				filtered = append(filtered, l)
			}
		}
		leads = filtered
	}

	// Verification: syntax, MX routing, disposable check, and optional SMTP
	// mailbox acceptance (never sends mail). Clearly invalid addresses are
	// dropped; inconclusive results stay marked as unknown/unverified.
	if o.Verify && len(leads) > 0 {
		if o.SMTP {
			logf("\n%s %d email(s) (DNS MX + SMTP mailbox + syntax) ...\n", cyan("Verifying"), len(leads))
		} else {
			logf("\n%s %d email(s) (DNS MX + syntax, SMTP off) ...\n", cyan("Verifying"), len(leads))
		}
		var countsMu sync.Mutex
		counts := map[string]int{}
		mapPool(leads, minInt(8, maxInt(2, o.Concurrency*2)), func(l *Lead) {
			res := verifyAddress(l.Email, minDuration(timeout, 8*time.Second), o.SMTP)
			applyVerification(l, res)
			countsMu.Lock()
			counts[res.Status]++
			countsMu.Unlock()
		})
		filtered := leads[:0]
		droppedInvalid := 0
		for _, l := range leads {
			if l.VerificationStatus == "invalid" {
				droppedInvalid++
				continue
			}
			filtered = append(filtered, l)
		}
		leads = filtered
		parts := []string{}
		for _, status := range []string{"valid", "domain_valid", "catchall", "unknown", "invalid"} {
			if counts[status] > 0 {
				parts = append(parts, fmt.Sprintf("%s=%d", status, counts[status]))
			}
		}
		if len(parts) > 0 {
			logf("  %s %s", dim("verification:"), strings.Join(parts, " · "))
		}
		if droppedInvalid > 0 {
			logf(" %s %s", dim("·"), red(fmt.Sprintf("dropped %d invalid", droppedInvalid)))
		}
		logf("\n")
	}

	// AI lead review (personal emails only)
	if ai.Enabled && o.AIQa && len(leads) > 0 {
		logf("\n%s reviewing %d lead(s) ...\n", magenta("AI"), len(leads))
		const batchSize = 20
		var kept []*Lead
		dropped := 0
		reviewFailed := false
		for start := 0; start < len(leads); start += batchSize {
			end := start + batchSize
			if end > len(leads) {
				end = len(leads)
			}
			batch := leads[start:end]
			review := aiReviewLeads(batch, ai, o.Niche, o.Buyers, o.IncludeRole)
			if review == nil {
				reviewFailed = true
				kept = append(kept, batch...)
				continue
			}
			for _, l := range batch {
				rev, ok := review[strings.ToLower(l.Email)]
				if !ok {
					kept = append(kept, l)
					continue
				}
				verdict := strings.ToLower(strings.TrimSpace(rev.Verdict))
				if verdict == "client" {
					verdict = "personal"
				}
				if verdict == "business" || verdict == "generic" {
					verdict = "role"
				}
				l.AIVerdict = verdict
				cf := rev.Confidence
				l.AIConfidence = &cf
				l.AIReason = rev.Reason
				if rev.Name != "" && l.PersonName == "" {
					l.PersonName = rev.Name
				}
				if rev.Role != "" && l.PersonRole == "" {
					l.PersonRole = rev.Role
				}
				if verdict == "personal" || (o.IncludeRole && verdict == "role") {
					kept = append(kept, l)
				} else {
					dropped++
				}
			}
		}
		if dropped > 0 {
			logf("  %s dropped %d non-personal/junk lead(s)\n", magenta("AI"), dropped)
		}
		if reviewFailed {
			logf("%s\n", yellow("  AI review failed for some batches — keeping leads as-is"))
		}
		leads = kept
	}

	// Score + sort
	for _, l := range leads {
		l.Score = formatLeadScore(l)
	}
	if o.MinScore > 0 {
		filtered := leads[:0]
		for _, l := range leads {
			if l.Score >= o.MinScore {
				filtered = append(filtered, l)
			}
		}
		leads = filtered
	}
	sort.Slice(leads, func(i, j int) bool {
		if leads[i].Score != leads[j].Score {
			return leads[i].Score > leads[j].Score
		}
		return leads[i].Email < leads[j].Email
	})

	// Group businesses
	bySite := map[string][]*Lead{}
	for _, l := range leads {
		site := l.Site
		if site == "" {
			site = l.Domain
		}
		bySite[site] = append(bySite[site], l)
	}
	var bizList []*Business
	for site, siteLeads := range bySite {
		sort.Slice(siteLeads, func(i, j int) bool {
			if siteLeads[i].Score != siteLeads[j].Score {
				return siteLeads[i].Score > siteLeads[j].Score
			}
			return siteLeads[i].Email < siteLeads[j].Email
		})
		b := &Business{Site: site, Socials: map[string]string{}}
		if meta, ok := businesses[site]; ok && meta != nil {
			b.Name = meta.Name
			b.Description = meta.Description
			b.Category = meta.Category
			b.Phone = meta.Phone
			b.Address = meta.Address
			b.City = meta.City
			b.Country = meta.Country
			if meta.Socials != nil {
				b.Socials = meta.Socials
			}
		}
		b.Leads = siteLeads
		b.Score = siteLeads[0].Score
		b.Email = siteLeads[0].Email
		if siteLeads[0].Verified != nil && *siteLeads[0].Verified {
			b.Verified = true
		}
		bizList = append(bizList, b)
	}
	sort.Slice(bizList, func(i, j int) bool {
		if bizList[i].Score != bizList[j].Score {
			return bizList[i].Score > bizList[j].Score
		}
		return bizList[i].Site < bizList[j].Site
	})

	// Outreach drafts
	if ai.Enabled && o.Pitch != "" && len(bizList) > 0 {
		n := minInt(20, len(bizList))
		logf("\n%s writing outreach drafts for %d business(es) ...\n", magenta("AI"), n)
		var okCount int32
		top := bizList[:n]
		mapPool(top, 3, func(b *Business) {
			draft := aiOutreach(b, o.Pitch, ai)
			if draft != nil {
				b.Outreach = draft
				atomic.AddInt32(&okCount, 1)
			}
		})
		logf("  %s %d outreach draft(s) ready\n", magenta("AI"), okCount)
	}

	if !o.PrintJSON {
		fmt.Printf("\n%s  %s\n", bold("══ LEADS ══"), dim(fmt.Sprintf("%d personal email(s) across %d business(es)", len(leads), len(bizList))))
		maxShow := 30
		if len(bizList) < maxShow {
			maxShow = len(bizList)
		}
		for _, b := range bizList[:maxShow] {
			printBusiness(b)
		}
		if len(bizList) > maxShow {
			fmt.Println(dim(fmt.Sprintf("\n  … and %d more businesses", len(bizList)-maxShow)))
		}
		if len(bizList) == 0 {
			fmt.Println(yellow("\n  No personal-email leads found."))
		}
		if len(failures) > 0 {
			fmt.Println("\n" + red("Failed sites:"))
			for _, f := range failures {
				fmt.Printf("  %s — %s\n", f.Seed, f.Error)
			}
		}
	}

	// Write outputs
	outBase := filepath.Join(outDir, o.Out)

	var formats []string
	if strings.ToLower(o.Format) == "all" {
		formats = append(formats, allFormats...)
	} else {
		for _, f := range strings.Split(o.Format, ",") {
			f = strings.ToLower(strings.TrimSpace(f))
			if f == "" {
				continue
			}
			if supportedFormats[f] {
				formats = append(formats, f)
			} else if !o.Quiet && !o.PrintJSON {
				fmt.Printf("%s\n", yellow("Unknown format ignored: "+f))
			}
		}
	}

	genAt := time.Now().UTC().Format(time.RFC3339)
	leadRecs := leadRecords(leads, bizList)
	bizRecs := businessRecords(bizList)
	var bizPayload []map[string]any
	for i, b := range bizList {
		var rec map[string]any
		if i < len(bizRecs) {
			rec = bizRecs[i]
		} else {
			rec = map[string]any{}
		}
		rec["socials"] = b.Socials
		if b.Outreach != nil {
			rec["outreach"] = map[string]any{"subject": b.Outreach.Subject, "body": b.Outreach.Body}
		} else {
			delete(rec, "outreach")
		}
		bizPayload = append(bizPayload, rec)
	}
	failPayload := make([]map[string]any, 0, len(failures))
	for _, f := range failures {
		failPayload = append(failPayload, map[string]any{"seed": f.Seed, "error": f.Error})
	}
	queryMap := map[string]any{
		"niche":  nilIfEmpty(o.Niche),
		"urls":   seeds,
		"names":  o.Names,
		"domain": nilIfEmpty(o.Domain),
	}
	if o.Buyers {
		queryMap["buyers"] = true
	}
	if o.Location != "" {
		queryMap["location"] = o.Location
	}
	payload := map[string]any{
		"generated_at": genAt,
		"version":      version,
		"query":        queryMap,
		"stats":        map[string]any{"businesses": len(bizList), "emails": len(leads), "sites_attempted": len(seeds), "failed_sites": len(failures), "duration_seconds": time.Since(startedAt).Seconds()},
		"businesses":   bizPayload,
		"leads":        leadRecs,
		"failures":     failPayload,
	}

	reportTitle := ""
	if o.Niche != "" {
		if o.Buyers {
			reportTitle = fmt.Sprintf("Buyers for %q%s", o.Niche, locPart(o.Location))
		} else {
			reportTitle = "Niche: " + o.Niche
		}
	} else if len(seeds) > 0 {
		show := seeds
		if len(show) > 6 {
			show = show[:6]
		}
		reportTitle = strings.Join(show, " · ")
		if len(seeds) > 6 {
			reportTitle += " …"
		}
	}

	var written []string
	var columns []string
	if len(formats) > 0 {
		var werr error
		written, columns, werr = writeOutputs(WriteOpts{
			OutBase: outBase,
			Formats: formats,
			Layout:  o.Layout,
			Preset:  o.Preset,
			Fields:  o.Fields,
			Leads:   leads,
			BizList: bizList,
			Payload: payload,
			Title:   reportTitle,
			GenAt:   genAt,
		})
		if werr != nil {
			fmt.Fprintln(os.Stderr, red("Output error: "+werr.Error()))
		}
	}
	if !o.Quiet && !o.PrintJSON && len(formats) > 0 {
		presetLabel := "preset=" + o.Preset
		if len(o.Fields) > 0 {
			presetLabel = "custom fields"
		}
		fmt.Printf("\n%s\n", dim(fmt.Sprintf("Output: layout=%s, %s", o.Layout, presetLabel)))
		fmt.Println(dim("Columns: " + strings.Join(columns, ", ")))
	}
	if o.PrintJSON {
		b, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Println(string(b))
	} else if len(written) > 0 {
		fmt.Printf("\n%s\n", green("Wrote:"))
		for _, w := range written {
			fmt.Println("  " + w)
		}
	}
	if !o.Quiet && !o.PrintJSON {
		fmt.Printf("\n%s\n", dim(fmt.Sprintf("Completed in %s", time.Since(startedAt).Round(10*time.Millisecond))))
	}
}

func locPart(loc string) string {
	if loc == "" {
		return ""
	}
	return " in " + bold(loc)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func main() {
	beginRunContext()
	defer endRunContext()
	args := os.Args[1:]
	if len(args) > 0 {
		first := strings.ToLower(args[0])
		switch first {
		case "providers", "keys":
			o := parseArgs(args[1:])
			printBanner("")
			printProviders(resolveAIConfig(o))
			return
		case "config":
			o := parseArgs(args[1:])
			printBanner("")
			printConfigStatus(loadConfig(), resolveAIConfig(o))
			return
		case "doctor":
			runDoctor()
			return
		case "setup":
			o := parseArgs(args[1:])
			printBanner("AI setup")
			if err := setupWizard(o); err != nil {
				fmt.Println(red("Fatal: " + err.Error()))
				os.Exit(1)
			}
			return
		case "install":
			if err := runSelfInstall(args[1:]); err != nil {
				fmt.Println(red("Install failed: " + err.Error()))
				os.Exit(1)
			}
			return
		case "verify":
			if err := runVerifyCommand(args[1:]); err != nil {
				if errors.Is(err, flag.ErrHelp) {
					return
				}
				fmt.Println(red("Verify failed: " + err.Error()))
				os.Exit(1)
			}
			return
		case "menu", "interactive", "ui", "workspace", "ws", "tui":
			interactiveMenu()
			return
		}
	}
	if len(args) == 0 {
		if isTerminal(os.Stdin) && isTerminal(os.Stdout) {
			interactiveMenu()
			return
		}
		fmt.Println(helpText())
		return
	}
	o := parseArgs(args)
	if o.Help {
		fmt.Println(helpText())
		return
	}
	if o.Version {
		fmt.Println(version)
		return
	}
	if o.Menu {
		interactiveMenu()
		return
	}
	runOptions(o)
}
