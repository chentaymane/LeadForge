package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type sendLogEntry struct {
	ID     string `json:"id"`
	Email  string `json:"email"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Time   string `json:"time"`
}

func readSendHistory(path string) (map[string]string, error) {
	history := map[string]string{}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return history, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	line := 0
	for scanner.Scan() {
		line++
		var entry sendLogEntry
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil || entry.ID == "" {
			return nil, fmt.Errorf("send log line %d is incomplete; review the log before resending", line)
		}
		if entry.Email == "" {
			return nil, fmt.Errorf("send log line %d has no recipient; review it before resending", line)
		}
		switch entry.Status {
		case "pending", "accepted", "failed", "unknown":
		default:
			return nil, fmt.Errorf("send log line %d has an invalid status; review it before resending", line)
		}
		history[entry.ID] = entry.Status
	}
	return history, scanner.Err()
}

func alreadyAttempted(status string, retryFailed bool) bool {
	return status != "" && !(status == "failed" && retryFailed)
}

func appendSendEntry(f *os.File, entry sendLogEntry) error {
	entry.Time = time.Now().UTC().Format(time.RFC3339)
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if _, err = f.Write(append(b, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

type sendSummary struct {
	Accepted  int  `json:"accepted"`
	Failed    int  `json:"failed"`
	Unknown   int  `json:"unknown"`
	Skipped   int  `json:"skipped"`
	Cancelled bool `json:"cancelled"`
}

func deliverPrepared(ctx context.Context, messages []RenderedMail, path string, delay time.Duration, retryFailed bool, deliver mailDelivery, logf func(string, ...any)) (sendSummary, error) {
	var summary sendSummary
	if err := ensureOutputParent(path); err != nil {
		return summary, err
	}
	lockPath := path + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return summary, fmt.Errorf("cannot lock send log (another send may be running); inspect %s: %w", lockPath, err)
	}
	defer os.Remove(lockPath)
	fmt.Fprintf(lock, "pid=%d\n", os.Getpid())
	lock.Close()
	history, err := readSendHistory(path)
	if err != nil {
		return summary, err
	}
	log, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return summary, err
	}
	defer log.Close()
	if err := log.Chmod(0600); err != nil {
		return summary, err
	}
	attempted := false
	for _, r := range messages {
		if ctx.Err() != nil {
			summary.Cancelled = true
			break
		}
		if alreadyAttempted(history[r.ID], retryFailed) {
			summary.Skipped++
			continue
		}
		if attempted && !waitContext(ctx, delay) {
			summary.Cancelled = true
			break
		}
		message, err := composeMail(r)
		if err != nil {
			return summary, err
		}
		entry := sendLogEntry{ID: r.ID, Email: r.To, Status: "pending"}
		// Persist intent before contacting SMTP. A crash after DATA must not result
		// in automatic duplicate sends on the next invocation.
		if err := appendSendEntry(log, entry); err != nil {
			return summary, err
		}
		attempted = true
		result := deliver(ctx, message)
		entry.Status = result.Status
		if result.Err != nil {
			entry.Error = result.Err.Error()
		}
		switch result.Status {
		case "accepted":
			summary.Accepted++
		case "failed":
			summary.Failed++
		default:
			entry.Status = "unknown"
			summary.Unknown++
		}
		if err := appendSendEntry(log, entry); err != nil {
			return summary, fmt.Errorf("delivery attempted but log update failed; reconcile this recipient before retrying: %w", err)
		}
		history[r.ID] = entry.Status
		logf("  %s  %s\n", entry.Status, terminalText(r.To))
		if entry.Error != "" {
			logf("    %s\n", terminalText(entry.Error))
		}
		// Stop on errors instead of continuing a potentially broken campaign or
		// automatically retrying a message with an uncertain DATA acknowledgement.
		if result.Err != nil {
			return summary, fmt.Errorf("send stopped after %s result; see %s", entry.Status, path)
		}
	}
	return summary, nil
}
