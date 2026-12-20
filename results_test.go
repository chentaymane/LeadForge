package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSavedResults(t *testing.T) {
	root := t.TempDir()
	write := func(run, name, data string) {
		t.Helper()
		dir := filepath.Join(root, "run-"+run)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "search.json", `{"batch":"run-a","title":"Bookshops"}`)
	write("a", "leads.progress.json", `{"leads":[{"email":"old@example.org"}]}`)
	write("a", "leads.json", `{"leads":[{"email":" Sales@Example.org ","verified":true,"verification_status":"valid","sources":["site-a"]},{"email":"second@example.org"}]}`)
	write("b", "leads.progress.json", `{"leads":[{"email":"sales@example.org","verification_status":"invalid","suppressed":true,"business_name":"Books","sources":["site-b","site-a"]}]}`)
	write("c", "checked.json", `{"leads":[{"email":"private@example.org"}]}`)
	write("d", "leads.json", "broken")
	get := func(query string) resultList {
		t.Helper()
		ws := newBrowserWorkspace(root, "localhost")
		req := httptest.NewRequest("GET", "http://localhost/api/results"+query, nil)
		req.Header.Set("X-LeadForge-Token", ws.token)
		response := httptest.NewRecorder()
		ws.handler().ServeHTTP(response, req)
		var list resultList
		if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	for range 2 {
		list := get("")
		if list.Groups["run-a"] == nil || list.Groups["run-a"].Title != "Bookshops" || list.Searches != 2 || list.Total != 3 || len(list.Leads) != 2 || list.Skipped != 1 {
			t.Fatalf("wrong totals: %+v", list)
		}
		row := list.Leads[0]
		if row["email"] != "sales@example.org" || row["verified"] != false || row["verification_status"] != "invalid" || row["business_name"] != "Books" || row["suppressed"] != true || row["occurrences"] != float64(2) || len(row["sources"].([]any)) != 2 {
			t.Fatalf("incorrect merge: %+v", row)
		}
	}
	if list := get("?batch=run-a"); list.Searches != 1 || list.Total != 2 || list.Leads[0]["occurrences"] != float64(1) {
		t.Fatalf("batch: %+v", list)
	}
}

func TestMultiSearchQueue(t *testing.T) {
	ws := newBrowserWorkspace(t.TempDir(), "localhost")
	// Occupy both slots to inspect the queued jobs without network traffic.
	for range 2 {
		_, cancel := context.WithCancel(context.Background())
		defer cancel()
		ws.jobs = append(ws.jobs, &browserJob{Kind: "Discovery", cancel: cancel})
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.Form = map[string][]string{"niche": {" Book shops\r\nBOOK  SHOPS\n\nGift shops"}, "target": {"24"}, "duration": {"5m"}, "location": {"Paris"}}
	jobs, err := ws.startDiscovery(r)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("jobs: %v %v", jobs, err)
	}
	for i, j := range jobs {
		if j.Status != "Queued" || j.Batch != jobs[0].ID {
			t.Fatal("unexpected group")
		}
		o := j.pending.Discovery
		if o.Niche != []string{"Book shops", "Gift shops"}[i] || o.Location != "Paris" || o.Target != 24 || o.Duration != 5*time.Minute || o.OutDir != j.dir {
			t.Fatalf("%+v", o)
		}
	}
	req := httptest.NewRequest("POST", "http://localhost/api/jobs/"+jobs[0].ID+"/stop", nil)
	req.Header.Set("X-LeadForge-Token", ws.token)
	ws.handler().ServeHTTP(httptest.NewRecorder(), req)
	if jobs[0].pending != nil || jobs[0].Status != "Stopped" || jobs[1].Status != "Queued" {
		t.Fatal("queued cancellation failed")
	}
	r.Form.Set("niche", strings.Join(makeQueries(51), "\n"))
	if _, err := ws.startDiscovery(r); err == nil {
		t.Fatal("oversized batch accepted")
	}
}
func makeQueries(n int) []string {
	var q []string
	for i := 1; i <= n; i++ {
		q = append(q, strings.Repeat("q", i))
	}
	return q
}
