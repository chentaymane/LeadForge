package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
