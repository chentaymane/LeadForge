package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var browserAssets embed.FS

type browserJob struct {
	Batch   string
	pending *workspaceTask
	Title   string
	Started time.Time
	ID      string
	Kind    string
	dir     string
	Status  string
	Log     string
	cancel  context.CancelFunc
	plan    sendPlan
	sender  SenderConfig
}

type browserWorkspace struct {
	workers                     sync.WaitGroup
	mu                          sync.Mutex
	jobs                        []*browserJob
	root, token, host, password string
}

func newBrowserWorkspace(root, host string) *browserWorkspace {
	return &browserWorkspace{root: root, host: host, token: hex.EncodeToString(randBytes(24))}
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func runBrowser(args []string) error {
	flags := flag.NewFlagSet("leadforge", flag.ContinueOnError)
	port := flags.Int("port", 0, "local browser port (default: choose a free port)")
	noOpen := flags.Bool("no-open", false, "print the URL without opening a browser")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("Open LeadForge with no arguments and use the browser workspace")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	workspace := newBrowserWorkspace(filepath.Join(configDir(), "workspace"), listener.Addr().String())
	server := &http.Server{Handler: workspace.handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	addr := "http://" + workspace.host
	fmt.Println("LeadForge is open at " + addr)
	if !*noOpen {
		openWorkspaceURL(addr)
	}
	go func() {
		<-runContext.Done()
		workspace.mu.Lock()
		for _, job := range workspace.jobs {
			if job.cancel != nil {
				job.cancel()
			}
		}
		workspace.mu.Unlock()
		_ = server.Close()
	}()
	err = server.Serve(listener)
	workspace.workers.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func openWorkspaceURL(addr string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", addr)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", addr)
	default:
		cmd = exec.Command("xdg-open", addr)
	}
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

func webJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func (s *browserWorkspace) handler() http.Handler {
	assets, _ := fs.Sub(browserAssets, "web")
	files := http.FileServer(http.FS(assets))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		page, _ := fs.ReadFile(assets, "index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(bytes.ReplaceAll(page, []byte("__WORKSPACE_TOKEN__"), []byte(s.token)))
	})
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", files))
	mux.HandleFunc("GET /api/results", s.results)
	mux.HandleFunc("GET /api/jobs", s.listJobs)
	mux.HandleFunc("POST /api/jobs", s.startJob)
	mux.HandleFunc("GET /api/jobs/{id}/files/{name}", s.download)
	mux.HandleFunc("POST /api/jobs/{id}/stop", s.stopJob)
	mux.HandleFunc("POST /api/jobs/{id}/send", s.sendJob)
	mux.HandleFunc("GET /api/settings", s.settings)
	mux.HandleFunc("POST /api/settings", s.saveSettings)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		if runContext.Err() != nil {
			http.Error(w, "Workspace is stopping", 503)
			return
		}
		if r.Host != s.host {
			http.Error(w, "Open the local workspace URL", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Header.Get("X-LeadForge-Token") != s.token || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+s.host) {
				http.Error(w, "Workspace session rejected", http.StatusForbidden)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *browserWorkspace) findJob(id string) *browserJob {
	for _, j := range s.jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

var browserExports = []string{"leads.json", "leads.csv", "leads.xlsx", "leads.tsv", "leads.jsonl", "leads.html", "leads.md", "leads.txt", "leads.progress.json", "checked.csv", "checked.json", "checked.ready.csv", "campaign.preview.json"}

func (s *browserWorkspace) listJobs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	type item struct {
		ID, Kind, Status, Log, Title, Batch string
		Started                             time.Time
		Files                               []string
		Checkpoint                          string
	}
	result := make([]item, 0, len(s.jobs))
	for _, j := range s.jobs {
		files := []string{}
		var checkpoint string
		for _, name := range browserExports {
			if info, err := os.Stat(filepath.Join(j.dir, name)); err == nil && info.Mode().IsRegular() {
				files = append(files, name)
				if name == "leads.progress.json" {
					checkpoint = info.ModTime().UTC().Format(time.RFC3339Nano)
				}
			}
		}
		result = append(result, item{j.ID, j.Kind, j.Status, j.Log, j.Title, j.Batch, j.Started, files, checkpoint})
	}
	webJSON(w, result)
}

func (s *browserWorkspace) download(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !containsString(browserExports, name) {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	job := s.findJob(r.PathValue("id"))
	s.mu.Unlock()
	if job == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, filepath.Join(job.dir, name))
}

func (s *browserWorkspace) startJob(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 23<<20)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		http.Error(w, "Check the form and upload size", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()
	kind := r.FormValue("kind")
	if err := os.MkdirAll(s.root, 0700); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if kind == "Discovery" {
		jobs, err := s.startDiscovery(r)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		webJSON(w, map[string]any{"id": jobs[0].ID, "count": len(jobs)})
		return
	}
	dir, err := os.MkdirTemp(s.root, "run-")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	j := &browserJob{ID: filepath.Base(dir), Kind: kind, Started: time.Now(), dir: dir, Status: "Running"}
	switch kind {
	case "Verification":
		j.Title = r.FormValue("source")
		if j.Title == "" && len(r.MultipartForm.File["contacts"]) > 0 {
			j.Title = r.MultipartForm.File["contacts"][0].Filename
		}
	case "Preview":
		j.Title = r.FormValue("subject")
	}
	title := []rune(strings.TrimSpace(j.Title))
	j.Title = string(title[:min(80, len(title))])
	task, err := s.prepareJob(j, r)
	if err != nil {
		_ = os.RemoveAll(dir)
		http.Error(w, err.Error(), 400)
		return
	}
	s.mu.Lock()
	if runContext.Err() != nil {
		s.mu.Unlock()
		_ = os.RemoveAll(dir)
		http.Error(w, "Workspace is stopping", 503)
		return
	}
	s.jobs = append([]*browserJob{j}, s.jobs...)
	if kind == "Preview" {
		j.Status = "Ready"
	} else {
		s.launchWorker(j, task)
	}
	s.mu.Unlock()
	webJSON(w, map[string]string{"id": j.ID})
}

func browserUpload(r *http.Request, field, path string, required bool) error {
	file, _, err := r.FormFile(field)
	if errors.Is(err, http.ErrMissingFile) && !required {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Choose a %s file", field)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxContactFileBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxContactFileBytes {
		return fmt.Errorf("Uploads are limited to 10 MiB per file")
	}
	return os.WriteFile(path, data, 0600)
}

func (s *browserWorkspace) contactInput(r *http.Request, destination string) error {
	source := r.FormValue("source")
	if source == "" {
		return browserUpload(r, "contacts", destination, true)
	}
	parts := strings.Split(source, "/")
	if len(parts) != 2 {
		return fmt.Errorf("Invalid contact source")
	}
	s.mu.Lock()
	job := s.findJob(parts[0])
	allowed := job != nil && (job.Status == "Complete" || job.Status == "Stopped") &&
		((job.Kind == "Discovery" && parts[1] == "leads.csv") || (job.Kind == "Verification" && parts[1] == "checked.ready.csv"))
	s.mu.Unlock()
	if !allowed {
		return fmt.Errorf("Choose an available contact export")
	}
	file, err := os.Open(filepath.Join(job.dir, parts[1]))
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxContactFileBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxContactFileBytes {
		return fmt.Errorf("Contact exports are limited to 10 MiB")
	}
	return os.WriteFile(destination, data, 0600)
}

func discoveryOptions(r *http.Request, dir string) (*Options, error) {
	o := defaultOptions()
	value := func(key string) string { return strings.TrimSpace(r.FormValue(key)) }
	o.OutDir = dir
	o.Niche, o.Location, o.Domain, o.Pitch = value("niche"), value("location"), value("domain"), value("pitch")
	o.Buyers = value("mode") == "buyers"
	o.Agent, o.NoAI = value("ai") == "agent", value("ai") == "off"
	o.Verify, o.IncludeRole = value("verify") == "on", value("include-role") == "on"
	o.SMTP, o.RespectRobots = value("no-smtp") != "on", value("respect-robots") == "on"
	for _, name := range strings.Split(value("names"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			o.Names = append(o.Names, name)
		}
	}
	for _, raw := range strings.FieldsFunc(value("sites"), func(c rune) bool { return c == '\n' || c == ',' }) {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		seed, err := normalizeSeed(strings.TrimSpace(raw))
		if err != nil || (seed.Scheme != "http" && seed.Scheme != "https") {
			return nil, fmt.Errorf("Enter valid HTTP or HTTPS websites")
		}
		o.Urls = append(o.Urls, seed.String())
	}
	if o.Niche == "" && len(o.Urls) == 0 && len(o.Names) == 0 && o.Domain == "" {
		return nil, fmt.Errorf("Enter a niche, website, name, or domain")
	}
	if raw := value("duration"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("Enter a positive time budget such as 30m or 2h")
		}
		o.Duration = d
	}
	for _, field := range []struct {
		key, label string
		dest       *int
		max        int
	}{
		{"target", "Email target", &o.Target, 0}, {"pages", "Pages per website", &o.MaxPages, 72}, {"steps", "AI planning steps", &o.AgentSteps, 40},
	} {
		raw := value(field.key)
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("%s must be a positive number", field.label)
		}
		if field.max > 0 && n > field.max {
			return nil, fmt.Errorf("%s cannot exceed %d", field.label, field.max)
		}
		*field.dest = n
	}
	return o, nil
}

func (s *browserWorkspace) prepareJob(j *browserJob, r *http.Request) (*workspaceTask, error) {
	value := r.FormValue
	contacts := filepath.Join(j.dir, "contacts.input")
	switch j.Kind {
	case "Verification":
		if err := s.contactInput(r, contacts); err != nil {
			return nil, err
		}
		v := &verificationTask{File: contacts, Out: filepath.Join(j.dir, "checked"), SMTP: value("smtp") == "on"}
		if raw := value("duration"); raw != "" {
			d, err := time.ParseDuration(raw)
			if err != nil || d <= 0 {
				return nil, fmt.Errorf("Use a time budget such as 10m")
			}
			v.Duration = d
		}
		return &workspaceTask{Verification: v}, nil
	case "Diagnostics":
		return &workspaceTask{Diagnostics: true}, nil
	case "Preview":
		if err := s.contactInput(r, contacts); err != nil {
			return nil, err
		}
		suppress := filepath.Join(j.dir, "suppression.input")
		if err := browserUpload(r, "suppression", suppress, false); err != nil {
			return nil, err
		}
		if _, err := os.Stat(suppress); os.IsNotExist(err) {
			suppress = ""
		}
		body := filepath.Join(j.dir, "message.txt")
		if err := os.WriteFile(body, []byte(value("body")), 0600); err != nil {
			return nil, err
		}
		cfg, err := resolveSenderConfig()
		if err != nil {
			return nil, err
		}
		cfg.From = firstNonEmpty(value("from"), cfg.From)
		limit := 50
		if v := value("limit"); v != "" {
			limit, err = strconv.Atoi(v)
			if err != nil {
				return nil, fmt.Errorf("Enter a valid message limit")
			}
		}
		opts := sendOptions{File: contacts, Subject: value("subject"), Template: body, Out: filepath.Join(j.dir, "campaign"), Suppress: suppress, TestTo: value("test_to"), Limit: limit, Delay: 2 * time.Second, Timeout: 20 * time.Second, AllowUnverified: value("allow_unverified") == "on", HistoryPath: filepath.Join(s.root, "delivery.jsonl")}
		if html := value("html"); strings.TrimSpace(html) != "" {
			opts.HTML = filepath.Join(j.dir, "message.html")
			if err := os.WriteFile(opts.HTML, []byte(html), 0600); err != nil {
				return nil, err
			}
		}
		plan, err := prepareSendPlan(opts, cfg)
		if err != nil {
			return nil, err
		}
		if err := writeSendPreview(opts, plan); err != nil {
			return nil, err
		}
		j.plan, j.sender = plan, cfg
		j.Log = fmt.Sprintf("%d messages ready · %d skipped", len(plan.Messages), len(plan.Skipped))
		return nil, nil
	default:
		return nil, fmt.Errorf("Unknown workspace tool")
	}
}

type browserLog struct {
	s *browserWorkspace
	j *browserJob
}

func (l browserLog) Write(data []byte) (int, error) {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	l.j.Log += string(data)
	if len(l.j.Log) > 32768 {
		l.j.Log = l.j.Log[len(l.j.Log)-32768:]
	}
	return len(data), nil
}

func (s *browserWorkspace) launchWorker(j *browserJob, task *workspaceTask) {
	ctx, cancel := context.WithCancel(runContext)
	j.cancel = cancel
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		defer cancel()
		path, err := os.Executable()
		if err == nil {
			var input bytes.Buffer
			if err := json.NewEncoder(&input).Encode(task); err != nil {
				s.finishJob(j, ctx, err)
				return
			}
			cmd := exec.CommandContext(ctx, path)
			cmd.Stdin = &input
			cmd.Env = append(os.Environ(), "LEADFORGE_INTERNAL_WORKER=1")
			cmd.Stdout, cmd.Stderr = browserLog{s, j}, browserLog{s, j}
			cmd.Cancel = func() error {
				if err := cmd.Process.Signal(os.Interrupt); err != nil {
					return cmd.Process.Kill()
				}
				return nil
			}
			cmd.WaitDelay = 8 * time.Second
			err = cmd.Run()
		}
		s.finishJob(j, ctx, err)
	}()
}

