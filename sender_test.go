package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gomail "github.com/wneessen/go-mail"
)

func TestContactImportPreservesPersonalization(t *testing.T) {
	cases := []string{
		"\ufeffEmail Address;Person Name;Company\nJane@bookshop.test;Jane Doe;Books & More\njane@bookshop.test;;Duplicate\n",
		"email\tperson_name\tcompany\nJane@bookshop.test\tJane Doe\tBooks & More\n",
		"\ufeff{\"leads\":[{\"email\":\"Jane@bookshop.test\",\"person_name\":\"Jane Doe\",\"company\":\"Books & More\"}]}",
	}
	for _, input := range cases {
		contacts, err := readContacts([]byte(input))
		if err != nil || len(contacts) != 1 {
			t.Fatalf("import: %v %+v", err, contacts)
		}
		if contacts[0].Email != "jane@bookshop.test" || contacts[0].Fields["person_name"] != "Jane Doe" || contacts[0].Fields["company"] != "Books & More" {
			t.Fatalf("lost fields: %+v", contacts)
		}
	}
	if _, err := readContacts([]byte("email,name\njane@bookshop.test")); err == nil {
		t.Fatal("silently accepted truncated CSV row")
	}
	if _, err := readContacts([]byte(`{"leads":["jane@bookshop.test"]} {}`)); err == nil {
		t.Fatal("silently ignored trailing JSON")
	}
}

func TestVerificationRetainsFieldsAndWritesReadyFile(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "contacts.csv")
	base := filepath.Join(dir, "nested", "checked")
	os.WriteFile(input, []byte("email,person_name,business_name\nbad-address,Jane Doe,Book shop\n"), 0600)
	output, err := runTestWorker(t, workspaceTask{Verification: &verificationTask{File: input, Out: base}})
	if err != nil {
		t.Fatalf("verify: %v %s", err, output)
	}
	report, err := os.ReadFile(base + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Leads    []map[string]any
		Complete bool
	}
	if err := json.Unmarshal(report, &payload); err != nil {
		t.Fatal(err)
	}
	if !payload.Complete || payload.Leads[0]["person_name"] != "Jane Doe" || payload.Leads[0]["status"] != "invalid" {
		t.Fatalf("bad report: %s", output)
	}
	ready, err := os.ReadFile(base + ".ready.csv")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ready), "bad-address") {
		t.Fatal("invalid row made it into ready file")
	}
	if err := verifyList(verificationTask{File: input, Out: strings.TrimSuffix(input, ".csv")}); err == nil {
		t.Fatal("allowed verification output to overwrite input")
	}
}

