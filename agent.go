package main

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// Autonomous email-finding agent: the AI chooses actions; tools do the real work.
// Emails only ever come from the tools (crawl/extract/verify), never from the model's prose.
// ---------------------------------------------------------------------------

type nameParts struct {
	First string
	Last  string
	Valid bool
}

func splitName(fullName string) nameParts {
	s := strings.ToLower(strings.TrimSpace(fullName))
	s = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || r == ' ' || r == '-' || r == '\'' {
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	parts := strings.Split(s, " ")
	if len(parts) < 2 {
		if len(parts) == 1 && parts[0] != "" {
			return nameParts{First: parts[0], Valid: true}
		}
		return nameParts{}
	}
	return nameParts{First: parts[0], Last: parts[len(parts)-1], Valid: true}
}

func generateEmailPatterns(fullName, domain string) []string {
	domain = strings.ToLower(strings.TrimSpace(domain))
	domain = strings.TrimPrefix(domain, "www.")
	domain = strings.TrimSuffix(domain, "/")
	np := splitName(fullName)
	if !np.Valid || np.First == "" || domain == "" {
		return nil
	}
	first, last, f, l := np.First, np.Last, np.First[:1], ""
	if last != "" {
		l = last[:1]
	}
	candidates := []string{}
	add := func(local string) {
		local = strings.ToLower(strings.Trim(local, ".-_"))
		if len(local) < 2 {
			return
		}
		e := local + "@" + domain
		if isValidEmail(e) && !containsString(candidates, e) {
			candidates = append(candidates, e)
		}
	}
	if last != "" {
		add(first + "." + last)
		add(first + last)
		add(first + "_" + last)
		add(f + last)
		add(f + "." + last)
		add(first + "-" + last)
		add(first + l)
		add(last + "." + first)
		add(last + first)
	}
	add(first)
	if last != "" {
		add(last)
	}
	add(f + l)
	return candidates
}

type agentSummaryEmail struct {
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
	Role  string `json:"role,omitempty"`
}

type agentState struct {
	o          *Options
	ai         AIConfig
	emails     map[string]*Lead
	businesses map[string]*Business
	failures   []SiteFailure
	seeds      []string
	coreTerms  []string
	mu         sync.Mutex
}

func newAgentState(o *Options, ai AIConfig) *agentState {
	return &agentState{
		o:          o,
		ai:         ai,
		emails:     map[string]*Lead{},
		businesses: map[string]*Business{},
		coreTerms:  meaningfulTerms(o.Niche),
	}
}

func (s *agentState) logf(format string, a ...any) {
	if !s.o.Quiet && !s.o.PrintJSON {
		fmt.Printf(format, a...)
	}
}

func (s *agentState) addEmail(email, host, sourceURL string, aiExtracted, pattern bool, personName, personRole string) (bool, EmailInfo) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !isValidEmail(email) {
		return false, EmailInfo{}
	}
	info := classifyEmail(email)
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.emails[email]; ok {
		if sourceURL != "" && !containsString(existing.Sources, sourceURL) {
			existing.Sources = append(existing.Sources, sourceURL)
		}
		if existing.PersonName == "" && personName != "" {
			existing.PersonName = personName
		}
		if existing.PersonRole == "" && personRole != "" {
			existing.PersonRole = personRole
		}
		if pattern {
			existing.PatternGuess = true
		}
		return false, info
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
		Sources:      []string{},
		AIExtracted:  aiExtracted,
		PatternGuess: pattern,
		PersonName:   personName,
		PersonRole:   personRole,
	}
	if sourceURL != "" {
		l.Sources = append(l.Sources, sourceURL)
	}
	s.emails[email] = l
	return true, info
}

func (s *agentState) attachPerson(pc PersonCandidate) {
	if pc.Email == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.emails[pc.Email]
	if l == nil {
		return
	}
	if pc.Name != "" && l.PersonName == "" {
		l.PersonName = pc.Name
	}
	if pc.Role != "" && l.PersonRole == "" {
		l.PersonRole = pc.Role
	}
	if pc.Label != "" && !strings.Contains(pc.Label, "@") && len(pc.Label) < 60 && l.PersonName == "" {
		label := strings.TrimSpace(pc.Label)
		comma := strings.Index(label, ",")
		namePart := label
		rolePart := ""
		if comma > 0 {
			namePart = strings.TrimSpace(label[:comma])
			rolePart = strings.TrimSpace(label[comma+1:])
		}
		if nameLabelRe.MatchString(namePart) {
			l.PersonName = namePart
			if rolePart != "" && l.PersonRole == "" {
				l.PersonRole = rolePart
			}
		} else if l.PersonRole == "" && label != "" {
			l.PersonRole = label
		}
	}
}

