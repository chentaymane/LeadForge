package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPlaceholderEmailsRejected(t *testing.T) {
	bad := []string{
		"you@company.com", "name@yourdomain.com", "your@email.com",
		"email@company.com", "test@example.com", "john@example.com",
		"yourname@mysite.com", "someone@website.com", "john.doe@gmail.com", "jane.doe@gmail.com",
	}
	for _, e := range bad {
		if isValidEmail(e) {
			t.Errorf("%s should be rejected as a placeholder", e)
		}
	}
	good := []string{"john.smith@acme-books.com", "alice@acme.com", "jane@gmail.com", "marie@boutique.fr"}
	for _, e := range good {
		if !isValidEmail(e) {
			t.Errorf("%s should be accepted", e)
		}
	}
}

func TestCloudflareEmailDecoding(t *testing.T) {
	html := `<span class="__cf_email__" data-cfemail="ceada1a0baafadba8eada1a2a1bca7a0a9a6bbace0ada1a3"></span>`
	got := extractEmailsFromHTML(html)
	if len(got) != 1 || got[0] != "contact@coloringhub.com" {
		t.Fatalf("data-cfemail decode = %v", got)
	}
	href := `<a href="/cdn-cgi/l/email-protection#fa9995948e9b998eba999596958893949d928f98d4999597">mail</a>`
	got = extractEmailsFromHTML(href)
	if len(got) != 1 || got[0] != "contact@coloringhub.com" {
		t.Fatalf("email-protection href decode = %v", got)
	}
}

func TestBase64AndSplitEmails(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString([]byte("john.smith@acme-books.com"))
	html := fmt.Sprintf(`var contact = "%s";`, enc)
	got := extractEmailsFromHTML(html)
	if len(got) != 1 || got[0] != "john.smith@acme-books.com" {
		t.Fatalf("base64 decode = %v", got)
	}

	split := `<span>john</span><span>@</span><span>acme-books.com</span>`
	got = extractEmailsFromHTML(split)
	if len(got) != 1 || got[0] != "john@acme-books.com" {
		t.Fatalf("tag-split email = %v", got)
	}

	obf := `Write to jane.doe [at] acme-books [dot] com`
	got = extractEmailsFromHTML(obf)
	if len(got) != 1 || got[0] != "jane.doe@acme-books.com" {
		t.Fatalf("obfuscated email = %v", got)
	}
}

func TestColoringBookNicheFiltering(t *testing.T) {
	terms := meaningfulTerms("coloring books")
	if len(terms) < 2 {
		t.Fatalf("expected core terms for coloring books, got %v", terms)
	}
	good := []SearchResult{
		{URL: "https://coloringbookpublishers.com/", Title: "Coloring Book Publisher"},
		{URL: "https://www.example-books.com/", Title: "Colouring Books Wholesale", Snippet: "Bulk coloring books for retailers"},
		{URL: "https://www.toy-store.test/", Title: "Art supplies and coloring books for kids"},
	}
	for _, r := range good {
		if !resultMatchesTerms(r, terms) {
			t.Errorf("relevant coloring-book result was filtered: %+v", r)
		}
	}
	bad := []SearchResult{
		{URL: "https://dictionary.cambridge.org/dictionary/english/gift", Title: "GIFT | English meaning - Cambridge Dictionary"},
		{URL: "https://github.com/RobSen0487/chatgpt-jailbroken", Title: "ChatGPT Jailbroken! Includes FREE GPT-4"},
		{URL: "https://gifft.me/", Title: "Surprise Gift Service: Send Free Virtual Gifts Online"},
		{URL: "https://aqua.adobe.com/draw", Title: "Free drawing online | Aqua"},
		{URL: "https://bbs.huaweicloud.com/blogs/453371", Title: "记忆革命：Gemini 1.5"},
	}
	for _, r := range bad {
		if resultMatchesTerms(r, terms) {
			t.Errorf("unrelated result should be filtered for coloring books: %+v", r)
		}
	}
	for _, u := range []string{
		"https://alibaba.com/coloring-book-suppliers.html",
		"https://github.com/RobSen0487/chatgpt-jailbroken",
		"https://aqua.adobe.com/draw",
		"https://dictionary.cambridge.org/dictionary/english/gift",
		"https://bbs.huaweicloud.com/blogs/453371",
	} {
		if !isNonBusinessResult(SearchResult{URL: u, Title: "Coloring books"}) {
			t.Errorf("%s should be rejected as directory/non-business", u)
		}
	}
	content := []SearchResult{
		{URL: "https://magicoloriage.com/", Title: "Coloriage Gratuit à Imprimer pour Enfant et Adulte"},
		{URL: "https://www.supercoloring.com/", Title: "Supercoloring.com - 100,000+ Free Printables: Coloring Pages"},
		{URL: "https://www.coloringlover.com/coloring-pages/", Title: "Coloring Pages for Kids and Adults to Enjoy"},
		{URL: "https://mondaymandala.com/coloring-pages/", Title: "Coloring Pages For All Ages (Free PDF Printables)"},
		{URL: "https://www.coloringonline.com/", Title: "Online coloring books and coloring pages"},
	}
	for _, r := range content {
		if !isNonBusinessResult(r) {
			t.Errorf("free coloring-page content site should be rejected: %+v", r)
		}
	}
	for _, r := range []SearchResult{
		{URL: "https://www.coloringbookwarehouse.com/", Title: "Coloring Book Warehouse"},
		{URL: "https://www.wholesalecoloringbooks.com/", Title: "Wholesale Bulk Coloring Books"},
		{URL: "https://www.staples.com/Coloring-Books/cat_CL219108", Title: "Coloring Books - Staples"},
	} {
		if isNonBusinessResult(r) {
			t.Errorf("real coloring-book business should be kept: %+v", r)
		}
	}
}

