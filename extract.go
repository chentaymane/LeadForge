package main

import (
	"encoding/json"
	"regexp"
	"strings"
)

var emailRe = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9\-]+(?:\.[a-z0-9\-]+)+`)
var atTokenRe = regexp.MustCompile(`(?i)\s*[\[\(]\s*at\s*[\]\)]\s*`)
var dotTokenRe = regexp.MustCompile(`(?i)\s*[\[\(]\s*dot\s*[\]\)]\s*`)
var cfEmailRe = regexp.MustCompile(`(?i)data-cfemail\s*=\s*["']([0-9a-f]+)["']`)
var wholeEmailRe = regexp.MustCompile(`(?i)^[a-z0-9._%+\-]+@[a-z0-9\-]+(?:\.[a-z0-9\-]+)+$`)
var nameLabelRe = regexp.MustCompile(`^[\p{Lu}][\p{L}'’-]+(?:\s+[\p{Lu}][\p{L}'’-]+){1,3}$`)
var tagStripRe = regexp.MustCompile(`(?s)<[^>]+>`)
var spacesRe = regexp.MustCompile(`\s+`)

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
}

var junkLocals = map[string]bool{
	"your": true, "yourname": true, "your.name": true, "name": true, "email": true,
	"username": true, "user": true, "test": true, "sample": true, "demo": true,
	"example": true, "firstname": true, "lastname": true, "fullname": true,
}

var imageExtRe = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|svg|ico|bmp|avif|pdf|zip|js|css|woff2?|ttf)$`)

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
	if junkLocals[local] {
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
	} else if len(info.Local) >= 4 && regexp.MustCompile(`^[a-z]+$`).MatchString(info.Local) {
		info.Confidence = 0.7
	}
	return info
}

func normalizeObfuscated(text string) string {
	s := decodeHTML(text)
	s = atTokenRe.ReplaceAllString(s, "@")
	s = dotTokenRe.ReplaceAllString(s, ".")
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

func decodeCFEmail(html string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range cfEmailRe.FindAllStringSubmatch(html, -1) {
		hexStr := m[1]
		if len(hexStr) < 4 || len(hexStr)%2 != 0 {
			continue
		}
		key := 0
		var b strings.Builder
		for i := 0; i+1 < len(hexStr); i += 2 {
			v := hexVal(hexStr[i])*16 + hexVal(hexStr[i+1])
			if i == 0 {
				key = v
			}
			b.WriteByte(byte(v ^ key))
		}
		e := strings.ToLower(strings.TrimSpace(b.String()))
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
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	add(extractEmailsFromText(html))
	add(decodeCFEmail(html))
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

func extractPersonCandidates(html string) []PersonCandidate {
	var people []PersonCandidate
	seenEmails := map[string]bool{}
	mailtoRe := regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*["']mailto:([^"'?\s>]+)[^"']*["'][^>]*>(.*?)</a>`)
	for _, m := range mailtoRe.FindAllStringSubmatch(html, -1) {
		email := strings.ToLower(strings.TrimSpace(decodeHTML(m[1])))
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
	ldRe := regexp.MustCompile(`(?is)<script\b[^>]*type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>`)
	for _, m := range ldRe.FindAllStringSubmatch(html, -1) {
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
		score -= 25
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