func (s *agentState) getBusiness(host string) *Business {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.businesses[host]
	if b == nil {
		b = &Business{Site: host, Socials: map[string]string{}}
		s.businesses[host] = b
	}
	return b
}

func (s *agentState) verifyLead(email string) VerifyResult {
	timeout := 8 * time.Second
	if s.o.TimeoutSec > 0 {
		timeout = minDuration(time.Duration(s.o.TimeoutSec*float64(time.Second)), 6*time.Second)
	}
	res := verifyEmail(email, timeout)
	s.mu.Lock()
	if l := s.emails[email]; l != nil {
		mx := res.MXValid
		ver := res.Verified
		l.MXValid = &mx
		l.Verified = &ver
		l.Gravatar = res.Gravatar
	}
	s.mu.Unlock()
	return res
}

// trackSite extracts everything from crawled pages, records leads/business info.
func (s *agentState) harvestPage(url, host, html string) (newEmails int, found []agentSummaryEmail) {
	mergeBusinessInfo(s.getBusiness(host), extractBusinessInfo(html))
	for _, email := range extractEmailsFromHTML(html) {
		isNew, info := s.addEmail(email, host, url, false, false, "", "")
		if isNew {
			newEmails++
		}
		if info.Kind == "personal" && len(found) < 40 {
			found = append(found, agentSummaryEmail{Email: email})
		}
	}
	for _, pc := range extractPersonCandidates(html) {
		s.attachPerson(pc)
	}
	s.mu.Lock()
	for i := range found {
		if l := s.emails[found[i].Email]; l != nil {
			found[i].Name = l.PersonName
			found[i].Role = l.PersonRole
		}
	}
	s.mu.Unlock()
	return newEmails, found
}

func (s *agentState) peopleOnSite(host string) []PersonCandidate {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []PersonCandidate
	for _, l := range s.emails {
		if l.Site != host || l.PersonName == "" {
			continue
		}
		n := l.PersonName
		if seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, PersonCandidate{Name: n, Role: l.PersonRole, Email: l.Email})
	}
	return out
}

func (s *agentState) summaryEmails(host string) []agentSummaryEmail {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []agentSummaryEmail
	for _, l := range s.emails {
		if host != "" && l.Site != host {
			continue
		}
		if l.Kind != "personal" {
			continue
		}
		out = append(out, agentSummaryEmail{Email: l.Email, Name: l.PersonName, Role: l.PersonRole})
	}
	return out
}

// ---------------------------------------------------------------------------
// Tool implementations
// ---------------------------------------------------------------------------

func (s *agentState) toolSearchWeb(query string) string {
	res, err := searchWeb(query, 10, time.Duration(s.o.TimeoutSec*float64(time.Second)))
	if err != nil {
		return "Search error: " + err.Error()
	}
	var sb strings.Builder
	shown := 0
	skipped := 0
	candidates := []string{}
	seenCandidate := map[string]bool{}
	for _, r := range res {
		if !s.o.IncludeDirectories && isNonBusinessResult(r) {
			skipped++
			continue
		}
		if !resultMatchesTerms(r, s.coreTerms) {
			skipped++
			continue
		}
		if shown >= 6 {
			continue
		}
		shown++
		title := truncateRunes(r.Title, 110)
		snippet := truncateRunes(r.Snippet, 150)
		fmt.Fprintf(&sb, "- %s | %s%s\n", title, r.URL, snippetSuffix(snippet))
		host := hostKey(r.URL)
		if isSearchableHost(host) && !isDirectoryURL(r.URL) && !seenCandidate[host] && len(candidates) < 5 {
			seenCandidate[host] = true
			candidates = append(candidates, host)
		}
		for _, email := range extractEmailsFromText(r.Title + " " + r.Snippet + " " + r.URL) {
			email = strings.ToLower(email)
			site := host
			if site == "" {
				at := strings.LastIndex(email, "@")
				if at > 0 {
					site = email[at+1:]
				}
			}
			added, _ := s.addEmail(email, site, r.URL, false, false, "", "")
			if added {
				fmt.Fprintf(&sb, "  [extracted email: %s]\n", email)
			}
		}
	}
	if shown == 0 {
		sb.WriteString("No relevant business results found. Try a more specific query with the niche or product keywords.\n")
	}
	if skipped > 0 {
		fmt.Fprintf(&sb, "(filtered out %d directory/unrelated result(s))\n", skipped)
	}
	if len(candidates) > 0 {
		fmt.Fprintf(&sb, "Candidate business websites to crawl_site: %s\n", strings.Join(candidates, ", "))
	}
	return sb.String()
}

