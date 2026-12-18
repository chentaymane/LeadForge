package main

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
)

var emailRe = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9\-]+(?:\.[a-z0-9\-]+)+`)
var atTokenRe = regexp.MustCompile(`(?i)\s*[\[\(\{]\s*at\s*[\]\)\}]\s*`)
var dotTokenRe = regexp.MustCompile(`(?i)\s*[\[\(\{]\s*dot\s*[\]\)\}]\s*`)
var plainAtDotRe = regexp.MustCompile(`(?i)(^|[\s>\(\[\{])([a-z0-9._%+\-]{2,40})\s+(?:at|@)\s+([a-z0-9\-]{2,40}(?:\.[a-z0-9\-]{2,40})*)\s+dot\s+([a-z]{2,12})\b`)
var cfEmailRe = regexp.MustCompile(`(?i)data-cfemail\s*=\s*["']([0-9a-f]+)["']`)
var cfProtectHrefRe = regexp.MustCompile(`(?i)email-protection#([0-9a-f]+)`)
var wholeEmailRe = regexp.MustCompile(`(?i)^[a-z0-9._%+\-]+@[a-z0-9\-]+(?:\.[a-z0-9\-]+)+$`)
var nameLabelRe = regexp.MustCompile(`^[\p{Lu}][\p{L}'’-]+(?:\s+[\p{Lu}][\p{L}'’-]+){1,3}$`)
var tagStripRe = regexp.MustCompile(`(?s)<[^>]+>`)
var spacesRe = regexp.MustCompile(`\s+`)
var zeroWidthRe = regexp.MustCompile(`[\x{200b}-\x{200d}\x{2060}\x{feff}]`)
var jsConcatEmailRe = regexp.MustCompile("(?i)[\"'\x60]([a-z0-9._%+\\-]{2,40})[\"'\x60]\\s*\\+\\s*[\"'\x60]@[\"'\x60]\\s*\\+\\s*[\"'\x60]([a-z0-9.\\-]{2,60}\\.[a-z]{2,24})[\"'\x60]")
var base64TokenRe = regexp.MustCompile(`[A-Za-z0-9+/]{16,160}={0,2}`)

var roleWords = func() map[string]bool {
	words := []string{
		"info", "contact", "contacts", "contactez", "contactus", "contact-us", "sales", "commercial",
		"commerciale", "support", "help", "helpdesk", "hello", "hi", "admin", "administrator", "office",
		"team", "staff", "marketing", "hr", "jobs", "job", "careers", "career", "billing", "finance",
		"accounts", "accounting", "service", "services", "sav", "assistance", "enquiries", "enquiry",
		"reservations", "booking", "bookings", "press", "media", "privacy", "legal", "webmaster",
		"postmaster", "hostmaster", "abuse", "security", "mail", "email", "emails", "general",
		"reception", "welcome", "clients", "client", "customers", "customer", "direction", "accueil",
		"devis", "recrutement", "rh", "partenariats", "partenariat", "partners", "partnership",
		"noreply", "no-reply", "donotreply", "do-not-reply", "notifications", "alerts", "newsletter",
		"news", "orders", "order", "shop", "store", "boutique", "sales-team", "info-team", "root",
		"daemon", "mailer-daemon", "bounces", "bounce", "unsubscribe", "subscriptions", "supportteam",
		"customercare", "customerservice", "relations", "communication", "presse", "investors",
		"investisseurs", "affiliates", "affiliation", "partners", "partenaires", "freelance", "agency",
		"agency-team", "dev", "developer", "developers", "it", "tech", "technical", "noc", "system",
		"systems", "sysadmin", "operator", "operators", "dispatch", "delivery", "logistics",
		"coloring", "colouring", "books", "book", "publishing", "publisher", "printing", "print",
		"design", "studio", "art", "english", "magazine", "magazines", "editorial", "submissions",
		"authors", "author", "illustration", "illustrations", "gallery", "workshop", "workshops",
	}
	m := make(map[string]bool, len(words)*2)
	for _, w := range words {
		m[w] = true
	}
	return m
}()

var freeMailDomains = func() map[string]bool {
	domains := []string{
		"gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "hotmail.fr", "hotmail.co.uk",
		"live.com", "live.fr", "msn.com", "yahoo.com", "yahoo.fr", "yahoo.co.uk", "ymail.com",
		"icloud.com", "me.com", "mac.com", "protonmail.com", "proton.me", "pm.me", "gmx.com",
		"gmx.fr", "gmx.net", "mail.com", "aol.com", "zoho.com", "yandex.com", "yandex.ru",
		"tutanota.com", "tuta.io", "orange.fr", "free.fr", "laposte.net", "wanadoo.fr", "sfr.fr",
		"neuf.fr", "club-internet.fr", "web.de", "t-online.de", "qq.com", "163.com", "126.com",
		"outlook.fr", "protonmail.ch", "fastmail.com", "hey.com", "mail.ru", "bk.ru", "inbox.ru",
	}
	m := make(map[string]bool, len(domains))
	for _, d := range domains {
		m[d] = true
	}
	return m
}()

var junkEmailDomains = map[string]bool{
	"example.com": true, "example.org": true, "example.net": true, "test.com": true,
	"domain.com": true, "yourdomain.com": true, "email.com": true, "sentry.io": true,
	"sentry-next.wixpress.com": true, "wixpress.com": true, "localhost": true,
	// contact-form placeholders and site-builder / vendor boilerplate
	"company.com": true, "yourcompany.com": true, "your-company.com": true,
	"companyname.com": true, "site.com": true, "mysite.com": true, "yoursite.com": true,
	"website.com": true, "mywebsite.com": true, "yourwebsite.com": true,
	"placeholder.com": true, "dummy.com": true, "dummyemail.com": true,
	"testmail.com": true,
	"wix.com":      true, "squarespace.com": true, "shopify.com": true, "godaddy.com": true,
	"wordpress.com": true, "cloudflare.com": true, "schema.org": true, "w3.org": true,
	"gstatic.com": true, "jquery.com": true, "google-analytics.com": true,
	"googletagmanager.com": true, "google.com": true, "microsoft.com": true,
	"apple.com": true, "gravatar.com": true,
}

var junkLocals = map[string]bool{
	"your": true, "yourname": true, "your.name": true, "name": true, "email": true,
	"username": true, "user": true, "test": true, "sample": true, "demo": true,
	"example": true, "firstname": true, "lastname": true, "fullname": true,
	"you": true, "your.email": true, "yourmail": true, "emailaddress": true,
	"someone": true, "somebody": true, "placeholder": true, "dummy": true,
	"first.last": true, "firstname.lastname": true, "name.surname": true,
	"your-email": true, "youremail": true, "myemail": true,
}

var imageExtRe = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|svg|ico|bmp|avif|pdf|zip|js|css|woff2?|ttf)$`)
var alphaOnlyRe = regexp.MustCompile(`^[a-z]+$`)
var mailtoLinkRe = regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*["']mailto:([^"'?\s>]+)[^"']*["'][^>]*>(.*?)</a>`)
var ldJSONRe = regexp.MustCompile(`(?is)<script\b[^>]*type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>`)

func looksLikePlaceholder(local, domain string) bool {
	if junkLocals[local] || junkEmailDomains[domain] {
		return true
	}
	if freeMailDomains[domain] {
		switch local {
		case "john.doe", "jane.doe", "johndoe", "janedoe", "john.doe1", "jane.doe1":
			return true
		}
	}
	if local == "your" || strings.HasPrefix(local, "your.") || strings.HasPrefix(local, "your_") || strings.HasPrefix(local, "your-") {
		return true
	}
	if strings.HasSuffix(local, ".example") {
		return true
	}
	return false
}

func isValidEmail(e string) bool {
	e = strings.TrimSpace(strings.ToLower(e))
	if e == "" || len(e) > 254 || !wholeEmailRe.MatchString(e) {
		return false
	}
	parts := strings.SplitN(e, "@", 2)
	local, domain := parts[0], parts[1]
	if local == "" || strings.Contains(domain, "..") || strings.Contains(local, "..") {
		return false
	}
	if imageExtRe.MatchString(local) {
		return false
	}
	if junkEmailDomains[domain] || strings.HasSuffix(domain, ".example") || strings.HasSuffix(domain, ".test") || strings.HasSuffix(domain, ".invalid") {
		return false
	}
	if looksLikePlaceholder(local, domain) {
		return false
	}
	// TLD must be at least 2 alpha chars
	dot := strings.LastIndex(domain, ".")
	if dot < 1 || len(domain[dot+1:]) < 2 {
		return false
	}
	for _, ch := range domain[dot+1:] {
		if ch < 'a' || ch > 'z' {
			return false
		}
	}
	return true
}

type EmailInfo struct {
	Email      string
	Local      string
	Domain     string
	Kind       string // "personal" or "role"
	IsRole     bool
	IsPersonal bool
	IsFreeMail bool
	Confidence float64
}

func isRoleLocal(local string) bool {
	l := strings.ToLower(local)
	if roleWords[l] {
		return true
	}
	tokens := strings.FieldsFunc(l, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == '+'
	})
	for _, t := range tokens {
		if roleWords[t] {
			return true
		}
	}
	// contact1 / support24 etc.
	trimmed := strings.TrimRight(l, "0123456789")
	if trimmed != l && roleWords[trimmed] {
		return true
	}
	if strings.HasPrefix(l, "noreply") || strings.HasPrefix(l, "no-reply") || strings.HasPrefix(l, "donotreply") {
		return true
	}
	return false
}

func classifyEmail(email string) EmailInfo {
	e := strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndex(e, "@")
	info := EmailInfo{Email: e}
	if at <= 0 {
		return info
	}
	info.Local = e[:at]
	info.Domain = e[at+1:]
	info.IsFreeMail = freeMailDomains[info.Domain]
	info.IsRole = isRoleLocal(info.Local)
	if info.IsRole || !isValidEmail(e) {
		info.Kind = "role"
		info.IsRole = true
		return info
	}
	info.Kind = "personal"
	info.IsPersonal = true
	info.Confidence = 0.62
	if strings.ContainsAny(info.Local, "._-") {
		info.Confidence = 0.85
	} else if len(info.Local) >= 4 && alphaOnlyRe.MatchString(info.Local) {
		info.Confidence = 0.7
	}
	return info
}

func decodeJSEscape(s string) string {
	pairs := []string{
		`\u0040`, "@", `\u0040`, "@", `\x40`, "@", `\x40`, "@", `%40`, "@",
		`\u002e`, ".", `\u002E`, ".", `\x2e`, ".", `\x2E`, ".", `%2e`, ".", `%2E`, ".",
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		s = strings.ReplaceAll(s, pairs[i], pairs[i+1])
	}
	return s
}

func normalizeObfuscated(text string) string {
	s := zeroWidthRe.ReplaceAllString(text, "")
	s = strings.ReplaceAll(s, "\uFF20", "@") // fullwidth @
	s = strings.ReplaceAll(s, "\uFF0E", ".") // fullwidth .
	s = decodeHTML(s)
	s = decodeJSEscape(s)
	s = atTokenRe.ReplaceAllString(s, "@")
	s = dotTokenRe.ReplaceAllString(s, ".")
	// "john at acme dot com" — conservative, only with a leading boundary.
	s = plainAtDotRe.ReplaceAllString(s, "$1$2@$3.$4")
	return s
}

func extractEmailsFromText(text string) []string {
	norm := normalizeObfuscated(text)
	seen := make(map[string]bool)
	var out []string
	for _, m := range emailRe.FindAllString(norm, -1) {
		e := strings.ToLower(strings.Trim(m, ".,;:'\"()[]<>"))
		e = strings.TrimSuffix(e, ".")
		if isValidEmail(e) && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}

// xorDecodeCF decodes Cloudflare's email obfuscation payload: the first byte
// is the XOR key, the remaining bytes are the address. (The previous version
// also wrote the key byte itself, producing a leading NUL and never matching.)
func xorDecodeCF(hexStr string) (string, bool) {
	if len(hexStr) < 6 || len(hexStr)%2 != 0 {
		return "", false
	}
	key := hexVal(hexStr[0])*16 + hexVal(hexStr[1])
	var b strings.Builder
	for i := 2; i+1 < len(hexStr); i += 2 {
		b.WriteByte(byte(hexVal(hexStr[i])*16+hexVal(hexStr[i+1])) ^ byte(key))
	}
	e := strings.ToLower(strings.TrimSpace(b.String()))
	if !isValidEmail(e) {
		return "", false
	}
	return e, true
}

func decodeCFEmail(html string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range cfEmailRe.FindAllStringSubmatch(html, -1) {
		if e, ok := xorDecodeCF(m[1]); ok && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}

func decodeCFHrefs(html string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range cfProtectHrefRe.FindAllStringSubmatch(html, -1) {
		if e, ok := xorDecodeCF(m[1]); ok && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}

// extractBase64Emails decodes short base64 blobs that contain an address, a
// trick used by JS bundles and some contact widgets.
func extractBase64Emails(html string) []string {
	var out []string
	seen := map[string]bool{}
	tokens := base64TokenRe.FindAllString(html, 400)
	for _, tok := range tokens {
		dec, err := base64.StdEncoding.DecodeString(tok)
		if err != nil {
			dec, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(tok, "="))
			if err != nil {
				continue
			}
		}
		if len(dec) == 0 || len(dec) > 200 {
			continue
		}
		s := string(dec)
		if !strings.Contains(s, "@") {
			continue
		}
		for _, e := range extractEmailsFromText(s) {
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	return out
}

func extractJSConcatEmails(html string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range jsConcatEmailRe.FindAllStringSubmatch(html, -1) {
		e := strings.ToLower(strings.TrimSpace(m[1] + "@" + m[2]))
		if isValidEmail(e) && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return 0
}

func extractEmailsFromHTML(html string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(list []string) {
		for _, e := range list {
			e = strings.ToLower(e)
			if isValidEmail(e) && !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	add(extractEmailsFromText(html))
	// Emails split across inline markup (john@<wbr>acme.com, span-per-letter).
	add(extractEmailsFromText(tagStripRe.ReplaceAllString(html, "")))
	add(decodeCFEmail(html))
	add(decodeCFHrefs(html))
	add(extractBase64Emails(html))
	add(extractJSConcatEmails(html))
	return out
}

type PersonCandidate struct {
	Email string
	Name  string
	Role  string
	Label string
}

func stripTags(s string) string {
	s = tagStripRe.ReplaceAllString(s, " ")
	s = decodeHTML(s)
	return strings.TrimSpace(spacesRe.ReplaceAllString(s, " "))
}

func cleanEmailToken(raw string) string {
	e := strings.ToLower(strings.TrimSpace(decodeHTML(raw)))
	e = strings.TrimPrefix(e, "mailto:")
	e = strings.ReplaceAll(e, "%40", "@")
	e = strings.Trim(e, ".,;:'\"()[]<>")
	return e
}

func extractPersonCandidates(html string) []PersonCandidate {
	var people []PersonCandidate
	seenEmails := map[string]bool{}
	for _, m := range mailtoLinkRe.FindAllStringSubmatch(html, -1) {
		email := cleanEmailToken(m[1])
		if !isValidEmail(email) {
			continue
		}
		label := stripTags(m[2])
		if strings.Contains(label, "@") && strings.EqualFold(label, email) {
			label = ""
		}
		pc := PersonCandidate{Email: email, Label: label}
		if label != "" {
			comma := strings.Index(label, ",")
			namePart := label
			rolePart := ""
			if comma > 0 {
				namePart = strings.TrimSpace(label[:comma])
				rolePart = strings.TrimSpace(label[comma+1:])
			}
			if nameLabelRe.MatchString(namePart) {
				pc.Name = namePart
				pc.Role = rolePart
			} else if rolePart == "" && len(label) < 40 {
				pc.Role = label
			}
		}
		if !seenEmails[email] || pc.Name != "" {
			seenEmails[email] = true
			people = append(people, pc)
		}
	}
	// JSON-LD Person nodes
	for _, m := range ldJSONRe.FindAllStringSubmatch(html, -1) {
		var data any
		if err := json.Unmarshal([]byte(strings.TrimSpace(m[1])), &data); err != nil {
			continue
		}
		walkJSONLD(data, func(node map[string]any) {
			t := ""
			switch tv := node["@type"].(type) {
			case string:
				t = tv
			case []any:
				for _, x := range tv {
					if s, ok := x.(string); ok {
						t += " " + s
					}
				}
			}
			if !strings.Contains(t, "Person") {
				return
			}
			name, _ := node["name"].(string)
			if name == "" || !nameLabelRe.MatchString(strings.TrimSpace(name)) {
				return
			}
			email := ""
			switch ev := node["email"].(type) {
			case string:
				email = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ev)), "mailto:")
			case map[string]any:
				if v, ok := ev["value"].(string); ok {
					email = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(v)), "mailto:")
				}
			}
			role, _ := node["jobTitle"].(string)
			pc := PersonCandidate{Email: email, Name: name, Role: role}
			if email != "" && !isValidEmail(email) {
				pc.Email = ""
			}
			if pc.Email != "" || pc.Name != "" {
				people = append(people, pc)
			}
		})
	}
	return people
}

func walkJSONLD(v any, fn func(map[string]any)) {
	switch t := v.(type) {
	case map[string]any:
		fn(t)
		for _, child := range t {
			walkJSONLD(child, fn)
		}
	case []any:
		for _, child := range t {
			walkJSONLD(child, fn)
		}
	}
}

// extractNameRolePairs finds "Jane Doe, Owner" / "Jane Doe — Founder" style
// pairs on team and about pages, the usual place staff names are published.
func extractNameRolePairs(html string) []PersonCandidate {
	text := stripTags(html)
	var out []PersonCandidate
	seen := map[string]bool{}
	for _, m := range nameRoleRe.FindAllStringSubmatch(text, -1) {
		name := strings.TrimSpace(m[1])
		role := strings.TrimSpace(m[2])
		role = strings.TrimSpace(strings.TrimRight(role, " ,|·—–-"))
		for _, tail := range []string{" and", " of", " the", " &", " et", " y", " e"} {
			role = strings.TrimSuffix(role, tail)
		}
		if !plausiblePersonName(name) || !roleKeywordRe.MatchString(role) {
			continue
		}
		if len([]rune(role)) > 40 {
			role = truncateRunes(role, 40)
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, PersonCandidate{Name: name, Role: role})
		if len(out) >= 12 {
			break
		}
	}
	return out
}

var orgishNameRe = regexp.MustCompile(`(?i)\b(team|staff|support|admin|administrator|editor|editors|sales|marketing|office|service|services|contact|webmaster|shop|store|company|agency|group|team)\b`)
var bylineRe = regexp.MustCompile(`(?i)\b(?:written|posted|published|created|reviewed)\s+by\s+([\p{Lu}][\p{L}'’-]+(?:\s+[\p{Lu}][\p{L}'’-]+){1,2})|\bby\s+([\p{Lu}][\p{L}'’-]+(?:\s+[\p{Lu}][\p{L}'’-]+){1,2})`)
var roleKeywordRe = regexp.MustCompile(`(?i)\b(owner|founder|co-?founder|ceo|cto|cfo|coo|president|director|manager|g[ée]rant|responsable|propri[ée]taire|inhaber|gesch[äa]ftsf[üu]hrer|partner|associate|head\s+of|lead|chef|vendeu(?:r|se)|bookseller|libraire|[ée]diteur|editor|author|artist|illustrator|designer|consultant|accountant|attorney|lawyer|sales|marketing|operations)\b`)
var nameRoleRe = regexp.MustCompile(`([\p{Lu}][\p{L}'’-]+(?:\s+[\p{Lu}][\p{L}'’-]+){1,2})\s*(?:[,|·—–-]\s*|\s+(?:is|est)\s+(?:the\s+)?)([A-Za-zÀ-ÿ][A-Za-zÀ-ÿ&.'-]*(?:\s+[a-zà-ÿ][A-Za-zÀ-ÿ&.'-]*){0,3})`)

func plausiblePersonName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 48 {
		return false
	}
	if !nameLabelRe.MatchString(name) {
		return false
	}
	return !orgishNameRe.MatchString(name)
}

// extractBylineNames harvests human names from author metadata and article
// bylines so email patterns can be generated for them later.
func extractBylineNames(html string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		n = strings.TrimSpace(n)
		if plausiblePersonName(n) && !seen[n] && len(out) < 12 {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, prop := range []string{"author", "article:author", "twitter:creator", "dc.creator"} {
		if v := metaContent(html, prop); v != "" && !strings.Contains(v, "/") {
			add(v)
		}
	}
	text := stripTags(html)
	for _, m := range bylineRe.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 && m[1] != "" {
			add(m[1])
		} else if len(m) > 2 {
			add(m[2])
		}
	}
	return out
}

func formatLeadScore(l *Lead) int {
	score := 0
	if l.Kind == "personal" {
		score += 45
	} else {
		score += 10
	}
	if l.Verified != nil && *l.Verified {
		score += 20
	}
	if l.MXValid != nil {
		if *l.MXValid {
			score += 12
		} else {
			score -= 30
		}
	}
	if l.Gravatar != nil && *l.Gravatar {
		score += 8
	}
	if l.SMTP == "valid" {
		score += 15
	}
	if l.PersonName != "" {
		score += 7
	}
	if l.AIAddedVerdict() == "personal" {
		score += 5
	}
	if l.AIExtracted {
		score += 3
	}
	if l.PatternGuess {
		score -= 15
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	return score
}

func (l *Lead) AIAddedVerdict() string {
	return strings.ToLower(l.AIVerdict)
}
