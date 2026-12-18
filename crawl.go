package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Link struct {
	URL  string
	Text string
}

type BusinessInfo struct {
	Name        string
	Description string
	Category    string
	Phone       string
	Address     string
	City        string
	Country     string
	Socials     map[string]string
}

type CrawlOpts struct {
	Timeout       time.Duration
	MaxPages      int
	DelayMs       int
	Concurrency   int
	Probe         bool
	Sitemap       bool
	JS            bool
	RespectRobots bool
	Reader        bool // use r.jina.ai text proxy when a site blocks direct requests
}

type SiteResult struct {
	Host         string
	Pages        []Page
	PagesFetched int
	Skipped      int
	LastErr      string
}

var errRobotsBlocked = errors.New("blocked by robots.txt")

var skipExtRe = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|svg|ico|bmp|avif|pdf|zip|rar|7z|gz|tar|mp4|mp3|wav|ogg|webm|mov|avi|css|js|mjs|map|woff2?|ttf|eot|otf|xlsx?|docx?|pptx?|csv|exe|dmg|iso|xml|txt|json|webmanifest|rss|atom)(\?|#|$)`)

var contactWords = []string{
	"contact", "contact-us", "contactus", "contactez", "nous-contacter", "kontakt",
	"contacto", "contatti", "contate", "sobre", "about", "about-us", "aboutus", "a-propos",
	"qui-sommes-nous", "impressum", "imprint", "mentions-legales", "legal-notice",
	"legal", "privacy", "confidentialite", "team", "our-team", "notre-equipe", "equipe",
	"staff", "leadership", "management", "direction", "people", "founders", "careers",
	"jobs", "recrutement", "support", "help", "helpdesk", "faq", "sales", "commercial",
	"partners", "press", "presse", "medias", "media", "journalistes", "investors",
	"investisseurs", "affiliates", "sav", "service-client", "assistance", "reach-us",
	"get-in-touch", "devenir-client", "nos-agences", "agences", "bureaux", "offices",
	"locations", "filiales", "subsidiaries", "rejoignez-nous", "travailler-avec-nous",
	"work-with-us", "pricing", "devis", "quote", "nos-services", "services",
	"meet-the-team", "our-people", "who-we-are", "quienes-somos", "nosotros", "chi-siamo",
	"quem-somos", "uber-uns", "team-member", "staff-member", "management-team", "our-story",
	"notre-histoire", "histoire", "company", "entreprise", "directeur", "owner", "founder",
	"auteurs", "autor", "redaktion", "impressum", "anfahrt", "kontaktformular",
	"author", "authors", "auteur", "auteures", "people", "team-members", "partners",
}

var commonPaths = []string{
	"/contact", "/contact-us", "/contact-us/", "/contactus", "/contact.html",
	"/about", "/about-us", "/about/", "/about-us/", "/team", "/team/", "/our-team",
	"/our-team/", "/meet-the-team", "/people", "/staff", "/leadership", "/management",
	"/company", "/who-we-are", "/our-story", "/about/team",
	"/about-us/team", "/company/team", "/team-members", "/meet-our-team",
	"/people/", "/staff/", "/leadership-team", "/authors", "/author",
	"/press", "/press-kit", "/media-kit",
	"/imprint", "/impressum", "/legal-notice", "/mentions-legales",
	"/politique-de-confidentialite", "/privacy-policy", "/qui-sommes-nous", "/a-propos",
	"/notre-equipe", "/nos-agences", "/contactez-nous", "/nous-contacter",
	"/kontakt", "/contacto", "/contatti", "/quienes-somos", "/nosotros", "/chi-siamo",
	"/quem-somos", "/devis", "/quote", "/pricing", "/tarifs",
	"/.well-known/security.txt",
	"/contact/", "/contact.html", "/contact.php", "/contact-us.html",
	"/about.html", "/about-us.html", "/about-us/", "/company/contact",
	"/team.html", "/about/team/", "/about-us/team/", "/company/team/",
	"/our-team/", "/team-members/", "/leadership/", "/management/", "/staff/",
	"/people/", "/auteurs/", "/author/", "/redaction", "/redaction/",
	"/impressum.html", "/mentions-legales.html", "/legal/", "/privacy/",
	"/careers/", "/jobs/", "/equipe/", "/notre-equipe/", "/nos-equipes",
	"/kontakt.html", "/contacto/", "/contatti/", "/quienes-somos/",
	"/nosotros/", "/quem-somos/", "/chi-siamo/",
	// Author/people archives and press/contact variants that often hold
	// bylines and personal addresses.
	"/blog/authors", "/authors/", "/author/admin", "/guest-authors",
	"/reviews", "/testimonials", "/partners", "/suppliers", "/distributors",
	"/wholesale", "/contact-us/contact", "/contact-us/team",
	"/en/contact", "/en/about", "/en/team", "/fr/contact", "/de/kontakt",
	"/es/contacto", "/it/contatti", "/nl/contact", "/pt/contato",
}

var trackingParams = map[string]bool{
	"fbclid": true, "gclid": true, "msclkid": true, "yclid": true, "mc_cid": true,
	"mc_eid": true, "utm_source": true, "utm_medium": true, "utm_campaign": true,
	"utm_term": true, "utm_content": true, "utm_id": true, "_ga": true, "ref": true,
}

var assetPathRe = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|svg|ico|bmp|avif|pdf|zip|rar|7z|gz|tar|mp4|mp3|wav|ogg|webm|mov|avi|css|js|mjs|map|woff2?|ttf|eot|otf|xlsx?|docx?|pptx?|csv|exe|dmg|iso|xml|txt|json|webmanifest|rss|atom)(\?|#|$)`)

// normalizeURLLoose folds together the same page reached with different
// spellings (trailing slash, tracking query params, host case) so the crawl
// budget is not spent fetching the same page three times.
func normalizeURLLoose(rawurl string) string {
	u, err := url.Parse(rawurl)
	if err != nil {
		return rawurl
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	u.RawFragment = ""
	if u.Path != "/" {
		u.Path = strings.TrimRight(u.Path, "/")
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if trackingParams[strings.ToLower(k)] {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func isContentPage(rawurl string) bool {
	u, err := url.Parse(rawurl)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	if assetPathRe.MatchString(p) {
		return false
	}
	for _, bad := range []string{"/wp-json/", "/wp-admin/", "/cdn-cgi/", "/xmlrpc.php", "/feed/", "/wp-login"} {
		if strings.Contains(p, bad) {
			return false
		}
	}
	if strings.Contains(strings.ToLower(u.RawQuery), "replytocom=") {
		return false
	}
	return true
}

var negPriorityRe = regexp.MustCompile(`(?i)/tag/|/category/|/page/\d|\?page=|\?p=|/wp-content/|/feed\b`)
var contactBoostRe = regexp.MustCompile(`(?i)/contact\b|/about\b|/team\b|/kontakt\b|/impressum\b|/author\b|/auteur\b|/staff\b|/people\b`)
var anchorRe = regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*["']?([^"'\s>]+)["']?[^>]*>(.*?)</a>`)
var scriptSrcRe = regexp.MustCompile(`(?i)<script\b[^>]*src\s*=\s*["']([^"']+\.js(?:\?[^"']*)?)["']`)
var locRe = regexp.MustCompile(`(?is)<loc>\s*([^<\s]+)\s*</loc>`)
var sitemapIndexRe = regexp.MustCompile(`(?i)<sitemapindex\b`)
var metaTagRe = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
var attrRe = regexp.MustCompile(`(?is)([a-z0-9_:\-]+)\s*=\s*["']([^"']*)["']`)
var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
var h1Re = regexp.MustCompile(`(?is)<h1[^>]*>(.*?)</h1>`)
var ldScriptRe = regexp.MustCompile(`(?is)<script\b[^>]*type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>`)
var telHrefRe = regexp.MustCompile(`(?i)href\s*=\s*["']tel:([^"']+)["']`)
var titleSplitRe = regexp.MustCompile(`\s+[-|–—·]\s+`)
var orgLDTypeRe = regexp.MustCompile(`(?i)Organization|LocalBusiness|Store|Corporation|Restaurant|ProfessionalService|BookStore`)
var genericLDTypes = map[string]bool{
	"Organization": true, "LocalBusiness": true, "Corporation": true, "Store": true,
	"Thing": true, "OnlineBusiness": true, "WebSite": true, "Place": true,
}
var socialPatterns = map[string]*regexp.Regexp{
	"linkedin":  regexp.MustCompile(`(?i)https?://(?:[a-z0-9-]+\.)*linkedin\.com/(?:company|in|school)/[^"'\s<)]+`),
	"facebook":  regexp.MustCompile(`(?i)https?://(?:[a-z0-9-]+\.)*facebook\.com/[^"'\s<)]+`),
	"instagram": regexp.MustCompile(`(?i)https?://(?:[a-z0-9-]+\.)*instagram\.com/[^"'\s<)]+`),
	"x":         regexp.MustCompile(`(?i)https?://(?:[a-z0-9-]+\.)*(?:twitter|x)\.com/[^"'\s<)]+`),
	"youtube":   regexp.MustCompile(`(?i)https?://(?:[a-z0-9-]+\.)*youtube\.com/(?:c/|channel/|@)?[^"'\s<)]+`),
}

func linkPriority(linkURL, text string) int {
	hay := strings.ToLower(linkURL + " " + text)
	score := 0
	for _, kw := range contactWords {
		if strings.Contains(hay, kw) {
			if len(kw) > 5 {
				score += 8
			} else {
				score += 5
			}
		}
	}
	if contactBoostRe.MatchString(hay) {
		score += 25
	}
	if negPriorityRe.MatchString(hay) {
		score -= 40
	}
	// Language-switcher duplicates (/fr/contact, /de/kontakt, ...) are cheap
	// but eat the page budget; keep the canonical page first.
	if localePrefixRe.MatchString(strings.ToLower(linkURL)) {
		score -= 35
	}
	return score
}

func extractLinks(html, baseURL string) []Link {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}
	var out []Link
	for _, m := range anchorRe.FindAllStringSubmatch(html, -1) {
		href := strings.TrimSpace(decodeHTML(m[1]))
		if href == "" {
			continue
		}
		low := strings.ToLower(href)
		if strings.HasPrefix(low, "mailto:") || strings.HasPrefix(low, "tel:") ||
			strings.HasPrefix(low, "javascript:") || strings.HasPrefix(low, "#") ||
			strings.HasPrefix(low, "data:") || strings.HasPrefix(low, "sms:") || strings.HasPrefix(low, "whatsapp:") {
			continue
		}
		abs, err := base.Parse(href)
		if err != nil {
			continue
		}
		if abs.Scheme != "http" && abs.Scheme != "https" {
			continue
		}
		if skipExtRe.MatchString(abs.Path + "?" + abs.RawQuery) {
			continue
		}
		abs.Fragment = ""
		text := stripTags(m[2])
		out = append(out, Link{URL: abs.String(), Text: text})
	}
	return out
}

func robotsAllows(robotsTxt, pathname string) bool {
	if robotsTxt == "" {
		return true
	}
	inStar := false
	var disallows []string
	for _, raw := range strings.Split(robotsTxt, "\n") {
		line := strings.TrimSpace(raw)
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "user-agent:") {
			inStar = strings.Contains(low, "*")
		} else if inStar && strings.HasPrefix(low, "disallow:") {
			p := strings.TrimSpace(line[strings.Index(line, ":")+1:])
			if p != "" {
				disallows = append(disallows, p)
			}
		}
	}
	for _, d := range disallows {
		if d == "/" {
			return false
		}
		if strings.HasPrefix(pathname, d) {
			return false
		}
	}
	return true
}

// fetchSitemapDoc fetches one sitemap and returns page URLs plus any child
// sitemaps listed by a <sitemapindex>. A sitemap is never treated as a content
// page: it is only used to discover real HTML pages.
func fetchSitemapDoc(rawurl string, timeout time.Duration) (pages []string, children []string, ok bool) {
	status, _, body, err := fetchText(rawurl, timeout, nil)
	if err != nil || status >= 400 || body == "" {
		return nil, nil, false
	}
	if !strings.Contains(body, "<loc>") {
		return nil, nil, false
	}
	isIndex := sitemapIndexRe.MatchString(body)
	for _, m := range locRe.FindAllStringSubmatch(body, -1) {
		u := strings.TrimSpace(decodeHTML(m[1]))
		if u == "" {
			continue
		}
		if isIndex {
			children = append(children, u)
		} else {
			pages = append(pages, u)
		}
	}
	return pages, children, true
}

func preferredSitemapChild(rawurl string) bool {
	low := strings.ToLower(rawurl)
	// Author sitemaps list people pages and are among the best sources for
	// personal addresses, so they are kept.
	for _, bad := range []string{"category", "tag", "attachment", "testimonial", "video", "review", "portfolio"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	return true
}

var localePrefixRe = regexp.MustCompile(`^/(?:[a-z]{2}|[a-z]{2}-[a-z]{2})/`)

// sitemapPenalty deprioritises locale duplicates (e.g. /fr/contact) so the
// crawl budget goes to the canonical page first.
func sitemapPenalty(rawurl string) int {
	u, err := url.Parse(rawurl)
	if err != nil {
		return 0
	}
	if localePrefixRe.MatchString(strings.ToLower(u.Path)) {
		return 35
	}
	return 0
}

// discoverSitemapURLs walks robots.txt Sitemap entries and the common sitemap
// locations, following one level of sitemap index. Fetches run in parallel and
// are hard-bounded so a huge sitemap cannot stall a crawl.
func discoverSitemapURLs(seed *url.URL, timeout time.Duration) []string {
	origin := seed.Scheme + "://" + seed.Host
	seen := map[string]bool{}
	var roots []string
	addRoot := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] || len(roots) >= 4 {
			return
		}
		seen[u] = true
		roots = append(roots, u)
	}
	if _, _, body, err := fetchText(origin+"/robots.txt", minDuration(timeout, 8*time.Second), nil); err == nil {
		for _, line := range strings.Split(body, "\n") {
			l := strings.TrimSpace(line)
			if strings.HasPrefix(strings.ToLower(l), "sitemap:") {
				addRoot(strings.TrimSpace(l[len("sitemap:"):]))
			}
		}
	}
	for _, p := range []string{"/sitemap.xml", "/sitemap_index.xml", "/sitemap-index.xml", "/wp-sitemap.xml"} {
		addRoot(origin + p)
	}

	smTimeout := minDuration(timeout, 10*time.Second)
	type smResult struct {
		pages    []string
		children []string
	}
	results := make([]smResult, len(roots))
	var wg sync.WaitGroup
	for i, root := range roots {
		wg.Add(1)
		go func(i int, root string) {
			defer wg.Done()
			pages, children, ok := fetchSitemapDoc(root, smTimeout)
			if ok {
				results[i] = smResult{pages: pages, children: children}
			}
		}(i, root)
	}
	wg.Wait()

	var out []string
	seenURL := map[string]bool{}
	push := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seenURL[u] || len(out) >= 400 {
			return
		}
		seenURL[u] = true
		out = append(out, u)
	}
	var childList []string
	seenChild := map[string]bool{}
	for _, r := range results {
		for _, u := range r.pages {
			push(u)
		}
		for _, c := range r.children {
			if !preferredSitemapChild(c) || seenChild[c] || len(childList) >= 6 {
				continue
			}
			seenChild[c] = true
			childList = append(childList, c)
		}
	}
	childResults := make([][]string, len(childList))
	var cwg sync.WaitGroup
	for i, child := range childList {
		cwg.Add(1)
		go func(i int, child string) {
			defer cwg.Done()
			pages, _, ok := fetchSitemapDoc(child, smTimeout)
			if ok {
				childResults[i] = pages
			}
		}(i, child)
	}
	cwg.Wait()
	for _, pages := range childResults {
		for _, u := range pages {
			push(u)
		}
	}
	return out
}