func snippetSuffix(s string) string {
	if s == "" {
		return ""
	}
	return " — " + s
}

func (s *agentState) toolCrawlSite(rawurl string) string {
	u, err := normalizeSeed(rawurl)
	if err != nil {
		return "Invalid URL: " + rawurl
	}
	host := hostKey(u.String())
	crawlOpts := CrawlOpts{
		Timeout:       time.Duration(s.o.TimeoutSec * float64(time.Second)),
		MaxPages:      s.o.MaxPages,
		DelayMs:       s.o.DelayMs,
		Concurrency:   5,
		Probe:         s.o.Probe,
		Sitemap:       s.o.Sitemap,
		JS:            s.o.JS,
		RespectRobots: s.o.RespectRobots,
		Reader:        s.o.Reader,
	}
	site, err := crawlSite(u.String(), crawlOpts)
	if err != nil {
		s.mu.Lock()
		s.failures = append(s.failures, SiteFailure{Seed: rawurl, Error: err.Error()})
		s.mu.Unlock()
		return "Crawl failed for " + rawurl + ": " + err.Error()
	}
	s.mu.Lock()
	s.seeds = append(s.seeds, u.String())
	s.mu.Unlock()
	newEmails := 0
	var allFound []agentSummaryEmail
	for _, page := range site.Pages {
		n, found := s.harvestPage(page.URL, host, page.HTML)
		newEmails += n
		allFound = append(allFound, found...)
	}
	for _, pc := range s.peopleOnSite(host) {
		for i := range allFound {
			if allFound[i].Email == pc.Email {
				if allFound[i].Name == "" {
					allFound[i].Name = pc.Name
				}
				if allFound[i].Role == "" {
					allFound[i].Role = pc.Role
				}
			}
		}
	}
	biz := s.getBusiness(host)
	name := firstNonEmpty(biz.Name, host)
	var b strings.Builder
	fmt.Fprintf(&b, "Crawled %s (%d page(s)). Business: %s\n", host, site.PagesFetched, name)
	if biz.Phone != "" {
		fmt.Fprintf(&b, "Phone: %s\n", biz.Phone)
	}
	if biz.Address != "" {
		fmt.Fprintf(&b, "Address: %s\n", biz.Address)
	}
	fmt.Fprintf(&b, "New emails collected: %d\n", newEmails)
	foundPersonal := s.summaryEmails(host)
	if len(foundPersonal) == 0 {
		b.WriteString("No personal emails found yet on this site.\n")
	} else {
		fmt.Fprintf(&b, "Personal emails on site:\n")
		for i, e := range foundPersonal {
			if i >= 15 {
				break
			}
			fmt.Fprintf(&b, "- %s%s\n", e.Email, nameRoleSuffix(e.Name, e.Role))
		}
	}
	people := s.peopleOnSite(host)
	if len(people) > 0 {
		fmt.Fprintf(&b, "People identified:\n")
		for i, p := range people {
			if i >= 10 {
				break
			}
			fmt.Fprintf(&b, "- %s (%s)\n", p.Name, p.Role)
		}
	}
	if names := siteNames(site.Pages); len(names) > 0 {
		fmt.Fprintf(&b, "Names found (no email yet):\n")
		for i, n := range names {
			if i >= 10 {
				break
			}
			fmt.Fprintf(&b, "- %s%s\n", n.Name, nameRoleSuffix("", n.Role))
		}
	}
	// candidate contact/team pages for deeper crawling
	contactPages := map[string]bool{}
	for _, page := range site.Pages {
		for _, l := range extractLinks(page.HTML, page.URL) {
			if !isSameSite(l.URL, u.String()) {
				continue
			}
			prio := linkPriority(l.URL, l.Text)
			if prio >= 25 && isContactPath(l.URL) && !contactPages[l.URL] {
				contactPages[l.URL] = true
			}
		}
	}
	if len(contactPages) > 0 {
		urls := make([]string, 0, len(contactPages))
		for url := range contactPages {
			urls = append(urls, url)
		}
		sort.Strings(urls)
		fmt.Fprintf(&b, "More pages worth deep checking:\n")
		for i, url := range urls {
			fmt.Fprintf(&b, "- %s\n", url)
			if i >= 5 {
				break
			}
		}
	}
	if len(foundPersonal) == 0 {
		b.WriteString("Suggested next: use deep_person with people's names, or guess_patterns with name + domain " + host + ".")
	}
	return b.String()
}

