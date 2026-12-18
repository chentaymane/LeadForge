package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerificationEvidence(t *testing.T) {
	for _, tc := range []struct {
		dns, want string
		mx        bool
	}{{"mx", "domain_valid", true}, {"implicit_mx", "domain_valid", true}, {"null_mx", "invalid", false}, {"no_mail", "invalid", false}, {"unknown", "unknown", false}} {
		t.Run(tc.dns, func(t *testing.T) {
			domain := strings.ReplaceAll(tc.dns, "_", "-") + ".example"
			result := mailDNSResult{Status: tc.dns}
			if tc.mx {
				result.Records = []string{"mail." + domain}
			}
			mailDNSCache.Store(domain, &mailDNSCacheEntry{result: result, expires: time.Now().Add(time.Minute)})
			defer mailDNSCache.Delete(domain)
			res := verifyAddress("jane@"+domain, time.Second, false)
			if res.Status != tc.want || res.MXValid != tc.mx || res.Verified {
				t.Fatalf("incorrect evidence: %+v", res)
			}
			l := &Lead{}
			applyVerification(l, res)
			if tc.dns == "unknown" && l.MXValid != nil {
				t.Fatal("DNS outage must not become a negative MX verdict")
			}
		})
	}
}
func TestVerificationSyntaxAndSMTPPolicy(t *testing.T) {
	for _, email := range []string{"bad", "a..b@example.com", "a@-example.com", "a@example.com\r\nRCPT TO:<x@y.com>", "Name <a@example.com>", "a@exa_mple.com"} {
		if validMailboxSyntax(email) {
			t.Errorf("accepted bad mailbox: %q", email)
		}
	}
	if !validMailboxSyntax("jane+orders@books.example") {
		t.Fatal("valid mailbox rejected")
	}
	for _, tc := range []struct {
		code    int
		detail  string
		invalid bool
	}{{550, "550 5.1.1 mailbox does not exist", true}, {550, "550 5.7.1 policy rejected", false}, {550, "550 access denied", false}, {550, "550 recipient address rejected", false}, {550, "550 hostname not found", false}, {450, "450 4.1.1 try later", false}} {
		if mailboxRejected(tc.code, tc.detail) != tc.invalid {
			t.Errorf("wrong interpretation: %+v", tc)
		}
	}
}
func TestReadEmailList(t *testing.T) {
	for _, input := range []string{"email,name\nJane@books.example,Jane\njane@books.example,Duplicate\nbad-address,Invalid", `{"leads":[{"email":"Jane@books.example"},{"email":"jane@books.example"},{"email":"bad-address"}]}`, "Jane@books.example\njane@books.example\nbad-address"} {
		got, err := readEmailList([]byte(input))
		if err != nil || len(got) != 2 || got[0] != "jane@books.example" || got[1] != "bad-address" {
			t.Fatalf("import %q: %v %v", input, got, err)
		}
	}
}
func TestVerifyCommandExportsInvalidEntries(t *testing.T) {
	out := filepath.Join(t.TempDir(), "checked")
	raw, err := runCLI(t, nil, "verify", "--email", "bad-address", "--out", out, "--json")
	if err != nil {
		t.Fatalf("verify: %v %s", err, raw)
	}
	var result struct{ Leads []VerificationRow }
	if err = json.Unmarshal([]byte(raw), &result); err != nil || len(result.Leads) != 1 || result.Leads[0].Status != "invalid" {
		t.Fatalf("invalid result: %s", raw)
	}
	if _, err = os.Stat(out + ".csv"); err != nil {
		t.Fatal(err)
	}
}