type queueItem struct {
	url      string
	priority int
}

func fetchReader(rawurl string, timeout time.Duration) (int, string, error) {
	t := timeout
	if t < 25*time.Second {
		t = 25 * time.Second
	}
	status, _, body, err := fetchText("https://r.jina.ai/"+rawurl, t, map[string]string{"Accept": "text/plain"})
	if err != nil {
		return status, "", err
	}
	if strings.TrimSpace(body) == "" {
		return status, "", fmt.Errorf("empty reader response")
	}
	return status, body, nil
}

func crawlSite(seedInput string, opts CrawlOpts) (*SiteResult, error) {
	seed, err := normalizeSeed(seedInput)
	if err != nil {
		return nil, err
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	if opts.MaxPages <= 0 {
		opts.MaxPages = 14
	}
	concurrency := opts.Concurrency
	if concurrency < 1 {
		concurrency = 5
	}
	if concurrency > 8 {
		concurrency = 8
	}
	seedURL := normalizeURLLoose(seed.String())

	robotsTxt := ""
	if opts.RespectRobots {
		_, _, body, err := fetchText(seed.Scheme+"://"+seed.Host+"/robots.txt", opts.Timeout, nil)
		if err == nil {
			robotsTxt = body
		}
	}

	queue := []queueItem{}
	queued := map[string]bool{}
	visited := map[string]bool{}
	fetchedFinal := map[string]bool{}
	jsSeen := map[string]bool{}

	enqueue := func(rawurl string, priority int) {
		final := normalizeURLLoose(rawurl)
		u, err := url.Parse(final)
		if err != nil || final == "" {
			return
		}
		if visited[final] {
			return
		}
		if queued[final] {
			for i := range queue {
				if queue[i].url == final && priority > queue[i].priority {
					queue[i].priority = priority
				}
			}
			return
		}
		if !strings.HasPrefix(u.Scheme, "http") || !isSameSite(final, seed.String()) {
			return
		}
		if !isContentPage(final) {
			return
		}
		if len(queue) > 700 && priority < 20 {
			return
		}
		queued[final] = true
		queue = append(queue, queueItem{url: final, priority: priority})
	}

	enqueue(seed.String(), 1000)
	if seed.Path != "" && seed.Path != "/" {
		enqueue(seed.Scheme+"://"+seed.Host+"/", 900)
	}
	if opts.Sitemap {
		for _, u := range discoverSitemapURLs(seed, opts.Timeout) {
			au, err := url.Parse(u)
			if err != nil || au.Host == "" || !isSameSite(u, seed.String()) {
				continue
			}
			base := linkPriority(u, "")
			p := 10 + base
			if base >= 25 {
				p = 50 + (base - 25)
			}
			p -= sitemapPenalty(u)
			if p < 1 {
				p = 1
			}
			enqueue(u, p)
		}
	}
	if opts.Probe {
		origin := seed.Scheme + "://" + seed.Host
		for _, p := range commonPaths {
			// Prefer published contact links over guessed paths.
			enqueue(origin+p, 18)
		}
	}

	pages := []Page{}
	requestsMade := 0
	skipped := 0
	fetchedPages := 0
	lastErr := ""
	var readerCalls int32
	maxRequests := minInt(72, opts.MaxPages*3+12)

	for len(queue) > 0 && requestsMade < maxRequests && fetchedPages < opts.MaxPages && !isCancelled() {
		sort.SliceStable(queue, func(i, j int) bool { return queue[i].priority > queue[j].priority })
		batchSize := concurrency
		if remaining := opts.MaxPages - fetchedPages; remaining < batchSize {
			batchSize = remaining
		}
		// Fetch the seed alone first so published contact links discovered on it
		// can outrank guessed probe paths before the page budget is spent.
		if fetchedPages == 0 && len(queue) > 0 && queue[0].priority >= 1000 {
			batchSize = 1
		}
		if fetchedPages == 0 && requestsMade >= 12 {
			break
		}
		batch := make([]queueItem, 0, batchSize)
		for len(batch) < batchSize && len(queue) > 0 && requestsMade < maxRequests {
			it := queue[0]
			queue = queue[1:]
			queued[it.url] = false
			if visited[it.url] || fetchedFinal[it.url] {
				continue
			}
			visited[it.url] = true
			batch = append(batch, it)
			requestsMade++
		}
		if len(batch) == 0 {
			continue
		}
		type fetchRes struct {
			it       queueItem
			ok       bool
			blocked  bool
			finalURL string
			html     string
			err      string
		}
		results := make([]fetchRes, len(batch))
		var wg sync.WaitGroup
		for i, it := range batch {
			wg.Add(1)
			go func(i int, it queueItem) {
				defer wg.Done()
				u, err := url.Parse(it.url)
				pathname := "/"
				if err == nil && u.Path != "" {
					pathname = u.Path
				}
				if opts.RespectRobots && robotsTxt != "" && !robotsAllows(robotsTxt, pathname) {
					results[i] = fetchRes{it: it, blocked: true}
					return
				}
				status, finalURL, body, ferr := fetchText(it.url, opts.Timeout, nil)
				if ferr != nil || body == "" {
					// Blocked/timed-out sites: fall back to the text proxy, but
					// only for the seed and high-priority contact pages so the
					// extra latency stays bounded.
					if opts.Reader && status != 404 && status != 410 && (it.url == seedURL || it.priority >= 70) && atomic.AddInt32(&readerCalls, 1) <= 2 {
						if _, rbody, rerr := fetchReader(it.url, opts.Timeout); rerr == nil && rbody != "" {
							results[i] = fetchRes{it: it, ok: true, finalURL: it.url, html: rbody}
							return
						}
					}
					results[i] = fetchRes{it: it, err: fetchErrText(status, ferr)}
					return
				}
				if finalURL == "" {
					finalURL = it.url
				}
				results[i] = fetchRes{it: it, ok: true, finalURL: finalURL, html: body}
			}(i, it)
		}
		wg.Wait()

		remaining := opts.MaxPages - fetchedPages
		for _, r := range results {
			if r.blocked {
				skipped++
				continue
			}
			if !r.ok {
				if r.err != "" && lastErr == "" {
					lastErr = r.it.url + ": " + r.err
				}
				if r.it.url == seedURL && seed.Scheme == "https" {
					alt := *seed
					alt.Scheme = "http"
					enqueue(alt.String(), r.it.priority)
				}
				continue
			}
			finalKey := normalizeURLLoose(r.finalURL)
			if fetchedFinal[finalKey] || remaining <= 0 {
				continue
			}
			fetchedFinal[finalKey] = true
			remaining--
			pages = append(pages, Page{URL: r.finalURL, HTML: r.html})
			fetchedPages++

			for _, l := range extractLinks(r.html, r.finalURL) {
				if !isSameSite(l.URL, seed.String()) {
					continue
				}
				p := linkPriority(l.URL, l.Text)
				if p <= 0 {
					p = 1
				}
				priority := 10 + p
				if p >= 25 {
					priority = 70 + p
				}
				enqueue(l.URL, priority)
			}

			if opts.JS && fetchedPages <= 6 {
				matches := scriptSrcRe.FindAllStringSubmatch(r.html, -1)
				base, _ := url.Parse(r.finalURL)
				var jsURLs []string
				for _, m := range matches {
					if len(jsURLs) >= 4 {
						break
					}
					ju, err := base.Parse(decodeHTML(m[1]))
					if err != nil || !isSameSite(ju.String(), seed.String()) {
						continue
					}
					key := normalizeURLLoose(ju.String())
					if jsSeen[key] {
						continue
					}
					jsSeen[key] = true
					jsURLs = append(jsURLs, ju.String())
				}
				if len(jsURLs) > 0 {
					jsPages := make([]*Page, len(jsURLs))
					var jwg sync.WaitGroup
					for ji, ju := range jsURLs {
						jwg.Add(1)
						go func(ji int, ju string) {
							defer jwg.Done()
							t := opts.Timeout
							if t > 8*time.Second {
								t = 8 * time.Second
							}
							st, _, body, err := fetchText(ju, t, nil)
							if err == nil && st < 400 && body != "" {
								jsPages[ji] = &Page{URL: ju, HTML: body, IsAsset: true}
							}
						}(ji, ju)
					}
					jwg.Wait()
					for _, jp := range jsPages {
						if jp != nil {
							pages = append(pages, *jp)
						}
					}
				}
			}
		}
		if opts.DelayMs > 0 && !waitContext(runContext, time.Duration(opts.DelayMs)*time.Millisecond) {
			break
		}
	}

	return &SiteResult{
		Host:         hostKey(seed.String()),
		Pages:        pages,
		PagesFetched: fetchedPages,
		Skipped:      skipped,
		LastErr:      lastErr,
	}, nil
}

func fetchErrText(status int, err error) string {
	if err != nil {
		if status > 0 {
			return fmt.Sprintf("HTTP %d (%v)", status, err)
		}
		return err.Error()
	}
	if status > 0 {
		return fmt.Sprintf("HTTP %d", status)
	}
	return "empty response"
}

func metaContent(html, prop string) string {
	for _, tag := range metaTagRe.FindAllString(html, -1) {
		attrs := map[string]string{}
		for _, am := range attrRe.FindAllStringSubmatch(tag, -1) {
			attrs[strings.ToLower(am[1])] = decodeHTML(am[2])
		}
		name := attrs["property"]
		if name == "" {
			name = attrs["name"]
		}
		if strings.EqualFold(name, prop) {
			return strings.TrimSpace(attrs["content"])
		}
	}
	return ""
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n]))
}

