package main

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// isSearchableHost reports whether a host is a real public domain worth a web
// search (skips localhost, IPs and test-only TLDs).
func isSearchableHost(host string) bool {
	if host == "" || net.ParseIP(host) != nil {
		return false
	}
	low := strings.ToLower(host)
	for _, suffix := range []string{".local", ".localhost", ".test", ".invalid", ".example"} {
		if strings.HasSuffix(low, suffix) {
			return false
		}
	}
	return strings.Contains(low, ".")
}

// ---------------------------------------------------------------------------
// Post-crawl enrichment: extra places personal addresses and people hide.
// ---------------------------------------------------------------------------

type SourceEmail struct {
	Email  string
	Source string
}

func fetchJSONBody(rawurl string, timeout time.Duration) ([]byte, error) {
	status, _, body, err := fetchText(rawurl, timeout, map[string]string{"Accept": "application/json"})
	if err != nil {
		return nil, err
	}
	if status >= 400 || strings.TrimSpace(body) == "" {
		return nil, fmt.Errorf("HTTP %d", status)
	}
	return []byte(body), nil
}

type wpUser struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
}

func nameFromSlug(slug string) string {
	fields := strings.FieldsFunc(strings.ToLower(slug), func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == '+'
	})
	if len(fields) < 2 {
		return ""
	}
	var parts []string
	for _, f := range fields {
		if f == "" {
			continue
		}
		parts = append(parts, strings.ToUpper(f[:1])+f[1:])
	}
	return strings.Join(parts, " ")
}

// wpUserPeople reads the public WordPress REST user list, a common source of
// staff display names (and sometimes bylines) that never appear in HTML.
func wpUserPeople(host string, timeout time.Duration) []PersonCandidate {
	body, err := fetchJSONBody("https://"+host+"/wp-json/wp/v2/users?per_page=100", timeout)
	if err != nil {
		return nil
	}
	var users []wpUser
	if json.Unmarshal(body, &users) != nil {
		return nil
	}
	var out []PersonCandidate
	for _, u := range users {
		name := strings.TrimSpace(u.Name)
		if !plausiblePersonName(name) {
			name = nameFromSlug(u.Slug)
		}
		if plausiblePersonName(name) {
			out = append(out, PersonCandidate{Name: name, Role: strings.TrimSpace(u.Description)})
		}
	}
	return out
}

func securityTxtEmails(host string, timeout time.Duration) []SourceEmail {
	var out []SourceEmail
	seen := map[string]bool{}
	for _, p := range []string{"/.well-known/security.txt", "/security.txt"} {
		src := "https://" + host + p
		status, _, body, err := fetchText(src, timeout, nil)
		if err != nil || status >= 400 || body == "" {
			continue
		}
		for _, e := range extractEmailsFromText(body) {
			if !seen[e] {
				seen[e] = true
				out = append(out, SourceEmail{Email: e, Source: src})
			}
		}
	}
	return out
}

func registrableDomain(host string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(host)), ".")
	if len(parts) <= 2 {
		return strings.Join(parts, ".")
	}
	second := map[string]bool{"co": true, "com": true, "org": true, "net": true, "gov": true, "edu": true, "ac": true}
	if len(parts) >= 3 && second[parts[len(parts)-2]] && len(parts[len(parts)-1]) == 2 {
		return strings.Join(parts[len(parts)-3:], ".")
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

// rdapEmails reads the public RDAP (WHOIS successor) record for the business
// domain. Registrant/tech emails are often redacted, but small businesses and
// some registries still publish a real contact address.
func rdapEmails(host string, timeout time.Duration) []SourceEmail {
	domain := registrableDomain(host)
	if domain == "" || !strings.Contains(domain, ".") {
		return nil
	}
	src := "https://rdap.org/domain/" + domain
	body, err := fetchJSONBody(src, timeout)
	if err != nil {
		return nil
	}
	var data any
	if json.Unmarshal(body, &data) != nil {
		return nil
	}
	var out []SourceEmail
	seen := map[string]bool{}
	walkRDAP(data, func(e string) {
		if !seen[e] && isValidEmail(e) {
			seen[e] = true
			out = append(out, SourceEmail{Email: e, Source: src})
		}
	})
	return out
}

func walkRDAP(v any, fn func(string)) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if k == "vcardArray" {
				walkVcard(child, fn)
				continue
			}
			walkRDAP(child, fn)
		}
	case []any:
		for _, child := range t {
			walkRDAP(child, fn)
		}
	}
}

func walkVcard(v any, fn func(string)) {
	arr, ok := v.([]any)
	if !ok {
		return
	}
	for _, entry := range arr {
		fields, ok := entry.([]any)
		if !ok || len(fields) < 4 {
			continue
		}
		if fmt.Sprint(fields[0]) != "email" {
			continue
		}
		if s, ok := fields[len(fields)-1].(string); ok {
			fn(strings.ToLower(strings.TrimSpace(s)))
		}
	}
}

