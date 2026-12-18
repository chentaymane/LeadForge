package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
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
	add := func(src, body string) {
		for _, e := range extractEmailsFromText(body) {
			if !seen[e] {
				seen[e] = true
				out = append(out, SourceEmail{Email: e, Source: src})
			}
		}
	}
	for _, p := range []string{"/.well-known/security.txt", "/security.txt"} {
		src := "https://" + host + p
		status, _, body, err := fetchText(src, minDuration(timeout, 8*time.Second), nil)
		if err != nil || status >= 400 || body == "" {
			continue
		}
		add(src, body)
	}
	return out
}

// staticFileEmails probes a small set of plain-text/JSON files that
// occasionally carry a published address: humans.txt, ads.txt, app-ads.txt,
// robots.txt, README.txt, manifest files and the WP search endpoint.
func staticFileEmails(host string, timeout time.Duration) []SourceEmail {
	var out []SourceEmail
	seen := map[string]bool{}
	for _, p := range []string{
		"/humans.txt", "/.well-known/humans.txt", "/ads.txt", "/app-ads.txt",
		"/README.txt", "/readme.txt", "/site.webmanifest", "/manifest.json",
		"/.well-known/openid-configuration", "/wp-json/wp/v2/search?per_page=20",
		"/feed/atom/", "/feed/", "/atom.xml", "/rss.xml", "/index.xml",
	} {
		src := "https://" + host + p
		status, _, body, err := fetchText(src, minDuration(timeout, 8*time.Second), nil)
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

func humansTxtSource(host string, timeout time.Duration) ([]SourceEmail, []PersonCandidate) {
	var emails []SourceEmail
	var people []PersonCandidate
	seenEmail := map[string]bool{}
	seenName := map[string]bool{}
	nameRe := regexp.MustCompile(`(?im)^\s*(?:name|lead|founder|owner|contact|developer|designer)\s*:\s*([^\r\n]+)`)
	for _, p := range []string{"/humans.txt", "/.well-known/humans.txt"} {
		src := "https://" + host + p
		status, _, body, err := fetchText(src, minDuration(timeout, 8*time.Second), nil)
		if err != nil || status >= 400 || body == "" {
			continue
		}
		for _, e := range extractEmailsFromText(body) {
			if !seenEmail[e] {
				seenEmail[e] = true
				emails = append(emails, SourceEmail{Email: e, Source: src})
			}
		}
		for _, m := range nameRe.FindAllStringSubmatch(body, -1) {
			value := strings.TrimSpace(m[1])
			if strings.Contains(value, "@") {
				continue
			}
			if plausiblePersonName(value) && !seenName[value] {
				seenName[value] = true
				people = append(people, PersonCandidate{Name: value})
			}
		}
	}
	return emails, people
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
	var secEmails, rdap, humansEmails, staticEmails, ghEmails, dnsEmails []SourceEmail
	var robotsEmails []SourceEmail
	var wpPeople, feedPeople, humansPeople, ghPeople, regPeople []PersonCandidate
	var feedEmails []SourceEmail
	var wg sync.WaitGroup
	wg.Add(4)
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
		humansEmails, humansPeople = humansTxtSource(host, timeout)
	}()
	go func() {
		defer wg.Done()
		if isSearchableHost(host) {
			rdap = rdapEmails(host, minDuration(timeout, 8*time.Second))
			feedEmails, feedPeople = feedData(host, timeout)
			staticEmails = staticFileEmails(host, minDuration(timeout, 8*time.Second))
			ghEmails, ghPeople = githubCommitFootprint(host, minDuration(timeout, 10*time.Second))
			dnsEmails = dnsTxtEmails(host, minDuration(timeout, 5*time.Second))
			regPeople = registrationPeople(host, minDuration(timeout, 8*time.Second))
			// Operators occasionally publish a contact address in robots.txt.
			src := "https://" + host + "/robots.txt"
			if status, _, raw, err := fetchText(src, minDuration(timeout, 8*time.Second), nil); err == nil && status < 400 && raw != "" {
				seen := map[string]bool{}
				for _, e := range extractEmailsFromText(raw) {
					if !seen[e] {
						seen[e] = true
						robotsEmails = append(robotsEmails, SourceEmail{Email: e, Source: src})
					}
				}
			}
		}
	}()
	wg.Wait()
	emails = append(emails, secEmails...)
	emails = append(emails, rdap...)
	emails = append(emails, humansEmails...)
	emails = append(emails, feedEmails...)
	emails = append(emails, robotsEmails...)
	emails = append(emails, staticEmails...)
	emails = append(emails, ghEmails...)
	emails = append(emails, dnsEmails...)
	people = append(people, wpPeople...)
	people = append(people, humansPeople...)
	people = append(people, feedPeople...)
	people = append(people, ghPeople...)
	people = append(people, regPeople...)
	return emails, people
}

type ghCommitSearch struct {
	Items []struct {
		Commit struct {
			Author struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			} `json:"author"`
		} `json:"commit"`
	} `json:"items"`
}

