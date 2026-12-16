package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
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
}

type SiteResult struct {
	Host         string
	Pages        []Page
	PagesFetched int
	Skipped      int
}

var errRobotsBlocked = errors.New("blocked by robots.txt")

var skipExtRe = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|svg|ico|bmp|avif|pdf|zip|rar|7z|gz|tar|mp4|mp3|wav|ogg|webm|mov|avi|css|js|mjs|woff2?|ttf|eot|otf|xlsx?|docx?|pptx?|csv|exe|dmg|iso)(\?|#|$)`)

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
}

var commonPaths = []string{
	"/contact", "/contact-us", "/contactus", "/contact.html",
	"/about", "/about-us", "/team", "/our-team", "/people",
	"/imprint", "/impressum", "/legal-notice", "/mentions-legales",
	"/politique-de-confidentialite", "/qui-sommes-nous", "/a-propos",
	"/notre-equipe", "/nos-agences", "/contactez-nous", "/nous-contacter",
	"/sitemap.xml", "/robots.txt",
}

var negPriorityRe = regexp.MustCompile(`(?i)/tag/|/category/|/author/|/page/\d|\?page=|\?p=|/wp-content/|/feed\b`)
var contactBoostRe = regexp.MustCompile(`(?i)/contact\b|/about\b|/team\b|/kontakt\b|/impressum\b`)
var anchorRe = regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*["']?([^"'\s>]+)["']?[^>]*>(.*?)</a>`)
var scriptSrcRe = regexp.MustCompile(`(?i)<script\b[^>]*src\s*=\s*["']([^"']+\.js(?:\?[^"']*)?)["']`)
var locRe = regexp.MustCompile(`(?is)<loc>\s*([^<\s]+)\s*</loc>`)
var metaTagRe = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
var attrRe = regexp.MustCompile(`(?is)([a-z0-9_:\-]+)\s*=\s*["']([^"']*)["']`)
var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
var h1Re = regexp.MustCompile(`(?is)<h1[^>]*>(.*?)</h1>`)
var ldScriptRe = regexp.MustCompile(`(?is)<script\b[^>]*type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>`)
var telHrefRe = regexp.MustCompile(`(?i)href\s*=\s*["']tel:([^"']+)["']`)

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

func discoverSitemap(seed *url.URL, timeout time.Duration) []string {
	origin := seed.Scheme + "://" + seed.Host
	var urls []string
	for _, path := range []string{"/sitemap.xml"} {
		_, _, body, err := fetchText(origin+path, timeout, nil)
		if err != nil || body == "" {
			continue
		}
		for _, m := range locRe.FindAllStringSubmatch(body, -1) {
			u := strings.TrimSpace(decodeHTML(m[1]))
			if u == "" {
				continue
			}
			abs, err := url.Parse(u)
			if err == nil && abs.Host != "" && abs.Host != seed.Host {
				continue
			}
			urls = append(urls, u)
		}
	}
	return urls
}

type queueItem struct {
	url      string
	priority int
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

	enqueue := func(rawurl string, priority int) {
		u, err := url.Parse(rawurl)
		if err != nil {
			return
		}
		u.Fragment = ""
		u.RawFragment = ""
		final := u.String()
		if visited[final] || queued[final] {
			return
		}
		if !strings.HasPrefix(u.Scheme, "http") || !isSameSite(final, seed.String()) {
			return
		}
		if skipExtRe.MatchString(u.Path + "?" + u.RawQuery) {
			return
		}
		queued[final] = true
		queue = append(queue, queueItem{url: final, priority: priority})
	}

	enqueue(seed.String(), 1000)
	if opts.Sitemap {
		for _, u := range discoverSitemap(seed, opts.Timeout) {
			enqueue(u, 40+linkPriority(u, ""))
		}
	}
	if opts.Probe {
		origin := seed.Scheme + "://" + seed.Host
		for _, p := range commonPaths {
			enqueue(origin+p, 30)
		}
	}

	pages := []Page{}
	requestsMade := 0
	skipped := 0
	maxRequests := opts.MaxPages*4 + 60
	countFetched := func() int {
		n := 0
		for _, p := range pages {
			if !p.IsAsset {
				n++
			}
		}
		return n
	}

	for len(queue) > 0 && requestsMade < maxRequests && countFetched() < opts.MaxPages {
		sort.SliceStable(queue, func(i, j int) bool { return queue[i].priority > queue[j].priority })
		batch := make([]queueItem, 0, concurrency)
		for len(batch) < concurrency && len(queue) > 0 && requestsMade < maxRequests {
			it := queue[0]
			queue = queue[1:]
			queued[it.url] = false
			if visited[it.url] {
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
				_, finalURL, body, err := fetchText(it.url, opts.Timeout, nil)
				if err != nil || body == "" {
					results[i] = fetchRes{it: it}
					return
				}
				if finalURL == "" {
					finalURL = it.url
				}
				results[i] = fetchRes{it: it, ok: true, finalURL: finalURL, html: body}
			}(i, it)
		}
		wg.Wait()

		for _, r := range results {
			if r.blocked {
				skipped++
				continue
			}
			if !r.ok {
				if r.it.url == seed.String() && seed.Scheme == "https" {
					alt := *seed
					alt.Scheme = "http"
					enqueue(alt.String(), r.it.priority)
				}
				continue
			}
			pages = append(pages, Page{URL: r.finalURL, HTML: r.html})

			for _, l := range extractLinks(r.html, r.finalURL) {
				if !isSameSite(l.URL, seed.String()) {
					continue
				}
				p := linkPriority(l.URL, l.Text)
				if p <= 0 {
					continue
				}
				enqueue(l.URL, 10+p)
			}

			if opts.JS && len(pages) <= 6 {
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
		if opts.DelayMs > 0 {
			sleepMs(opts.DelayMs)
		}
	}

	return &SiteResult{
		Host:         hostKey(seed.String()),
		Pages:        pages,
		PagesFetched: countFetched(),
		Skipped:      skipped,
	}, nil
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
		splitRe := regexp.MustCompile(`\s+[-|–—·]\s+`)
		name = strings.TrimSpace(splitRe.Split(titleText, -1)[0])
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
			if !regexp.MustCompile(`(?i)Organization|LocalBusiness|Store|Corporation|Restaurant|ProfessionalService|BookStore`).MatchString(tStr) {
				return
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

	socialPatterns := map[string]*regexp.Regexp{
		"linkedin":  regexp.MustCompile(`(?i)https?://(?:[a-z]{2,3}\.)?linkedin\.com/(?:company|in)/[^"'\s<)]+`),
		"facebook":  regexp.MustCompile(`(?i)https?://[^"'\s<)]*facebook\.com/[^"'\s<)]+`),
		"instagram": regexp.MustCompile(`(?i)https?://[^"'\s<)]*instagram\.com/[^"'\s<)]+`),
		"x":         regexp.MustCompile(`(?i)https?://(?:[^"'\s<)]*twitter\.com|[^"'\s<)]*x\.com)/[^"'\s<)]+`),
		"youtube":   regexp.MustCompile(`(?i)https?://[^"'\s<)]*youtube\.com/(?:c/|channel/|@)?[^"'\s<)]+`),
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
