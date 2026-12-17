package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDiagSMTP(t *testing.T) {
	email := os.Getenv("DIAG_EMAIL")
	if email == "" {
		t.Skip("set DIAG_EMAIL")
	}
	domain := strings.SplitN(email, "@", 2)[1]
	res := verifySMTP(email, 8*time.Second)
	fmt.Printf("smtp %s => status=%s code=%d detail=%s\n", email, res.Status, res.Code, res.Detail)
	mx, recs := lookupMX(domain, 8*time.Second)
	fmt.Printf("mx valid=%v records=%v\n", mx, recs)
	for _, h := range primaryMXHosts(domain, 8*time.Second) {
		code, detail, err := smtpRCPT(h, email, 8*time.Second)
		fmt.Printf("direct %s => code=%d err=%v\nreply=%q\n", h, code, err, detail)
	}
	g := checkGravatar(email, 8*time.Second)
	fmt.Printf("gravatar=%v\n", g)
}

func TestDiagCrawl(t *testing.T) {
	seed := os.Getenv("DIAG_URL")
	if seed == "" {
		t.Skip("set DIAG_URL")
	}
	opts := CrawlOpts{
		Timeout:     20 * time.Second,
		MaxPages:    14,
		DelayMs:     0,
		Concurrency: 5,
		Probe:       true,
		Sitemap:     true,
		JS:          true,
	}
	site, err := crawlSite(seed, opts)
	if err != nil {
		t.Fatalf("crawl: %v", err)
	}
	fmt.Printf("pages=%d fetched=%d skipped=%d\n", len(site.Pages), site.PagesFetched, site.Skipped)
	for _, p := range site.Pages {
		emails := extractEmailsFromHTML(p.HTML)
		people := extractPersonCandidates(p.HTML)
		fmt.Printf("PAGE %-90s len=%-7d asset=%v emails=%v people=%d\n", p.URL, len(p.HTML), p.IsAsset, emails, len(people))
		for _, pc := range people {
			if pc.Email != "" || pc.Name != "" {
				fmt.Printf("    person: name=%q role=%q email=%q label=%q\n", pc.Name, pc.Role, pc.Email, pc.Label)
			}
		}
	}
}