func TestBuyerResultQuality(t *testing.T) {
	cases := []struct {
		r    SearchResult
		skip bool
	}{
		{SearchResult{URL: "https://shop.museum.example/collections/coloring-books", Title: "Our best coloring books", Snippet: "Includes free coloring pages"}, false},
		{SearchResult{URL: "https://museum.example/vendor-directory/coloring-books", Title: "Coloring books"}, true},
		{SearchResult{URL: "https://game.example/game/coloring-toy-shop", Title: "Coloring Book: Toy Shop"}, true},
		{SearchResult{URL: "https://indiebound.org/indie-store-finder", Title: "Indie store finder"}, true},
	}
	for _, tc := range cases {
		if got := isNonBusinessResult(tc.r); got != tc.skip {
			t.Errorf("filter %+v got %v", tc.r, got)
		}
	}
	for _, q := range buyerHeuristicQueries("coloring books", "Paris") {
		if !strings.Contains(q, "Paris") || strings.Contains(q, "supplier") {
			t.Errorf("bad buyer query: %s", q)
		}
	}
}
func TestCrawlPrefersPublishedContactToGuessedPaths(t *testing.T) {
	var origin string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/product":
			fmt.Fprint(w, `<a href="/pages/contact-us">Contact our bookstore</a>`)
		case "/pages/contact-us":
			fmt.Fprint(w, "jane@books.example")
		default:
			fmt.Fprintf(w, "<title>Generic page</title><a href=%q>Home</a>", origin)
		}
	}))
	defer server.Close()
	origin = server.URL
	result, err := crawlSite(server.URL+"/product", CrawlOpts{Timeout: time.Second, MaxPages: 3, Concurrency: 5, Probe: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range result.Pages {
		if strings.Contains(p.HTML, "jane@books.example") {
			found = true
		}
	}
	if !found {
		t.Fatal("guessed paths consumed page budget before actual contact link")
	}
}

func TestAIRejectsUnobservedAddresses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": `{"emails":[{"email":"jane@bookshop.com"},{"email":"invented@bookshop.com"}]}`}}}})
	}))
	defer server.Close()
	ai := AIConfig{Provider: getProvider("custom"), Key: "test", BaseURL: server.URL + "/v1", Model: "fixture"}
	analysis, err := aiAnalyzeSite("bookshop.com", []Page{{HTML: "Contact Jane at jane@bookshop.com"}}, nil, ai)
	if err != nil || analysis == nil || len(analysis.Emails) != 1 || analysis.Emails[0].Email != "jane@bookshop.com" {
		t.Fatalf("ungrounded AI result: %+v %v", analysis, err)
	}
}

func TestInlineEmailMarkupDoesNotInventSuffixAddresses(t *testing.T) {
	emails := extractEmailsFromHTML(`<p>jane.<span>doe@business.com</span></p><p>Contact</p><p>alice@books.com</p>`)
	if len(emails) != 2 || !containsString(emails, "jane.doe@business.com") || !containsString(emails, "alice@books.com") {
		t.Fatalf("bad inline extraction: %v", emails)
	}
}

func TestAbsoluteInputPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "urls.txt")
	if got := resolveInputPath("/unrelated", path); got != path {
		t.Fatalf("absolute file path changed to %s", got)
	}
}

func TestSMTPProbeNeverSendsMessage(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	commands := make(chan []string, 1)
	go func() {
		defer server.Close()
		var seen []string
		_, _ = fmt.Fprint(server, "220 fixture ESMTP\r\n")
		scanner := bufio.NewScanner(server)
		for scanner.Scan() {
			line := scanner.Text()
			seen = append(seen, line)
			switch {
			case strings.HasPrefix(line, "EHLO"):
				fmt.Fprint(server, "250-fixture\r\n250 HELP\r\n")
			case strings.HasPrefix(line, "MAIL FROM:"):
				fmt.Fprint(server, "250 Sender OK\r\n")
			case strings.HasPrefix(line, "RCPT TO:"):
				fmt.Fprint(server, "250 2.1.5 Recipient OK\r\n")
			case line == "QUIT":
				fmt.Fprint(server, "221 Bye\r\n")
				commands <- seen
				return
			default:
				commands <- seen
				return
			}
		}
		commands <- seen
	}()
	code, _, err := smtpRCPTSession(client, "jane@books.com", time.Second)
	if err != nil || code != 250 {
		t.Fatalf("SMTP session: %d %v", code, err)
	}
	seen := <-commands
	if len(seen) != 4 || seen[2] != "RCPT TO:<jane@books.com>" || seen[3] != "QUIT" {
		t.Fatalf("unexpected SMTP exchange: %v", seen)
	}
}

