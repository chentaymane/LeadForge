package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type VerificationRow struct {
	Email string `json:"email"`
	VerifyResult
}

// Accept LeadForge JSON, arrays of addresses/objects, CSV with an email column,
// and one-address-per-line text. Invalid entries remain visible in the report.
func readEmailList(data []byte) ([]string, error) {
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	var emails []string
	if strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
		var value any
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		var collect func(any)
		collect = func(v any) {
			switch x := v.(type) {
			case string:
				emails = append(emails, x)
			case []any:
				for _, it := range x {
					collect(it)
				}
			case map[string]any:
				if e, ok := x["email"].(string); ok {
					emails = append(emails, e)
				} else if v, ok := x["leads"]; ok {
					collect(v)
				} else if v, ok := x["emails"]; ok {
					collect(v)
				}
			}
		}
		collect(value)
	} else {
		reader := csv.NewReader(strings.NewReader(text))
		reader.FieldsPerRecord = -1
		rows, err := reader.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("invalid CSV/text: %w", err)
		}
		column := -1
		if len(rows) > 0 {
			for i, h := range rows[0] {
				if strings.EqualFold(strings.TrimSpace(h), "email") {
					column = i
					rows = rows[1:]
					break
				}
			}
		}
		for _, row := range rows {
			if column >= 0 {
				if column < len(row) {
					emails = append(emails, row[column])
				}
				continue
			}
			for _, cell := range row {
				emails = append(emails, strings.Split(cell, ";")...)
			}
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, email := range emails {
		email = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(email, "\ufeff")))
		if email != "" && !seen[email] {
			out = append(out, email)
			seen[email] = true
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no email addresses found; use TXT, CSV with an email column, or LeadForge JSON")
	}
	if len(out) > 10000 {
		return nil, fmt.Errorf("maximum 10,000 addresses per batch")
	}
	return out, nil
}

func verifyStatusLabel(status string) string {
	switch status {
	case "valid":
		return green("✓ valid")
	case "domain_valid":
		return cyan("✓ mx-ok")
	case "catchall":
		return yellow("catch-all")
	case "invalid":
		return red("✗ invalid")
	case "unknown":
		return dim("? unknown")
	default:
		return status
	}
}

func verifyUsage(fs *flag.FlagSet) {
	fmt.Fprintln(os.Stderr, bold("LeadForge verify")+" — check email lists for validity without sending mail")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, bold("USAGE"))
	fmt.Fprintln(os.Stderr, "  leadforge verify --email a@b.com,c@d.com")
	fmt.Fprintln(os.Stderr, "  leadforge verify --file leads.csv --smtp --out checked")
	fmt.Fprintln(os.Stderr, "  cat emails.txt | leadforge verify --file - --json")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, bold("CHECKS"))
	fmt.Fprintln(os.Stderr, "  syntax · disposable domain · DNS MX / DoH · optional SMTP RCPT (no DATA)")
	fmt.Fprintln(os.Stderr, "  statuses: valid, domain_valid, catchall, unknown, invalid")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, bold("OPTIONS"))
	fs.PrintDefaults()
}

func runVerifyCommand(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	file := fs.String("file", "", "TXT, CSV or JSON email list; - for stdin")
	email := fs.String("email", "", "comma-separated addresses")
	out := fs.String("out", "verified", "output base path")
	smtp := fs.Bool("smtp", false, "check SMTP mailbox acceptance (never sends a message)")
	asJSON := fs.Bool("json", false, "print JSON")
	timeout := fs.Duration("timeout", 6*time.Second, "timeout per network operation")
	fs.Usage = func() { verifyUsage(fs) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments; use --email or --file")
	}
	if *file != "" && *email != "" {
		return fmt.Errorf("choose either --file or --email")
	}
	if *timeout <= 0 || *timeout > 30*time.Second {
		return fmt.Errorf("timeout must be between 0 and 30s")
	}
	if *file == "" && *email == "" {
		fs.Usage()
		return fmt.Errorf("provide --email or --file")
	}
	var data []byte
	var err error
	if *file == "-" {
		data, err = io.ReadAll(io.LimitReader(os.Stdin, 10<<20))
	} else if *file != "" {
		data, err = os.ReadFile(*file)
	} else {
		data = []byte(*email)
	}
	if err != nil {
		return err
	}
	emails, err := readEmailList(data)
	if err != nil {
		return err
	}
	rows := make([]VerificationRow, len(emails))
	indices := make([]int, len(emails))
	for i := range indices {
		indices[i] = i
	}
	var done atomic.Int32
	mapPool(indices, 6, func(i int) {
		rows[i] = VerificationRow{Email: emails[i], VerifyResult: verifyAddress(emails[i], *timeout, *smtp)}
		n := done.Add(1)
		if !*asJSON {
			fmt.Printf("  %s %d/%d  %-40s %s\n", cyan("·"), n, len(emails), terminalText(emails[i]), verifyStatusLabel(rows[i].Status))
		}
	})
	if isCancelled() {
		return fmt.Errorf("verification cancelled")
	}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.Status]++
	}
	stats := map[string]int{"emails": len(rows)}
	for _, status := range []string{"valid", "domain_valid", "catchall", "unknown", "invalid"} {
		stats[status] = counts[status]
	}
	payload := map[string]any{"leads": rows, "stats": stats, "generated_at": time.Now().UTC().Format(time.RFC3339)}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(*out+".json", append(b, '\n'), 0600); err != nil {
		return err
	}
	var sb strings.Builder
	cw := csv.NewWriter(&sb)
	_ = cw.Write([]string{"email", "status", "verified", "mx_valid", "smtp", "role", "disposable", "reason"})
	for _, r := range rows {
		_ = cw.Write([]string{verificationCSVCell(r.Email), r.Status, fmt.Sprint(r.Verified), fmt.Sprint(r.MXValid), r.SMTP, fmt.Sprint(r.Role), fmt.Sprint(r.Disposable), r.Reason})
	}
	cw.Flush()
	if err = os.WriteFile(*out+".csv", []byte(sb.String()), 0600); err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(b))
	} else {
		parts := []string{}
		for _, status := range []string{"valid", "domain_valid", "catchall", "unknown", "invalid"} {
			if counts[status] > 0 {
				parts = append(parts, fmt.Sprintf("%s=%d", status, counts[status]))
			}
		}
		fmt.Printf("\n%s %s\n", bold("Results:"), strings.Join(parts, " · "))
		fmt.Printf("%s %s.json and %s.csv\n", green("Wrote"), *out, *out)
	}
	return nil
}

func verificationCSVCell(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed != "" && strings.ContainsAny(trimmed[:1], "=+-@") {
		return "'" + value
	}
	return value
}
