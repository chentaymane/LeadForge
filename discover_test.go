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
		"yourname@mysite.com", "someone@website.com",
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