func TestQuerySanitizationKeepsNicheTerms(t *testing.T) {
	queries := []string{
		"coloring books",
		"gift shop",
		"toy store coloring books bulk wholesale order",
		"bookstore",
	}
	kept := filterQueriesForTerms(queries, meaningfulTerms("coloring books"))
	if len(kept) != 3 {
		t.Fatalf("filterQueriesForTerms = %v, want the coloring-book and bookstore queries", kept)
	}
	for _, q := range kept {
		if q == "gift shop" {
			t.Errorf("generic gift shop query should be dropped: %v", kept)
		}
	}
	if got := sanitizeExpandedQueries([]string{"gift shop", "dictionary"}, "coloring books", 6); len(got) != 0 {
		t.Errorf("generic AI queries should be dropped, got %v", got)
	}
	if got := sanitizeExpandedQueries([]string{"librairies Paris", "bookstores Paris contact"}, "bookstores Paris", 5); len(got) != 2 {
		t.Errorf("niche queries with location should survive, got %v", got)
	}
}

func TestSocialXLinkIgnoresVendorDomain(t *testing.T) {
	html := `<script src="https://cdn.convertbox.com/convertbox/js/embed.js"></script>
<a href="https://twitter.com/coloringhub">Twitter</a>
<a href="https://www.youtube.com/@coloringhub">YouTube</a>`
	info := extractBusinessInfo(html)
	if strings.Contains(info.Socials["x"], "convertbox") {
		t.Errorf("x.com pattern matched a vendor domain: %q", info.Socials["x"])
	}
	if info.Socials["x"] != "https://twitter.com/coloringhub" {
		t.Errorf("expected twitter social link, got %q", info.Socials["x"])
	}
	if !strings.Contains(info.Socials["youtube"], "youtube.com/@coloringhub") {
		t.Errorf("expected youtube social link, got %q", info.Socials["youtube"])
	}
}

func TestJSONLDCategoryExtraction(t *testing.T) {
	html := `<html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"BookStore","name":"Acme Books"}</script>
</head></html>`
	info := extractBusinessInfo(html)
	if info.Category != "BookStore" {
		t.Errorf("specific JSON-LD type should become category, got %q", info.Category)
	}
	generic := `<html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"LocalBusiness","name":"Generic Co"}</script>
</head></html>`
	info = extractBusinessInfo(generic)
	if info.Category != "" {
		t.Errorf("generic JSON-LD type should not become category, got %q", info.Category)
	}
}

func TestLeadCategoryDoesNotLeakKind(t *testing.T) {
	lead := &Lead{Email: "jane@acme.com", Kind: "personal", Site: "acme.com", Score: 50}
	recs := leadRecords([]*Lead{lead}, nil)
	if len(recs) != 1 {
		t.Fatalf("expected one record")
	}
	if recs[0]["category"] != nil {
		t.Errorf("lead category should be empty without business category, got %v", recs[0]["category"])
	}
}

func TestNameRolePairs(t *testing.T) {
	html := `<p>Jane Doe, Owner</p><p>Bob Smith — Founder &amp; CEO</p><p>Our Team</p>`
	got := extractNameRolePairs(html)
	if len(got) != 2 {
		t.Fatalf("name/role pairs = %+v", got)
	}
	if got[0].Name != "Jane Doe" || got[1].Name != "Bob Smith" {
		t.Errorf("unexpected names: %+v", got)
	}
}

func TestCrawlFollowsSitemapIndexWithoutCountingItAsPage(t *testing.T) {
	pages := map[string]string{
		"/sitemap.xml":      `<sitemapindex><sitemap><loc>%s/page-sitemap.xml</loc></sitemap></sitemapindex>`,
		"/page-sitemap.xml": `<urlset><url><loc>%s/contact</loc></url></urlset>`,
		"/":                 `<html><head><title>Acme Books</title></head><body><h1>Acme Books</h1></body></html>`,
		"/contact":          `<html><body><a href="mailto:jane@acme-books.com">Jane</a></body></html>`,
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Path
		if key == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		body, ok := pages[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(body, "%s") {
			body = fmt.Sprintf(body, srv.URL)
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, body)
	}))
	defer srv.Close()

	site, err := crawlSite(srv.URL, CrawlOpts{
		Timeout: 5 * time.Second, MaxPages: 4, Concurrency: 2,
		Probe: false, Sitemap: true, JS: false,
	})
	if err != nil {
		t.Fatalf("crawl: %v", err)
	}
	var sawContact, sawSitemap bool
	for _, p := range site.Pages {
		if strings.Contains(p.URL, "/page-sitemap.xml") || strings.Contains(p.URL, "/sitemap.xml") {
			sawSitemap = true
		}
		if strings.HasSuffix(strings.TrimRight(p.URL, "/"), "/contact") {
			sawContact = true
		}
	}
	if sawSitemap {
		t.Errorf("sitemap XML was fetched as a content page")
	}
	if !sawContact {
		t.Errorf("contact page discovered through sitemap index was not crawled: %+v", site.Pages)
	}
}