func (s *browserWorkspace) finishJob(j *browserJob, ctx context.Context, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j.cancel = nil
	defer s.scheduleSearches()
	switch {
	case ctx.Err() != nil:
		j.Status = "Stopped"
	case err != nil:
		j.Status = "Failed"
		j.Log += "\n" + err.Error()
	default:
		j.Status = "Complete"
	}
}

func (s *browserWorkspace) stopJob(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.findJob(r.PathValue("id"))
	if j != nil && j.pending != nil {
		j.pending = nil
		j.Status = "Stopped"
		j.Log = "Cancelled before starting."
		webJSON(w, map[string]bool{"ok": true})
		return
	}
	if j == nil || j.cancel == nil {
		http.Error(w, "No active run", 409)
		return
	}
	j.Status = "Stopping"
	j.cancel()
	webJSON(w, map[string]bool{"ok": true})
}

func (s *browserWorkspace) sendJob(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if runContext.Err() != nil {
		http.Error(w, "Workspace is stopping", 503)
		return
	}
	j := s.findJob(r.PathValue("id"))
	if j == nil || j.Kind != "Preview" || j.Status != "Ready" || len(j.plan.Messages) == 0 {
		http.Error(w, "Prepare a preview with eligible messages first", 409)
		return
	}
	current, err := resolveSenderConfig()
	if err != nil || current.Host != j.sender.Host || current.Port != j.sender.Port || current.TLS != j.sender.TLS || current.Username != j.sender.Username {
		http.Error(w, "SMTP settings changed. Generate a new preview before sending.", 409)
		return
	}
	password := firstNonEmpty(s.password, os.Getenv("LEADFORGE_SMTP_PASSWORD"))
	if err := validateSMTPServer(j.sender); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if j.sender.Username != "" && password == "" {
		http.Error(w, "Set an SMTP password in Settings and generate a new preview", 400)
		return
	}
	delivery, err := smtpDeliveryWithPassword(j.sender, 20*time.Second, nil, password)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithCancel(runContext)
	j.cancel = cancel
	j.Status = "Running"
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		defer cancel()
		log := browserLog{s, j}
		summary, err := deliverPrepared(ctx, j.plan.Messages, filepath.Join(s.root, "delivery.jsonl"), 2*time.Second, false, delivery, func(f string, a ...any) { fmt.Fprintf(log, f, a...) })
		fmt.Fprintf(log, "\nSMTP accepted: %d · Failed: %d · Uncertain: %d · Skipped: %d\n", summary.Accepted, summary.Failed, summary.Unknown, summary.Skipped)
		s.finishJob(j, ctx, err)
	}()
	webJSON(w, map[string]bool{"ok": true})
}

