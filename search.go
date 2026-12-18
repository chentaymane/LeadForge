package main

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// blockedEngines remembers search engines that returned a challenge/empty
// page, so later queries don't wait on them again.
var blockedEngines sync.Map

var directoryDomains = map[string]bool{
	"yelp.com": true, "yelp.fr": true, "pagesjaunes.fr": true, "houzz.com": true, "houzz.fr": true,
	"tripadvisor.com": true, "tripadvisor.fr": true, "tripadvisor.co.uk": true, "facebook.com": true,
	"instagram.com": true, "linkedin.com": true, "twitter.com": true, "x.com": true, "youtube.com": true,
	"pinterest.com": true, "tiktok.com": true, "wikipedia.org": true, "amazon.com": true, "amazon.fr": true,
	"google.com": true, "google.fr": true, "yellowpages.com": true, "yellowpages.ca": true, "yellowpages.fr": true,
	"bbb.org": true, "angieslist.com": true, "thumbtack.com": true, "manta.com": true, "foursquare.com": true,
	"cylex.fr": true, "cylex.com": true, "hotfrog.com": true, "hotfrog.fr": true, "kompass.com": true,
	"societe.com": true, "indeed.com": true, "glassdoor.com": true, "glassdoor.fr": true, "leboncoin.fr": true,
	"ebay.com": true, "ebay.fr": true, "etsy.com": true, "booking.com": true, "airbnb.com": true,
	"opentable.com": true, "opentable.fr": true, "thefork.com": true, "thefork.fr": true, "lafourchette.com": true,
	"trustpilot.com": true, "reddit.com": true, "quora.com": true, "medium.com": true, "crunchbase.com": true,
	"pappers.fr": true, "infogreffe.fr": true, "annuaire-entreprises.data.gouv.fr": true, "justdial.com": true,
	"sulekha.com": true, "olx.com": true, "craigslist.org": true, "producthunt.com": true, "g2.com": true,
	"capterra.com": true, "mywed.com": true, "wherewedding.com": true, "wezoree.com": true, "mariages.net": true,
	"weddingwire.com": true, "weddingwire.fr": true, "tripsavvy.com": true, "joinbookquest.com": true,
	"parislibrairies.fr": true, "theknot.com": true, "zola.com": true, "meetup.com": true, "eventbrite.com": true,
	"doctolib.fr": true, "goldenpages.be": true, "europages.com": true, "europages.fr": true, "clutch.co": true,
	"sortlist.com": true, "sortlist.fr": true, "goodfirms.co": true, "guest-suite.com": true, "agendise.fr": true,
	"thelocal.fr": true, "timeout.com": true, "timeout.fr": true,
	"alibaba.com": true, "aliexpress.com": true, "made-in-china.com": true, "globalsources.com": true,
	"dhgate.com": true, "1688.com": true, "taobao.com": true, "wish.com": true, "joom.com": true,
	"tradeindia.com": true, "indiamart.com": true, "ec21.com": true, "tradewheel.com": true,
	"chinabrands.com": true,
	// Big tech / media / reference / code hosts: never a local business lead.
	"adobe.com": true, "github.com": true, "gitlab.com": true, "huaweicloud.com": true,
	"cambridge.org": true, "britannica.com": true, "merriam-webster.com": true,
	"dictionary.com": true, "thesaurus.com": true, "stackoverflow.com": true,
	"stackexchange.com": true, "csdn.net": true, "zhihu.com": true, "baidu.com": true,
	"bilibili.com": true, "fandom.com": true, "wikihow.com": true, "substack.com": true,
	"blogspot.com": true, "tumblr.com": true, "wordpress.com": true, "wixsite.com": true,
	"squarespace.com": true, "weebly.com": true, "shopify.com": true, "godaddy.com": true,
	"nytimes.com": true, "bbc.com": true, "bbc.co.uk": true, "cnn.com": true, "forbes.com": true,
	"huffpost.com": true, "buzzfeed.com": true, "mashable.com": true, "theguardian.com": true,
}