// githubCommitFootprint searches public commit metadata for addresses on the
// business domain. Developers often commit with a real personal/business
// address that never appears on the company website.
func githubCommitFootprint(host string, timeout time.Duration) ([]SourceEmail, []PersonCandidate) {
	domain := registrableDomain(host)
	if domain == "" || !strings.Contains(domain, ".") {
		return nil, nil
	}
	q := "author-email:" + domain
	body, err := fetchJSONBody("https://api.github.com/search/commits?q="+url.QueryEscape(q)+"&per_page=20", timeout)
	if err != nil {
		return nil, nil
	}
	var res ghCommitSearch
	if json.Unmarshal(body, &res) != nil {
		return nil, nil
	}
	var emails []SourceEmail
	var people []PersonCandidate
	seenEmail := map[string]bool{}
	seenName := map[string]bool{}
	src := "https://github.com/search?q=" + url.QueryEscape(q) + "&type=commits"
	for _, it := range res.Items {
		email := strings.ToLower(strings.TrimSpace(it.Commit.Author.Email))
		name := strings.TrimSpace(it.Commit.Author.Name)
		if isValidEmail(email) {
			at := strings.LastIndex(email, "@")
			dom := email[at+1:]
			if dom == host || strings.HasSuffix(dom, "."+host) || dom == domain || strings.HasSuffix(dom, "."+domain) {
				if !seenEmail[email] {
					seenEmail[email] = true
					emails = append(emails, SourceEmail{Email: email, Source: src})
				}
			}
		}
		if plausiblePersonName(name) {
			key := strings.ToLower(name)
			if !seenName[key] {
				seenName[key] = true
				people = append(people, PersonCandidate{Name: name})
			}
		}
	}
	return emails, people
}

// dnsTxtEmails reads published DNS TXT records (SPF/DMARC/contact/verification)
// that occasionally include an operator address.
func dnsTxtEmails(host string, timeout time.Duration) []SourceEmail {
	domain := registrableDomain(host)
	if domain == "" || !strings.Contains(domain, ".") || !isSearchableHost(domain) {
		return nil
	}
	ctx, cancel := context.WithTimeout(runContext, timeout)
	defer cancel()
	records, err := net.DefaultResolver.LookupTXT(ctx, domain)
	if err != nil {
		return nil
	}
	var out []SourceEmail
	seen := map[string]bool{}
	for _, rec := range records {
		for _, e := range extractEmailsFromText(rec) {
			if !seen[e] {
				seen[e] = true
				out = append(out, SourceEmail{Email: e, Source: "DNS TXT " + domain})
			}
		}
	}
	return out
}

