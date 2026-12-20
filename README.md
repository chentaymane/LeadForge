<div align="center">
  <img src="assets/leadforge-logo.png" alt="LeadForge logo" width="160">
  <h1>LeadForge</h1>
  <p><strong>Open-source AI lead discovery and outreach toolkit for Go.</strong></p>
  <p>Find real businesses, discover relevant personal contacts, and export clean, reviewable lead data from the command line.</p>
  <p>
    <a href="https://github.com/chentaymane/LeadForge/actions/workflows/ci.yml"><img src="https://github.com/chentaymane/LeadForge/actions/workflows/ci.yml/badge.svg" alt="CI status"></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-6366f1.svg" alt="MIT license"></a>
    <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg" alt="Go version"></a>
    <a href="https://github.com/chentaymane/LeadForge/stargazers"><img src="https://img.shields.io/github/stars/chentaymane/LeadForge?style=flat&color=f59e0b" alt="GitHub stars"></a>
  </p>
</div>

<p align="center">
  <img src="assets/leadforge-hero.png" alt="LeadForge abstract forge and network illustration" width="100%">
</p>

LeadForge is an open-source **AI lead discovery and outreach toolkit**, written in Go, with [go-mail](https://github.com/wneessen/go-mail) for SMTP delivery and message formatting.
Give it a niche or a website and it finds real businesses, extracts **personal email addresses** of people (owners, founders, staff — not `info@`/`contact@` mailboxes), and outputs leads in CSV, Excel, JSON and more.

High-concurrency by design: multiple sites are crawled in parallel (goroutines), pages within each site are fetched concurrently, search queries run in parallel, email verification and AI calls use worker pools.

LeadForge is designed as a local-first, provider-agnostic toolkit. It does not require a hosted account, database, browser automation runtime, or JavaScript dependency. Use a local Ollama/LM Studio model, a supported API, or any OpenAI-compatible gateway.

## Why LeadForge?

| Capability | What you get |
| --- | --- |
| Local-first | Run from a terminal with local files and optional local AI models. |
| Provider-agnostic | Use Ollama, LM Studio, Anthropic, OpenAI-compatible gateways, or the built-in provider presets. |
| Agent-ready | Let an AI agent choose focused search, crawl, person lookup, pattern, and verification steps. |
| Safe by design | Personal-email filtering, domain controls, bounded crawling, retries, robots support, and no outbound email sending. |
| Automation-friendly | Deterministic exports, clean `--json` output, CSV/XLSX/JSONL/HTML/Markdown/TXT, and CI coverage. |

## Core workflow

```text
query or URLs → search → bounded concurrent crawl → extraction + verification → AI review → scored exports
                                      ↘ autonomous agent tools ↗
```

LeadForge only exports discovered or tool-verified data. The AI model can choose actions in agent mode, but it cannot directly invent an email into the result set.

## Install

### One-line installer (Linux / macOS)

```bash
curl -fsSL https://raw.githubusercontent.com/chentaymane/LeadForge/master/install.sh | sh
```

Or from a clone:

```bash
./install.sh
```

The installer builds LeadForge with Go 1.26.10+ (the module selects the patched Go 1.26.12 toolchain) and installs `leadforge` onto your `PATH`
(`/usr/local/bin` when writable, otherwise `~/.local/bin`), adding the folder to your shell
profile when needed. Open a new terminal and run `leadforge` from any directory.
From a source checkout it also refreshes `./leadforge` in the project root from the
same build. The PowerShell installer likewise refreshes the root `leadforge.exe`.
Remote installs use the `master` branch by default; set `LEADFORGE_VERSION` to choose another revision.

Options: `--dir <folder>`, `--no-modify-path`, `LEADFORGE_INSTALL_DIR`.

### Windows (PowerShell)

```powershell
.\install.ps1
```

Installs to `%LOCALAPPDATA%\Programs\LeadForge` and adds it to your user `PATH`.
On Git Bash, use `./install.sh` instead.

### Go install / manual build

```bash
go install github.com/chentaymane/LeadForge@master
leadforge install            # copy the binary onto PATH so it works from any folder
```

Or build and install locally:

```bash
go build -trimpath -o leadforge .
./leadforge install          # installs this local build onto PATH
make install                 # alternative: PREFIX=~/.local make install
```

`leadforge install --dir <folder> --no-modify-path` gives you manual control over the target.

### Windows Git Bash (manual `go install`)

After `go install`, restart Git Bash or refresh its command lookup:

```bash
export PATH="$PATH:/c/Users/$USERNAME/go/bin"
hash -r
leadforge --version
```

Or simply run `./install.sh` from the repository, which installs to `~/.local/bin` and updates
your shell profile for you. If your shell still requires the Windows extension, run
`leadforge.exe --version`.

The primary command is `leadforge`. The legacy `mail-scraper` command and config directory remain supported for existing users.

## Quick start

```bash
leadforge                              # opens the browser workspace
leadforge setup                        # add/change AI key (optional but recommended)
leadforge providers                    # list all providers & key env vars
leadforge config                       # show saved configuration
leadforge verify --file leads.csv       # check an existing TXT/CSV/JSON list
leadforge doctor                       # check config, storage, and AI connectivity
leadforge --niche "bookstores in Paris" --target 50 --duration 30m --verify
leadforge --buyers --niche "coloring books" --location "Paris" --verify
leadforge --url https://bookshop.com --verify --out leads
```

## Personal emails only (default)

By default the tool keeps **only personal email addresses** — e.g. `john.smith@acme.com`, `alice.martin@…`, `jane@gmail.com` — and **drops** role/business inboxes (`info@`, `contact@`, `sales@`, `support@`, `hello@`, `admin@`, `noreply@`, `jobs@`, …) plus contact-form placeholders (`you@company.com`, `name@yourdomain.com`) and obfuscated Cloudflare `data-cfemail` addresses that decode to role mailboxes.
The AI lead reviewer is also instructed to keep only personal addresses.

- `--include-role` — also keep role/business mailboxes (off by default).
- `--keep-off-domain` — keep emails on other domains (e.g. Gmail) — free-mail addresses are kept by default.
- `--strict` — only keep emails on the business domain or free-mail providers.

## Extra discovery (where personal emails actually are)

When a site hides its inbox, LeadForge looks in the places addresses and names usually leak:

- **Deep crawl** — contact/about/team/people/legal pages, expanded path probing, sitemap indexes (followed as discovery only, never fetched as pages), JSON-LD, author metadata, JS bundles, and obfuscated emails (`[at]`, `(at)`, `{at}`, ` at ` / ` dot `, HTML entities, Cloudflare `data-cfemail` and `email-protection#…`, base64 and `"name" + "@" + "domain"` JS strings).
- **Web search** — per business, searches the public web for `"@domain"` and harvests addresses from result snippets (directories, press pages, profiles). `--no-email-search` disables it.
- **Smart linking & pattern learning** — names are inferred from name-shaped personal addresses, team-page names are matched to existing addresses, and each domain's observed convention (`first.last@`, `flast@`, …) is tried first for other staff. Named people on sparse sites also get targeted web lookups, and addresses visible in niche search snippets are collected directly.
- **WordPress REST users** — `wp-json/wp/v2/users` often exposes staff display names; `security.txt` sometimes carries a personal security contact.
- **Other public extras** — `robots.txt`, `humans.txt`, RDAP, RSS/Atom author feeds, JSON-LD `Person` nodes, and bylines.
- **Name → SMTP-verified pattern guesses** — for people whose names were discovered on the site, generates `first.last@`, `flast@`, `first@`, … candidates and asks the domain's **mail server (SMTP RCPT)** whether the mailbox exists. Confirmed addresses are kept and marked `pattern_guess` with `smtp=valid`; a Gravatar profile alone never confirms mailbox deliverability. Catch-all domains remain unconfirmed. If a server refuses the verification connection (missing reverse DNS is common), `--guess-unverified` instead keeps the single most likely pattern per person, clearly marked `smtp=unknown` so you can review it. `--no-guess` / `--no-smtp` disable this; it runs with `--verify`.

## Responsible use

Only collect and contact people when you have a lawful, authorized purpose. Respect robots.txt, site terms, rate limits, privacy requirements, and applicable anti-spam laws. Use `--respect-robots`, a conservative `--delay`, and a clear opt-out process for outreach. LeadForge is a discovery and export tool; it does not send email.

## AI providers

Configure once with `leadforge setup`, or pass flags (`--ai-provider`, `--ai-key`, `--ai-model`, `--ai-base`), or set an environment variable.

Free routers / gateways supported out of the box:

| Provider key | What it is | Default base URL | Key env var(s) |
|---|---|---|---|
| `tokenrouter` | TokenRouter | `https://api.tokenrouter.com/v1` | `TOKENROUTER_API_KEY` |
| `freellm` | FreeLLMAPI local gateway | `http://localhost:3001/v1` | `FREELLMAPI_API_KEY`, `FREELLM_KEY` |
| `omnirouter` | OmniRouter | `https://omnirouter.app/api/v1` | `OMNIROUTER_API_KEY` |
| `9router` | 9Router local gateway | `http://localhost:20128/v1` | `NINEROUTER_API_KEY` |
| `omniroute` | OmniRoute local gateway | `http://localhost:20128/v1` | `OMNIROUTE_API_KEY` |

Common providers: `openai`, `anthropic`, `gemini`, `openrouter`, `groq`, `mistral`, `deepseek`, `xai`, `together`, `fireworks`, `perplexity`, `cerebras`, `sambanova`, `nvidia`, `huggingface`, `github`, `moonshot`, `qwen`, `azure`, `ollama` (local), `lmstudio` (local), `custom` (any OpenAI-compatible base URL).

Key lookup order: `--ai-key` → `LEADFORGE_AI_KEY` → legacy `MAIL_SCRAPER_AI_KEY` → provider env vars → saved config at `~/.leadforge/config.json`.
For custom/self-hosted OpenAI-compatible gateways, `AI_API_KEY`, `AI_API_BASE`, and
`AI_API_MODEL` are also accepted. The base may be either the API root (for example
`https://host/v1`) or the complete `/chat/completions` URL. Transient provider failures
(timeouts, rate limits, and 5xx responses) are retried automatically with bounded backoff.

What AI does when enabled:

- **Query expansion** — turns a niche into several targeted local-language searches.
- **Buyer discovery** (`--buyers`) — works out which business types would buy/resell your product (e.g. coloring books → bookstores, gift shops, stationery/toy stores, schools, libraries) and searches for them.
- **Email extraction rescue** — reads pages that yielded no regex emails and extracts visible contact details.
- **Personal-email lead review** — reviews each lead and removes role/junk/unrelated addresses, fills contact names/roles.
- **Outreach drafts** — with `--pitch "what you sell"`, writes a personalized subject + email per business.

Disable selectively: `--no-ai`, `--no-ai-queries`, `--no-ai-extract`, `--no-ai-qa`.

## AI Agent mode (deep email hunting)

`--agent` turns the fixed pipeline into an **autonomous agent**: the AI decides each step and loops
until it has personal emails (or hits the step limit). The tools do all the real work — the model
cannot invent addresses; emails only ever come from crawls, searches, patterns and verification.

Agent actions:

| Action | What it does |
|---|---|
| `search_web` | Web search for businesses/pages/emails; harvests any emails in results. |
| `crawl_site` | Deep-crawls a website (contact/about/team/legal pages, sitemap, JS bundles) and extracts emails, people (name + role) and business info. |
| `fetch_page` | Fetches one specific page found earlier (e.g. a team page). |
| `deep_person` | Many targeted searches for one named person's real email (domain + free-mail). |
| `guess_patterns` | Generates name/domain email patterns (`first.last@`, `flast@`, `first@`…) and **verifies** each via DNS mail routing + SMTP RCPT. Only proven patterns are kept as leads (`--guess-unverified` keeps one clearly marked best guess); marked `pattern_guess`. |
| `verify_email` | Checks mail routing and optional SMTP recipient acceptance. |
| `done` | Stops and summarizes. |

```bash
leadforge --agent --buyers --niche "coloring books" --location "Paris" --verify
leadforge --agent --niche "bookstores in Paris" --steps 20 --verify
leadforge --agent --url https://bookshop.com --pitch "I publish adult coloring books"
```

- `--steps <n>` — AI planning budget (default 14, max 40). With `--target` or `--duration`, the standard discovery pipeline continues afterward if needed; an AI `done` response cannot end the overall run early.
- Agent-found leads go through the same personal-email filter, verification, QA, scoring and output pipeline.
- `--agent` requires an AI provider; without one it falls back to the standard pipeline with a note.

## Input

- `--niche, -n <query>` — search the web for businesses in this niche.
- `--buyers` — treat `--niche` as your product; find businesses that could buy/resell it. `--location <place>` adds a location.
- `--url, -u <url>` — scrape one or more websites (comma-separated or repeated).
- `--file, -f <path>` — file with URLs/domains, one per line.
- `--target <n>` (or `--goal`) — keep searching for this many unique matching emails. Counts contacts after your filters and verification; duplicates, rejected contacts and unconfirmed guesses do not count.
- `--duration <time>` (or `--time-budget`) — overall run budget such as `30m` or `2h`. A target defaults to a 30-minute budget. With a duration alone, continue discovery until the deadline.
- `--limit <n>` — sites per search pass (default 12). Target/time-budget runs use batches of up to four sites, retain unused candidates, and keep searching across batches. This flag is not an email target.
- `--include-directories` — keep directory/social/article results (filtered out by default).

## Crawling & concurrency

- `--max-pages <n>` — max pages per business (default 14).
- `--concurrency <n>` — businesses crawled in parallel (default 6); each site fetches 5 pages in parallel; search queries run in parallel; verification runs with a worker pool.
- Deep crawl follows contact/about/team/legal links, sitemaps, JS bundles, JSON-LD, meta tags and obfuscated emails (`[at]`, HTML entities, Cloudflare `data-cfemail`, etc.).
- Sites that answer `403`/`503` to plain HTTP can be read through the `r.jina.ai` text proxy (`--no-reader` disables it).
- `--no-probe`, `--no-sitemap`, `--no-js`, `--no-reader`, `--respect-robots`, `--delay <ms>`, `--timeout <sec>`.

## Verification & filtering

- `--verify` — syntax, DNS mail routing and SMTP recipient acceptance. `--no-smtp` checks domain routing only.
- `verified=true` requires recipient acceptance and rejection of a random control address. MX and profile matches alone never set it. Acceptance is not a delivery guarantee.
- `verification_status` / `verification_reason` explain `valid`, `domain_valid`, `catchall`, `unknown`, or `invalid`. Temporary failures and policy blocks stay inconclusive.
- Null MX rejects mail; A/AAAA routing is supported when MX is absent. Repeated domain lookups are cached. Disposable and role addresses are flagged separately.

Verify your existing lists in the browser workspace under **Verification**, or directly:

```sh
leadforge verify --file leads.csv --out checked
leadforge verify --file leads.json --smtp --out checked
leadforge verify --email "buyer@shop.com,owner@shop.com" --json --out checked
```

TXT, CSV with an `email` column, and LeadForge JSON are supported. Duplicates are removed;
invalid entries remain in verification reports. Each run writes CSV and JSON. SMTP probes
never send DATA or deliver a message. Known invalid contacts are excluded from discovery
exports after verification; catch-all and unknown contacts remain clearly labeled.

- `--min-score <n>` — filter by lead score (0-100).

## Output

Formats via `--format` (default `all` = every format):

| Format | Contents |
|---|---|
| `csv` | Spreadsheet table (exact columns from layout/preset/fields) |
| `xlsx` | Excel workbook (real .xlsx, opens in Excel / Google Sheets) |
| `tsv` | Tab-separated table |
| `json` | Full structured data (businesses, leads, stats, query, failures) |
| `jsonl` | One JSON object per row |
| `html` | Dark-themed visual report with business cards + outreach drafts |
| `md` | Markdown report |
| `txt` | Plain list of unique emails, one per line |

What you want in the output:

- `--layout lead` (default) — one row per email; `--layout business` — one row per business.
- `--preset full` (default) | `crm` | `emails` | `outreach`.
- `--fields business_name,email,phone,website` — exact custom columns.
- `--out <name>` and `--out-dir <folder>` — basename and destination folder.
  If the chosen folder is not writable (for example a Git Bash `/` that maps to `C:\Program Files\Git`), outputs go to `Desktop\leadforge-leads`, `~\leadforge-leads` or the temp folder, and the chosen path is printed.
- `--json` — print only the final JSON payload to stdout, so it can be piped directly to
  another program without progress text mixed into the data.

## Performance notes

The Go runtime reuses a tuned shared HTTP connection pool across crawling, search,
verification, and AI requests. Sites and their pages remain bounded by the existing
concurrency and max-page settings, crawl page counting is incremental, and AI agent
history is compacted during long runs so smaller providers do not receive an ever-growing
prompt. Repeated agent actions are skipped and reported back to the model.

Examples:

```bash
# Excel + CSV, one row per business, CRM columns
leadforge --niche "bookstores in Paris" --layout business --preset crm --format csv,xlsx

# Buyers for your product + outreach drafts
leadforge --buyers --niche "coloring books" --location "Paris" --verify \
  --pitch "I publish adult coloring books" --out-dir ./coloring-leads

# Custom columns
leadforge --url bookstore.com --fields business_name,email,phone,website --format csv

# Just personal emails as a text list
leadforge --niche "yoga studios Lyon" --preset emails --format csv,txt
```

## Browser workspace

Run `leadforge` to start the local server and open your default browser. Use `leadforge web --no-open` to print the URL. The server listens on loopback and chooses an available port. Use `--port 8080` for a fixed port.

- **Discovery** covers niche searches, buyer searches, explicit websites, named contacts, and AI agent runs.
- **Verification** accepts contact files or a discovery export and produces a report and a ready list.
- **Email sender** accepts typed text and HTML templates, supports suppression lists and test inboxes, and previews each message before sending.
- **Activity** shows named runs, target progress, stop reasons, and report downloads. Search all results by email, name, or company, filter by status, and browse 25 contacts at a time.
- **Verify full list** opens the entire discovery export in Verification. **Open ready list in sender** loads the ready CSV for preview. Table filters only change what you see. Sending still requires confirmation.
- **Settings** configures AI and SMTP and runs diagnostics. Browser SMTP passwords last for the current server session.

Activity lists runs from the current server session. Files are kept under the LeadForge configuration directory in `workspace/run-*`. Delivery history persists across restarts. Press Ctrl+C in the launch terminal to stop the server. Existing command-line flags and subcommands remain available for scripts.

## Development

```bash
make check        # gofmt check + go vet + go test
make build        # builds ./leadforge
make install      # installs to /usr/local/bin (or: make install PREFIX=~/.local)
go test ./...
```

`go install github.com/chentaymane/LeadForge@master && leadforge install` is the quickest way
to install the current source build as a globally callable binary. The repository also includes
[CONTRIBUTING.md](CONTRIBUTING.md), [SECURITY.md](SECURITY.md), a [MIT license](LICENSE), and
GitHub Actions CI. Configuration automatically migrates from `~/.mail-scraper` to `~/.leadforge`
when no explicit config directory is set.

## Search until a goal or deadline

```bash
leadforge --buyers --niche "coloring books" --location "United Kingdom" --target 50 --duration 30m --include-role --verify --no-smtp
```

The Discovery panel asks for an email target and time budget for niche/buyer searches. Buyer mode offers published business inboxes (shop, purchasing, contact), which can be more useful than restricting a run to named employees.

LeadForge keeps a queue of unused candidate websites, varies follow-up searches within the requested niche and location, and excludes recently visited domains. Empty rounds back off and retry until the deadline. It reports progress during long searches and checks the goal after each batch; a final batch can produce more than the requested number.

Each batch saves `<output>.progress.json`. The final exports include `run` metadata and a stop reason: `target_reached`, `time_limit`, `cancelled`, `sources_exhausted`, or `completed`. Ctrl+C cancels active requests and exports partial results. A finite list of supplied URLs can end with `sources_exhausted`; it does not expand to unrelated businesses. Runs without a target or duration retain the single-pass behavior.

A target is a desired result, not a promise that the public web contains that many matching contacts. Blocked engines, unavailable sites, and your filters can leave fewer results at the deadline. Published contacts with inconclusive verification remain labelled unknown; an MX record does not prove a working mailbox. Progress files are local snapshots, not automatic resume files.

## Verify a file, then send a template

Verification accepts TXT, CSV, TSV, semicolon-separated CSV, and LeadForge JSON. Names, company fields and other scalar columns survive verification, so they remain available for personalization. Duplicate addresses are merged. Invalid rows remain in the report.

```bash
leadforge verify --file contacts.csv --duration 10m --out checked
# Optional SMTP recipient check; this does not send a message:
leadforge verify --file contacts.csv --smtp --out checked
```

Outputs are `checked.json`, `checked.csv`, and `checked.ready.csv`. The ready file contains non-disposable addresses with `valid` or `domain_valid` results. `domain_valid` means mail routing exists; it does not prove the individual mailbox works. Ctrl+C or the time budget saves partial results, with unchecked rows marked `unknown` and `verification_checked=false`. Input files are never intentionally overwritten.

Redistribution notices are included in the binary (`leadforge licenses`) and in `third_party/`.

The sender uses the open-source [go-mail v0.8.2 library](https://github.com/wneessen/go-mail/releases/tag/v0.8.2). It requires your own SMTP account or authorized relay; the library is not a hosted email service. The browser workspace includes **Email sender**, with template previews, test sends, and delivery. Configure SMTP under **Settings**.

```bash
leadforge send setup
leadforge send init
```

Setup stores the hostname, port, sender identity and username locally. STARTTLS is required by default; implicit TLS is available for providers using port 465. Certificate verification stays enabled. Set the SMTP password/app password/token in `LEADFORGE_SMTP_PASSWORD`; it is not saved in config or passed as a command-line argument. Provider-specific examples are available in the [go-mail documentation](https://github.com/wneessen/go-mail/wiki/Provider-Examples).

For Bash, enter the password without echoing it or placing it in shell history:

```bash
read -rs -p 'SMTP password: ' LEADFORGE_SMTP_PASSWORD
export LEADFORGE_SMTP_PASSWORD
```

For PowerShell:

```powershell
$env:LEADFORGE_SMTP_PASSWORD = [System.Net.NetworkCredential]::new('', (Read-Host 'SMTP password' -AsSecureString)).Password
```

Edit `mail-templates/subject.txt`, `message.txt`, and optionally `message.html`. Fields use Go template syntax: `{{.person_name}}`, `{{.first_name}}`, `{{.business_name}}`, `{{.email}}`, `{{.sender_name}}`, and `{{.sender_email}}`. CSV column names are normalized to lowercase with underscores. For an optional field, use `{{or .first_name "there"}}`. HTML values are context-escaped; unknown field names and multiline subject headers fail before sending.

```bash
# Preview only: no SMTP connection.
leadforge send --file checked.ready.csv --subject-file mail-templates/subject.txt --template mail-templates/message.txt --html-template mail-templates/message.html --out coloring-books

# Send exactly one test, addressed only to your own test inbox.
leadforge send --file checked.ready.csv --subject-file mail-templates/subject.txt --template mail-templates/message.txt --test-to you@yourdomain.com --out coloring-books-test --send

# Send the personalized messages using the configured account.
leadforge send --file checked.ready.csv --subject-file mail-templates/subject.txt --template mail-templates/message.txt --out coloring-books --suppress unsubscribed.txt --limit 50 --delay 2s --send
```

Omit `--suppress` if you have no suppression file. Suppressed/unsubscribed and known-invalid contacts are always excluded. Unknown, catch-all and unchecked contacts are excluded unless you explicitly pass `--allow-unverified`. Test sends can use an unchecked sample row, but still exclude invalid and suppressed rows. An optional `unsubscribe_url` field adds an HTTPS unsubscribe link/header; you supply the working endpoint. Replies requesting removal must be added to your suppression list manually—LeadForge does not monitor replies or host an unsubscribe service.

Each preview writes `<out>.preview.json` and individual `.eml` files under `<out>.preview/`. Each send writes a private `<out>.sendlog.jsonl`. Reuse the same output basename to skip messages already attempted; the next run processes the next unsent contacts up to the limit. Accepted, pending and uncertain deliveries are never automatically resent. `--retry-failed` retries only failures classified as occurring before message content was transmitted. Sending stops on an error so you can inspect the result. Do not delete a send log or stale lock until you have checked whether the previous send completed.

Delivery results mean **SMTP accepted**, **failed**, or **unknown**. SMTP acceptance is not proof of final delivery or inbox placement. Domain authentication, provider limits and recipient filtering still apply. No tracking pixels or automatic reply handling are added.
