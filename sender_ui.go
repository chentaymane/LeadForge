package main

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

//go:embed templates/subject.txt
var exampleMailSubject string

//go:embed templates/message.txt
var exampleMailText string

//go:embed templates/message.html
var exampleMailHTML string

func initMailTemplates(args []string) error {
	fs := flag.NewFlagSet("send init", flag.ContinueOnError)
	dir := fs.String("dir", "mail-templates", "directory for editable example templates")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("use --dir for the template directory")
	}
	files := []struct{ name, body string }{{"subject.txt", exampleMailSubject}, {"message.txt", exampleMailText}, {"message.html", exampleMailHTML}}
	for _, file := range files {
		if _, err := os.Stat(filepath.Join(*dir, file.name)); !os.IsNotExist(err) {
			return fmt.Errorf("template already exists or is unreadable: %s", filepath.Join(*dir, file.name))
		}
	}
	for _, file := range files {
		if err := writePrivateFile(filepath.Join(*dir, file.name), []byte(file.body)); err != nil {
			return err
		}
	}
	fmt.Printf("Created editable subject, text and HTML templates in %s\n", *dir)
	return nil
}

func runSenderSetup(args []string, prompt *Prompter) error {
	cfg, err := resolveSenderConfig()
	if err != nil {
		return err
	}
	if len(args) > 0 {
		fs := flag.NewFlagSet("send setup", flag.ContinueOnError)
		fs.StringVar(&cfg.Host, "host", cfg.Host, "SMTP server hostname")
		fs.IntVar(&cfg.Port, "port", cfg.Port, "SMTP port (usually 587 for STARTTLS, 465 for implicit TLS)")
		fs.StringVar(&cfg.TLS, "tls", cfg.TLS, "starttls or implicit")
		fs.StringVar(&cfg.Username, "username", cfg.Username, "SMTP login name; password comes from LEADFORGE_SMTP_PASSWORD")
		fs.StringVar(&cfg.From, "from", cfg.From, "your sender address, optionally Name <email>")
		fs.StringVar(&cfg.ReplyTo, "reply-to", cfg.ReplyTo, "optional reply address")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("unexpected sender setup arguments")
		}
		portSet := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "port" {
				portSet = true
			}
		})
		if !portSet && cfg.TLS == "implicit" {
			cfg.Port = 465
		}
	} else {
		if prompt == nil {
			prompt = newPrompter()
		}
		fmt.Println("\nSMTP sender setup — use the account settings supplied by your email provider.")
		cfg.Host = prompt.ask("SMTP hostname", cfg.Host)
		cfg.TLS = prompt.ask("Encryption (starttls or implicit)", cfg.TLS)
		defaultPort := cfg.Port
		if cfg.TLS == "implicit" && defaultPort == 587 {
			defaultPort = 465
		}
		port, err := strconv.Atoi(prompt.ask("SMTP port", strconv.Itoa(defaultPort)))
		if err != nil {
			return fmt.Errorf("invalid SMTP port")
		}
		cfg.Port = port
		cfg.Username = prompt.ask("SMTP username (blank for an authenticated network relay)", cfg.Username)
		cfg.From = prompt.ask("From address, e.g. Your Name <you@yourdomain.com>", cfg.From)
		cfg.ReplyTo = prompt.ask("Reply-to address (optional)", cfg.ReplyTo)
		if prompt.closed {
			return fmt.Errorf("sender setup cancelled: input closed")
		}
	}
	if err := validateSenderConfig(cfg, false); err != nil {
		return err
	}
	if err := validateSMTPServer(cfg); err != nil {
		return err
	}
	saved := loadConfig()
	saved.Sender = &cfg
	if err := saveConfig(saved); err != nil {
		return err
	}
	fmt.Printf("Saved SMTP settings for %s at %s:%d (%s).\n", terminalText(cfg.From), terminalText(cfg.Host), cfg.Port, cfg.TLS)
	if cfg.Username != "" {
		fmt.Println("Set LEADFORGE_SMTP_PASSWORD in your terminal before sending. The password is not stored in config.")
	}
	return nil
}

func runSenderMenu(prompt *Prompter) {
	choice := prompt.selectOption("Template email sender", []string{"Configure SMTP account", "Create example templates", "Preview personalized messages", "Send one test to my inbox", "Send messages from a contact file", "Back"})
	if choice < 0 || choice == 5 {
		return
	}
	if choice == 0 {
		if err := runSenderSetup(nil, prompt); err != nil {
			fmt.Println(red(err.Error()))
		}
		return
	}
	if choice == 1 {
		if err := initMailTemplates([]string{"--dir", prompt.ask("Template directory", "mail-templates")}); err != nil {
			fmt.Println(red(err.Error()))
		}
		return
	}
	file := prompt.ask("Contact file (use verified.ready.csv after verification)", "verified.ready.csv")
	subject := prompt.ask("Subject template file", "mail-templates/subject.txt")
	body := prompt.ask("Plain-text template file", "mail-templates/message.txt")
	html := prompt.ask("HTML template file (optional)", "")
	out := prompt.ask("Campaign output basename (reuse it to avoid duplicate sends)", "campaign")
	args := []string{"--file", file, "--subject-file", subject, "--template", body, "--out", out}
	if html != "" {
		args = append(args, "--html-template", html)
	}
	if path := prompt.ask("Suppression/unsubscribe list file (optional)", ""); path != "" {
		args = append(args, "--suppress", path)
	}
	if choice == 3 {
		to := prompt.ask("Your test inbox address", "")
		if to == "" {
			return
		}
		args = append(args, "--test-to", to)
	}
	// Produce a concrete preview before the user decides to transmit anything.
	if err := runSendCommand(args); err != nil {
		fmt.Println(red(err.Error()))
		return
	}
	if choice == 2 {
		return
	}
	if !prompt.confirm("Send the previewed message(s) through your configured SMTP account now?", false) {
		return
	}
	withRunContext(func() {
		if err := runSendCommand(append(args, "--send")); err != nil {
			fmt.Println(red(err.Error()))
		}
	})
}