func isContactPath(rawurl string) bool {
	u, err := normalizeSeed(rawurl)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	for _, kw := range []string{"contact", "team", "staff", "about", "equipe", "notre-equipe", "people", "leadership", "mentions-legales", "impressum"} {
		if strings.Contains(p, kw) {
			return true
		}
	}
	return false
}

func nameRoleSuffix(name, role string) string {
	if name == "" {
		return ""
	}
	if role != "" {
		return " (" + name + " — " + role + ")"
	}
	return " (" + name + ")"
}

func (s *agentState) toolFetchPage(rawurl string) string {
	_, finalURL, html, err := fetchText(rawurl, time.Duration(s.o.TimeoutSec*float64(time.Second)), nil)
	if (err != nil || html == "") && s.o.Reader {
		_, rbody, rerr := fetchReader(rawurl, time.Duration(s.o.TimeoutSec*float64(time.Second)))
		if rerr == nil && rbody != "" {
			finalURL, html, err = rawurl, rbody, nil
		}
	}
	if err != nil {
		return "Fetch failed: " + err.Error()
	}
	if finalURL == "" {
		finalURL = rawurl
	}
	host := hostKey(finalURL)
	newEmails, found := s.harvestPage(finalURL, host, html)
	var b strings.Builder
	fmt.Fprintf(&b, "Fetched %s — %d new email(s).\n", finalURL, newEmails)
	for i, e := range found {
		if i >= 10 {
			break
		}
		fmt.Fprintf(&b, "- %s%s\n", e.Email, nameRoleSuffix(e.Name, e.Role))
	}
	people := extractPersonCandidates(html)
	if len(people) > 0 {
		seen := map[string]bool{}
		var lines []string
		for _, p := range people {
			if p.Name != "" && !seen[p.Name] {
				seen[p.Name] = true
				lines = append(lines, "- "+p.Name)
				if p.Role != "" {
					lines[len(lines)-1] += " (" + p.Role + ")"
				}
			}
			if len(lines) >= 6 {
				break
			}
		}
		if len(lines) > 0 {
			fmt.Fprintf(&b, "People identified:\n%s\n", strings.Join(lines, "\n"))
		}
	}
	if newEmails == 0 {
		b.WriteString("No emails here. Consider deep_person or guess_patterns with name + domain " + host + ".")
	}
	return b.String()
}

