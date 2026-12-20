package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type sendOptions struct {
	File            string
	Subject         string
	SubjectFile     string
	Template        string
	HTML            string
	From            string
	ReplyTo         string
	Out             string
	Suppress        string
	TestTo          string
	Limit           int
	Delay           time.Duration
	Timeout         time.Duration
	AllowUnverified bool
	RetryFailed     bool
	HistoryPath     string
	Send            bool
}

type skippedContact struct {
	Email  string `json:"email"`
	Reason string `json:"reason"`
}
type sendPlan struct {
	Messages []RenderedMail   `json:"messages"`
	Skipped  []skippedContact `json:"skipped"`
}

func recipientBlockReason(contact Contact, allowUnverified bool, suppressed map[string]bool) string {
	if !validMailboxSyntax(contact.Email) {
		return "invalid email syntax"
	}
	if suppressed[contact.Email] || strings.EqualFold(contact.Fields["unsubscribed"], "true") || strings.EqualFold(contact.Fields["suppressed"], "true") {
		return "suppressed/unsubscribed"
	}
	if strings.EqualFold(contact.Fields["disposable"], "true") || isDisposableEmail(contact.Email) {
		return "disposable address"
	}
	status := strings.ToLower(firstNonEmpty(contact.Fields["verification_status"], contact.Fields["status"]))
	if strings.EqualFold(contact.Fields["verification_status"], "invalid") || strings.EqualFold(contact.Fields["status"], "invalid") {
		return "verification rejected this address"
	}
	if !allowUnverified && (strings.EqualFold(contact.Fields["verification_checked"], "false") || (status != "valid" && status != "domain_valid")) {
		return "verify this address first, or explicitly allow unverified contacts"
	}
	return ""
}

func prepareSendPlan(o sendOptions, cfg SenderConfig) (sendPlan, error) {
	plan := sendPlan{Messages: []RenderedMail{}, Skipped: []skippedContact{}}
	if strings.TrimSpace(o.Out) == "" {
		return plan, fmt.Errorf("output basename cannot be empty")
	}
	if o.File == "" || o.Template == "" {
		return plan, fmt.Errorf("provide --file and --template")
	}
	if o.Subject != "" && o.SubjectFile != "" {
		return plan, fmt.Errorf("choose --subject or --subject-file")
	}
	if o.Limit < 1 || o.Limit > 10000 {
		return plan, fmt.Errorf("limit must be between 1 and 10000")
	}
	if o.Delay < time.Second {
		return plan, fmt.Errorf("delay must be at least 1s between messages")
	}
	if o.Timeout < time.Second || o.Timeout > 2*time.Minute {
		return plan, fmt.Errorf("timeout must be between 1s and 2m")
	}
	if err := validateSenderConfig(cfg, false); err != nil {
		return plan, err
	}
	contacts, err := readContactFile(o.File)
	if err != nil {
		return plan, err
	}
	subject := o.Subject
	if o.SubjectFile != "" {
		b, err := readTemplateFile(o.SubjectFile)
		if err != nil {
			return plan, err
		}
		subject = strings.TrimSpace(b)
	}
	plain, err := readTemplateFile(o.Template)
	if err != nil {
		return plan, err
	}
	html := ""
	if o.HTML != "" {
		html, err = readTemplateFile(o.HTML)
		if err != nil {
			return plan, err
		}
	}
	templates, err := parseMailTemplates(subject, plain, html)
	if err != nil {
		return plan, err
	}
	suppressed := map[string]bool{}
	if o.Suppress != "" {
		entries, err := readContactFile(o.Suppress)
		if err != nil {
			return plan, err
		}
		for _, c := range entries {
			suppressed[c.Email] = true
		}
	}
	if o.TestTo != "" {
		address, err := singleMailAddress(o.TestTo)
		if err != nil {
			return plan, err
		}
		if suppressed[strings.ToLower(address.Address)] {
			return plan, fmt.Errorf("the test address is on the suppression list")
		}
	}
	history, err := readSendHistory(firstNonEmpty(o.HistoryPath, o.Out+".sendlog.jsonl"))
	if err != nil {
		return plan, err
	}
	for _, c := range contacts {
		// Test sends personalize from a sample row but only address the test inbox.
		reason := recipientBlockReason(c, o.AllowUnverified || o.TestTo != "", suppressed)
		if reason != "" {
			plan.Skipped = append(plan.Skipped, skippedContact{c.Email, reason})
			continue
		}
		rendered, err := renderMail(templates, c, cfg, o.TestTo)
		if err != nil {
			return plan, fmt.Errorf("template for %s: %w", c.Email, err)
		}
		if _, err := composeMail(rendered); err != nil {
			return plan, fmt.Errorf("message for %s: %w", c.Email, err)
		}
		if alreadyAttempted(history[rendered.ID], o.RetryFailed) {
			plan.Skipped = append(plan.Skipped, skippedContact{c.Email, "already attempted; consult send log"})
			continue
		}
		if len(plan.Messages) >= o.Limit || (o.TestTo != "" && len(plan.Messages) > 0) {
			plan.Skipped = append(plan.Skipped, skippedContact{c.Email, "run limit"})
			continue
		}
		plan.Messages = append(plan.Messages, rendered)
	}
	return plan, nil
}

func readTemplateFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return "", err
	}
	if len(data) > 1<<20 {
		return "", fmt.Errorf("template exceeds 1 MiB: %s", path)
	}
	return strings.TrimPrefix(string(data), "\ufeff"), nil
}

func writeSendPreview(o sendOptions, plan sendPlan) error {
	path := o.Out + ".preview.json"
	for _, input := range []string{o.File, o.SubjectFile, o.Template, o.HTML, o.Suppress} {
		if input != "" && (sameFilePath(input, path) || sameFilePath(input, o.Out+".sendlog.jsonl")) {
			return fmt.Errorf("output would overwrite an input file")
		}
	}
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}
	if err := writePrivateFile(path, append(data, '\n')); err != nil {
		return err
	}
	dir := o.Out + ".preview"
	// One EML per recipient can be opened in a normal email client without
	// connecting to SMTP. Filenames use a message hash, never contact input.
	for _, r := range plan.Messages {
		msg, err := composeMail(r)
		if err != nil {
			return err
		}
		var buffer bytes.Buffer
		if _, err := msg.WriteTo(&buffer); err != nil {
			return err
		}
		if err := writePrivateFile(filepath.Join(dir, r.ID+".eml"), buffer.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

func sendUsage(fs *flag.FlagSet) {
	fmt.Fprintln(os.Stderr, "LeadForge send — preview and send personalized email templates")
	fmt.Fprintln(os.Stderr, "  leadforge send setup                    Configure your SMTP account")
	fmt.Fprintln(os.Stderr, "  leadforge send init                     Create editable templates")
	fmt.Fprintln(os.Stderr, "  leadforge send --file verified.ready.csv --subject-file templates/subject.txt --template templates/message.txt")
	fmt.Fprintln(os.Stderr, "  Add --send to transmit, or --test-to your@email.com --send for one test.")
	fmt.Fprintln(os.Stderr, "  Templates use {{.person_name}}, {{.business_name}}, {{.email}}, {{.sender_name}}.")
	fs.PrintDefaults()
}

func runSendCommand(args []string) error {
	if len(args) > 0 && args[0] == "setup" {
		return runSenderSetup(args[1:], nil)
	}
	if len(args) > 0 && args[0] == "init" {
		return initMailTemplates(args[1:])
	}
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var o sendOptions
	fs.StringVar(&o.File, "file", "", "contacts TXT, CSV, TSV or JSON")
	fs.StringVar(&o.Subject, "subject", "", "subject template text")
	fs.StringVar(&o.SubjectFile, "subject-file", "", "subject template file")
	fs.StringVar(&o.Template, "template", "", "plain-text message template file")
	fs.StringVar(&o.HTML, "html-template", "", "optional HTML alternative template")
	fs.StringVar(&o.From, "from", "", "sender address override, optionally Name <email>")
	fs.StringVar(&o.ReplyTo, "reply-to", "", "reply-to address override")
	fs.StringVar(&o.Out, "out", "campaign", "output basename for previews and persistent send log")
	fs.StringVar(&o.Suppress, "suppress", "", "file of addresses that must not be sent to")
	fs.StringVar(&o.TestTo, "test-to", "", "send one personalized test to this inbox only")
	fs.IntVar(&o.Limit, "limit", 50, "maximum messages in this run")
	fs.DurationVar(&o.Delay, "delay", 2*time.Second, "delay between messages (minimum 1s)")
	fs.DurationVar(&o.Timeout, "timeout", 20*time.Second, "SMTP operation timeout")
	fs.BoolVar(&o.AllowUnverified, "allow-unverified", false, "explicitly allow unknown/catch-all/unchecked contacts; invalid addresses remain blocked")
	fs.BoolVar(&o.RetryFailed, "retry-failed", false, "retry logged failures known to have occurred before sending message content")
	fs.BoolVar(&o.Send, "send", false, "actually send messages; default writes previews only")
	fs.Usage = func() { sendUsage(fs) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments; use --file, --subject-file and --template")
	}
	cfg, err := resolveSenderConfig()
	if err != nil {
		return err
	}
	if o.From != "" {
		cfg.From = o.From
	}
	if o.ReplyTo != "" {
		cfg.ReplyTo = o.ReplyTo
	}
	plan, err := prepareSendPlan(o, cfg)
	if err != nil {
		return err
	}
	history, err := readSendHistory(firstNonEmpty(o.HistoryPath, o.Out+".sendlog.jsonl"))
	if err != nil {
		return err
	}
	pending := plan.Messages[:0]
	for _, r := range plan.Messages {
		if alreadyAttempted(history[r.ID], o.RetryFailed) {
			plan.Skipped = append(plan.Skipped, skippedContact{r.To, "already attempted; consult send log"})
			continue
		}
		pending = append(pending, r)
	}
	plan.Messages = pending
	if err := writeSendPreview(o, plan); err != nil {
		return err
	}
	fmt.Printf("\nPreview: %d message(s), %d skipped. From: %s\n", len(plan.Messages), len(plan.Skipped), terminalText(cfg.From))
	fmt.Printf("Wrote %s.preview.json and EML previews in %s.preview/\n", o.Out, o.Out)
	if len(plan.Messages) > 0 {
		r := plan.Messages[0]
		fmt.Printf("\nTo: %s\nSubject: %s\n\n%s\n", terminalText(r.To), terminalText(r.Subject), terminalText(r.Text))
	}
	if !o.Send {
		fmt.Println("Preview only. Add --send to transmit, or --test-to your address --send for one test.")
		return nil
	}
	if len(plan.Messages) == 0 {
		return fmt.Errorf("no eligible unsent contacts; inspect the preview's skipped reasons")
	}
	if err := validateSenderConfig(cfg, true); err != nil {
		return err
	}
	deliver, err := newSMTPDelivery(cfg, o.Timeout, nil)
	if err != nil {
		return err
	}
	summary, err := deliverPrepared(runContext, plan.Messages, o.Out+".sendlog.jsonl", o.Delay, o.RetryFailed, deliver, func(format string, args ...any) { fmt.Printf(format, args...) })
	fmt.Printf("\nSMTP accepted: %d · failed: %d · uncertain: %d · already attempted: %d\n", summary.Accepted, summary.Failed, summary.Unknown, summary.Skipped)
	if summary.Cancelled {
		fmt.Println("Sending stopped. The send log preserves attempted recipients.")
	}
	fmt.Println("SMTP acceptance does not guarantee delivery or inbox placement.")
	return err
}
