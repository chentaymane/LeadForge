package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type VerificationRow struct {
	Email string `json:"email"`
	VerifyResult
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
	workers := fs.Int("workers", 6, "parallel verification workers (1-32)")
	duration := fs.Duration("duration", 0, "overall time budget; saves partial results when reached")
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
	if strings.TrimSpace(*out) == "" {
		return fmt.Errorf("output basename cannot be empty")
	}
	var contacts []Contact
	var err error
	if *file != "" {
		contacts, err = readContactFile(*file)
	} else {
		contacts, err = readContacts([]byte(*email))
	}
	if err != nil {
		return err
	}
	if *workers < 1 || *workers > 32 {
		return fmt.Errorf("workers must be between 1 and 32")
	}
	if *duration < 0 {
		return fmt.Errorf("duration cannot be negative")
	}
	for _, ext := range []string{".csv", ".json", ".ready.csv"} {
		if *file != "" && *file != "-" && sameFilePath(*file, *out+ext) {
			return fmt.Errorf("output would overwrite the input file; choose another --out")
		}
	}
	if *duration > 0 {
		parent := runContext
		ctx, cancel := context.WithTimeout(parent, *duration)
		runContext = ctx
		defer func() { cancel(); runContext = parent }()
	}
	rows := make([]VerificationRow, len(contacts))
	checked := make([]bool, len(contacts))
	indices := make([]int, len(contacts))
	for i, c := range contacts {
		indices[i] = i
		rows[i] = VerificationRow{Email: c.Email, VerifyResult: VerifyResult{Status: "unknown", Reason: "Not checked: run stopped before verification."}}
	}
	var done atomic.Int32
	mapPool(indices, *workers, func(i int) {
		rows[i] = VerificationRow{Email: contacts[i].Email, VerifyResult: verifyAddress(contacts[i].Email, *timeout, *smtp)}
		checked[i] = true
		n := done.Add(1)
		if !*asJSON {
			fmt.Printf("  %s %d/%d  %-40s %s\n", cyan("·"), n, len(contacts), terminalText(contacts[i].Email), verifyStatusLabel(rows[i].Status))
		}
	})
	counts := map[string]int{}
	var records, ready []map[string]string
	var jsonRecords []map[string]any
	columnSet := map[string]bool{}
	columns := []string{"email", "status", "verified", "mx_valid", "smtp", "role", "disposable", "reason", "verification_checked"}
	for _, column := range columns {
		columnSet[column] = true
	}
	for i, row := range rows {
		counts[row.Status]++
		record := map[string]string{}
		for k, v := range contacts[i].Fields {
			record[k] = v
		}
		record["email"] = row.Email
		record["status"] = row.Status
		record["verification_status"] = row.Status
		record["reason"] = row.Reason
		record["verification_reason"] = row.Reason
		record["smtp"] = row.SMTP
		record["verified"] = strconv.FormatBool(row.Verified)
		record["mx_valid"] = strconv.FormatBool(row.MXValid)
		record["role"] = strconv.FormatBool(row.Role)
		record["disposable"] = strconv.FormatBool(row.Disposable)
		record["verification_checked"] = strconv.FormatBool(checked[i])
		records = append(records, record)
		if checked[i] && !row.Disposable && !strings.EqualFold(record["unsubscribed"], "true") && !strings.EqualFold(record["suppressed"], "true") && (row.Status == "valid" || row.Status == "domain_valid") {
			ready = append(ready, record)
		}
		jsonRecord := map[string]any{}
		for k, v := range record {
			jsonRecord[k] = v
			columnSet[k] = true
		}
		for _, key := range []string{"verified", "mx_valid", "role", "disposable", "verification_checked"} {
			jsonRecord[key] = record[key] == "true"
		}
		jsonRecord["mx_records"] = row.MXRecord
		jsonRecords = append(jsonRecords, jsonRecord)
	}
	var extra []string
	for k := range columnSet {
		if !containsString(columns, k) {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	columns = append(columns, extra...)
	stats := map[string]int{"emails": len(rows), "checked": int(done.Load()), "not_checked": len(rows) - int(done.Load()), "ready": len(ready)}
	for _, status := range []string{"valid", "domain_valid", "catchall", "unknown", "invalid"} {
		stats[status] = counts[status]
	}
	payload := map[string]any{"leads": jsonRecords, "stats": stats, "complete": !isCancelled(), "generated_at": time.Now().UTC().Format(time.RFC3339)}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	csvBytes, err := contactCSV(records, columns)
	if err != nil {
		return err
	}
	readyBytes, err := contactCSV(ready, columns)
	if err != nil {
		return err
	}
	for _, file := range []struct {
		path string
		data []byte
	}{{*out + ".json", append(b, '\n')}, {*out + ".csv", csvBytes}, {*out + ".ready.csv", readyBytes}} {
		if err := writePrivateFile(file.path, file.data); err != nil {
			return err
		}
	}
	if *asJSON {
		fmt.Println(string(b))
	} else {
		if isCancelled() {
			fmt.Println(yellow("Verification stopped; partial results were saved, including unchecked rows."))
		}
		fmt.Printf("\n%s %d checked · %d ready · %d invalid · %d unchecked\n", bold("Results:"), done.Load(), len(ready), counts["invalid"], stats["not_checked"])
		fmt.Printf("%s %s.json, %s.csv and %s.ready.csv\n", green("Wrote"), *out, *out, *out)
		fmt.Println(dim("Ready includes mail-routing checks; it does not guarantee mailbox delivery or inbox placement."))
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

func sameFilePath(a, b string) bool {
	if aa, errA := os.Stat(a); errA == nil {
		if bb, errB := os.Stat(b); errB == nil && os.SameFile(aa, bb) {
			return true
		}
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb)
}