func (s *agentState) toolDeepPerson(name, domain string) string {
	baseQueries := []string{
		fmt.Sprintf("\"%s\" email OR contact", name),
		fmt.Sprintf("\"%s\" \"@gmail.com\"", name),
		fmt.Sprintf("\"%s\" \"@outlook.com\"", name),
	}
	if domain != "" {
		baseQueries = append(baseQueries, fmt.Sprintf("\"%s\" \"@%s\"", name, domain))
		baseQueries = append(baseQueries, fmt.Sprintf("\"%s\" \"%s\"", name, domain))
	}
	queries := dedupeStrings(baseQueries)
	var mu sync.Mutex
	var foundEmails []string
	var resultLines []string
	timeout := time.Duration(s.o.TimeoutSec * float64(time.Second))
	mapPool(queries, 2, func(q string) {
		res, err := searchWeb(q, 5, timeout)
		if err != nil {
			return
		}
		for _, r := range res {
			blob := r.Title + " " + r.Snippet + " " + r.URL
			for _, email := range extractEmailsFromText(blob) {
				email = strings.ToLower(email)
				at := strings.LastIndex(email, "@")
				if at <= 0 {
					continue
				}
				dom := email[at+1:]
				site := domain
				if site == "" {
					site = hostKey(r.URL)
				}
				interesting := (domain != "" && (dom == domain || strings.HasSuffix(dom, "."+domain))) || freeMailDomains[dom]
				if !interesting {
					continue
				}
				isNew, _ := s.addEmail(email, site, r.URL, false, false, name, "")
				mu.Lock()
				if isNew {
					foundEmails = append(foundEmails, fmt.Sprintf("- %s (from %s)", email, hostKey(r.URL)))
				}
				resultLines = append(resultLines, truncateRunes(r.Title, 90)+" | "+r.URL)
				mu.Unlock()
			}
		}
	})
	var b strings.Builder
	fmt.Fprintf(&b, "Deep search for %s: %d new email(s).\n", name, len(foundEmails))
	for i, e := range foundEmails {
		if i >= 10 {
			break
		}
		b.WriteString(e + "\n")
	}
	if len(resultLines) > 0 {
		fmt.Fprintf(&b, "Relevant results:\n")
		for i, r := range dedupeStrings(resultLines) {
			if i >= 4 {
				break
			}
			b.WriteString("- " + r + "\n")
		}
	}
	if len(foundEmails) == 0 {
		b.WriteString("No direct email found. Try guess_patterns with this name and the business domain.")
	}
	return b.String()
}

type guessCandidateResult struct {
	email   string
	res     VerifyResult
	smtp    SMTPResult
	hasSMTP bool
	proven  bool
	proof   string
	status  string
	kept    bool
}

func (s *agentState) markPatternLead(email string, res VerifyResult, proof string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.emails[email]
	if l == nil {
		return
	}
	mxValid := res.MXValid
	verified := res.Verified
	l.MXValid = &mxValid
	l.Verified = &verified
	l.Gravatar = res.Gravatar
	l.SMTP = proof
	note := "pattern guess"
	switch proof {
	case "valid":
		note += " confirmed by SMTP RCPT"
	case "gravatar":
		note += " matched to a Gravatar profile"
	default:
		note += " (unverified — verify before outreach)"
	}
	if !containsString(l.Context, note) {
		l.Context = append(l.Context, note)
	}
}