var listicleRe = regexp.MustCompile(`(?i)\b(best|top\s*\d+|top\s+[a-z]+|guide|ranking|ranked|reviews?\s+of|comparison|\d+\s+(best|great|amazing|top))\b`)
var blogPathRe = regexp.MustCompile(`(?i)/(blog|news|article|articles|guides?|magazine|culture|stories|wiki)\b`)
var contentTitleRe = regexp.MustCompile(`(?i)\b(definition|meaning|dictionary|wikipedia|wiki|how\s+to|tutorial|lyrics|recipe|free\s+(?:online|printable|coloring\s+pages?)|printable\s+coloring|download\s+(?:free|pdf))\b`)
var freeContentRe = regexp.MustCompile(`(?i)(free\s+(?:online\s+|printable\s+|coloring\s+|colouring\s+)?(?:coloring|colouring|printables?|pages?|sheets?|downloads?)|online\s+coloring|coloring\s+pages?|colouring\s+pages?|coloring\s+games?|printables?|coloriage\s+gratuit|à\s+imprimer)`)
var freeContentPathRe = regexp.MustCompile(`(?i)/(free[-_]?)?(coloring|colouring)[-_]pages?/|/(free[-_]?)?printables?/|/coloriages?[-_]gratuits?/`)
var nonBusinessPathRe = regexp.MustCompile(`(?i)(^|/)(?:vendor[-_]directory|directory|store[-_]?finder|indie[-_]?store[-_]?finder|game|games|play)(/|$)`)
var retailPathRe = regexp.MustCompile(`(?i)/(?:products?|collections?|shop|store|catalog|catalogue|buy)(/|$)`)
var retailHostRe = regexp.MustCompile(`(?i)^(?:shop|store|www\.shop|www\.store)\.`)

var searchStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true, "near": true, "into": true,
	"that": true, "this": true, "your": true, "you": true, "are": true, "our": true, "their": true,
	"shop": true, "shops": true, "store": true, "stores": true,
	"buy": true, "buyer": true, "buyers": true, "sell": true, "seller": true, "sellers": true,
	"wholesale": true, "supplier": true, "suppliers": true, "distributor": true, "distributors": true,
	"retailer": true, "retailers": true, "contact": true, "email": true, "emails": true, "mail": true,
	"best": true, "top": true, "guide": true, "list": true, "online": true, "cheap": true, "local": true,
	"de": true, "du": true, "des": true, "la": true, "le": true, "les": true, "et": true, "en": true,
	"au": true, "aux": true, "pour": true, "dans": true, "sur": true, "avec": true, "par": true,
	"un": true, "une": true,
}

// meaningfulTerms extracts the distinctive words of a niche/product query,
// dropping generic words like "shop", "supplier" or "contact". They are used
// to keep search results that actually match the user's niche.
func meaningfulTerms(s string) []string {
	var terms []string
	seen := map[string]bool{}
	var word []rune
	flush := func() {
		if len(word) == 0 {
			return
		}
		t := strings.ToLower(string(word))
		word = word[:0]
		if len([]rune(t)) < 3 || searchStopWords[t] || seen[t] {
			return
		}
		seen[t] = true
		terms = append(terms, t)
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			word = append(word, r)
		} else {
			flush()
		}
	}
	flush()
	return terms
}

func termVariants(term string) []string {
	out := []string{term}
	add := func(v string) {
		for _, x := range out {
			if x == v {
				return
			}
		}
		out = append(out, v)
	}
	if len(term) > 3 && strings.HasSuffix(term, "s") {
		add(strings.TrimSuffix(term, "s"))
	}
	if len(term) > 5 && strings.HasSuffix(term, "ing") {
		if stem := strings.TrimSuffix(term, "ing"); len(stem) >= 3 {
			add(stem)
		}
	}
	if strings.Contains(term, "color") {
		add(strings.ReplaceAll(term, "color", "colour"))
	}
	if strings.Contains(term, "colour") {
		add(strings.ReplaceAll(term, "colour", "color"))
	}
	return out
}

func textMatchesTerms(text string, terms []string) bool {
	low := strings.ToLower(text)
	for _, term := range terms {
		for _, variant := range termVariants(term) {
			if variant != "" && strings.Contains(low, variant) {
				return true
			}
		}
	}
	return false
}

func resultMatchesTerms(r SearchResult, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	return textMatchesTerms(r.Title+" "+r.Snippet+" "+r.URL, terms)
}

func queryMatchesTerms(query string, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	return textMatchesTerms(query, terms)
}

func filterQueriesForTerms(queries []string, terms []string) []string {
	if len(terms) == 0 {
		return queries
	}
	var out []string
	for _, q := range queries {
		if queryMatchesTerms(q, terms) {
			out = append(out, q)
		}
	}
	return out
}

