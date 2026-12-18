package main

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var emailRe = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9\-]+(?:\.[a-z0-9\-]+)+`)
var atTokenRe = regexp.MustCompile(`(?i)\s*[\[\(\{<]\s*(?:at|@)\s*[\]\)\}>]\s*`)
var dotTokenRe = regexp.MustCompile(`(?i)\s*[\[\(\{<]\s*(?:dot|\.)\s*[\]\)\}>]\s*`)
var plainAtDotRe = regexp.MustCompile(`(?i)(^|[\s>\(\[\{])([a-z0-9._%+\-]{2,40})\s+(?:at|@)\s+([a-z0-9\-]{2,40}(?:\.[a-z0-9\-]{2,40})*)\s+dot\s+([a-z]{2,12})\b`)
var spacedAtEmailRe = regexp.MustCompile(`(?i)(^|[\s>\(\[\{])([a-z0-9._%+\-]{2,40})\s+@\s+([a-z0-9\-]{2,40}(?:\.[a-z0-9\-]{2,40})+)`)
var cfEmailRe = regexp.MustCompile(`(?i)data-cfemail\s*=\s*["']([0-9a-f]+)["']`)
var cfProtectHrefRe = regexp.MustCompile(`(?i)email-protection#([0-9a-f]+)`)
var wholeEmailRe = regexp.MustCompile(`(?i)^[a-z0-9._%+\-]+@[a-z0-9\-]+(?:\.[a-z0-9\-]+)+$`)
var nameLabelRe = regexp.MustCompile(`^[\p{Lu}][\p{L}'’-]+(?:\s+[\p{Lu}][\p{L}'’-]+){1,3}$`)
var tagStripRe = regexp.MustCompile(`(?s)<[^>]+>`)
var spacesRe = regexp.MustCompile(`\s+`)
var zeroWidthRe = regexp.MustCompile(`[\x{200b}-\x{200d}\x{2060}\x{feff}]`)
var jsConcatEmailRe = regexp.MustCompile("(?i)[\"'\x60]([a-z0-9._%+\\-]{2,40})[\"'\x60]\\s*\\+\\s*[\"'\x60]@[\"'\x60]\\s*\\+\\s*[\"'\x60]([a-z0-9.\\-]{2,60}\\.[a-z]{2,24})[\"'\x60]")
var jsAtConcatRe = regexp.MustCompile("(?i)[\"'\x60]([a-z0-9._%+\\-]{2,40}@)[\"'\x60]\\s*\\+\\s*[\"'\x60]([a-z0-9.\\-]{2,60}\\.[a-z]{2,24})[\"'\x60]")
var jsAtConcatRevRe = regexp.MustCompile("(?i)[\"'\x60]([a-z0-9._%+\\-]{2,40})[\"'\x60]\\s*\\+\\s*[\"'\x60](@[a-z0-9.\\-]{2,60}\\.[a-z]{2,24})[\"'\x60]")
var jsJoinCallRe = regexp.MustCompile(`(?is)\[\s*([^\]]{1,240})\]\s*\.\s*join\(\s*["']([^"']*)["']\s*\)`)
var jsQuotedPartRe = regexp.MustCompile(`["']([^"']*)["']`)
var jsFromCharCodeRe = regexp.MustCompile(`(?is)(?:String\.)?fromCharCode\(\s*([0-9,\s]{3,900})\)`)
var base64TokenRe = regexp.MustCompile(`[A-Za-z0-9+/_-]{16,200}={0,2}`)
var anyMailtoRe = regexp.MustCompile(`(?i)mailto:([^\s"'<>)]+)`)
var mailtoLabelPrefixRe = regexp.MustCompile(`(?i)^\s*(?:send\s+(?:an?\s+)?e?-?mail(?:\s+to)?|e?-?mail|contact|write(?:\s+to)?|mail|message|envoyer(?:\s+un)?\s+e?-?mail|contacter|[ée]crire(?:\s+[àa])?|contactar|escribir|schreiben(?:\s+an)?)\s*[:\-–—]?\s*`)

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
		"management", "manager", "managers", "images", "image", "purchasing", "procurement",
		"buyer", "buyers", "merchandising", "merchandise", "wholesale", "retail", "products",
		"product", "catalog", "catalogue", "distribution", "shipping", "warehouse", "editor",
		"artists", "artist", "illustrator", "illustrators", "permissions", "rights", "licensing",
	}
	m := make(map[string]bool, len(words)*2)
	for _, w := range words {
		m[w] = true
	}
	return m
}()

var rolePrefixes = []string{
	"marketing", "sales", "info", "contact", "support", "admin", "office", "team",
	"service", "billing", "finance", "accounts", "purchasing", "procurement", "press",
	"media", "jobs", "careers", "customer", "customers", "client", "clients", "orders",
	"hello", "mail", "email", "newsletter", "reception", "direction", "management",
	"wholesale", "retail", "editorial", "submissions", "rights", "licensing",
}

var roleSuffixes = []string{
	"store", "shop", "team", "support", "sales", "info", "contact", "office",
	"service", "services", "admin", "marketing", "media", "orders", "order",
	"billing", "accounts", "finance", "management", "books", "press",
}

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
	flat := strings.Map(func(r rune) rune {
		if r == '.' || r == '_' || r == '-' || r == '+' {
			return -1
		}
		return r
	}, l)
	if flat != l {
		if roleWords[flat] {
			return true
		}
		for _, t := range strings.FieldsFunc(l, func(r rune) bool {
			return r == '.' || r == '_' || r == '-' || r == '+'
		}) {
			for _, p := range rolePrefixes {
				if strings.HasPrefix(t, p) && len(t) <= len(p)+8 {
					return true
				}
			}
			for _, s := range roleSuffixes {
				if strings.HasSuffix(t, s) && len(t) <= len(s)+12 {
					return true
				}
			}
		}
	}
	for _, p := range rolePrefixes {
		if strings.HasPrefix(flat, p) && len(flat) <= len(p)+8 {
			return true
		}
	}
	for _, s := range roleSuffixes {
		if strings.HasSuffix(flat, s) && len(flat) <= len(s)+12 {
			return true
		}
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
	s = strings.ReplaceAll(s, "\u00A0", " ")
	s = decodeHTML(s)
	s = decodeJSEscape(s)
	s = atTokenRe.ReplaceAllString(s, "@")
	s = dotTokenRe.ReplaceAllString(s, ".")
	// "john at acme dot com" — conservative, only with a leading boundary.
	s = plainAtDotRe.ReplaceAllString(s, "$1$2@$3.$4")
	// "john @ acme.com" — intro address spaced around the at sign.
	s = spacedAtEmailRe.ReplaceAllString(s, "$1$2@$3")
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

// decodeMailto extracts the address from the target of a mailto: link. RFC
// 6068 targets may include query parameters (subject, body), percent-escapes,
// HTML entities or bracket obfuscation, so the target is cleaned before
// matching.
func decodeMailto(raw string) string {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	raw = decodeHTML(raw)
	if dec, err := url.QueryUnescape(raw); err == nil {
		raw = dec
	}
	raw = normalizeObfuscated(raw)
	raw = strings.TrimSpace(strings.Trim(raw, ".,;:'\"()[]<>"))
	raw = strings.ToLower(raw)
	if strings.Contains(raw, "@") && isValidEmail(raw) {
		return raw
	}
	if list := extractEmailsFromText(raw); len(list) > 0 {
		return list[0]
	}
	return ""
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
// trick used by JS bundles and some contact widgets. Both standard and
// URL-safe alphabets are tried, padded or unpadded.
func extractBase64Emails(html string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if !strings.Contains(s, "@") {
			return
		}
		for _, e := range extractEmailsFromText(s) {
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	tokens := base64TokenRe.FindAllString(html, 600)
	for _, tok := range tokens {
		if len(tok) < 8 {
			continue
		}
		var dec []byte
		var err error
		trimmed := strings.TrimRight(tok, "=")
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			if strings.ContainsAny(tok, "-_") && enc != base64.URLEncoding && enc != base64.RawURLEncoding {
				continue
			}
			if dec, err = enc.DecodeString(trimmed); err == nil && len(dec) > 0 {
				if enc == base64.RawStdEncoding || enc == base64.RawURLEncoding {
					// Raw decoders already accept unpadded input.
				}
				break
			}
		}
		if err != nil || len(dec) == 0 || len(dec) > 240 {
			continue
		}
		s := strings.TrimSpace(string(dec))
		add(s)
		// Some widgets encode an entire "mailto:..." or JSON snippet.
		if strings.Contains(s, "mailto:") {
			for _, m := range anyMailtoRe.FindAllStringSubmatch(s, -1) {
				if e := decodeMailto(m[1]); e != "" && !seen[e] {
					seen[e] = true
					out = append(out, e)
				}
			}
		}
	}
	return out
}

func extractJSConcatEmails(html string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(e string) {
		e = strings.ToLower(strings.TrimSpace(e))
		if isValidEmail(e) && !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	for _, m := range jsConcatEmailRe.FindAllStringSubmatch(html, -1) {
		add(m[1] + "@" + m[2])
	}
	for _, m := range jsAtConcatRe.FindAllStringSubmatch(html, -1) {
		add(m[1] + m[2])
	}
	for _, m := range jsAtConcatRevRe.FindAllStringSubmatch(html, -1) {
		add(m[1] + m[2])
	}
	// ["jane.doe", "acme.com"].join("@") or obfuscated parts joined then normalized.
	for _, m := range jsJoinCallRe.FindAllStringSubmatch(html, -1) {
		sep := m[2]
		var parts []string
		for _, q := range jsQuotedPartRe.FindAllStringSubmatch(m[1], -1) {
			parts = append(parts, q[1])
		}
		if len(parts) == 0 {
			continue
		}
		joined := strings.ToLower(strings.TrimSpace(strings.Join(parts, sep)))
		if isValidEmail(joined) {
			add(joined)
			continue
		}
		// Handles obfuscated joins such as ["jane", "acme", "com"].join(" at ").
		// Only normalized forms are accepted here; plain malformed addresses
		// like jane@doe@acme.com must not yield a truncated "doe@acme.com".
		if norm := normalizeObfuscated(joined); norm != joined {
			if list := extractEmailsFromText(norm); len(list) == 1 {
				add(list[0])
			}
		}
	}
	// String.fromCharCode(106, 97, 110, 101, 64, ...)
	for _, m := range jsFromCharCodeRe.FindAllStringSubmatch(html, -1) {
		var b strings.Builder
		okCount := 0
		for _, piece := range strings.Split(m[1], ",") {
			piece = strings.TrimSpace(piece)
			if piece == "" {
				continue
			}
			n, err := strconv.Atoi(piece)
			if err != nil || n < 1 || n > 126 {
				b.Reset()
				okCount = 0
				break
			}
			b.WriteByte(byte(n))
			okCount++
		}
		if okCount >= 5 {
			for _, e := range extractEmailsFromText(b.String()) {
				add(e)
			}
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

var blockTagRe = regexp.MustCompile(`(?is)</?(?:address|article|aside|blockquote|br|dd|div|dl|dt|fieldset|figcaption|figure|footer|form|h[1-6]|header|hr|li|main|nav|ol|p|pre|section|table|tbody|td|tfoot|th|thead|tr|ul)\b[^>]*>`)

var dataEmailAttrRe = regexp.MustCompile(`(?i)data-(?:e-?mail|mail|contact-?email)\s*=\s*(?:"([^"]+)"|'([^']+)')`)
var dataUserRe = regexp.MustCompile(`(?i)data-(?:user|user-?name|local)\s*=\s*(?:"([^"]+)"|'([^']+)')`)
var dataDomainRe = regexp.MustCompile(`(?i)data-(?:domain|host)\s*=\s*(?:"([^"]+)"|'([^']+)')`)
var itempropEmailRe = regexp.MustCompile(`(?is)itemprop\s*=\s*["']email["'][^>]*?(?:content\s*=\s*["']([^"']+)["']|href\s*=\s*["']([^"']+)["']|>\s*([^<]{3,120})\s*<)`)
var itempropEmailBeforeRe = regexp.MustCompile(`(?is)(?:content|href)\s*=\s*["']([^"']+)["'][^>]*?itemprop\s*=\s*["']email["']`)
var tagOpenRe = regexp.MustCompile(`(?is)<[^>]+>`)

// extractStructuredEmails reads addresses stored in meta tags, microdata
// (itemprop="email"), data-* attributes, or split data-user/data-domain pairs.
func extractStructuredEmails(html string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(decodeHTML(raw))
		if raw == "" {
			return
		}
		if strings.HasPrefix(strings.ToLower(raw), "mailto:") {
			if e := decodeMailto(raw); e != "" && !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
			return
		}
		for _, e := range extractEmailsFromText(raw) {
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	for _, prop := range []string{"email", "og:email", "contact:email", "business:contact_data:email"} {
		if v := metaContent(html, prop); v != "" {
			add(v)
		}
	}
	for _, m := range dataEmailAttrRe.FindAllStringSubmatch(html, -1) {
		add(firstNonEmpty(m[1], m[2]))
	}
	for _, m := range itempropEmailRe.FindAllStringSubmatch(html, -1) {
		add(firstNonEmpty(m[1], m[2], m[3]))
	}
	for _, m := range itempropEmailBeforeRe.FindAllStringSubmatch(html, -1) {
		add(m[1])
	}
	for _, tag := range tagOpenRe.FindAllString(html, 300) {
		if !strings.Contains(strings.ToLower(tag), "data-") {
			continue
		}
		um := dataUserRe.FindStringSubmatch(tag)
		if um == nil {
			continue
		}
		user := firstNonEmpty(um[1], um[2])
		dm := dataDomainRe.FindStringSubmatch(tag)
		if dm == nil {
			continue
		}
		dom := firstNonEmpty(dm[1], dm[2])
		if user != "" && dom != "" && !strings.Contains(user, "@") && strings.Contains(dom, ".") {
			add(user + "@" + dom)
		}
	}
	return out
}

// extractNameEmailPairs links a person's name to a plain-text email address
// found nearby (e.g. "Jane Doe — jane@acme.com"). It ignores organisation-like
// phrases so company names are not mistaken for people.
func extractNameEmailPairs(html string) []PersonCandidate {
	text := htmlVisibleTextForEmails(html)
	norm := normalizeObfuscated(text)
	var out []PersonCandidate
	seen := map[string]bool{}
	locs := emailRe.FindAllStringIndex(norm, -1)
	for _, loc := range locs {
		email := strings.ToLower(strings.Trim(norm[loc[0]:loc[1]], ".,;:'\"()[]<>"))
		email = strings.TrimSuffix(email, ".")
		if !isValidEmail(email) || seen[email] {
			continue
		}
		start := loc[0] - 120
		if start < 0 {
			start = 0
		}
		end := loc[1] + 80
		if end > len(norm) {
			end = len(norm)
		}
		window := norm[start:end]
		// Remove the address itself from the window before looking for a name.
		relStart := loc[0] - start
		relEnd := loc[1] - start
		if relStart < 0 {
			relStart = 0
		}
		if relEnd > len(window) {
			relEnd = len(window)
		}
		clean := window[:relStart] + " " + window[relEnd:]
		name := nearestPersonName(clean)
		if name == "" {
			continue
		}
		// Only bind a nearby name to this address when the local part actually
		// encodes that person (jane.doe@, jdoe@, jane@). Otherwise a name in
		// the surrounding prose would be misattributed to a different inbox.
		at := strings.LastIndex(email, "@")
		if at <= 0 || !localMatchesName(email[:at], name) {
			continue
		}
		seen[email] = true
		pc := PersonCandidate{Email: email, Name: name}
		// Try to capture "Name, Role" / "Name — Role" style text nearby.
		for _, m := range nameRoleRe.FindAllStringSubmatch(window, -1) {
			if strings.EqualFold(strings.TrimSpace(m[1]), name) {
				role := strings.TrimSpace(strings.TrimRight(m[2], " ,|·—–-"))
				for _, tail := range []string{" and", " of", " the", " &", " et", " y", " e"} {
					role = strings.TrimSuffix(role, tail)
				}
				if roleKeywordRe.MatchString(role) {
					pc.Role = truncateRunes(role, 40)
				}
				break
			}
		}
		out = append(out, pc)
	}
	return out
}

var personNameSeqRe = regexp.MustCompile(`\b[\p{Lu}][\p{L}'’-]+(?:\s+[\p{Lu}][\p{L}'’-]+){1,3}\b`)

var nonPersonWords = map[string]bool{
	"nous": true, "vous": true, "notre": true, "votre": true, "nos": true, "vos": true,
	"les": true, "des": true, "une": true, "pour": true, "avec": true, "dans": true,
	"contacter": true, "contactez": true, "email": true, "mail": true, "phone": true,
	"address": true, "adresse": true, "about": true, "more": true, "info": true,
	"send": true, "write": true, "message": true, "please": true, "here": true,
	"copyright": true, "privacy": true, "policy": true, "terms": true, "rights": true,
	"reserved": true, "all": true, "read": true, "view": true, "click": true,
}

func nearestPersonName(s string) string {
	matches := personNameSeqRe.FindAllString(s, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		name := strings.TrimSpace(matches[i])
		fields := strings.Fields(strings.ToLower(name))
		bad := false
		for _, f := range fields {
			if nonPersonWords[f] || roleWords[f] {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		if plausiblePersonName(name) {
			return name
		}
	}
	return ""
}

func htmlVisibleTextForEmails(html string) string {
	s := scriptStyleRe.ReplaceAllString(html, " ")
	s = commentRe.ReplaceAllString(s, " ")
	s = blockTagRe.ReplaceAllString(s, " ")
	s = tagStripRe.ReplaceAllString(s, "")
	return decodeHTML(s)
}

func isEmailFragmentOf(fragment, full string) bool {
	fragment = strings.ToLower(fragment)
	full = strings.ToLower(full)
	if len(full) <= len(fragment) || !strings.HasSuffix(full, fragment) {
		return false
	}
	boundary := full[len(full)-len(fragment)-1]
	return boundary == '.' || boundary == '_' || boundary == '-' || boundary == '+'
}

func isOverextendedEmail(candidate, raw string) bool {
	if len(raw) >= len(candidate) || !strings.HasPrefix(candidate, raw) {
		return false
	}
	next := candidate[len(raw)]
	return next == '.' || next == '-' || next == '_' || next == '+' ||
		(next >= '0' && next <= '9') || (next >= 'a' && next <= 'z')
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
	rawEmails := extractEmailsFromText(html)
	visibleEmails := extractEmailsFromText(htmlVisibleTextForEmails(html))
	// Drop visible addresses that were over-extended by concatenating
	// neighbouring text nodes (e.g. an email followed immediately by a label).
	var keptVisible []string
	for _, e := range visibleEmails {
		extended := false
		for _, raw := range rawEmails {
			if isOverextendedEmail(e, raw) {
				extended = true
				break
			}
		}
		if !extended {
			keptVisible = append(keptVisible, e)
		}
	}
	// Drop raw addresses that are only a suffix fragment of an address split
	// across inline markup (jane.<span>doe@example.com</span>).
	var keptRaw []string
	for _, e := range rawEmails {
		fragment := false
		for _, v := range keptVisible {
			if isEmailFragmentOf(e, v) {
				fragment = true
				break
			}
		}
		if !fragment {
			keptRaw = append(keptRaw, e)
		}
	}
	add(keptVisible)
	add(keptRaw)
	add(decodeCFEmail(html))
	add(decodeCFHrefs(html))
	add(extractBase64Emails(html))
	add(extractJSConcatEmails(html))
	add(extractStructuredEmails(html))
	// mailto: targets (including query strings and entities/obfuscation in href).
	for _, m := range mailtoLinkRe.FindAllStringSubmatch(html, -1) {
		if e := decodeMailto(m[1]); e != "" {
			add([]string{e})
		}
	}
	for _, m := range anyMailtoRe.FindAllStringSubmatch(html, -1) {
		if e := decodeMailto(m[1]); e != "" {
			add([]string{e})
		}
	}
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
	if e := decodeMailto(raw); e != "" {
		return e
	}
	e := strings.ToLower(strings.TrimSpace(decodeHTML(raw)))
	e = strings.TrimPrefix(e, "mailto:")
	if i := strings.IndexAny(e, "?#"); i >= 0 {
		e = e[:i]
	}
	if dec, err := url.QueryUnescape(e); err == nil {
		e = dec
	}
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
	// Local-part-derived names attached to plain-text addresses and structured
	// markup (itemprop, meta, data-*). A nearby person name wins over the
	// guess from the local part.
	for _, e := range extractStructuredEmails(html) {
		if seenEmails[e] {
			continue
		}
		seenEmails[e] = true
		people = append(people, PersonCandidate{Email: e, Name: personNameFromEmail(e)})
	}
	for _, pc := range extractNameEmailPairs(html) {
		merged := false
		for i := range people {
			if people[i].Email == pc.Email {
				if people[i].Name == "" && pc.Name != "" {
					people[i].Name = pc.Name
				}
				if people[i].Role == "" && pc.Role != "" {
					people[i].Role = pc.Role
				}
				merged = true
				break
			}
		}
		if !merged {
			if _, ok := seenEmails[pc.Email]; !ok {
				seenEmails[pc.Email] = true
				people = append(people, pc)
			}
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
var roleKeywordRe = regexp.MustCompile(`(?i)\b(owner|founder|co-?founder|ceo|cto|cfo|coo|president|director|manager|g[ée]rant|responsable|propri[ée]taire|inhaber|gesch[äa]ftsf[üu]hrer|partner|associate|head\s+of|lead|chef|vendeu(?:r|se)|bookseller|libraire|[ée]diteur|editor|author|artist|illustrator|designer|consultant|accountant|attorney|lawyer|sales|marketing|operations|purchasing|procurement|buyer|merchandis(?:er|ing)|retail|wholesale)\b`)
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
	for _, prop := range []string{"author", "article:author", "twitter:creator", "dc.creator", "article:author:name"} {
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
	// Author names in rel="author" anchors, common on blogs and news sites.
	for _, m := range relAuthorRe.FindAllStringSubmatch(html, -1) {
		label := stripTags(m[1])
		if plausiblePersonName(label) {
			add(label)
		}
	}
	return out
}

var relAuthorRe = regexp.MustCompile(`(?is)<a\b[^>]*rel\s*=\s*["']author["'][^>]*>(.*?)</a>`)
var headingRe = regexp.MustCompile(`(?is)<h[1-4][^>]*>(.*?)</h[1-4]>`)
var headingNameRe = regexp.MustCompile(`^([\p{Lu}][\p{L}'’-]+(?:\s+[\p{Lu}][\p{L}'’-]+){1,3})$`)

// extractCardPeople finds team-card style blocks: a heading/strong element
// with a person's name followed by a role line (h3/accent + <p>).
func extractCardPeople(html string) []PersonCandidate {
	var out []PersonCandidate
	seen := map[string]bool{}
	for _, loc := range headingRe.FindAllStringSubmatchIndex(html, -1) {
		name := stripTags(html[loc[2]:loc[3]])
		nm := headingNameRe.FindStringSubmatch(strings.TrimSpace(name))
		if nm == nil || !plausiblePersonName(nm[1]) {
			continue
		}
		name = nm[1]
		if seen[strings.ToLower(name)] {
			continue
		}
		from := loc[1]
		to := from + 260
		if to > len(html) {
			to = len(html)
		}
		after := stripTags(html[from:to])
		role := ""
		for _, rm := range roleKeywordRe.FindAllString(after, -1) {
			role = rm
			break
		}
		if role != "" {
			if mm := nameRoleRe.FindStringSubmatch(after); mm != nil {
				cand := strings.TrimSpace(strings.TrimRight(mm[2], " ,|·—–-"))
				if roleKeywordRe.MatchString(cand) && len([]rune(cand)) <= 40 {
					role = cand
				}
			}
		}
		seen[strings.ToLower(name)] = true
		out = append(out, PersonCandidate{Name: name, Role: role})
		if len(out) >= 16 {
			break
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
	switch l.SMTP {
	case "valid":
		score += 15
	case "catchall":
		score += 2
	case "invalid":
		score -= 25
	}
	if l.Disposable {
		score -= 30
	}
	if l.PersonName != "" {
		score += 7
		if localMatchesName(l.Local, l.PersonName) {
			score += 6
		}
	}
	if l.PersonRole != "" {
		if personRolePriority(l.PersonRole) >= 10 {
			score += 5
		} else {
			score += 2
		}
	}
	if len(l.Sources) > 0 {
		score += 2
	}
	if len(l.Sources) > 1 {
		score += 2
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