// toolGuessPatterns generates name/domain patterns and only keeps candidates
// with real proof (SMTP RCPT acceptance or a Gravatar profile). Unproven
// patterns are never promoted to leads unless --guess-unverified is set, and
// even then only a single best candidate per person is kept and marked.
func (s *agentState) toolGuessPatterns(name, domain string) string {
	domain = strings.ToLower(strings.TrimSpace(domain))
	domain = strings.TrimPrefix(domain, "https://")
	domain = strings.TrimPrefix(domain, "http://")
	domain = strings.TrimPrefix(domain, "www.")
	domain = strings.TrimSuffix(domain, "/")
	if domain == "" {
		return "guess_patterns requires a domain (e.g. acme.com)."
	}
	candidates := generateEmailPatterns(name, domain)
	if len(candidates) == 0 {
		return "Could not derive email patterns for " + name + "@" + domain + "."
	}
	if len(candidates) > 12 {
		candidates = candidates[:12]
	}
	timeout := time.Duration(s.o.TimeoutSec * float64(time.Second))
	if timeout <= 0 || timeout > 6*time.Second {
		timeout = 6 * time.Second
	}
	results := make([]guessCandidateResult, len(candidates))
	mapPool(candidates, 4, func(email string) {
		idx := 0
		for i, c := range candidates {
			if c == email {
				idx = i
				break
			}
		}
		s.mu.Lock()
		_, already := s.emails[email]
		s.mu.Unlock()
		if already {
			results[idx] = guessCandidateResult{email: email, status: "already-collected"}
			return
		}
		res := verifyEmail(email, timeout)
		gr := res.Gravatar != nil && *res.Gravatar
		out := guessCandidateResult{email: email, res: res}
		if s.o.SMTP {
			out.smtp = verifySMTP(email, timeout)
			out.hasSMTP = true
		}
		switch {
		case out.hasSMTP && out.smtp.Status == "valid":
			out.proven, out.proof, out.status = true, "valid", "smtp-verified"
		case gr:
			out.proven, out.proof, out.status = true, "gravatar", "gravatar-matched"
		case out.hasSMTP && out.smtp.Status == "invalid":
			out.status = "mailbox-rejected"
		case out.hasSMTP && out.smtp.Status == "catchall":
			out.status = "catchall-unconfirmed"
		case res.MXValid:
			out.status = "mx-only-unconfirmed"
		default:
			out.status = "no-mail-server"
		}
		if out.proven {
			if isNew, _ := s.addEmail(email, domain, "pattern:"+name, false, true, name, ""); isNew {
				out.kept = true
				s.markPatternLead(email, res, out.proof)
			}
		}
		results[idx] = out
	})
	// If nothing was proven, optionally keep only the single most likely
	// pattern, clearly marked as unverified.
	anyKept := false
	for _, r := range results {
		if r.kept {
			anyKept = true
			break
		}
	}
	if !anyKept && s.o.GuessUnverified && len(candidates) > 0 {
		best := candidates[0]
		for i := range results {
			if results[i].email == best && results[i].status != "already-collected" {
				if isNew, _ := s.addEmail(best, domain, "pattern:"+name, false, true, name, ""); isNew {
					s.markPatternLead(best, results[i].res, "unknown")
					results[i].kept = true
					results[i].status = "unverified-best-guess"
				}
				break
			}
		}
	}
	var b strings.Builder
	keptCount := 0
	for _, r := range results {
		if r.kept {
			keptCount++
		}
	}
	fmt.Fprintf(&b, "Checked %d candidate patterns for %s@%s (%d kept):\n", len(candidates), name, domain, keptCount)
	for _, r := range results {
		marker := ""
		if r.kept {
			marker = " [KEPT]"
		}
		fmt.Fprintf(&b, "- %s [%s]%s\n", r.email, r.status, marker)
	}
	if keptCount == 0 {
		b.WriteString("No pattern could be proven (SMTP/Gravatar). Do not report guessed addresses as verified.")
	}
	return b.String()
}

const agentSystemPrompt = `You are an AUTONOMOUS EMAIL AGENT for lead generation. Goal: find PERSONAL email addresses of real people (owners, founders, managers, staff) at relevant businesses. NO business/role inboxes (info@, contact@, sales@, support@, hello@, admin@, noreply@) as leads.

You act by returning EXACTLY ONE JSON action per turn. Do NOT write free text. Tools do the real fetching and verification for you. Never invent email addresses yourself — only tools produce emails.

Available actions (return exactly one):
{"action":"search_web","query":"..."} — web search for relevant businesses/pages/emails. Results are already filtered for directories and niche relevance; the tool lists candidate business domains to crawl.
{"action":"crawl_site","url":"https://..."} — deep-crawl a business website (contact/about/team pages, sitemaps, JS) and extract emails + business info + people.
{"action":"fetch_page","url":"https://..."} — fetch a specific page (e.g. a single contact/team page discovered earlier).
{"action":"deep_person","name":"Full Name","domain":"business.com"} — targeted searches for a person's real email (gmail/outlook/domain).
{"action":"guess_patterns","name":"Full Name","domain":"business.com"} — generate email patterns for a person (first.last@, f.last@, first@) AND verify them. Only proven patterns are kept as leads. Use ONLY when you learned both a person's name and their business domain.
{"action":"verify_email","email":"..."} — verify one email (MX + Gravatar).
{"action":"done","summary":"..."} — you have enough personal emails (or exhausted reasonable options), stop and summarize findings with names + roles.

Strategy:
1. Use the provided websites first; otherwise use search_web to find relevant business sites, then crawl_site the candidate domains it returns.
2. crawl_site each promising business. Read personal emails + people identified + deeper contact/team page links.
3. For important people with no visible personal email: deep_person first, then guess_patterns. Only report patterns the tool marked KEPT.
4. Verify any unsure email. Prefer people with name/role attached.
5. Skip websites that are directories, social media, marketplaces, free-content sites, or unrelated to the niche/product.
6. Every tool result ends with a [STATE] line showing progress. Stop early with done once you have several strong personal leads; do not burn steps on one dead site.

Keep steps focused; never repeat an action or query you already tried. Work efficiently.`