var (
	ddgAnchorRe   = regexp.MustCompile(`(?is)<a\b([^>]*)>(.*?)</a>`)
	ddgClassRe    = regexp.MustCompile(`(?i)class\s*=\s*["'][^"']*result__a`)
	ddgHrefRe     = regexp.MustCompile(`(?i)href\s*=\s*["']([^"']+)["']`)
	ddgSnippetRe  = regexp.MustCompile(`(?is)class\s*=\s*["'][^"']*result__snippet[^"']*["'][^>]*>(.*?)</`)
	ddgLiteClass  = regexp.MustCompile(`(?i)class\s*=\s*['"][^'"]*result-link`)
	ddgLiteHref   = regexp.MustCompile(`(?i)href\s*=\s*['"]([^'"]+)['"]`)
	ddgLiteSnippe = regexp.MustCompile(`(?is)class=['"]result-snippet['"][^>]*>(.*?)</td>`)
	bingResultRe  = regexp.MustCompile(`(?is)<li class="b_algo"[\s\S]*?<h2[^>]*>\s*<a[^>]*href="([^"]+)"[^>]*>(.*?)</a>([\s\S]*?)</li>`)
	bingSnippetRe = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)
)

func isDirectoryURL(rawurl string) bool {
	h := hostKey(rawurl)
	if directoryDomains[h] {
		return true
	}
	for d := range directoryDomains {
		if strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

func isRetailResult(r SearchResult) bool {
	h := hostKey(r.URL)
	if retailHostRe.MatchString(h) {
		return true
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	if nonBusinessPathRe.MatchString(p) {
		return false
	}
	if retailPathRe.MatchString(p) && (strings.Contains(p, "/shop") || strings.Contains(p, "/store") || strings.Contains(p, "/product") || strings.Contains(p, "/collection") || strings.Contains(p, "/catalog")) {
		return true
	}
	return strings.Contains(strings.ToLower(r.Title), "shop") && retailPathRe.MatchString(p)
}

func isNonBusinessResult(r SearchResult) bool {
	if isDirectoryURL(r.URL) {
		return true
	}
	if u, err := url.Parse(r.URL); err == nil {
		p := strings.ToLower(u.Path)
		if nonBusinessPathRe.MatchString(p) {
			return true
		}
		if blogPathRe.MatchString(p) || freeContentPathRe.MatchString(p) {
			return true
		}
	}
	if isRetailResult(r) {
		return false
	}
	if listicleRe.MatchString(r.Title) {
		return true
	}
	if contentTitleRe.MatchString(r.Title) {
		return true
	}
	if freeContentRe.MatchString(r.Title + " " + r.Snippet) {
		return true
	}
	return false
}

func decodeDuckRedirect(href string) string {
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	if u, err := url.Parse(href); err == nil {
		if uddg := u.Query().Get("uddg"); uddg != "" {
			return decodeHTML(uddg)
		}
	}
	return decodeHTML(href)
}

func parseDDGHTML(html string, limit int) []SearchResult {
	var out []SearchResult
	seen := map[string]bool{}
	for _, loc := range ddgAnchorRe.FindAllStringSubmatchIndex(html, -1) {
		if len(out) >= limit {
			break
		}
		attrs := html[loc[2]:loc[3]]
		label := html[loc[4]:loc[5]]
		if !ddgClassRe.MatchString(attrs) {
			continue
		}
		hm := ddgHrefRe.FindStringSubmatch(attrs)
		if hm == nil {
			continue
		}
		href := decodeDuckRedirect(hm[1])
		u, err := url.Parse(href)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		key := strings.TrimRight(u.String(), "/")
		if seen[key] {
			continue
		}
		seen[key] = true
		title := stripTags(label)
		windowEnd := loc[1] + 1500
		if windowEnd > len(html) {
			windowEnd = len(html)
		}
		snippet := ""
		if sm := ddgSnippetRe.FindStringSubmatch(html[loc[0]:windowEnd]); sm != nil {
			snippet = stripTags(sm[1])
		}
		out = append(out, SearchResult{URL: u.String(), Title: title, Snippet: snippet})
	}
	return out
}

func parseDDGLite(html string, limit int) []SearchResult {
	var out []SearchResult
	seen := map[string]bool{}
	for _, loc := range ddgAnchorRe.FindAllStringSubmatchIndex(html, -1) {
		if len(out) >= limit {
			break
		}
		attrs := html[loc[2]:loc[3]]
		label := html[loc[4]:loc[5]]
		if !ddgLiteClass.MatchString(attrs) {
			continue
		}
		hm := ddgLiteHref.FindStringSubmatch(attrs)
		if hm == nil {
			continue
		}
		href := decodeDuckRedirect(hm[1])
		u, err := url.Parse(href)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		key := strings.TrimRight(u.String(), "/")
		if seen[key] {
			continue
		}
		seen[key] = true
		windowEnd := loc[1] + 1500
		if windowEnd > len(html) {
			windowEnd = len(html)
		}
		snippet := ""
		if sm := ddgLiteSnippe.FindStringSubmatch(html[loc[1]:windowEnd]); sm != nil {
			snippet = stripTags(sm[1])
		}
		out = append(out, SearchResult{URL: u.String(), Title: stripTags(label), Snippet: snippet})
	}
	return out
}

func decodeBingURL(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return href
	}
	enc := u.Query().Get("u")
	if strings.HasPrefix(enc, "a1") {
		raw := enc[2:]
		if b, err := base64.RawURLEncoding.DecodeString(raw); err == nil && strings.HasPrefix(string(b), "http") {
			return string(b)
		}
		if b, err := base64.URLEncoding.DecodeString(enc[2:]); err == nil && strings.HasPrefix(string(b), "http") {
			return string(b)
		}
	}
	return href
}

func parseBingWeb(html string, limit int) []SearchResult {
	var out []SearchResult
	seen := map[string]bool{}
	for _, m := range bingResultRe.FindAllStringSubmatch(html, -1) {
		if len(out) >= limit {
			break
		}
		href := decodeBingURL(decodeHTML(m[1]))
		u, err := url.Parse(href)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		if strings.Contains(u.Hostname(), "bing.com") || strings.Contains(u.Hostname(), "microsoft.com") {
			continue
		}
		key := strings.TrimRight(u.String(), "/")
		if seen[key] {
			continue
		}
		seen[key] = true
		snippet := ""
		if sm := bingSnippetRe.FindStringSubmatch(m[3]); sm != nil {
			snippet = stripTags(sm[1])
		}
		out = append(out, SearchResult{URL: u.String(), Title: stripTags(m[2]), Snippet: snippet})
	}
	return out
}

func searchWeb(query string, limit int, timeout time.Duration) ([]SearchResult, error) {
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	enc := url.QueryEscape(query)
	engines := []struct {
		name  string
		url   string
		parse func(string, int) []SearchResult
		check func(string) bool
	}{
		{
			name:  "ddg-html",
			url:   "https://html.duckduckgo.com/html/?q=" + enc,
			parse: parseDDGHTML,
			check: func(h string) bool { return strings.Contains(h, "result__a") },
		},
		{
			name:  "ddg-lite",
			url:   "https://lite.duckduckgo.com/lite/?q=" + enc,
			parse: parseDDGLite,
			check: func(h string) bool { return strings.Contains(h, "result-link") },
		},
		{
			name:  "bing-web",
			url:   fmt.Sprintf("https://www.bing.com/search?setlang=en&count=%d&q=%s", maxInt(10, minInt(30, limit)), enc),
			parse: parseBingWeb,
			check: func(h string) bool { return strings.Contains(h, "b_algo") },
		},
	}
	lastErr := "search failed"
	for _, e := range engines {
		if value, blocked := blockedEngines.Load(e.name); blocked {
			if until, ok := value.(time.Time); ok && time.Now().Before(until) {
				continue
			}
			blockedEngines.Delete(e.name)
		}
		_, _, html, err := fetchText(e.url, timeout, nil)
		if err != nil || !e.check(html) {
			if err != nil {
				lastErr = e.name + ": " + err.Error()
			} else {
				// Cache explicit challenges briefly; an empty query result is not a block.
				lastErr = e.name + ": blocked/empty response"
				if low := strings.ToLower(html); strings.Contains(low, "captcha") || strings.Contains(low, "anomaly.js") || strings.Contains(low, "unusual traffic") {
					blockedEngines.Store(e.name, time.Now().Add(5*time.Minute))
				}
			}
			continue
		}
		res := e.parse(html, limit)
		if len(res) > 0 {
			return res, nil
		}
		lastErr = e.name + ": no parseable results"
	}
	return nil, fmt.Errorf("%s", lastErr)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func buyerResultScore(result SearchResult) int {
	score := 0
	if isRetailResult(result) {
		score += 3
	}
	text := strings.ToLower(result.Title + " " + result.Snippet)
	for _, term := range []string{"publisher", "manufacturer", "wholesale supplier", "vendor directory"} {
		if strings.Contains(text, term) {
			score -= 4
		}
	}
	return score
}
