package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

const defaultCampaignDuration = 30 * time.Minute

func campaignDuration(o *Options) time.Duration {
	if o.Duration > 0 {
		return o.Duration
	}
	if o.Target > 0 {
		return defaultCampaignDuration
	}
	return 0
}

func validateRunOptions(o *Options) error {
	if o.Target < 0 || o.Duration < 0 {
		return fmt.Errorf("target and duration must be positive")
	}
	return nil
}

type campaignBatch struct {
	Seeds     []string
	Snippets  []snippetEvidence
	Agent     bool
	Names     bool
	Exhausted bool
}

type campaignResult struct {
	Seeds      []string
	Businesses map[string]*Business
	Failures   []SiteFailure
	Leads      []*Lead
	Rounds     int
	StopReason string
}

// Unconfirmed guesses can be exported when explicitly requested, but cannot
// make an email target look complete. Published addresses may have unknown SMTP.
func targetLeadCount(leads []*Lead) int {
	n := 0
	for _, l := range leads {
		if l.VerificationStatus != "invalid" && (!l.PatternGuess || (l.Verified != nil && *l.Verified)) {
			n++
		}
	}
	return n
}

func (r campaignResult) Progress(o *Options) map[string]any {
	count := targetLeadCount(r.Leads)
	return map[string]any{
		"target": o.Target, "matched_emails": count, "target_reached": o.Target > 0 && count >= o.Target,
		"duration_budget_seconds": campaignDuration(o).Seconds(), "rounds": r.Rounds, "stop_reason": firstNonEmpty(r.StopReason, "running"),
	}
}

func (r campaignResult) StopMessage(o *Options) string {
	reason := map[string]string{
		"target_reached": "email target reached", "time_limit": "time budget reached; partial results saved",
		"cancelled": "stopped by you; partial results saved", "sources_exhausted": "supplied sources exhausted",
		"completed": "search pass completed",
	}[r.StopReason]
	if reason == "" {
		reason = r.StopReason
	}
	if o.Target > 0 {
		return fmt.Sprintf("%d/%d matching emails — %s", targetLeadCount(r.Leads), o.Target, reason)
	}
	return fmt.Sprintf("%d matching emails — %s", targetLeadCount(r.Leads), reason)
}

type campaignHooks struct {
	Next    func(round, remaining int) campaignBatch
	Collect func(campaignBatch) campaignResult
	Qualify func(map[string]*Lead) []*Lead
	Save    func(campaignResult)
	Wait    func(time.Duration) bool
	Log     func(string, ...any)
}

// The controller counts results only after filtering and verification. An empty
// round or an AI 'done' message cannot terminate a target/time-budget run.
func executeCampaign(ctx context.Context, o *Options, h campaignHooks) campaignResult {
	result := campaignResult{Businesses: map[string]*Business{}}
	all := map[string]*Lead{}
	accepted := map[string]*Lead{}
	seenSeeds := map[string]bool{}
	failures := map[string]bool{}
	idle := 0
	persistent := campaignDuration(o) > 0
	for {
		if o.Target > 0 && targetLeadCount(result.Leads) >= o.Target {
			result.StopReason = "target_reached"
			break
		}
		if ctx.Err() != nil {
			result.StopReason = "cancelled"
			if ctx.Err() == context.DeadlineExceeded {
				result.StopReason = "time_limit"
			}
			break
		}
		remaining := 0
		if o.Target > 0 {
			remaining = o.Target - targetLeadCount(result.Leads)
		}
		batch := h.Next(result.Rounds+1, remaining)
		if batch.Exhausted && ctx.Err() == nil {
			result.StopReason = "sources_exhausted"
			break
		}
		before := targetLeadCount(result.Leads)
		part := h.Collect(batch)
		result.Rounds++
		for _, seed := range part.Seeds {
			if !seenSeeds[seed] {
				seenSeeds[seed] = true
				result.Seeds = append(result.Seeds, seed)
			}
		}
		for site, b := range part.Businesses {
			result.Businesses[site] = b
		}
		for _, f := range part.Failures {
			key := f.Seed + "\n" + f.Error
			if !failures[key] {
				failures[key] = true
				result.Failures = append(result.Failures, f)
			}
		}
		fresh := map[string]*Lead{}
		for _, l := range part.Leads {
			key := strings.ToLower(strings.TrimSpace(l.Email))
			l.Email = key
			if old := all[key]; old != nil {
				for _, source := range l.Sources {
					if !containsString(old.Sources, source) {
						old.Sources = append(old.Sources, source)
					}
				}
				continue
			}
			all[key] = l
			fresh[key] = l
		}
		for _, l := range h.Qualify(fresh) {
			accepted[l.Email] = l
		}
		result.Leads = result.Leads[:0]
		for _, l := range accepted {
			result.Leads = append(result.Leads, l)
		}
		sort.Slice(result.Leads, func(i, j int) bool {
			if result.Leads[i].Score != result.Leads[j].Score {
				return result.Leads[i].Score > result.Leads[j].Score
			}
			return result.Leads[i].Email < result.Leads[j].Email
		})
		if h.Save != nil {
			h.Save(result)
		}
		count := targetLeadCount(result.Leads)
		if persistent {
			progress := fmt.Sprintf("%d matching emails", count)
			if o.Target > 0 {
				progress = fmt.Sprintf("%d/%d matching emails", count, o.Target)
			}
			h.Log("\n%s round %d: %s · %d sites attempted\n", "Progress", result.Rounds, progress, len(result.Seeds))
		}
		if !persistent {
			result.StopReason = "completed"
			break
		}
		if o.Target > 0 && count >= o.Target {
			continue
		}
		if ctx.Err() != nil {
			continue
		}
		// Empty rounds back off exponentially instead of burning API calls.
		// After too many consecutive empty rounds, stop early.
		if count == before && len(part.Seeds) == 0 && !batch.Agent {
			idle++
			if idle >= 8 {
				result.StopReason = "sources_exhausted"
				h.Log("  %s\n", "Stopping: 8 consecutive rounds with no new emails.")
				break
			}
			delay := time.Duration(1<<minInt(idle, 5)) * 3 * time.Second
			h.Log("  %s\n", fmt.Sprintf("No new matching emails; trying other sources after %s (Ctrl+C saves and stops). Round %d/8 idle.", delay, idle))
			if !h.Wait(delay) {
				continue
			}
		} else {
			idle = 0
		}
	}
	if h.Save != nil {
		h.Save(result)
	}
	return result
}