func runAgentMode(o *Options, ai AIConfig) (seeds []string, emails map[string]*Lead, businesses map[string]*Business, failures []SiteFailure) {
	state := newAgentState(o, ai)
	state.seeds = append(state.seeds, o.Urls...)

	task := ""
	if o.Niche != "" {
		if o.Buyers {
			where := ""
			if o.Location != "" {
				where = " in " + o.Location
			}
			task = fmt.Sprintf("Product: %q. Find businesses that could BUY or RESELL this product%s and get PERSONAL emails of their owners/staff.", o.Niche, where)
		} else {
			task = fmt.Sprintf("Niche: %q. Find businesses in this niche and get PERSONAL emails of their owners/staff.", o.Niche)
		}
	}
	if len(o.Urls) > 0 {
		task += fmt.Sprintf("\nWebsites to crawl directly: %s", strings.Join(o.Urls, ", "))
	}
	if len(o.Names) > 0 {
		task += fmt.Sprintf("\nPeople to find: %s", strings.Join(o.Names, ", "))
	}
	if o.Domain != "" {
		task += fmt.Sprintf("\nDomain constraint (only keep emails at this domain or free-mail): %s", o.Domain)
	}
	task += fmt.Sprintf("\nMax steps available: %d. Start now.", o.AgentSteps)

	msgs := []ChatMessage{
		{Role: "system", Content: agentSystemPrompt},
		{Role: "user", Content: task},
	}
	maxSteps := o.AgentSteps
	if maxSteps <= 0 {
		maxSteps = 14
	}
	state.logf("%s %s\n", magenta("AGENT"), dim("AI agent started — step-by-step deep email hunting"))

	completed := false
	summary := ""
	seenActions := map[string]bool{}
	for step := 1; step <= maxSteps && !isCancelled(); step++ {
		msgs = compactAgentMessages(msgs, 28000)
		raw, err := aiChatMessages(ai, msgs, 1100, 0.25, 90*time.Second)
		if err != nil {
			state.logf("  %s step %d: %s\n", red("AGENT"), step, err.Error())
			msgs = append(msgs, ChatMessage{Role: "user", Content: "Previous request errored: " + err.Error() + ". Reply with NEXT action JSON."})
			continue
		}
		parsed, ok := parseJSONLoose(raw).(map[string]any)
		if !ok {
			msgs = append(msgs, ChatMessage{Role: "user", Content: "Not valid JSON. Return exactly one JSON action object only."})
			continue
		}
		action := strings.ToLower(strings.TrimSpace(fmt.Sprint(parsed["action"])))
		msgs = append(msgs, ChatMessage{Role: "assistant", Content: raw})
		if action == "done" {
			state.logf("  %s step %d/%d: %s\n", magenta("AGENT"), step, maxSteps, dim("done — "+truncateRunes(fmt.Sprint(parsed["summary"]), 140)))
			completed = true
			summary = fmt.Sprint(parsed["summary"])
			break
		}
		state.logf("  %s step %d/%d: %s\n", magenta("AGENT"), step, maxSteps, cyan(action))
		var obs string
		actionKey := agentActionKey(action, parsed)
		if actionKey != "" && seenActions[actionKey] {
			obs = "This exact action was already executed. Choose a different next action or finish."
		} else {
			if actionKey != "" {
				seenActions[actionKey] = true
			}
			switch action {
			case "search_web":
				query := fmt.Sprint(parsed["query"])
				state.logf("    %s %s => ", dim("search"), query)
				obs = state.toolSearchWeb(query)
			case "crawl_site":
				url := fmt.Sprint(parsed["url"])
				state.logf("    %s %s => ", dim("deep crawl"), url)
				obs = state.toolCrawlSite(url)
			case "fetch_page":
				url := fmt.Sprint(parsed["url"])
				state.logf("    %s %s => ", dim("fetch"), url)
				obs = state.toolFetchPage(url)
			case "deep_person":
				name := fmt.Sprint(parsed["name"])
				domain := fmt.Sprint(parsed["domain"])
				state.logf("    %s %s@%s => ", dim("deep person"), name, domain)
				obs = state.toolDeepPerson(name, domain)
			case "guess_patterns":
				name := fmt.Sprint(parsed["name"])
				domain := fmt.Sprint(parsed["domain"])
				state.logf("    %s %s@%s => ", dim("patterns"), name, domain)
				obs = state.toolGuessPatterns(name, domain)
			case "verify_email":
				email := fmt.Sprint(parsed["email"])
				state.logf("    %s %s => ", dim("verify"), email)
				res := state.verifyLead(email)
				obs = fmt.Sprintf("Email %s: mx_valid=%v verified=%v gravatar=%v", email, res.MXValid, res.Verified, res.Gravatar != nil && *res.Gravatar)
			default:
				obs = "Unknown action: " + action + ". Use one of the allowed actions."
			}
		}
		state.logf("%s\n", dim(strResult(obs)))
		if len(obs) > 6000 {
			obs = obs[:6000] + "\n...(truncated)"
		}
		obs += "\n" + state.stateSummary(step, maxSteps)
		msgs = append(msgs, ChatMessage{Role: "user", Content: "TOOL RESULT (" + action + "):\n" + obs})
	}
	if !completed {
		if isCancelled() {
			state.logf("  %s\n", yellow("AGENT stopped by cancellation"))
		} else {
			state.logf("  %s\n", dim("AGENT finished (step limit reached)"))
		}
	}
	if summary != "" && !o.Quiet {
		state.logf("  %s %s\n", magenta("Summary:"), summary)
	}
	return state.seeds, state.emails, state.businesses, state.failures
}

