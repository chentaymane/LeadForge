package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBrowserWorkspaceLocalSessionBoundary(t *testing.T) {
	workspace := newBrowserWorkspace(t.TempDir(), "127.0.0.1:12345")
	handler := workspace.handler()
	for _, test := range []struct {
		name, host, path, token, origin string
		status                          int
	}{
		{"workspace", workspace.host, "/", "", "", http.StatusOK},
		{"invalid host", "example.org", "/", "", "", http.StatusForbidden},
		{"missing token", workspace.host, "/api/jobs", "", "", http.StatusForbidden},
		{"foreign origin", workspace.host, "/api/jobs", workspace.token, "https://example.org", http.StatusForbidden},
		{"local session", workspace.host, "/api/jobs", workspace.token, "http://" + workspace.host, http.StatusOK},
		{"unlisted file", workspace.host, "/api/jobs/some-id/files/contacts.input", workspace.token, "", http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", "http://"+test.host+test.path, nil)
			request.Header.Set("Origin", test.origin)
			request.Header.Set("X-LeadForge-Token", test.token)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("got %d, want %d", response.Code, test.status)
			}
			if test.path == "/" && test.status == 200 && (!strings.Contains(response.Body.String(), workspace.token) || !strings.Contains(response.Body.String(), "LeadForge Workspace")) {
				t.Fatal("workspace entry point was not served")
			}
		})
	}
}

func TestBrowserActivityMetadata(t *testing.T) {
	dir := t.TempDir()
	workspace := newBrowserWorkspace(dir, "127.0.0.1:12345")
	started := time.Now().UTC()
	workspace.jobs = []*browserJob{{ID: "run-123", Kind: "Discovery", Title: "Bookshops", Started: started, dir: dir, Status: "Running"}}
	read := func() string {
		t.Helper()
		response := httptest.NewRecorder()
		workspace.listJobs(response, httptest.NewRequest("GET", "/api/jobs", nil))
		var rows []struct {
			Title, Checkpoint string
			Started           time.Time
		}
		if err := json.Unmarshal(response.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Title != "Bookshops" || !rows[0].Started.Equal(started) {
			t.Fatalf("unexpected metadata: %+v", rows)
		}
		return rows[0].Checkpoint
	}
	if read() != "" {
		t.Fatal("unexpected initial checkpoint")
	}
	if err := os.WriteFile(filepath.Join(dir, "leads.progress.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if revision := read(); revision == "" || read() != revision {
		t.Fatal("expected a stable checkpoint revision")
	}
}

// Exercise the documented first run without an SMTP account or external requests.
func TestQuickStartPreview(t *testing.T) {
	t.Setenv("LEADFORGE_CONFIG_DIR", t.TempDir())
	for _, name := range []string{"HOST", "USERNAME", "PASSWORD", "PORT", "TLS", "FROM", "REPLY_TO"} {
		t.Setenv("LEADFORGE_SMTP_"+name, "")
	}
	workspace := newBrowserWorkspace(t.TempDir(), "localhost")
	handler := workspace.handler()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for key, value := range map[string]string{"kind": "Preview", "from": "publisher@example.org", "subject": strings.TrimSpace(exampleMailSubject), "body": exampleMailText, "html": exampleMailHTML} {
		if err := form.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("contacts", "shops.csv")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("docs", "shops.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "http://localhost/api/jobs", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("X-LeadForge-Token", workspace.token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != 200 {
		t.Fatalf("preview: %s", res.Body.String())
	}
	var result struct{ ID string }
	if err = json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	j := workspace.findJob(result.ID)
	if j == nil || j.Status != "Ready" {
		t.Fatal("preview is not ready")
	}
	if len(j.plan.Messages) != 2 || len(j.plan.Skipped) != 1 || j.plan.Skipped[0].Email != "hello@birchink.example" || !strings.Contains(j.plan.Skipped[0].Reason, "unsubscribed") {
		t.Fatalf("unexpected preview: %+v", j.plan)
	}
	if !strings.Contains(j.plan.Messages[0].Text, "Mina") || !strings.Contains(j.plan.Messages[1].Subject, "Atlas Paper") {
		t.Fatal("sample contacts were not personalized")
	}
	if _, err = os.Stat(filepath.Join(workspace.root, "delivery.jsonl")); !os.IsNotExist(err) {
		t.Fatal("unexpected delivery log")
	}
}

func TestDiagnosticsRejectUnavailableStorage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEADFORGE_CONFIG_DIR", path)
	if err := runDoctor(); err == nil {
		t.Fatal("storage failure reported as healthy")
	}
}
