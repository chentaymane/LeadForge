package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type snippetEvidence struct{ Email, Source, Host string }

// collectBatch handles one bounded group of sites. The campaign owns discovery,
// accumulation and stopping, so this pipeline cannot silently end a target run.
func collectBatch(o *Options, ai AIConfig, snippetEmails []snippetEvidence, logf func(string, ...any)) ([]string, map[string]*Lead, map[string]*Business, []SiteFailure) {
	timeout := time.Duration(o.TimeoutSec * float64(time.Second))
	seeds := append([]string{}, o.Urls...)
	emailsByAddr := map[string]*Lead{}
	businesses := map[string]*Business{}
	peopleBySite := map[string][]PersonCandidate{}
	var failures []SiteFailure
	var dataMu sync.Mutex
	var failMu sync.Mutex
	var peopleMu sync.Mutex

	if o.Agent && !ai.Enabled {
		logf("%s\n", yellow(fmt.Sprintf("Note: --agent requires AI — run \"%s setup\" to add an API key. Running standard pipeline.", appCommand)))
	}
	if o.Agent && ai.Enabled {
		logf("%s %s\n", cyan("Agent"), dim("autonomous AI email hunting — the agent chooses search/crawl/deep-lookup steps"))
		seeds, emailsByAddr, businesses, failures = runAgentMode(o, ai)
	} else {

		// dedupe seeds
		seedMap := map[string]string{}
		var seedOrder []string
		for _, s := range seeds {
			u, err := normalizeSeed(s)
			if err != nil {
				fmt.Fprintln(os.Stderr, red("Skipping invalid URL: "+s+" ("+err.Error()+")"))
				continue
			}
			key := u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/")
			if _, ok := seedMap[key]; !ok {
				seedMap[key] = u.String()
				seedOrder = append(seedOrder, u.String())
			}
		}
		seeds = seedOrder

		crawlOpts := CrawlOpts{
			Timeout:       timeout,
			MaxPages:      o.MaxPages,
			DelayMs:       o.DelayMs,
			Concurrency:   5,
			Probe:         o.Probe,
			Sitemap:       o.Sitemap,
			JS:            o.JS,
			RespectRobots: o.RespectRobots,
			Reader:        o.Reader,
		}

		addLeadEmail := func(email, host, sourceURL string, aiExtracted bool) (isNew bool, info EmailInfo) {
			email = strings.ToLower(strings.TrimSpace(email))
			if !isValidEmail(email) {
				return false, EmailInfo{}
			}
			if isDisposableEmail(email) {
				return false, EmailInfo{}
			}
			info = classifyEmail(email)
			dataMu.Lock()
			defer dataMu.Unlock()
			if existing, ok := emailsByAddr[email]; ok {
				if sourceURL != "" && !containsString(existing.Sources, sourceURL) {
					existing.Sources = append(existing.Sources, sourceURL)
				}
				return false, info
			}
			personName := ""
			if info.IsPersonal {
				personName = personNameFromEmail(email)
			}
			l := &Lead{
				Email:        email,
				Local:        info.Local,
				Domain:       info.Domain,
				Kind:         info.Kind,
				IsRole:       info.IsRole,
				IsPersonal:   info.IsPersonal,
				IsFreeMail:   info.IsFreeMail,
				Confidence:   info.Confidence,
				Site:         host,
				PersonName:   personName,
				AIExtracted:  aiExtracted,
				PatternGuess: false,
			}
			if sourceURL != "" {
				l.Sources = append(l.Sources, sourceURL)
			}
			emailsByAddr[email] = l
			return true, info
		}

		for _, se := range snippetEmails {
			if isNew, info := addLeadEmail(se.Email, se.Host, se.Source, false); isNew {
				dataMu.Lock()
				if l := emailsByAddr[se.Email]; l != nil {
					l.Context = append(l.Context, "found in web search results")
				}
				dataMu.Unlock()
				if info.Kind == "personal" {
					logf("  %s %s %s\n", dim("["+se.Host+"]"), bold(se.Email), dim("(search snippet)"))
				}
			}
		}

		if len(seeds) > 0 {
			logf("\n%s %d business website(s) (max %d pages each, concurrency %d) ...\n", cyan("Crawling"), len(seeds), o.MaxPages, o.Concurrency)
			mapPool(seeds, o.Concurrency, func(seed string) {
				host := hostKey(seed)
				site, err := crawlSite(seed, crawlOpts)
				if err != nil {
					failMu.Lock()
					failures = append(failures, SiteFailure{Seed: seed, Error: err.Error()})
					failMu.Unlock()
					logf("  %s %s\n", red("["+host+"] error:"), err.Error())
					return
				}
				if site.PagesFetched == 0 {
					reason := "no pages fetched (site blocks automated requests or is unreachable)"
					if site.LastErr != "" {
						reason = "no pages fetched: " + site.LastErr
					}
					failMu.Lock()
					failures = append(failures, SiteFailure{Seed: seed, Error: reason})
					failMu.Unlock()
					logf("  %s %s\n", red("["+host+"] error:"), reason)
				}
				biz := &Business{Site: host, Socials: map[string]string{}}
				for _, page := range site.Pages {
					info := extractBusinessInfo(page.HTML)
					mergeBusinessInfo(biz, info)
				}

				siteEmails := 0
				sitePersonal := 0
				var sitePeople []PersonCandidate
				seenPeople := map[string]bool{}
				addPerson := func(pc PersonCandidate) {
					name := strings.TrimSpace(pc.Name)
					if name == "" || !plausiblePersonName(name) {
						return
					}
					key := strings.ToLower(name)
					if seenPeople[key] {
						return
					}
					seenPeople[key] = true
					sitePeople = append(sitePeople, PersonCandidate{Name: name, Role: pc.Role, Email: pc.Email})
				}
				for _, page := range site.Pages {
					emails := extractEmailsFromHTML(page.HTML)
					for _, email := range emails {
						if o.Strict {
							dom := email[strings.LastIndex(email, "@")+1:]
							match := dom == host || strings.HasSuffix(dom, "."+host) || strings.HasSuffix(host, "."+dom)
							if !match && !freeMailDomains[dom] {
								continue
							}
						}
						isNew, info := addLeadEmail(email, host, page.URL, false)
						if isNew {
							siteEmails++
							if info.Kind == "personal" {
								sitePersonal++
							}
						}
					}
					for _, pc := range extractPersonCandidates(page.HTML) {
						addPerson(pc)
						if pc.Email == "" {
							continue
						}
						dataMu.Lock()
						lead := emailsByAddr[pc.Email]
						if lead != nil {
							if pc.Name != "" && lead.PersonName == "" {
								lead.PersonName = pc.Name
							}
							if pc.Role != "" && lead.PersonRole == "" {
								lead.PersonRole = pc.Role
							}
							if pc.Label != "" && !strings.Contains(pc.Label, "@") && len(pc.Label) < 60 && lead.PersonName == "" {
								label := strings.TrimSpace(pc.Label)
								comma := strings.Index(label, ",")
								namePart := label
								rolePart := ""
								if comma > 0 {
									namePart = strings.TrimSpace(label[:comma])
									rolePart = strings.TrimSpace(label[comma+1:])
								}
								if nameLabelRe.MatchString(namePart) {
									lead.PersonName = namePart
									if rolePart != "" && lead.PersonRole == "" {
										lead.PersonRole = rolePart
									}
								} else if lead.PersonRole == "" && label != "" {
									lead.PersonRole = label
								}
							}
						}
						dataMu.Unlock()
					}
					for _, name := range extractBylineNames(page.HTML) {
						addPerson(PersonCandidate{Name: name})
					}
					for _, pc := range extractNameRolePairs(page.HTML) {
						addPerson(pc)
					}
					for _, pc := range extractCardPeople(page.HTML) {
						addPerson(pc)
					}
				}

				// Extra address/people sources that do not spend the page budget:
				// security.txt, WordPress REST users, author metadata.
				var extraEmails []SourceEmail
				var extraPeople []PersonCandidate
				matching := 0
				dataMu.Lock()
				for _, l := range emailsByAddr {
					if l.Site == host && leadWithinScope(o, l) {
						matching++
					}
				}
				dataMu.Unlock()
				if !isCancelled() && !(campaignDuration(o) > 0 && matching > 0) {
					extraEmails, extraPeople = enrichSite(host, minDuration(timeout, 10*time.Second))
				}
				for _, se := range extraEmails {
					if isNew, info := addLeadEmail(se.Email, host, se.Source, false); isNew {
						siteEmails++
						if info.Kind == "personal" {
							sitePersonal++
						}
					}
				}
				for _, p := range extraPeople {
					addPerson(p)
				}
				peopleMu.Lock()
				peopleBySite[host] = append(peopleBySite[host], sitePeople...)
				peopleMu.Unlock()

				if !isCancelled() && ai.Enabled && o.AIExtract && (siteEmails == 0 || biz.Name == "") {
					dataMu.Lock()
					var existing []string
					for _, l := range emailsByAddr {
						if l.Site == host {
							existing = append(existing, l.Email)
						}
					}
					dataMu.Unlock()
					analysis, aerr := aiAnalyzeSite(host, site.Pages, existing, ai)
					if aerr == nil && analysis != nil {
						if analysis.Company != "" && biz.Name == "" {
							biz.Name = truncateRunes(analysis.Company, 120)
						}
						if analysis.Description != "" && biz.Description == "" {
							biz.Description = truncateRunes(analysis.Description, 240)
						}
						if analysis.Category != "" && biz.Category == "" {
							biz.Category = truncateRunes(analysis.Category, 60)
						}
						if analysis.Phone != "" && biz.Phone == "" {
							biz.Phone = analysis.Phone
						}
						if analysis.Address != "" && biz.Address == "" {
							biz.Address = analysis.Address
						}
						src := seed
						if len(site.Pages) > 0 {
							src = site.Pages[0].URL
						}
						rescued := 0
						for _, ae := range analysis.Emails {
							em := strings.ToLower(strings.TrimSpace(ae.Email))
							if !isValidEmail(em) {
								continue
							}
							isNew, info := addLeadEmail(em, host, src, true)
							if isNew {
								rescued++
								siteEmails++
								if info.Kind == "personal" {
									sitePersonal++
								}
								dataMu.Lock()
								if l := emailsByAddr[em]; l != nil {
									if ae.Name != "" {
										l.PersonName = ae.Name
									}
									if ae.Role != "" {
										l.PersonRole = ae.Role
									}
									if !containsString(l.Context, "AI-extracted from page text") {
										l.Context = append(l.Context, "AI-extracted from page text")
									}
								}
								dataMu.Unlock()
							}
						}
						if rescued > 0 {
							logf("  %s %s\n", magenta("AI"), dim(fmt.Sprintf("[%s] rescued %d email(s)", host, rescued)))
						}
					}
				}

				dataMu.Lock()
				businesses[host] = biz
				dataMu.Unlock()
				logf("  %s %s — %d page(s), %s email(s) (%d personal)\n", dim("["+host+"]"), bold(firstNonEmpty(biz.Name, host)), site.PagesFetched, bold(fmt.Sprintf("%d", siteEmails)), sitePersonal)
			})
		}

		// Web-search harvesting: when a site hides its inbox, addresses often
		// surface in snippets from directories, press pages and profiles.
		if o.EmailSearch && len(seeds) > 0 {
			var searchSeeds []string
			for _, s := range seeds {
				if isSearchableHost(hostKey(s)) {
					searchSeeds = append(searchSeeds, s)
				}
			}
			if len(searchSeeds) > 0 {
				logf("\n%s for published addresses ...\n", cyan("Web search"))
				mapPool(searchSeeds, 2, func(seed string) {
					host := hostKey(seed)
					dataMu.Lock()
					personal := 0
					for _, l := range emailsByAddr {
						if l.Site == host && leadWithinScope(o, l) {
							personal++
						}
					}
					dataMu.Unlock()
					if personal >= 2 || (campaignDuration(o) > 0 && personal > 0) {
						return
					}
					for _, se := range webEmailsForDomain(host, timeout) {
						if isNew, _ := addLeadEmail(se.Email, host, se.Source, false); isNew {
							dataMu.Lock()
							if l := emailsByAddr[se.Email]; l != nil {
								l.Context = append(l.Context, "found via web search")
							}
							dataMu.Unlock()
							logf("  %s %s %s\n", dim("["+host+"]"), bold(se.Email), dim("via search"))
						}
					}
					// Named people on the site get a focused lookup for their
					// own address when the site is still sparse.
					peopleMu.Lock()
					sitePeople := append([]PersonCandidate{}, peopleBySite[host]...)
					peopleMu.Unlock()
					sort.SliceStable(sitePeople, func(i, j int) bool {
						return personRolePriority(sitePeople[i].Role) > personRolePriority(sitePeople[j].Role)
					})
					looked := 0
					for _, pc := range sitePeople {
						if looked >= 2 {
							break
						}
						if strings.TrimSpace(pc.Name) == "" {
							continue
						}
						looked++
						for _, se := range personEmailsFromWeb(pc.Name, pc.Role, host, timeout) {
							isNew, info := addLeadEmail(se.Email, host, se.Source, false)
							dataMu.Lock()
							if l := emailsByAddr[se.Email]; l != nil {
								if l.PersonName == "" {
									l.PersonName = pc.Name
								}
								if l.PersonRole == "" {
									l.PersonRole = pc.Role
								}
								if !containsString(l.Context, "found via person web search") {
									l.Context = append(l.Context, "found via person web search")
								}
							}
							dataMu.Unlock()
							if isNew && info.Kind == "personal" {
								logf("  %s %s %s\n", dim("["+host+"]"), bold(se.Email), dim("for "+pc.Name))
							}
						}
					}
				})
			}
		}

		// Pattern guessing + SMTP RCPT verification: names discovered on the
		// site become candidate business addresses; only mailboxes the mail
		// server itself confirms are kept (no guessing without proof).
		peopleMu.Lock()
		allPeople := make(map[string][]PersonCandidate, len(peopleBySite))
		for k, v := range peopleBySite {
			allPeople[k] = append([]PersonCandidate{}, v...)
		}
		peopleMu.Unlock()
		if len(allPeople) > 0 {
			dataMu.Lock()
			for host, people := range allPeople {
				var siteLeads []*Lead
				for _, l := range emailsByAddr {
					if l.Site == host {
						siteLeads = append(siteLeads, l)
					}
				}
				attachPeopleToLeads(people, siteLeads)
			}
			dataMu.Unlock()
		}
		if o.Verify && o.Guess && o.SMTP && len(allPeople) > 0 {
			dataMu.Lock()
			currentLeads := make([]*Lead, 0, len(emailsByAddr))
			for _, l := range emailsByAddr {
				currentLeads = append(currentLeads, l)
			}
			dataMu.Unlock()
			hints := patternHintsFromLeads(currentLeads)
			addGuess := func(email, host, source, name, role, proof string) bool {
				dataMu.Lock()
				_, exists := emailsByAddr[email]
				dataMu.Unlock()
				if exists {
					return false
				}
				isNew, _ := addLeadEmail(email, host, source, false)
				if !isNew {
					return false
				}
				dataMu.Lock()
				if l := emailsByAddr[email]; l != nil {
					l.PatternGuess = true
					switch proof {
					case "smtp":
						l.SMTP = "valid"
					case "gravatar":
						l.SMTP = "gravatar"
					default:
						l.SMTP = "unknown"
					}
					l.PersonName = name
					l.PersonRole = role
					note := "pattern guess"
					switch proof {
					case "smtp":
						note += " confirmed by SMTP RCPT"
					case "gravatar":
						note += " matched to a Gravatar profile"
					default:
						note += " (unverified — verify before outreach)"
					}
					l.Context = append(l.Context, note)
				}
				dataMu.Unlock()
				return true
			}
			confirmed, unverified := guessVerifiedPatterns(allPeople, addGuess, 120, o.GuessUnverified, hints, logf)
			if confirmed > 0 || unverified > 0 {
				logf("  %s %d confirmed, %d unverified pattern lead(s)\n", magenta("Guess"), confirmed, unverified)
			}
		}

		// Optional name-based lookups
		if len(o.Names) > 0 {
			domain := o.Domain
			if domain == "" && len(seeds) > 0 {
				domain = hostKey(seeds[0])
			}
			logf("\n%s %d person(s) ...\n", cyan("Name search"), len(o.Names))
			for _, name := range o.Names {
				var qs []string
				if domain != "" {
					qs = []string{fmt.Sprintf("\"%s\" \"%s\"", name, domain), fmt.Sprintf("\"%s\" email OR contact \"%s\"", name, domain)}
				} else {
					qs = []string{fmt.Sprintf("\"%s\" email OR contact", name)}
				}
				for _, q := range qs {
					res, err := searchWeb(q, 8, timeout)
					if err != nil {
						continue
					}
					for _, r := range res {
						blob := r.Title + " " + r.Snippet + " " + r.URL
						for _, email := range extractEmailsFromText(blob) {
							host := domain
							if host == "" {
								host = email[strings.LastIndex(email, "@")+1:]
							}
							addLeadEmail(email, host, r.URL, false)
							dataMu.Lock()
							if l := emailsByAddr[email]; l != nil && l.PersonName == "" {
								l.PersonName = name
							}
							dataMu.Unlock()
						}
					}
				}
			}
		}
	}

	return seeds, emailsByAddr, businesses, failures
}