func TestVerificationCancellationKeepsUncheckedRows(t *testing.T) {
	old := runContext
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runContext = ctx
	defer func() { runContext = old }()
	base := filepath.Join(t.TempDir(), "partial")
	input := base + ".txt"
	if err := os.WriteFile(input, []byte("jane@bookshop.test\njoe@bookshop.test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyList(verificationTask{File: input, Out: base}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(base + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Complete bool
		Leads    []map[string]any
		Stats    map[string]int
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Complete || payload.Stats["not_checked"] != 2 || len(payload.Leads) != 2 {
		t.Fatalf("lost cancelled rows: %s", data)
	}
	for _, row := range payload.Leads {
		if row["email"] == "" || row["verification_checked"] != false || row["status"] != "unknown" {
			t.Fatalf("bad unchecked row: %+v", row)
		}
	}
}

func senderFixtureOptions(t *testing.T) (sendOptions, SenderConfig) {
	t.Helper()
	dir := t.TempDir()
	input := filepath.Join(dir, "contacts.csv")
	body := filepath.Join(dir, "body.txt")
	html := filepath.Join(dir, "body.html")
	os.WriteFile(input, []byte("email,person_name,business_name,status\njane@bookshop.test,Jane Doe,Books & More,domain_valid\njane@bookshop.test,Duplicate,Other,domain_valid\njoe@bookshop.test,Joe Bloggs,More books,domain_valid\n"), 0600)
	os.WriteFile(body, []byte("Hello {{.first_name}}, from {{.sender_name}} to {{.business_name}}."), 0600)
	os.WriteFile(html, []byte("<p>Hello {{.person_name}}</p>"), 0600)
	return sendOptions{File: input, Template: body, HTML: html, Subject: "Hello {{.person_name}}", Out: filepath.Join(dir, "campaign"), Limit: 50, Delay: time.Second, Timeout: time.Second}, SenderConfig{From: "Publisher <publisher@sender.test>", Host: "smtp.invalid", Port: 587, TLS: "starttls"}
}

func TestSenderPreviewNoSMTPAndTestRecipientIsolation(t *testing.T) {
	o, cfg := senderFixtureOptions(t)
	plan, err := prepareSendPlan(o, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Messages) != 2 || !strings.Contains(plan.Messages[0].Text, "Hello Jane, from Publisher") {
		t.Fatalf("bad personalization: %+v", plan)
	}
	if err := writeSendPreview(o, plan); err != nil {
		t.Fatal(err)
	}
	o.TestTo = "my-test@sender.test"
	testPlan, err := prepareSendPlan(o, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(testPlan.Messages) != 1 || testPlan.Messages[0].To != o.TestTo {
		t.Fatalf("test leaked recipients: %+v", testPlan)
	}
	msg, err := composeMail(testPlan.Messages[0])
	if err != nil {
		t.Fatal(err)
	}
	var wire strings.Builder
	if _, err := msg.WriteTo(&wire); err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(strings.NewReader(wire.String()))
	if err != nil {
		t.Fatal(err)
	}
	to, err := parsed.Header.AddressList("To")
	if err != nil || len(to) != 1 || to[0].Address != o.TestTo {
		t.Fatalf("wrong To header: %v %v", to, err)
	}
	// Missing SMTP password and an unreachable host must not prevent preview.
	cfg.Username = "fixture"
	t.Setenv("LEADFORGE_SMTP_PASSWORD", "")
	if _, err := prepareSendPlan(o, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(o.Out + ".sendlog.jsonl"); !os.IsNotExist(err) {
		t.Fatal("preview created a send log")
	}
}

func TestTemplateEscapingAndHeaderValidation(t *testing.T) {
	cfg := SenderConfig{From: "Sender <sender@sender.test>"}
	templates, err := parseMailTemplates("Hello", "Hello {{.person_name}}", "<p>{{.person_name}}</p>")
	if err != nil {
		t.Fatal(err)
	}
	contact := Contact{Email: "jane@bookshop.test", Fields: map[string]string{"person_name": "<script>alert(1)</script>"}}
	rendered, err := renderMail(templates, contact, cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rendered.HTML, "<script>") || !strings.Contains(rendered.HTML, "&lt;script&gt;") {
		t.Fatalf("HTML not escaped: %s", rendered.HTML)
	}
	templates, _ = parseMailTemplates("Hello {{.person_name}}", "body", "")
	contact.Fields["person_name"] = "Jane\r\nBcc: other@bookshop.test"
	if _, err := renderMail(templates, contact, cfg, ""); err == nil {
		t.Fatal("allowed subject header injection")
	}
	templates, _ = parseMailTemplates("Hello", "{{.misspelled_field}}", "")
	if _, err := renderMail(templates, contact, cfg, ""); err == nil {
		t.Fatal("ignored missing template field")
	}
}

func TestRecipientStatusAndSuppression(t *testing.T) {
	c := Contact{Email: "jane@bookshop.test", Fields: map[string]string{"status": "domain_valid"}}
	if reason := recipientBlockReason(c, false, nil); reason != "" {
		t.Fatal(reason)
	}
	if reason := recipientBlockReason(c, false, map[string]bool{c.Email: true}); reason == "" {
		t.Fatal("ignored suppression")
	}
	c.Fields["verification_status"] = "invalid"
	if reason := recipientBlockReason(c, true, nil); reason == "" {
		t.Fatal("allow-unverified bypassed invalid status")
	}
	c.Fields = map[string]string{"status": "catchall"}
	if recipientBlockReason(c, false, nil) == "" || recipientBlockReason(c, true, nil) != "" {
		t.Fatal("catch-all policy wrong")
	}
	c.Fields = map[string]string{"status": "domain_valid", "verification_checked": "false"}
	if recipientBlockReason(c, false, nil) == "" {
		t.Fatal("unchecked row was treated as verified")
	}
}

func TestSendJournalPreventsDuplicatesAndAdvancesLimit(t *testing.T) {
	o, cfg := senderFixtureOptions(t)
	o.Limit = 1
	plan, err := prepareSendPlan(o, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	deliver := func(context.Context, *gomail.Msg) deliveryResult {
		calls.Add(1)
		return deliveryResult{Status: "accepted"}
	}
	path := o.Out + ".sendlog.jsonl"
	summary, err := deliverPrepared(context.Background(), plan.Messages, path, 0, false, deliver, campaignTestLog)
	if err != nil || summary.Accepted != 1 {
		t.Fatalf("send: %+v %v", summary, err)
	}
	again, err := deliverPrepared(context.Background(), plan.Messages, path, 0, false, deliver, campaignTestLog)
	if err != nil || again.Skipped != 1 || calls.Load() != 1 {
		t.Fatalf("duplicate sent: %+v %v calls=%d", again, err, calls.Load())
	}
	next, err := prepareSendPlan(o, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Messages) != 1 || next.Messages[0].To == plan.Messages[0].To {
		t.Fatalf("limit prevented the next unsent contact: %+v", next)
	}
	history, err := readSendHistory(path)
	if err != nil || history[plan.Messages[0].ID] != "accepted" {
		t.Fatalf("history: %v %v", history, err)
	}
	if !alreadyAttempted("pending", true) || !alreadyAttempted("unknown", true) || alreadyAttempted("failed", true) {
		t.Fatal("unsafe retry policy")
	}
}

func TestSendFailureStopsAndIsLogged(t *testing.T) {
	o, cfg := senderFixtureOptions(t)
	plan, err := prepareSendPlan(o, cfg)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	deliver := func(context.Context, *gomail.Msg) deliveryResult {
		calls++
		return deliveryResult{Status: "unknown", Err: fmt.Errorf("connection lost after DATA")}
	}
	summary, err := deliverPrepared(context.Background(), plan.Messages, o.Out+".sendlog.jsonl", 0, false, deliver, campaignTestLog)
	if err == nil || calls != 1 || summary.Unknown != 1 {
		t.Fatalf("did not stop: %+v %v", summary, err)
	}
	history, _ := readSendHistory(o.Out + ".sendlog.jsonl")
	if history[plan.Messages[0].ID] != "unknown" {
		t.Fatal("uncertain outcome lost")
	}
}

func startFixtureSMTP(t *testing.T, encrypted, quitFails bool) (string, int, *tls.Config, <-chan string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var clientTLS *tls.Config
	if encrypted {
		certServer := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		certificates := certServer.TLS.Certificates
		pool := x509.NewCertPool()
		pool.AddCert(certServer.Certificate())
		certServer.Close()
		listener = tls.NewListener(listener, &tls.Config{Certificates: certificates, MinVersion: tls.VersionTLS12})
		clientTLS = &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
	}
	received := make(chan string, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		reader := textproto.NewReader(bufio.NewReader(conn))
		fmt.Fprint(conn, "220 fixture ESMTP\r\n")
		for {
			line, err := reader.ReadLine()
			if err != nil {
				return
			}
			command := strings.ToUpper(strings.Fields(line)[0])
			switch command {
			case "EHLO":
				fmt.Fprint(conn, "250-fixture\r\n250 8BITMIME\r\n")
			case "HELO", "NOOP", "RSET", "MAIL", "RCPT":
				fmt.Fprint(conn, "250 OK\r\n")
			case "DATA":
				fmt.Fprint(conn, "354 End with dot\r\n")
				body, err := reader.ReadDotBytes()
				if err != nil {
					return
				}
				received <- string(body)
				fmt.Fprint(conn, "250 queued\r\n")
			case "QUIT":
				if quitFails {
					return
				}
				fmt.Fprint(conn, "221 bye\r\n")
				return
			default:
				fmt.Fprint(conn, "500 unsupported\r\n")
			}
		}
	}()
	host, portString, _ := net.SplitHostPort(listener.Addr().String())
	port, _ := strconv.Atoi(portString)
	return host, port, clientTLS, received, func() { listener.Close(); <-finished }
}

func TestGoMailTLSDeliveryAndQuitFailure(t *testing.T) {
	host, port, tlsConfig, received, closeServer := startFixtureSMTP(t, true, true)
	defer closeServer()
	cfg := SenderConfig{From: "Publisher <publisher@sender.test>", Host: host, Port: port, TLS: "implicit"}
	templates, _ := parseMailTemplates("Fixture subject", "Hi {{.person_name}}", "<p>Hi {{.person_name}}</p>")
	rendered, err := renderMail(templates, Contact{Email: "jane@bookshop.test", Fields: map[string]string{"person_name": "Jane"}}, cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	message, err := composeMail(rendered)
	if err != nil {
		t.Fatal(err)
	}
	deliver, err := newSMTPDelivery(cfg, time.Second, tlsConfig)
	if err != nil {
		t.Fatal(err)
	}
	result := deliver(context.Background(), message)
	if result.Status != "accepted" || result.Err != nil {
		t.Fatalf("delivery: %+v", result)
	}
	select {
	case wire := <-received:
		parsed, err := mail.ReadMessage(strings.NewReader(wire))
		if err != nil {
			t.Fatal(err)
		}
		if parsed.Header.Get("Subject") != "Fixture subject" || !strings.Contains(parsed.Header.Get("Content-Type"), "multipart/alternative") {
			t.Fatalf("bad MIME: %+v", parsed.Header)
		}
		body, _ := io.ReadAll(parsed.Body)
		if !strings.Contains(string(body), "Hi Jane") {
			t.Fatalf("missing personalization: %s", body)
		}
	default:
		t.Fatal("SMTP fixture did not receive DATA")
	}
}

func TestGoMailRefusesUnencryptedSMTP(t *testing.T) {
	host, port, _, received, closeServer := startFixtureSMTP(t, false, false)
	defer closeServer()
	cfg := SenderConfig{From: "Publisher <publisher@sender.test>", Host: host, Port: port, TLS: "starttls"}
	deliver, err := newSMTPDelivery(cfg, time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	message := gomail.NewMsg()
	_ = message.From(cfg.From)
	_ = message.To("jane@bookshop.test")
	message.Subject("Fixture")
	message.SetBodyString(gomail.TypeTextPlain, "fixture")
	result := deliver(context.Background(), message)
	if result.Status != "failed" || result.Err == nil {
		t.Fatalf("unencrypted SMTP was accepted: %+v", result)
	}
	select {
	case <-received:
		t.Fatal("transmitted DATA without TLS")
	default:
	}
}

func TestSMTPSetupPreservesAIAndDoesNotSavePassword(t *testing.T) {
	t.Setenv("LEADFORGE_CONFIG_DIR", t.TempDir())
	t.Setenv("LEADFORGE_SMTP_PASSWORD", "fixture-password-not-for-config")
	if err := saveConfig(Config{AI: &AISaved{Provider: "custom", Key: "fixture-ai-key", Model: "fixture"}}); err != nil {
		t.Fatal(err)
	}
	settings := testSettings(t, `{"kind":"sender","password":"fixture-password-not-for-config","sender":{"host":"smtp.sender.test","port":465,"from":"Publisher <publisher@sender.test>","username":"publisher@sender.test","tls":"implicit"}}`)
	if strings.Contains(settings, "fixture-password-not-for-config") {
		t.Fatal("settings leaked password")
	}
	cfg := loadConfig()
	if cfg.AI == nil || cfg.AI.Key != "fixture-ai-key" || cfg.Sender == nil || cfg.Sender.Port != 465 {
		t.Fatalf("configuration lost: %+v", cfg)
	}
	data, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "fixture-password-not-for-config") {
		t.Fatal("SMTP password saved in config")
	}
}

func TestDuplicateCannotHideOptOut(t *testing.T) {
	contacts, err := readContacts([]byte("email,status,unsubscribed\njane@bookshop.test,domain_valid,false\njane@bookshop.test,domain_valid,true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(contacts) != 1 || recipientBlockReason(contacts[0], true, nil) == "" {
		t.Fatal("duplicate hid unsubscribe flag")
	}
}

func TestGoMailRejectsUntrustedCertificate(t *testing.T) {
	host, port, _, received, closeServer := startFixtureSMTP(t, true, false)
	defer closeServer()
	cfg := SenderConfig{From: "Publisher <publisher@sender.test>", Host: host, Port: port, TLS: "implicit"}
	deliver, err := newSMTPDelivery(cfg, time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	message := gomail.NewMsg()
	_ = message.From(cfg.From)
	_ = message.To("jane@bookshop.test")
	message.SetBodyString(gomail.TypeTextPlain, "fixture")
	result := deliver(context.Background(), message)
	if result.Status != "failed" || result.Err == nil {
		t.Fatalf("untrusted certificate accepted: %+v", result)
	}
	select {
	case <-received:
		t.Fatal("sent DATA to untrusted SMTP server")
	default:
	}
}
