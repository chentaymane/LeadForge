# Changelog

## 8.1.1

- Add a visual walkthrough, a sample CSV and an automated preview test for the quick start.
- Correct the invalid email badge, give email addresses more room and keep export shortcuts on the visible tab.
- Report failed storage and AI checks as failed runs in Activity.

## 8.1.0

- Queue multiple searches, skip repeated queries, and cancel queued runs individually.
- Combine saved discovery reports across sessions, review duplicate emails and source searches, and verify filtered contacts.
- Export filtered results across pages as CSV, JSON, or TXT.

## 8.0.0

- Make the browser the only workspace. Launch with `leadforge` and use Settings for AI and SMTP configuration.
- Remove terminal workflows and command-line jobs. Discovery, verification and diagnostics run in isolated workers with private input.
- Use the same LeadForge logo in the app, browser tab and README.

## 7.1.0

- Add search modes, named runs, target progress, contact filtering and pagination.
- Keep email previews stable during live updates and pass lists between tools.

## 7.0.0

- Replace the interactive terminal menu with a dark, responsive local browser workspace.
- Add discovery, verification, template email, diagnostics, and account settings screens with live run output and downloadable results.
- Pass workspace exports directly into verification and sending. Review personalized messages in the browser before SMTP submission.

## 6.4.0

- Add a template email sender using go-mail v0.8.2, with required TLS, SMTP account setup, text/HTML personalization, EML previews, test-address isolation, suppression lists and a persistent delivery log.
- Default to preview; actual delivery requires `--send` or the menu send action. Repeated runs skip prior attempts, and uncertain delivery is never automatically retried.
- Preserve contact fields through verification, support TSV/semicolon CSV/BOM JSON, export a ready list, and save partial verification results on cancellation or a time limit.
- Validate templates and headers before SMTP, preserve negative/suppression flags when deduplicating, and distinguish SMTP acceptance from final delivery.
- Update the Go toolchain requirement for the patched mail dependency and include third-party license notices.

## 6.3.0

- Add email targets and overall time budgets to the classic menu and CLI (`--target 50 --duration 30m`). Continue across search rounds until the goal, deadline, or cancellation, with clear partial-result reporting.
- Keep unused candidates, rotate focused searches, avoid revisiting sites, and back off after empty rounds. Count deduplicated contacts after filtering and verification; unconfirmed guesses cannot satisfy the target.
- Continue standard discovery after the AI planning budget or early `done`, preserving its collected leads.
- Save progress snapshots per batch, display periodic progress, and cancel queued work and active SMTP sessions promptly at the deadline or Ctrl+C.
- Make published business inboxes selectable in the classic menu and skip unnecessary enrichment once a target-run site has a matching contact.
- Add deterministic tests for 50-contact discovery across multiple searches, empty rounds, rejected and duplicate contacts, deadlines, cancellation, checkpoints, and AI handoff.

## 6.2.0

- Restore the classic interactive menu as the default; remove the full-screen workspace. Add an existing-list verification action to the classic menu.
- Add TXT/CSV/JSON verification imports and explicit mailbox, domain-only, catch-all, invalid, and unknown statuses. Correct null MX, implicit MX, DNS failures and SMTP control probes. Never confirm a mailbox from MX or Gravatar alone.
- Improve published-contact discovery, name matching, learned domain patterns, buyer queries, and crawl prioritization. Honor role-mailbox and disabled-guess preferences.
- Require source evidence for AI-proposed email addresses, including pages without email evidence.
- Refresh both the project-root and installed binaries from source installers. Fix Windows executable naming, Go module installation, absolute input paths, and the bootstrap branch URL.
- Add verification, discovery, AI grounding, menu, and SMTP regression coverage. Keep generated lead exports local.

## 6.1.0 — 2026-12-18

- Fixed CLI parsing so positional arguments no longer swallow the following option flags; added `--no-verify`.
- Rebranded the terminal banner to LeadForge with a live animated gradient; added `install.sh`, `install.ps1`, Makefile install targets, and a `leadforge install` command that places the binary on PATH for global use (bash, zsh, fish, and Windows user PATH).
- Improved interactive UX: boxed menus, back/quit hints, run summary with confirmation, AI setup guard for agent mode, per-run Ctrl+C reset, and a pause prompt after runs.
- Fixed lead `category` leaking the email kind, and populated business categories from JSON-LD schema types.
- Smarter search/AI: niche relevance and free-content filtering, sanitized AI query expansion, niche-aware AI lead review, and agent search candidate suggestions with progress state.
- Agent `guess_patterns` now keeps only SMTP/Gravatar-proven patterns instead of adding every candidate.
- Fixed social link detection matching vendor domains (`convertbox.com`) as `x.com`; reject free-mail placeholder addresses such as `john.doe@gmail.com`.
- Removed leftover diagnostic artifacts and manual diagnostic test files.
- Renamed the product to LeadForge while preserving `mail-scraper` compatibility.
- Added migration-safe configuration and `LEADFORGE_*` environment variables.
- Added Ctrl+C cancellation for crawl and AI requests.
- Added open-source project governance, security guidance, and CI documentation.

## 5.1.0

- Tuned shared HTTP pooling, provider retries, agent context compaction, deterministic output, and clean `--json` mode.