func qualifyLeads(o *Options, ai AIConfig, emailsByAddr map[string]*Lead, logf func(string, ...any)) []*Lead {
	timeout := time.Duration(o.TimeoutSec * float64(time.Second))

	// Apply the same contact policy before counting a result or deciding that
	// a site already has a usable contact. Third-party inboxes must not suppress
	// enrichment for the actual business.
	leads := make([]*Lead, 0, len(emailsByAddr))
	for _, l := range emailsByAddr {
		if leadWithinScope(o, l) {
			leads = append(leads, l)
		}
	}

	// Verification: syntax, MX routing, disposable check, and optional SMTP
	// mailbox acceptance (never sends mail). Clearly invalid addresses are
	// dropped; inconclusive results stay marked as unknown/unverified.
	if o.Verify && len(leads) > 0 {
		if o.SMTP {
			logf("\n%s %d email(s) (DNS MX + SMTP mailbox + syntax) ...\n", cyan("Verifying"), len(leads))
		} else {
			logf("\n%s %d email(s) (DNS MX + syntax, SMTP off) ...\n", cyan("Verifying"), len(leads))
		}
		var countsMu sync.Mutex
		counts := map[string]int{}
		mapPool(leads, minInt(8, maxInt(2, o.Concurrency*2)), func(l *Lead) {
			res := verifyAddress(l.Email, minDuration(timeout, 8*time.Second), o.SMTP)
			applyVerification(l, res)
			countsMu.Lock()
			counts[res.Status]++
			countsMu.Unlock()
		})
		filtered := leads[:0]
		droppedInvalid := 0
		for _, l := range leads {
			if l.VerificationStatus == "" && isCancelled() {
				applyVerification(l, VerifyResult{Status: "unknown", Reason: "Run stopped before verification completed."})
			}
			if l.VerificationStatus == "invalid" {
				droppedInvalid++
				continue
			}
			filtered = append(filtered, l)
		}
		leads = filtered
		parts := []string{}
		for _, status := range []string{"valid", "domain_valid", "catchall", "unknown", "invalid"} {
			if counts[status] > 0 {
				parts = append(parts, fmt.Sprintf("%s=%d", status, counts[status]))
			}
		}
		if len(parts) > 0 {
			logf("  %s %s", dim("verification:"), strings.Join(parts, " · "))
		}
		if droppedInvalid > 0 {
			logf(" %s %s", dim("·"), red(fmt.Sprintf("dropped %d invalid", droppedInvalid)))
		}
		logf("\n")
	}

	// AI lead review (personal emails only)
	if !isCancelled() && ai.Enabled && o.AIQa && len(leads) > 0 {
		logf("\n%s reviewing %d lead(s) ...\n", magenta("AI"), len(leads))
		const batchSize = 20
		var kept []*Lead
		dropped := 0
		reviewFailed := false
		for start := 0; start < len(leads); start += batchSize {
			end := start + batchSize
			if end > len(leads) {
				end = len(leads)
			}
			batch := leads[start:end]
			review := aiReviewLeads(batch, ai, o.Niche, o.Buyers, o.IncludeRole)
			if review == nil {
				reviewFailed = true
				kept = append(kept, batch...)
				continue
			}
			for _, l := range batch {
				rev, ok := review[strings.ToLower(l.Email)]
				if !ok {
					kept = append(kept, l)
					continue
				}
				verdict := strings.ToLower(strings.TrimSpace(rev.Verdict))
				if verdict == "client" {
					verdict = "personal"
				}
				if verdict == "business" || verdict == "generic" {
					verdict = "role"
				}
				l.AIVerdict = verdict
				cf := rev.Confidence
				l.AIConfidence = &cf
				l.AIReason = rev.Reason
				if rev.Name != "" && l.PersonName == "" {
					l.PersonName = rev.Name
				}
				if rev.Role != "" && l.PersonRole == "" {
					l.PersonRole = rev.Role
				}
				if verdict == "personal" || (o.IncludeRole && verdict == "role") {
					kept = append(kept, l)
				} else {
					dropped++
				}
			}
		}
		if dropped > 0 {
			logf("  %s dropped %d non-personal/junk lead(s)\n", magenta("AI"), dropped)
		}
		if reviewFailed {
			logf("%s\n", yellow("  AI review failed for some batches — keeping leads as-is"))
		}
		leads = kept
	}

	// Score + sort
	for _, l := range leads {
		l.Score = formatLeadScore(l)
	}
	if o.MinScore > 0 {
		filtered := leads[:0]
		for _, l := range leads {
			if l.Score >= o.MinScore {
				filtered = append(filtered, l)
			}
		}
		leads = filtered
	}
	sort.Slice(leads, func(i, j int) bool {
		if leads[i].Score != leads[j].Score {
			return leads[i].Score > leads[j].Score
		}
		return leads[i].Email < leads[j].Email
	})

	return leads
}

func leadWithinScope(o *Options, l *Lead) bool {
	if l.VerificationStatus == "invalid" {
		return false
	}
	if !o.IncludeRole && l.Kind != "personal" {
		return false
	}
	if o.KeepOffDomain || l.Site == "" || l.IsFreeMail {
		return true
	}
	return l.Domain == l.Site || strings.HasSuffix(l.Domain, "."+l.Site) || strings.HasSuffix(l.Site, "."+l.Domain)
}