func TestAgentHonorsDisabledGuessAndIncludedRole(t *testing.T) {
	options := defaultOptions()
	options.Guess = false
	options.IncludeRole = true
	state := newAgentState(options, AIConfig{})
	result := state.toolGuessPatterns("Jane Doe", "books.com")
	if !strings.Contains(result, "disabled") {
		t.Fatal("agent ignored no-guess option")
	}
	state.addEmail("orders@books.com", "books.com", "https://books.com/contact", false, false, "", "")
	if len(state.summaryEmails("books.com")) != 1 {
		t.Fatal("agent omitted requested role contact")
	}
}

func TestBuyerRoleMailboxes(t *testing.T) {
	for _, email := range []string{"management@museum.org", "museumstore@museum.org", "images@museum.org", "marketingusa@publisher.com", "salesuk@publisher.com", "purchasing@bookshop.com"} {
		if !classifyEmail(email).IsRole {
			t.Errorf("misclassified functional address %s", email)
		}
	}
}

func TestInconclusiveControlProbeNeverConfirmsMailbox(t *testing.T) {
	for _, tc := range []struct {
		code   int
		detail string
		want   int8
	}{{250, "OK", 1}, {550, "5.1.1 no mailbox", 2}, {450, "try later", 0}, {550, "5.7.1 policy", 0}, {0, "", 0}} {
		if got := controlProbeState(tc.code, tc.detail, nil); got != tc.want {
			t.Errorf("probe %+v got %d", tc, got)
		}
	}
	if got := controlProbeState(250, "OK", fmt.Errorf("timeout")); got != 0 {
		t.Fatal("timed-out control probe confirmed a mailbox")
	}
}
func TestVerificationCSVDoesNotExecuteFormula(t *testing.T) {
	if verificationCSVCell("=1+1") != "'=1+1" {
		t.Fatal("formula cell was not escaped")
	}
	if verificationCSVCell("jane@books.com") != "jane@books.com" {
		t.Fatal("normal mailbox changed")
	}
}

func TestTerminalSanitization(t *testing.T) {
	if got := terminalText("hello\x1b[2Jworld\x1b]52;c;secret\a!\r\n"); got != "helloworld!" {
		t.Fatalf("control injection: %q", got)
	}
}

func TestAIRejectsAddressesWhenPageHasNoEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": `{"emails":[{"email":"invented@bookshop.com"}]}`}}}})
	}))
	defer server.Close()
	ai := AIConfig{Provider: getProvider("custom"), Key: "test", BaseURL: server.URL + "/v1", Model: "fixture"}
	analysis, err := aiAnalyzeSite("bookshop.com", []Page{{HTML: "Please use our contact form."}}, nil, ai)
	if err != nil || analysis == nil || len(analysis.Emails) != 0 {
		t.Fatalf("unsupported address: %+v %v", analysis, err)
	}
}

func TestMailDNSJSONIgnoresCNAME(t *testing.T) {
	body := `{"Status":0,"Answer":[{"type":5,"data":"alias.books.com."},{"type":15,"data":"0 ."}]}`
	status, answers, ok := parseMailDNSJSON(body, "MX")
	if !ok || status != 0 || len(answers) != 1 || answers[0] != "0 ." {
		t.Fatalf("bad MX answer: %v %v", answers, ok)
	}
	_, answers, ok = parseMailDNSJSON(body, "AAAA")
	if !ok || len(answers) != 0 {
		t.Fatal("CNAME/MX mistaken for an IPv6 address")
	}
}

func TestVerifyEmailDoesNotPromoteDomainEvidence(t *testing.T) {
	domain := "verification.example"
	mailDNSCache.Store(domain, &mailDNSCacheEntry{result: mailDNSResult{Status: "mx", Records: []string{"mail." + domain}}, expires: time.Now().Add(time.Minute)})
	defer mailDNSCache.Delete(domain)
	result := verifyEmail("jane@"+domain, time.Second)
	if result.Verified || result.Status != "domain_valid" {
		t.Fatalf("mail route treated as mailbox proof: %+v", result)
	}
}
