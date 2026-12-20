package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type searchInfo struct {
	Created time.Time `json:"created"`
	Title   string    `json:"title"`
	Batch   string    `json:"batch"`
}

func splitSearches(text string) []string {
	seen := map[string]bool{}
	var queries []string
	for _, line := range strings.Split(text, "\n") {
		query := strings.Join(strings.Fields(line), " ")
		key := strings.ToLower(query)
		if query != "" && !seen[key] {
			queries = append(queries, query)
			seen[key] = true
		}
	}
	return queries
}

// Prepare the whole submission before publishing any jobs to the scheduler.
func (s *browserWorkspace) startDiscovery(r *http.Request) ([]*browserJob, error) {
	base, err := discoveryOptions(r, "")
	if err != nil {
		return nil, err
	}
	queries := splitSearches(base.Niche)
	if len(queries) > 50 {
		return nil, fmt.Errorf("Use up to 50 distinct searches per submission")
	}
	if len(queries) == 0 {
		queries = []string{""}
	}
	var jobs []*browserJob
	committed := false
	defer func() {
		if !committed {
			for _, j := range jobs {
				_ = os.RemoveAll(j.dir)
			}
		}
	}()
	for _, q := range queries {
		dir, err := os.MkdirTemp(s.root, "run-")
		if err != nil {
			return nil, err
		}
		opts := *base
		opts.Niche, opts.OutDir = q, dir
		title := firstNonEmpty(q, opts.Domain, strings.Join(opts.Urls, ", "), strings.Join(opts.Names, ", "))
		if opts.Location != "" {
			title += " · " + opts.Location
		}
		label := []rune(title)
		j := &browserJob{ID: filepath.Base(dir), dir: dir, Kind: "Discovery", Title: string(label[:min(100, len(label))]), Started: time.Now(), Status: "Queued", pending: &workspaceTask{Discovery: &opts}}
		jobs = append(jobs, j)
		j.Batch = jobs[0].ID
		data, err := json.Marshal(searchInfo{Title: j.Title, Batch: j.Batch, Created: j.Started})
		if err != nil {
			return nil, err
		}
		if err = os.WriteFile(filepath.Join(dir, "search.json"), data, 0600); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if runContext.Err() != nil {
		return nil, fmt.Errorf("Workspace is stopping")
	}
	s.jobs = append(jobs, s.jobs...)
	committed = true
	s.scheduleSearches()
	return jobs, nil
}

// Caller holds s.mu. Waiting time never consumes a search's own time budget.
func (s *browserWorkspace) scheduleSearches() {
	if runContext.Err() != nil {
		return
	}
	slots := 2
	for _, j := range s.jobs {
		if j.Kind == "Discovery" && j.cancel != nil {
			slots--
		}
	}
	for slots > 0 {
		var next *browserJob
		for _, j := range s.jobs {
			if j.pending != nil && (next == nil || j.Started.Before(next.Started)) {
				next = j
			}
		}
		if next == nil {
			return
		}
		task := next.pending
		next.pending = nil
		next.Status = "Running"
		next.Started = time.Now()
		s.launchWorker(next, task)
		slots--
	}
}

type searchReport struct {
	Query struct{ Niche, Location, Domain string }
	Leads []map[string]any
}

type savedGroup struct {
	searchInfo
	Count int `json:"count"`
}

type resultList struct {
	Groups   map[string]*savedGroup `json:"groups"`
	Leads    []map[string]any       `json:"leads"`
	Searches int                    `json:"searches"`
	Total    int                    `json:"total"`
	Skipped  int                    `json:"skipped"`
}

func mergeResult(dst, src map[string]any) {
	for k, v := range src {
		switch k {
		case "email", "searches", "occurrences":
			continue
		case "suppressed", "unsubscribed", "disposable":
			if strings.EqualFold(fmt.Sprint(v), "true") {
				dst[k] = true
				continue
			}
		case "sources":
			old, _ := dst[k].([]any)
			seen := map[string]bool{}
			for _, url := range old {
				seen[fmt.Sprint(url)] = true
			}
			urls, _ := v.([]any)
			for _, url := range urls {
				if !seen[fmt.Sprint(url)] {
					old = append(old, url)
					seen[fmt.Sprint(url)] = true
				}
			}
			dst[k] = old
			continue
		}
		if dst[k] == nil || dst[k] == "" {
			dst[k] = v
		}
	}
	for _, key := range []string{"verification_status", "status"} {
		if strings.EqualFold(fmt.Sprint(src[key]), "invalid") {
			dst["verification_status"] = "invalid"
			dst["verified"] = false
			dst["verification_reason"] = src["verification_reason"]
		}
	}
}

// Saved reports are the source of truth. A final report replaces its own
// checkpoint, so reloading or restarting never counts a search twice.
func (s *browserWorkspace) results(w http.ResponseWriter, r *http.Request) {
	list := resultList{Leads: []map[string]any{}, Groups: make(map[string]*savedGroup)}
	entries, err := os.ReadDir(s.root)
	if errors.Is(err, os.ErrNotExist) {
		webJSON(w, list)
		return
	}
	if err != nil {
		http.Error(w, "Could not read saved searches", 500)
		return
	}
	byEmail := map[string]map[string]any{}
	batch := r.URL.Query().Get("batch")
	for _, entry := range entries {
		if r.Context().Err() != nil {
			return
		}
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "run-") {
			continue
		}
		dir := filepath.Join(s.root, entry.Name())
		read := func(name string) ([]byte, error) {
			path := filepath.Join(dir, name)
			info, err := os.Lstat(path)
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("not a report")
			}
			return os.ReadFile(path)
		}
		var meta searchInfo
		if data, err := read("search.json"); err == nil {
			_ = json.Unmarshal(data, &meta)
		}
		if meta.Batch != "" {
			g := list.Groups[meta.Batch]
			if g == nil {
				g = &savedGroup{searchInfo: meta}
				list.Groups[meta.Batch] = g
			}
			if entry.Name() == meta.Batch {
				g.searchInfo = meta
			}
			g.Count++
		}
		if batch != "" && batch != meta.Batch {
			continue
		}
		var report searchReport
		data, err := read("leads.json")
		if err != nil || json.Unmarshal(data, &report) != nil {
			missing := errors.Is(err, os.ErrNotExist)
			data, err = read("leads.progress.json")
			if missing && errors.Is(err, os.ErrNotExist) {
				continue
			}
			report = searchReport{}
			if err != nil || json.Unmarshal(data, &report) != nil {
				list.Skipped++
				continue
			}
		}
		list.Searches++
		title := firstNonEmpty(meta.Title, report.Query.Niche, report.Query.Domain, entry.Name())
		if meta.Title == "" && report.Query.Location != "" {
			title += " · " + report.Query.Location
		}
		for _, src := range report.Leads {
			raw, _ := src["email"].(string)
			email := strings.ToLower(strings.TrimSpace(raw))
			if email == "" {
				continue
			}
			list.Total++
			row := byEmail[email]
			if row == nil {
				row = map[string]any{"email": email}
				byEmail[email] = row
				list.Leads = append(list.Leads, row)
			}
			mergeResult(row, src)
			names, _ := row["searches"].([]string)
			row["searches"] = append(names, title)
			row["occurrences"] = len(names) + 1
		}
	}
	sort.Slice(list.Leads, func(i, j int) bool { return list.Leads[i]["email"].(string) < list.Leads[j]["email"].(string) })
	webJSON(w, list)
}