// registrationPersonPeople searches public company/business registries (via
// structured search results) for director/owner names tied to the domain — a
// frequent source of personal addresses for small businesses.
func registrationPeople(host string, timeout time.Duration) []PersonCandidate {
	domain := registrableDomain(host)
	if domain == "" || !isSearchableHost(domain) {
		return nil
	}
	queries := []string{
		`"` + domain + `" owner OR founder OR gérant OR director`,
		`"` + domain + `" "président" OR "dirigeant" OR "manager"`,
	}
	var out []PersonCandidate
	seen := map[string]bool{}
	for _, q := range queries {
		res, err := searchWeb(q, 6, timeout)
		if err != nil {
			break
		}
		for _, r := range res {
			for _, pc := range extractNameRolePairs(r.Snippet) {
				key := strings.ToLower(pc.Name)
				if !seen[key] {
					seen[key] = true
					out = append(out, pc)
				}
			}
			for _, pc := range extractNameRolePairs(r.Title) {
				key := strings.ToLower(pc.Name)
				if !seen[key] {
					seen[key] = true
					out = append(out, pc)
				}
			}
		}
		time.Sleep(120 * time.Millisecond)
	}
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// osmBusinesses queries OpenStreetMap's Nominatim for businesses matching a
// niche/location. OSM entries expose the business website and sometimes the
// published contact email directly, without needing a web search engine.
func osmBusinesses(query, location string, timeout time.Duration) []SearchResult {
	q := strings.TrimSpace(query)
	if loc := strings.TrimSpace(location); loc != "" && !strings.Contains(strings.ToLower(q), strings.ToLower(loc)) {
		q += " " + loc
	}
	if q == "" {
		return nil
	}
	if timeout <= 0 || timeout > 12*time.Second {
		timeout = 12 * time.Second
	}
	endpoint := "https://nominatim.openstreetmap.org/search?format=jsonv2&limit=25&addressdetails=1&extratags=1&accept-language=en&q=" + url.QueryEscape(q)
	body, err := fetchJSONBody(endpoint, timeout)
	if err != nil {
		return nil
	}
	var rows []struct {
		Name      string `json:"name"`
		Type      string `json:"type"`
		Category  string `json:"category"`
		Extratags struct {
			Website      string `json:"website"`
			ContactWeb   string `json:"contact:website"`
			Email        string `json:"email"`
			ContactEmail string `json:"contact:email"`
			Phone        string `json:"phone"`
			ContactPhone string `json:"contact:phone"`
		} `json:"extratags"`
		Address struct {
			City        string `json:"city"`
			Country     string `json:"country"`
			DisplayName string `json:"display_name"`
		} `json:"address"`
	}
	if json.Unmarshal(body, &rows) != nil {
		return nil
	}
	var out []SearchResult
	seen := map[string]bool{}
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		website := firstNonEmpty(r.Extratags.Website, r.Extratags.ContactWeb)
		email := firstNonEmpty(r.Extratags.Email, r.Extratags.ContactEmail)
		phone := firstNonEmpty(r.Extratags.Phone, r.Extratags.ContactPhone)
		if website == "" && email == "" {
			continue
		}
		// Some OSM tags store a bare domain or "http://domain".
		if website != "" {
			if !schemeRe.MatchString(website) {
				website = "https://" + strings.TrimPrefix(website, "//")
			}
			u, err := url.Parse(website)
			if err != nil || u.Host == "" {
				website = ""
			}
		}
		key := firstNonEmpty(website, email)
		if key == "" || seen[strings.ToLower(key)] {
			continue
		}
		seen[strings.ToLower(key)] = true
		if website == "" {
			// An email-only OSM entry has no website to crawl; skipping avoids
			// attributing the address to the openstreetmap.org host.
			continue
		}
		bits := []string{}
		if email != "" {
			bits = append(bits, "email: "+email)
		}
		if phone != "" {
			bits = append(bits, "phone: "+phone)
		}
		if r.Address.City != "" {
			bits = append(bits, r.Address.City)
		}
		out = append(out, SearchResult{URL: website, Title: name, Snippet: strings.Join(bits, " · ")})
		if len(out) >= 15 {
			break
		}
	}
	return out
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
		`"` + host + `" email OR contact`,
		`"` + host + `" owner OR founder email`,
		`"` + host + `" team OR staff OR équipe email`,
		`"` + host + `" "@gmail.com" OR "@outlook.com"`,
		`site:` + host + ` contact OR team OR about`,
		`"` + host + `" "mailto"`,
		`"` + host + `" press OR media OR "contact us" email`,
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
			// Snippets often name the page carrying the address; fetch it when
			// it belongs to the business site and look for more addresses.
			if u, err := url.Parse(r.URL); err == nil {
				h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
				if h == host || strings.HasSuffix(h, "."+host) {
					if status, _, body, err := fetchText(r.URL, minDuration(timeout, 6*time.Second), nil); err == nil && status < 400 && body != "" {
						for _, e := range extractEmailsFromHTML(body) {
							if seen[e] {
								continue
							}
							at := strings.LastIndex(e, "@")
							if at <= 0 {
								continue
							}
							dom := e[at+1:]
							if dom != host && !strings.HasSuffix(dom, "."+host) && !freeMailDomains[dom] {
								continue
							}
							seen[e] = true
							out = append(out, SourceEmail{Email: e, Source: r.URL})
						}
					}
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return out
}

// personEmailsFromWeb looks for a named person's address in public search
// results (press mentions, directories, profiles). It only accepts an address
// whose local part actually matches the person, so unrelated contacts from a
// snippet are not misattributed.
func personEmailsFromWeb(name, role, host string, timeout time.Duration) []SourceEmail {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	if timeout <= 0 || timeout > 10*time.Second {
		timeout = 10 * time.Second
	}
	var queries []string
	if host != "" {
		queries = []string{
			fmt.Sprintf(`"%s" "%s" email`, name, host),
			fmt.Sprintf(`"%s" "@%s"`, name, host),
		}
	} else {
		queries = []string{fmt.Sprintf(`"%s" email`, name)}
	}
	var out []SourceEmail
	seen := map[string]bool{}
	for _, q := range queries {
		res, err := searchWeb(q, 6, timeout)
		if err != nil {
			break
		}
		for _, r := range res {
			blob := r.Title + " " + r.Snippet + " " + r.URL
			for _, e := range extractEmailsFromText(blob) {
				if seen[e] {
					continue
				}
				at := strings.LastIndex(e, "@")
				if at <= 0 {
					continue
				}
				dom := e[at+1:]
				if host != "" && !(dom == host || strings.HasSuffix(dom, "."+host) || freeMailDomains[dom]) {
					continue
				}
				if !localMatchesName(e[:at], name) {
					continue
				}
				seen[e] = true
				out = append(out, SourceEmail{Email: e, Source: r.URL})
			}
		}
		time.Sleep(150 * time.Millisecond)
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
		for _, pc := range extractCardPeople(p.HTML) {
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
// addresses. A guess is kept only with SMTP RCPT acceptance evidence.
// --guess-unverified additionally keeps the most
// likely pattern per person, clearly marked, for hosts whose mail servers
// refuse the verification connection (e.g. missing reverse DNS).
func guessVerifiedPatterns(people map[string][]PersonCandidate, add func(email, host, source, name, role, proof string) bool, maxProbes int, allowUnverified bool, hints map[string][]string, logf func(string, ...any)) (confirmed int, unverified int) {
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
		var preferred []string
		if hints != nil {
			preferred = hints[t.Domain]
		}
		patterns := generateEmailPatternsPreferred(t.Name, t.Domain, preferred)
		if len(patterns) == 0 {
			return
		}
		if len(patterns) > 6 {
			patterns = patterns[:6]
		}
		pick := ""
		proven := false
		for _, cand := range patterns {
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
			case "invalid":
				continue
			default:
				if pick == "" {
					pick = cand
				}
			}
			if proven || res.Status == "blocked" || res.Status == "error" || res.Status == "catchall" {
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