func (s *agentState) stateSummary(step, maxSteps int) string {
	s.mu.Lock()
	sites := len(s.businesses)
	totalEmails := len(s.emails)
	s.mu.Unlock()
	personal := len(s.summaryEmails(""))
	return fmt.Sprintf("[STATE] step=%d/%d sites_crawled=%d personal_emails=%d total_emails=%d", step, maxSteps, sites, personal, totalEmails)
}

func agentActionKey(action string, parsed map[string]any) string {
	if action == "" {
		return ""
	}
	parts := []string{action}
	for _, key := range []string{"query", "url", "name", "domain", "email"} {
		if value := strings.TrimSpace(fmt.Sprint(parsed[key])); value != "" && value != "<nil>" {
			parts = append(parts, strings.ToLower(value))
		}
	}
	return strings.Join(parts, "|")
}

// Keep the system prompt, original task, and the most recent tool turns. Long
// autonomous runs otherwise grow the prompt until smaller providers reject it
// or spend most of their latency rereading stale observations.
func compactAgentMessages(msgs []ChatMessage, maxChars int) []ChatMessage {
	if maxChars <= 0 || len(msgs) <= 3 {
		return msgs
	}
	total := 0
	for _, msg := range msgs {
		total += len(msg.Content)
	}
	if total <= maxChars {
		return msgs
	}
	marker := ChatMessage{Role: "user", Content: "Earlier tool turns were compacted; rely on the current tool state and do not repeat completed actions."}
	trimmed := []ChatMessage{msgs[0], msgs[1], marker}
	budget := maxChars - len(msgs[0].Content) - len(msgs[1].Content) - len(marker.Content)
	if budget <= 0 {
		return trimmed
	}
	var tail []ChatMessage
	for i := len(msgs) - 1; i >= 2 && budget > 0; i-- {
		content := msgs[i].Content
		if len(content) > budget {
			content = content[len(content)-budget:]
		}
		tail = append([]ChatMessage{{Role: msgs[i].Role, Content: content}}, tail...)
		budget -= len(content)
	}
	trimmed = append(trimmed, tail...)
	return trimmed
}

func strResult(obs string) string {
	lines := strings.Split(strings.TrimSpace(obs), "\n")
	if len(lines) > 4 {
		lines = lines[:4]
		return strings.Join(lines, "\n    ") + " ..."
	}
	return strings.Join(lines, "\n    ")
}