func (s *browserWorkspace) settings(w http.ResponseWriter, r *http.Request) {
	cfg := loadConfig()
	ai := resolveAIConfig(defaultOptions())
	sender, _ := resolveSenderConfig()
	providers := make([]map[string]string, 0, len(providerList))
	for _, p := range providerList {
		providers = append(providers, map[string]string{"key": p.Key, "label": p.Label, "model": p.Model, "base": p.Base})
	}
	aiSaved := AISaved{}
	if cfg.AI != nil {
		aiSaved = *cfg.AI
	}
	aiSaved.Key = ""
	s.mu.Lock()
	hasPassword := s.password != "" || os.Getenv("LEADFORGE_SMTP_PASSWORD") != ""
	s.mu.Unlock()
	webJSON(w, map[string]any{"version": version, "ai": aiSaved, "aiReady": ai.Available, "sender": sender, "providers": providers, "passwordReady": hasPassword, "subject": strings.TrimSpace(exampleMailSubject), "body": exampleMailText, "html": exampleMailHTML})
}

func (s *browserWorkspace) saveSettings(w http.ResponseWriter, r *http.Request) {
	var data struct {
		Kind     string
		AI       AISaved
		Sender   SenderConfig
		Password string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&data); err != nil {
		http.Error(w, "Invalid settings", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := loadConfig()
	previous := cfg.Sender
	switch data.Kind {
	case "ai":
		p := getProvider(data.AI.Provider)
		if p == nil {
			http.Error(w, "Choose an AI provider", 400)
			return
		}
		data.AI.Base = firstNonEmpty(data.AI.Base, p.Base)
		data.AI.Model = firstNonEmpty(data.AI.Model, p.Model)
		u, err := url.Parse(data.AI.Base)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || data.AI.Model == "" {
			http.Error(w, "Enter a valid AI base URL and model", 400)
			return
		}
		if data.AI.Key == "" && cfg.AI != nil && cfg.AI.Provider == data.AI.Provider && firstNonEmpty(cfg.AI.Base, p.Base) == data.AI.Base {
			data.AI.Key = cfg.AI.Key
		}
		cfg.AI = &data.AI
	case "sender":
		if err := validateSenderConfig(data.Sender); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err := validateSMTPServer(data.Sender); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		cfg.Sender = &data.Sender
	default:
		http.Error(w, "Unknown settings panel", 400)
		return
	}
	if err := saveConfig(cfg); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if data.Kind == "sender" && (data.Password != "" || previous == nil || previous.Host != data.Sender.Host || previous.Port != data.Sender.Port || previous.Username != data.Sender.Username) {
		s.password = data.Password
	}
	webJSON(w, map[string]bool{"ok": true})
}