// feedEmails reads the site's RSS/Atom feeds, which occasionally publish an
// author or contact address, and collects author display names.
var feedAuthorRes = []*regexp.Regexp{
	regexp.MustCompile(`(?is)<dc:creator[^>]*>(?:<!\[CDATA\[)?\s*([^<\]]{3,60})`),
	regexp.MustCompile(`(?is)<author[^>]*>\s*<name[^>]*>([^<]{3,60})</name>`),
}

func feedData(host string, timeout time.Duration) ([]SourceEmail, []PersonCandidate) {
	var emails []SourceEmail
	var people []PersonCandidate
	seenEmail := map[string]bool{}
	seenName := map[string]bool{}
	for _, p := range []string{"/feed/", "/rss.xml"} {
		src := "https://" + host + p
		status, _, body, err := fetchText(src, minDuration(timeout, 10*time.Second), nil)
		if err != nil || status >= 400 || body == "" {
			continue
		}
		for _, e := range extractEmailsFromText(body) {
			if !seenEmail[e] {
				seenEmail[e] = true
				emails = append(emails, SourceEmail{Email: e, Source: src})
			}
		}
		for _, re := range feedAuthorRes {
			for _, m := range re.FindAllStringSubmatch(body, -1) {
				name := strings.TrimSpace(m[1])
				if plausiblePersonName(name) && !seenName[name] {
					seenName[name] = true
					people = append(people, PersonCandidate{Name: name})
				}
			}
		}
	}
	return emails, people
}

// enrichSite finds extra people (WordPress users, author bylines) and contact
// addresses (security.txt) without spending the crawl page budget.
func enrichSite(host string, timeout time.Duration) ([]SourceEmail, []PersonCandidate) {
	var emails []SourceEmail
	var people []PersonCandidate
	if host == "" {
		return emails, people
	}
	var secEmails, rdap []SourceEmail
	var wpPeople, feedPeople []PersonCandidate
	var feedEmails []SourceEmail
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		secEmails = securityTxtEmails(host, timeout)
	}()
	go func() {
		defer wg.Done()
		wpPeople = wpUserPeople(host, timeout)
	}()
	go func() {
		defer wg.Done()
		if isSearchableHost(host) {
			rdap = rdapEmails(host, minDuration(timeout, 8*time.Second))
			feedEmails, feedPeople = feedData(host, timeout)
		}
	}()
	wg.Wait()
	emails = append(emails, secEmails...)
	emails = append(emails, rdap...)
	emails = append(emails, feedEmails...)
	people = append(people, wpPeople...)
	people = append(people, feedPeople...)
	return emails, people
}

