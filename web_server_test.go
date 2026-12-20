package main

import (
	"encoding/json"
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
