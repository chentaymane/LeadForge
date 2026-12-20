package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func runOptions(o *Options) error {
	if err := validateRunOptions(o); err != nil {
		return err
	}
	if budget := campaignDuration(o); budget > 0 {
		parent := runContext
		ctx, cancel := context.WithTimeout(parent, budget)
		runContext = ctx
		defer func() { cancel(); runContext = parent }()
	}

	startedAt := time.Now()
	var logMu sync.Mutex
	logf := func(format string, a ...any) {
		if o.Quiet {
			return
		}
		logMu.Lock()
		defer logMu.Unlock()
		fmt.Printf(format, a...)
	}

	outDir := o.OutDir
	if !dirWritable(outDir) {
		return errors.New("cannot write reports to the workspace folder")
	}
	ai := resolveAIConfig(o)
	if ai.Enabled {
		logf("%s %s %s\n", "AI", describeAI(ai), fmt.Sprintf("(queries: %v, extract: %v, qa: %v)", o.AIQueries, o.AIExtract, o.AIQa))
	}
	if o.Pitch != "" && !ai.Enabled {
		logf("%s\n", "Configure AI in Settings to generate outreach drafts.")
	}
	if len(o.Urls) == 0 && o.Niche == "" && len(o.Names) == 0 && o.Domain == "" {
		return errors.New("enter a search query or a website")
	}

	result := runSearchCampaign(o, ai, outDir, logf)
	seeds, businesses, failures, leads := result.Seeds, result.Businesses, result.Failures, result.Leads

	logf("\n%s %s\n", "Run finished:", result.StopMessage(o))

	// Group businesses
	bySite := map[string][]*Lead{}
	for _, l := range leads {
		site := l.Site
		if site == "" {
			site = l.Domain
		}
		bySite[site] = append(bySite[site], l)
	}
	var bizList []*Business
	for site, siteLeads := range bySite {
		sort.Slice(siteLeads, func(i, j int) bool {
			if siteLeads[i].Score != siteLeads[j].Score {
				return siteLeads[i].Score > siteLeads[j].Score
			}
			return siteLeads[i].Email < siteLeads[j].Email
		})
		b := &Business{Site: site, Socials: map[string]string{}}
		if meta, ok := businesses[site]; ok && meta != nil {
			b.Name = meta.Name
			b.Description = meta.Description
			b.Category = meta.Category
			b.Phone = meta.Phone
			b.Address = meta.Address
			b.City = meta.City
			b.Country = meta.Country
			if meta.Socials != nil {
				b.Socials = meta.Socials
			}
		}
		b.Leads = siteLeads
		b.Score = siteLeads[0].Score
		b.Email = siteLeads[0].Email
		if siteLeads[0].Verified != nil && *siteLeads[0].Verified {
			b.Verified = true
		}
		bizList = append(bizList, b)
	}
	sort.Slice(bizList, func(i, j int) bool {
		if bizList[i].Score != bizList[j].Score {
			return bizList[i].Score > bizList[j].Score
		}
		return bizList[i].Site < bizList[j].Site
	})

	// Outreach drafts
	if !isCancelled() && ai.Enabled && o.Pitch != "" && len(bizList) > 0 {
		n := minInt(20, len(bizList))
		logf("\n%s writing outreach drafts for %d business(es) ...\n", "AI", n)
		var okCount int32
		top := bizList[:n]
		mapPool(top, 3, func(b *Business) {
			draft := aiOutreach(b, o.Pitch, ai)
			if draft != nil {
				b.Outreach = draft
				atomic.AddInt32(&okCount, 1)
			}
		})
		logf("  %s %d outreach draft(s) ready\n", "AI", okCount)
	}

	// Write outputs
	outBase := filepath.Join(outDir, o.Out)

	var formats []string
	if strings.ToLower(o.Format) == "all" {
		formats = append(formats, allFormats...)
	} else {
		for _, f := range strings.Split(o.Format, ",") {
			f = strings.ToLower(strings.TrimSpace(f))
			if f == "" {
				continue
			}
			if supportedFormats[f] {
				formats = append(formats, f)
			} else if !o.Quiet {
				fmt.Printf("%s\n", "Unknown format ignored: "+f)
			}
		}
	}

	genAt := time.Now().UTC().Format(time.RFC3339)
	leadRecs := leadRecords(leads, bizList)
	bizRecs := businessRecords(bizList)
	var bizPayload []map[string]any
	for i, b := range bizList {
		var rec map[string]any
		if i < len(bizRecs) {
			rec = bizRecs[i]
		} else {
			rec = map[string]any{}
		}
		rec["socials"] = b.Socials
		if b.Outreach != nil {
			rec["outreach"] = map[string]any{"subject": b.Outreach.Subject, "body": b.Outreach.Body}
		} else {
			delete(rec, "outreach")
		}
		bizPayload = append(bizPayload, rec)
	}
	failPayload := make([]map[string]any, 0, len(failures))
	for _, f := range failures {
		failPayload = append(failPayload, map[string]any{"seed": f.Seed, "error": f.Error})
	}
	queryMap := map[string]any{
		"niche":  nilIfEmpty(o.Niche),
		"urls":   seeds,
		"names":  o.Names,
		"domain": nilIfEmpty(o.Domain),
	}
	if o.Buyers {
		queryMap["buyers"] = true
	}
	if o.Location != "" {
		queryMap["location"] = o.Location
	}
	payload := map[string]any{
		"generated_at": genAt,
		"version":      version,
		"run":          result.Progress(o),
		"query":        queryMap,
		"stats":        map[string]any{"businesses": len(bizList), "emails": len(leads), "sites_attempted": len(seeds), "failed_sites": len(failures), "duration_seconds": time.Since(startedAt).Seconds(), "target": o.Target, "target_reached": o.Target > 0 && targetLeadCount(leads) >= o.Target, "stop_reason": result.StopReason, "rounds": result.Rounds},
		"businesses":   bizPayload,
		"leads":        leadRecs,
		"failures":     failPayload,
	}

	reportTitle := ""
	if o.Niche != "" {
		if o.Buyers {
			reportTitle = fmt.Sprintf("Buyers for %q%s", o.Niche, locPart(o.Location))
		} else {
			reportTitle = "Niche: " + o.Niche
		}
	} else if len(seeds) > 0 {
		show := seeds
		if len(show) > 6 {
			show = show[:6]
		}
		reportTitle = strings.Join(show, " · ")
		if len(seeds) > 6 {
			reportTitle += " …"
		}
	}

	written, _, err := writeOutputs(WriteOpts{
		OutBase: outBase, Formats: formats, Layout: o.Layout, Preset: o.Preset, Fields: o.Fields,
		Leads: leads, BizList: bizList, Payload: payload, Title: reportTitle, GenAt: genAt,
	})
	if err != nil {
		return fmt.Errorf("save reports: %w", err)
	}
	logf("Saved %d reports in %s.\n", len(written), time.Since(startedAt).Round(10*time.Millisecond))
	return nil
}

func locPart(loc string) string {
	if loc == "" {
		return ""
	}
	return " in " + loc
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// Each search or verification runs in an isolated process so its deadline and
// cancellation cannot affect other jobs. Only the server builds worker input.
type workspaceTask struct {
	Discovery    *Options
	Verification *verificationTask
	Diagnostics  bool
}

func runWorker() error {
	var task workspaceTask
	if err := json.NewDecoder(os.Stdin).Decode(&task); err != nil {
		return err
	}
	switch {
	case task.Discovery != nil:
		return runOptions(task.Discovery)
	case task.Verification != nil:
		return verifyList(*task.Verification)
	case task.Diagnostics:
		runDoctor()
	default:
		return errors.New("empty workspace job")
	}
	return nil
}

func launch(args []string) error {
	if os.Getenv("LEADFORGE_INTERNAL_WORKER") == "1" {
		return runWorker()
	}
	if len(args) > 0 {
		switch args[0] {
		case "web":
			args = args[1:]
		case "--version", "-V":
			fmt.Println(version)
			return nil
		case "licenses":
			printLicenses()
			return nil
		}
	}
	return runBrowser(args)
}

func main() {
	beginRunContext()
	defer endRunContext()
	if err := launch(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
