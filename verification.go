package main

import (
	"context"
	"encoding/json"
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
		return "✓ valid"
	case "domain_valid":
		return "✓ mx-ok"
	case "catchall":
		return "catch-all"
	case "invalid":
		return "✗ invalid"
	case "unknown":
		return "? unknown"
	default:
		return status
	}
}

type verificationTask struct {
	File, Out string
	SMTP      bool
	Duration  time.Duration
}

func verifyList(job verificationTask) error {
	file, out, duration := job.File, job.Out, job.Duration
	contacts, err := readContactFile(file)
	if err != nil {
		return err
	}
	if duration < 0 {
		return fmt.Errorf("duration cannot be negative")
	}
	for _, ext := range []string{".csv", ".json", ".ready.csv"} {
		if sameFilePath(file, out+ext) {
			return fmt.Errorf("output would overwrite the input file")
		}
	}
	if duration > 0 {
		parent := runContext
		ctx, cancel := context.WithTimeout(parent, duration)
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
	mapPool(indices, 6, func(i int) {
		rows[i] = VerificationRow{Email: contacts[i].Email, VerifyResult: verifyAddress(contacts[i].Email, 6*time.Second, job.SMTP)}
		checked[i] = true
		n := done.Add(1)

		fmt.Printf("  %s %d/%d  %-40s %s\n", "·", n, len(contacts), logText(contacts[i].Email), verifyStatusLabel(rows[i].Status))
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
	}{{out + ".json", append(b, '\n')}, {out + ".csv", csvBytes}, {out + ".ready.csv", readyBytes}} {
		if err := writePrivateFile(file.path, file.data); err != nil {
			return err
		}
	}
	if isCancelled() {
		fmt.Println("Verification stopped; partial results were saved, including unchecked rows.")
	}
	fmt.Printf("\n%s %d checked · %d ready · %d invalid · %d unchecked\n", "Results:", done.Load(), len(ready), counts["invalid"], stats["not_checked"])
	fmt.Printf("%s %s.json, %s.csv and %s.ready.csv\n", "Wrote", out, out, out)
	fmt.Println("Ready includes mail-routing checks; it does not guarantee mailbox delivery or inbox placement.")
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