func runSearchCampaign(o *Options, ai AIConfig, outDir string, logf func(string, ...any)) campaignResult {
	if o.Agent && !ai.Enabled {
		logf("%s\n", "AI agent is unavailable; continuing with standard discovery.")
	}
	planner := newDiscoveryPlanner(o, ai, logf)
	first := true
	persistent := campaignDuration(o) > 0
	if persistent {
		goal := "search until the deadline"
		if o.Target > 0 {
			goal = fmt.Sprintf("%d matching emails", o.Target)
		}
		logf("%s %s · time budget %s · Ctrl+C saves partial results\n", "Goal", goal, campaignDuration(o))
		logf("  %s\n", "Targets count unique emails after your filters; unconfirmed guesses do not count.")
	}
	hooks := campaignHooks{
		Log:  logf,
		Wait: func(d time.Duration) bool { return waitContext(runContext, d) },
		Next: func(round, remaining int) campaignBatch {
			if first && o.Agent && ai.Enabled {
				first = false
				return campaignBatch{Seeds: append([]string{}, o.Urls...), Agent: true, Names: true}
			}
			wasFirst := first
			first = false
			batch := planner.nextBatch(remaining)
			batch.Names = wasFirst && len(o.Names) > 0
			if batch.Names {
				batch.Exhausted = false
			}
			return batch
		},
		Collect: func(batch campaignBatch) campaignResult {
			if len(batch.Seeds) == 0 && !batch.Agent && !batch.Names {
				return campaignResult{}
			}
			copyOptions := *o
			copyOptions.Urls = batch.Seeds
			copyOptions.Agent = batch.Agent
			if !batch.Names {
				copyOptions.Names = nil
			}
			seeds, emails, businesses, failures := collectBatch(&copyOptions, ai, batch.Snippets, logf)
			planner.markAttempted(seeds)
			for _, f := range failures {
				planner.markAttempted([]string{f.Seed})
			}
			part := campaignResult{Seeds: seeds, Businesses: businesses, Failures: failures}
			for _, l := range emails {
				part.Leads = append(part.Leads, l)
			}
			if batch.Agent && persistent {
				logf("  %s\n", "AI planning budget finished; continuing discovery toward the email target.")
			}
			return part
		},
		Qualify: func(emails map[string]*Lead) []*Lead { return qualifyLeads(o, ai, emails, logf) },
	}
	if persistent {
		var matched atomic.Int64
		stopHeartbeat := make(chan struct{})
		heartbeatStopped := make(chan struct{})
		go func() {
			defer close(heartbeatStopped)
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-stopHeartbeat:
					return
				case <-runContext.Done():
					return
				case <-ticker.C:
					remaining := ""
					if deadline, ok := runContext.Deadline(); ok {
						remaining = fmt.Sprintf(" · %s remaining", time.Until(deadline).Round(time.Second))
					}
					goal := fmt.Sprintf("%d accepted emails", matched.Load())
					if o.Target > 0 {
						goal = fmt.Sprintf("%d/%d accepted emails", matched.Load(), o.Target)
					}
					logf("  %s %s%s\n", "Still searching:", goal, remaining)
				}
			}
		}()
		defer func() { close(stopHeartbeat); <-heartbeatStopped }()
		checkpoint := filepath.Join(outDir, o.Out+".progress.json")
		hooks.Save = func(r campaignResult) {
			matched.Store(int64(targetLeadCount(r.Leads)))
			if err := saveCampaignCheckpoint(checkpoint, o, r); err != nil {
				fmt.Fprintln(os.Stderr, "Progress save failed: "+err.Error())
			}
		}
		logf("  %s %s\n", "Progress file:", checkpoint)
	}
	return executeCampaign(runContext, o, hooks)
}

// Replace the checkpoint only after a complete file has been written. It uses
// the regular export schema so existing email-list import tools can read it.
func saveCampaignCheckpoint(path string, o *Options, r campaignResult) error {
	var biz []*Business
	for _, b := range r.Businesses {
		biz = append(biz, b)
	}
	body, err := json.MarshalIndent(map[string]any{
		"version": version, "generated_at": time.Now().UTC().Format(time.RFC3339),
		"run": r.Progress(o), "leads": leadRecords(r.Leads, biz), "failures": r.Failures,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".leadforge-progress-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(body); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
