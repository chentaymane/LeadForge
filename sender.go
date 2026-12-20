package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/template"
	"time"

	gomail "github.com/wneessen/go-mail"
)

type SenderConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	TLS      string `json:"tls"`
	Username string `json:"username,omitempty"`
	From     string `json:"from"`
	ReplyTo  string `json:"reply_to,omitempty"`
}

func resolveSenderConfig() (SenderConfig, error) {
	var cfg SenderConfig
	if saved := loadConfig().Sender; saved != nil {
		cfg = *saved
	}
	cfg.Host = firstNonEmpty(os.Getenv("LEADFORGE_SMTP_HOST"), cfg.Host)
	cfg.Username = firstNonEmpty(os.Getenv("LEADFORGE_SMTP_USERNAME"), cfg.Username)
	cfg.From = firstNonEmpty(os.Getenv("LEADFORGE_SMTP_FROM"), cfg.From)
	cfg.ReplyTo = firstNonEmpty(os.Getenv("LEADFORGE_SMTP_REPLY_TO"), cfg.ReplyTo)
	cfg.TLS = strings.ToLower(firstNonEmpty(os.Getenv("LEADFORGE_SMTP_TLS"), cfg.TLS, "starttls"))
	if raw := os.Getenv("LEADFORGE_SMTP_PORT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return cfg, fmt.Errorf("LEADFORGE_SMTP_PORT must be a number")
		}
		cfg.Port = n
	}
	if cfg.Port == 0 {
		cfg.Port = 587
		if cfg.TLS == "implicit" {
			cfg.Port = 465
		}
	}
	return cfg, nil
}

func singleMailAddress(value string) (*mail.Address, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return nil, fmt.Errorf("email header contains a control character")
	}
	address, err := mail.ParseAddress(strings.TrimSpace(value))
	if err != nil || !validMailboxSyntax(address.Address) {
		return nil, fmt.Errorf("invalid email address %q", terminalText(value))
	}
	return address, nil
}

func validateSenderConfig(cfg SenderConfig, delivery bool) error {
	if _, err := singleMailAddress(cfg.From); err != nil {
		return fmt.Errorf("sender address: %w; run 'leadforge send setup' or pass --from", err)
	}
	if cfg.ReplyTo != "" {
		if _, err := singleMailAddress(cfg.ReplyTo); err != nil {
			return fmt.Errorf("reply-to: %w", err)
		}
	}
	if !delivery {
		return nil
	}
	if err := validateSMTPServer(cfg); err != nil {
		return err
	}
	if cfg.Username != "" && os.Getenv("LEADFORGE_SMTP_PASSWORD") == "" {
		return fmt.Errorf("set LEADFORGE_SMTP_PASSWORD in your terminal; passwords are not stored in the project")
	}
	return nil
}

type mailTemplates struct {
	subject *template.Template
	plain   *template.Template
	html    *htmltemplate.Template
}

func parseMailTemplates(subject, plain, html string) (mailTemplates, error) {
	var result mailTemplates
	var err error
	if strings.TrimSpace(subject) == "" || strings.TrimSpace(plain) == "" {
		return result, fmt.Errorf("provide a subject and a non-empty plain-text template")
	}
	result.subject, err = template.New("subject").Option("missingkey=error").Parse(subject)
	if err != nil {
		return result, fmt.Errorf("subject template: %w", err)
	}
	result.plain, err = template.New("message").Option("missingkey=error").Parse(plain)
	if err != nil {
		return result, fmt.Errorf("message template: %w", err)
	}
	if html != "" {
		result.html, err = htmltemplate.New("html").Option("missingkey=error").Parse(html)
		if err != nil {
			return result, fmt.Errorf("HTML template: %w", err)
		}
	}
	return result, nil
}

type RenderedMail struct {
	ID              string `json:"id"`
	To              string `json:"to"`
	TemplateContact string `json:"template_contact"`
	From            string `json:"from"`
	ReplyTo         string `json:"reply_to,omitempty"`
	Subject         string `json:"subject"`
	Text            string `json:"text"`
	HTML            string `json:"html,omitempty"`
	UnsubscribeURL  string `json:"unsubscribe_url,omitempty"`
	Test            bool   `json:"test"`
}

func templateFields(contact Contact, cfg SenderConfig) map[string]string {
	fields := map[string]string{}
	for _, key := range []string{"email", "name", "person_name", "first_name", "last_name", "business_name", "company", "unsubscribe_url"} {
		fields[key] = ""
	}
	for k, v := range contact.Fields {
		fields[k] = v
	}
	fields["email"] = contact.Email
	fields["person_name"] = firstNonEmpty(fields["person_name"], fields["name"])
	fields["name"] = firstNonEmpty(fields["name"], fields["person_name"])
	fields["business_name"] = firstNonEmpty(fields["business_name"], fields["company"])
	if fields["first_name"] == "" {
		if parts := strings.Fields(fields["person_name"]); len(parts) > 0 {
			fields["first_name"] = parts[0]
		}
	}
	from, _ := singleMailAddress(cfg.From)
	if from != nil {
		fields["sender_name"] = firstNonEmpty(from.Name, from.Address)
		fields["sender_email"] = from.Address
	}
	return fields
}

