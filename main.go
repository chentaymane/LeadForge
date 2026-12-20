package main

import (
	"context"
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
  leadforge                              Open the browser workspace (default)
  leadforge --niche "bookstores in Paris"       Find businesses in a niche, scrape personal emails
  leadforge --buyers --niche "coloring books" --location "Paris"
                                                   Find businesses that could BUY/RESELL your product
  leadforge --url https://bookshop.com          Scrape one business website
  leadforge setup                        Configure your AI provider/API key
  leadforge install                      Install the binary onto PATH so "leadforge" works anywhere
  leadforge providers                    List all supported AI providers & their key env vars
  leadforge config                       Show current configuration
  leadforge licenses                     Show embedded third-party notices
  leadforge doctor                       Check local configuration and AI connectivity
  leadforge web --no-open                 Start the local browser workspace
  leadforge send setup                   Configure an SMTP sender account
  leadforge send init                    Create editable email templates
  leadforge send --help                  Preview and send personalized messages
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
  --steps <n>             AI planning steps (default 14); target runs continue afterward.

` + bold("INPUT") + `
  --url, -u <url>         Business website(s); comma-separated or repeated. Protocol optional.
  --file, -f <path>       File with URLs or domains, one per line.
  --niche, -n <query>     Search the web for businesses in this niche.
  --buyers                Treat --niche as YOUR product: find businesses that could buy/resell it.
  --location <place>      Location for --buyers queries (e.g. "Paris", "Lyon, France").
  --target <n>            Keep searching for n unique matching emails (e.g. 50).
  --duration <time>       Overall time budget, e.g. 30m or 2h (target default: 30m).
                         Stops at target, deadline, or Ctrl+C; saves partial results.
  --limit <n>             Business sites per search pass (default 12; target batches up to 4).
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
  leadforge --niche "bookstores in Lyon" --target 50 --duration 30m --verify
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
		case "--target", "--goal":
			if n, err := strconv.Atoi(val); err == nil && n > 0 {
				o.Target = n
			} else {
				o.ArgumentErrors = append(o.ArgumentErrors, key+" requires a positive email count")
			}
		case "--duration", "--time-budget":
			if d, err := time.ParseDuration(val); err == nil && d > 0 {
				o.Duration = d
			} else {
				o.ArgumentErrors = append(o.ArgumentErrors, key+" requires a positive duration such as 30m or 2h")
			}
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
	if err := validateRunOptions(o); err != nil {
		fmt.Fprintln(os.Stderr, "Invalid run settings: "+err.Error())
		return
	}
	if budget := campaignDuration(o); budget > 0 {
		parent := runContext
		ctx, cancel := context.WithTimeout(parent, budget)
		runContext = ctx
		defer func() { cancel(); runContext = parent }()
	}
	cwd, _ := os.Getwd()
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

	result := runSearchCampaign(o, ai, outDir, logf)
	seeds, businesses, failures, leads := result.Seeds, result.Businesses, result.Failures, result.Leads

	logf("\n%s %s\n", cyan("Run finished:"), result.StopMessage(o))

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
	if !isCancelled() && ai.Enabled && o.Pitch != "" && len(bizList) > 0 {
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
		fmt.Printf("\n%s  %s\n", bold("══ LEADS ══"), dim(fmt.Sprintf("%d email(s) across %d business(es)", len(leads), len(bizList))))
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
			fmt.Println(yellow("\n  No matching email leads found."))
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
		"run":          result.Progress(o),
		"query":        queryMap,
		"stats":        map[string]any{"businesses": len(bizList), "emails": len(leads), "sites_attempted": len(seeds), "failed_sites": len(failures), "duration_seconds": time.Since(startedAt).Seconds(), "target": o.Target, "target_reached": o.Target > 0 && targetLeadCount(leads) >= o.Target, "stop_reason": result.StopReason, "rounds": result.Rounds},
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
		case "licenses":
			printLicenses()
			return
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
		case "send":
			if err := runSendCommand(args[1:]); err != nil {
				if errors.Is(err, flag.ErrHelp) {
					return
				}
				fmt.Fprintln(os.Stderr, "Send failed: "+err.Error())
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
		case "web", "menu", "interactive", "ui", "workspace", "ws", "tui":
			if err := runBrowser(args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}
	if len(args) == 0 {
		if err := runBrowser(nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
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
	if err := validateRunOptions(o); err != nil {
		fmt.Fprintln(os.Stderr, "Invalid run settings: "+err.Error())
		os.Exit(1)
	}
	if o.Menu {
		if err := runBrowser(nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	runOptions(o)
}
