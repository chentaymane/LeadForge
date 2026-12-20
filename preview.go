package main

import (
	"bytes"
	"encoding/json"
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
	Template        string
	HTML            string
	Out             string
	Suppress        string
	TestTo          string
	Limit           int
	Delay           time.Duration
	Timeout         time.Duration
	AllowUnverified bool
	HistoryPath     string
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
		return plan, fmt.Errorf("Choose a contact list and enter a message template.")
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
	if err := validateSenderConfig(cfg); err != nil {
		return plan, err
	}
	contacts, err := readContactFile(o.File)
	if err != nil {
		return plan, err
	}
	subject := o.Subject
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
		if alreadyAttempted(history[rendered.ID], false) {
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
	for _, input := range []string{o.File, o.Template, o.HTML, o.Suppress} {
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