func renderMail(t mailTemplates, contact Contact, cfg SenderConfig, testTo string) (RenderedMail, error) {
	fields := templateFields(contact, cfg)
	result := RenderedMail{To: contact.Email, TemplateContact: contact.Email, From: cfg.From, ReplyTo: cfg.ReplyTo, UnsubscribeURL: fields["unsubscribe_url"]}
	var subject, plain, html bytes.Buffer
	if err := t.subject.Execute(&subject, fields); err != nil {
		return result, err
	}
	if err := t.plain.Execute(&plain, fields); err != nil {
		return result, err
	}
	if t.html != nil {
		if err := t.html.Execute(&html, fields); err != nil {
			return result, err
		}
	}
	result.Subject = strings.TrimSpace(subject.String())
	result.Text = plain.String()
	result.HTML = html.String()
	if strings.ContainsAny(result.Subject, "\r\n\x00") || result.Subject == "" {
		return result, fmt.Errorf("rendered subject must be a non-empty single line")
	}
	if strings.TrimSpace(result.Text) == "" {
		return result, fmt.Errorf("rendered message is empty")
	}
	if testTo != "" {
		address, err := singleMailAddress(testTo)
		if err != nil {
			return result, err
		}
		result.To = address.Address
		result.Subject = "[TEST] " + result.Subject
		result.Test = true
	}
	if result.UnsubscribeURL != "" {
		u, err := url.Parse(result.UnsubscribeURL)
		if err != nil || strings.ContainsAny(result.UnsubscribeURL, "\r\n\x00") || u.Scheme != "https" || u.Host == "" {
			return result, fmt.Errorf("unsubscribe_url must be a complete HTTPS URL")
		}
	}
	digest := sha256.Sum256([]byte(strings.Join([]string{result.From, result.ReplyTo, result.To, result.Subject, result.Text, result.HTML, result.UnsubscribeURL}, "\x00")))
	result.ID = hex.EncodeToString(digest[:])
	return result, nil
}

func composeMail(r RenderedMail) (*gomail.Msg, error) {
	message := gomail.NewMsg(gomail.WithNoDefaultUserAgent())
	if err := message.From(r.From); err != nil {
		return nil, err
	}
	if err := message.To(r.To); err != nil {
		return nil, err
	}
	if r.ReplyTo != "" {
		if err := message.ReplyTo(r.ReplyTo); err != nil {
			return nil, err
		}
	}
	message.Subject(r.Subject)
	message.SetBodyString(gomail.TypeTextPlain, r.Text)
	if r.HTML != "" {
		message.AddAlternativeString(gomail.TypeTextHTML, r.HTML)
	}
	from, err := singleMailAddress(r.From)
	if err != nil {
		return nil, err
	}
	domain := strings.SplitN(from.Address, "@", 2)[1]
	message.SetMessageIDWithValue(r.ID + "@" + domain)
	if r.UnsubscribeURL != "" {
		message.SetListUnsubscribe(r.UnsubscribeURL)
	}
	return message, nil
}

type deliveryResult struct {
	Status string
	Err    error
}
type mailDelivery func(context.Context, *gomail.Msg) deliveryResult

func newSMTPDelivery(cfg SenderConfig, timeout time.Duration, tlsConfig *tls.Config) (mailDelivery, error) {
	return smtpDeliveryWithPassword(cfg, timeout, tlsConfig, os.Getenv("LEADFORGE_SMTP_PASSWORD"))
}

func smtpDeliveryWithPassword(cfg SenderConfig, timeout time.Duration, tlsConfig *tls.Config, password string) (mailDelivery, error) {
	// Always validate the certificate and require encryption. The optional TLS
	// config is for callers supplying a trusted CA pool, not a CLI bypass.
	if tlsConfig == nil {
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.Host}
	}
	if tlsConfig.InsecureSkipVerify {
		return nil, fmt.Errorf("TLS certificate verification must stay enabled")
	}
	opts := []gomail.Option{gomail.WithPort(cfg.Port), gomail.WithTimeout(timeout), gomail.WithTLSConfig(tlsConfig), gomail.WithTLSPolicy(gomail.TLSMandatory)}
	if cfg.TLS == "implicit" {
		opts = append(opts, gomail.WithSSL())
	}
	if cfg.Username != "" {
		opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover), gomail.WithUsername(cfg.Username), gomail.WithPassword(password))
	}
	client, err := gomail.NewClient(cfg.Host, opts...)
	if err != nil {
		return nil, err
	}
	return func(parent context.Context, message *gomail.Msg) deliveryResult {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		connection, err := client.DialToSMTPClientWithContext(ctx)
		if err != nil {
			return deliveryResult{Status: "failed", Err: redactSendError(err, password)}
		}
		stop := context.AfterFunc(ctx, func() { _ = connection.Close() })
		defer stop()
		err = client.SendWithSMTPClient(connection, message)
		// A QUIT failure cannot undo a positive DATA acknowledgement. Never turn
		// that into a retry that would duplicate an already accepted message.
		_ = client.CloseWithSMTPClient(connection)
		if err == nil {
			return deliveryResult{Status: "accepted"}
		}
		status := "unknown"
		var sendErr *gomail.SendError
		if errors.As(err, &sendErr) {
			switch sendErr.Reason {
			case gomail.ErrGetSender, gomail.ErrGetRcpts, gomail.ErrSMTPMailFrom, gomail.ErrSMTPRcptTo, gomail.ErrSMTPData, gomail.ErrConnCheck, gomail.ErrNoUnencoded:
				status = "failed"
			}
		}
		return deliveryResult{Status: status, Err: redactSendError(err, password)}
	}, nil
}

func redactSendError(err error, password string) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	if password != "" {
		message = strings.ReplaceAll(message, password, "[redacted]")
	}
	return fmt.Errorf("%s", terminalText(message))
}

func validateSMTPServer(cfg SenderConfig) error {
	if cfg.Host == "" || strings.ContainsAny(cfg.Host, "/\\\r\n\x00 ") {
		return fmt.Errorf("configure a valid SMTP hostname with 'leadforge send setup'")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("SMTP port must be between 1 and 65535")
	}
	if cfg.TLS != "starttls" && cfg.TLS != "implicit" {
		return fmt.Errorf("SMTP TLS mode must be starttls or implicit")
	}
	return nil
}