func cleanSocialURL(raw string) string {
	u := raw
	for _, sep := range []string{"&quot;", "&#", "\"", "'", "<", ">", "\\", " "} {
		if idx := strings.Index(u, sep); idx >= 0 {
			u = u[:idx]
		}
	}
	u = strings.TrimRight(u, "),.;")
	return u
}

func extractBusinessInfo(html string) BusinessInfo {
	info := BusinessInfo{Socials: map[string]string{}}
	ogSite := metaContent(html, "og:site_name")
	info.Description = firstNonEmpty(metaContent(html, "og:description"), metaContent(html, "description"))
	titleText := ""
	if m := titleRe.FindStringSubmatch(html); len(m) > 1 {
		titleText = stripTags(m[1])
	}
	h1Text := ""
	if m := h1Re.FindStringSubmatch(html); len(m) > 1 {
		h1Text = stripTags(m[1])
	}
	name := ogSite
	if name == "" && titleText != "" {
		name = strings.TrimSpace(titleSplitRe.Split(titleText, -1)[0])
	}
	if name == "" {
		name = h1Text
	}
	info.Name = truncateRunes(strings.TrimSpace(name), 120)

	for _, m := range ldScriptRe.FindAllStringSubmatch(html, -1) {
		var data any
		if err := json.Unmarshal([]byte(strings.TrimSpace(m[1])), &data); err != nil {
			continue
		}
		walkJSONLD(data, func(node map[string]any) {
			tStr := ""
			switch tv := node["@type"].(type) {
			case string:
				tStr = tv
			case []any:
				for _, x := range tv {
					if s, ok := x.(string); ok {
						tStr += " " + s
					}
				}
			}
			if !orgLDTypeRe.MatchString(tStr) {
				return
			}
			if info.Category == "" {
				for _, token := range strings.Fields(tStr) {
					if !genericLDTypes[token] {
						info.Category = truncateRunes(token, 60)
						break
					}
				}
			}
			if n, ok := node["name"].(string); ok && strings.TrimSpace(n) != "" {
				if info.Name == "" || len(info.Name) < 8 {
					info.Name = truncateRunes(strings.TrimSpace(n), 120)
				}
			}
			if d, ok := node["description"].(string); ok && info.Description == "" {
				info.Description = truncateRunes(strings.TrimSpace(d), 240)
			}
			if phone, ok := node["telephone"].(string); ok && info.Phone == "" && strings.TrimSpace(phone) != "" {
				info.Phone = strings.TrimSpace(phone)
			}
			if info.Address == "" {
				switch av := node["address"].(type) {
				case string:
					info.Address = strings.TrimSpace(av)
				case map[string]any:
					var parts []string
					add := func(k string) {
						if s, ok := av[k].(string); ok && strings.TrimSpace(s) != "" {
							parts = append(parts, strings.TrimSpace(s))
						}
					}
					add("streetAddress")
					add("postalCode")
					city, _ := av["addressLocality"].(string)
					add("addressLocality")
					add("addressRegion")
					country, _ := av["addressCountry"].(string)
					add("addressCountry")
					info.Address = strings.Join(parts, ", ")
					if city != "" {
						info.City = city
					}
					if country != "" {
						info.Country = country
					}
				}
			}
		})
	}

	if info.Phone == "" {
		if m := telHrefRe.FindStringSubmatch(html); len(m) > 1 {
			info.Phone = strings.TrimSpace(decodeHTML(m[1]))
		}
	}

	for k, re := range socialPatterns {
		if m := re.FindString(html); m != "" {
			u := cleanSocialURL(m)
			if len(u) > 10 && len(u) < 200 {
				info.Socials[k] = u
			}
		}
	}
	return info
}

func mergeBusinessInfo(biz *Business, info BusinessInfo) {
	if info.Name != "" && biz.Name == "" {
		biz.Name = info.Name
	}
	if info.Description != "" && biz.Description == "" {
		biz.Description = info.Description
	}
	if info.Category != "" && biz.Category == "" {
		biz.Category = info.Category
	}
	if info.Phone != "" && biz.Phone == "" {
		biz.Phone = info.Phone
	}
	if info.Address != "" && biz.Address == "" {
		biz.Address = info.Address
		if info.City != "" {
			biz.City = info.City
		}
		if info.Country != "" {
			biz.Country = info.Country
		}
	}
	if biz.Socials == nil {
		biz.Socials = map[string]string{}
	}
	for k, v := range info.Socials {
		if biz.Socials[k] == "" {
			biz.Socials[k] = v
		}
	}
}