// webEmailsForDomain searches the public web for the business domain and
// harvests addresses that appear in result snippets (directories, profiles,
// press pages) — a classic OSINT path when the site itself hides its inbox.
func webEmailsForDomain(host string, timeout time.Duration) []SourceEmail {
	if timeout <= 0 || timeout > 10*time.Second {
		timeout = 10 * time.Second
	}
	queries := []string{
		`"@` + host + `"`,
		`"` + host + `" email`,
	}
	var out []SourceEmail
	seen := map[string]bool{}
	for _, q := range queries {
		res, err := searchWeb(q, 8, timeout)
		if err != nil {
			// Rate-limited/blocked engine: don't pay the timeout again.
			break
		}
		for _, r := range res {
			blob := r.Title + " " + r.Snippet + " " + r.URL
			for _, e := range extractEmailsFromText(blob) {
				at := strings.LastIndex(e, "@")
				if at <= 0 {
					continue
				}
				dom := e[at+1:]
				if dom != host && !strings.HasSuffix(dom, "."+host) && !freeMailDomains[dom] {
					continue
				}
				if seen[e] {
					continue
				}
				seen[e] = true
				out = append(out, SourceEmail{Email: e, Source: r.URL})
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return out
}

func personRolePriority(role string) int {
	r := strings.ToLower(role)
	for _, kw := range []string{"owner", "founder", "ceo", "president", "director", "gérant", "gerant", "manager", "head", "partner", "propriétaire", "proprietaire", "inhaber", "patron", "responsable"} {
		if strings.Contains(r, kw) {
			return 10
		}
	}
	if strings.TrimSpace(role) != "" {
		return 3
	}
	return 0
}

func gravatarOK(email string) bool {
	g := checkGravatar(email, 5*time.Second)
	return g != nil && *g
}

// siteNames lists humans seen on crawled pages (team pairs, bylines, JSON-LD,
// mailto labels) so they can be fed to pattern generation.
func siteNames(pages []Page) []PersonCandidate {
	seen := map[string]bool{}
	var out []PersonCandidate
	add := func(pc PersonCandidate) {
		name := strings.TrimSpace(pc.Name)
		if name == "" || !plausiblePersonName(name) {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, PersonCandidate{Name: name, Role: pc.Role})
	}
	for _, p := range pages {
		for _, pc := range extractPersonCandidates(p.HTML) {
			add(pc)
		}
		for _, pc := range extractNameRolePairs(p.HTML) {
			add(pc)
		}
		for _, n := range extractBylineNames(p.HTML) {
			add(PersonCandidate{Name: n})
		}
		if len(out) >= 12 {
			break
		}
	}
	return out
}

// guessVerifiedPatterns turns discovered human names into candidate business
// addresses. A guess is kept only with proof: SMTP RCPT confirmation (strong),
// or a Gravatar profile (good). --guess-unverified additionally keeps the most
// likely pattern per person, clearly marked, for hosts whose mail servers
// refuse the verification connection (e.g. missing reverse DNS).
func guessVerifiedPatterns(people map[string][]PersonCandidate, add func(email, host, source, name, role, proof string) bool, maxProbes int, allowUnverified bool, logf func(string, ...any)) (confirmed int, unverified int) {
	type target struct {
		Name   string
		Role   string
		Domain string
	}
	var targets []target
	seen := map[string]bool{}
	for host, list := range people {
		for _, p := range list {
			name := strings.TrimSpace(p.Name)
			if !plausiblePersonName(name) || strings.Contains(name, ".") {
				continue
			}
			key := strings.ToLower(name) + "@" + host
			if seen[key] {
				continue
			}
			seen[key] = true
			targets = append(targets, target{Name: name, Role: p.Role, Domain: host})
		}
	}
	if len(targets) == 0 {
		return 0, 0
	}
	sort.SliceStable(targets, func(i, j int) bool {
		return personRolePriority(targets[i].Role) > personRolePriority(targets[j].Role)
	})
	if len(targets) > 60 {
		targets = targets[:60]
	}
	var probes, confirmedCount, unverifiedCount int32
	mapPool(targets, 3, func(t target) {
		patterns := generateEmailPatterns(t.Name, t.Domain)
		if len(patterns) == 0 {
			return
		}
		if len(patterns) > 6 {
			patterns = patterns[:6]
		}
		pick := ""
		proven := false
		for i, cand := range patterns {
			if atomic.LoadInt32(&probes) >= int32(maxProbes) {
				break
			}
			atomic.AddInt32(&probes, 1)
			res := verifySMTP(cand, 5*time.Second)
			switch res.Status {
			case "valid":
				if add(cand, t.Domain, "pattern:"+t.Name, t.Name, t.Role, "smtp") {
					atomic.AddInt32(&confirmedCount, 1)
					logf("  %s %s %s\n", green("✚ SMTP-verified:"), bold(cand), dim("("+t.Name+")"))
				}
				proven = true
			case "catchall":
				// Server accepts every address, so SMTP cannot distinguish.
				// A Gravatar profile is the remaining proof.
				if i < 2 && gravatarOK(cand) {
					if add(cand, t.Domain, "pattern:"+t.Name, t.Name, t.Role, "gravatar") {
						atomic.AddInt32(&confirmedCount, 1)
						logf("  %s %s %s\n", green("✚ Gravatar-confirmed:"), bold(cand), dim("("+t.Name+")"))
					}
					proven = true
					break
				}
				if pick == "" {
					pick = cand
				}
			case "invalid":
				continue
			case "blocked":
				if pick == "" {
					pick = cand
				}
				if i < 2 && gravatarOK(cand) {
					if add(cand, t.Domain, "pattern:"+t.Name, t.Name, t.Role, "gravatar") {
						atomic.AddInt32(&confirmedCount, 1)
						logf("  %s %s %s\n", green("✚ Gravatar-confirmed:"), bold(cand), dim("("+t.Name+")"))
					}
					proven = true
				}
			default: // unknown / error
				if i < 2 && gravatarOK(cand) {
					if add(cand, t.Domain, "pattern:"+t.Name, t.Name, t.Role, "gravatar") {
						atomic.AddInt32(&confirmedCount, 1)
						logf("  %s %s %s\n", green("✚ Gravatar-confirmed:"), bold(cand), dim("("+t.Name+")"))
					}
					proven = true
				}
				if pick == "" {
					pick = cand
				}
			}
			if proven || res.Status == "blocked" {
				break
			}
		}
		if !proven && allowUnverified && pick != "" {
			if add(pick, t.Domain, "pattern:"+t.Name, t.Name, t.Role, "unverified") {
				atomic.AddInt32(&unverifiedCount, 1)
			}
		}
	})
	return int(confirmedCount), int(unverifiedCount)
}
