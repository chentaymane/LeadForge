# mail-scraper (Go)

AI-powered **personal-email lead generator** CLI, written entirely in Go (standard library only, zero dependencies).
Give it a niche or a website and it finds real businesses, extracts **personal email addresses** of people (owners, founders, staff — not `info@`/`contact@` mailboxes), and outputs leads in CSV, Excel, JSON and more.

High-concurrency by design: multiple sites are crawled in parallel (goroutines), pages within each site are fetched concurrently, search queries run in parallel, email verification and AI calls use worker pools.

## Install / build

```bash
go build -o "$env:APPDATA\npm\mail-scraper.exe" .
```

The binary is already installed on PATH as `mail-scraper` (from any folder).

## Quick start

```bash
mail-scraper                              # interactive menu (default)
mail-scraper setup                        # add/change AI key (optional but recommended)
mail-scraper providers                    # list all providers & key env vars
mail-scraper config                       # show saved configuration
mail-scraper --niche "bookstores in Paris" --limit 15 --verify
mail-scraper --buyers --niche "coloring books" --location "Paris" --verify
mail-scraper --url https://bookshop.com --verify --out leads
```

## Personal emails only (default)

By default the tool keeps **only personal email addresses** — e.g. `john.smith@acme.com`, `alice.martin@…`, `jane@gmail.com` — and **drops** role/business inboxes (`info@`, `contact@`, `sales@`, `support@`, `hello@`, `admin@`, `noreply@`, `jobs@`, …).
The AI lead reviewer is also instructed to keep only personal addresses.

- `--include-role` — also keep role/business mailboxes (off by default).
- `--keep-off-domain` — keep emails on other domains (e.g. Gmail) — free-mail addresses are kept by default.
- `--strict` — only keep emails on the business domain or free-mail providers.

## AI providers

Configure once with `mail-scraper setup`, or pass flags (`--ai-provider`, `--ai-key`, `--ai-model`, `--ai-base`), or set an environment variable.

Free routers / gateways supported out of the box:

| Provider key | What it is | Default base URL | Key env var(s) |
|---|---|---|---|
| `tokenrouter` | TokenRouter | `https://api.tokenrouter.com/v1` | `TOKENROUTER_API_KEY` |
| `freellm` | FreeLLMAPI local gateway | `http://localhost:3001/v1` | `FREELLMAPI_API_KEY`, `FREELLM_KEY` |
| `omnirouter` | OmniRouter | `https://omnirouter.app/api/v1` | `OMNIROUTER_API_KEY` |
| `9router` | 9Router local gateway | `http://localhost:20128/v1` | `NINEROUTER_API_KEY` |
| `omniroute` | OmniRoute local gateway | `http://localhost:20128/v1` | `OMNIROUTE_API_KEY` |

Common providers: `openai`, `anthropic`, `gemini`, `openrouter`, `groq`, `mistral`, `deepseek`, `xai`, `together`, `fireworks`, `perplexity`, `cerebras`, `sambanova`, `nvidia`, `huggingface`, `github`, `moonshot`, `qwen`, `azure`, `ollama` (local), `lmstudio` (local), `custom` (any OpenAI-compatible base URL).

Key lookup order: `--ai-key` → `MAIL_SCRAPER_AI_KEY` → provider env vars → saved config at `~/.mail-scraper/config.json`.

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
| `guess_patterns` | Generates name/domain email patterns (`first.last@`, `flast@`, `first@`…) and **verifies** each via DNS MX + Gravatar; marked `pattern_guess`. |
| `verify_email` | Verifies one email (MX + Gravatar). |
| `done` | Stops and summarizes. |

```bash
mail-scraper --agent --buyers --niche "coloring books" --location "Paris" --verify
mail-scraper --agent --niche "bookstores in Paris" --steps 20 --verify
mail-scraper --agent --url https://bookshop.com --pitch "I publish adult coloring books"
```

- `--steps <n>` — max agent steps (default 14, max 40).
- Agent-found leads go through the same personal-email filter, verification, QA, scoring and output pipeline.
- `--agent` requires an AI provider; without one it falls back to the standard pipeline with a note.

## Input

- `--niche, -n <query>` — search the web for businesses in this niche.
- `--buyers` — treat `--niche` as your product; find businesses that could buy/resell it. `--location <place>` adds a location.
- `--url, -u <url>` — scrape one or more websites (comma-separated or repeated).
- `--file, -f <path>` — file with URLs/domains, one per line.
- `--limit <n>` — max business sites for niche search (default 12).
- `--include-directories` — keep directory/social/article results (filtered out by default).

## Crawling & concurrency

- `--max-pages <n>` — max pages per business (default 14).
- `--concurrency <n>` — businesses crawled in parallel (default 6); each site fetches 5 pages in parallel; search queries run in parallel; verification runs with a worker pool.
- Deep crawl follows contact/about/team/legal links, sitemaps, JS bundles, JSON-LD, meta tags and obfuscated emails (`[at]`, HTML entities, Cloudflare `data-cfemail`, etc.).
- `--no-probe`, `--no-sitemap`, `--no-js`, `--respect-robots`, `--delay <ms>`, `--timeout <sec>`.

## Verification & filtering

- `--verify` — DNS MX (with DNS-over-HTTPS fallback) + Gravatar check.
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

Examples:

```bash
# Excel + CSV, one row per business, CRM columns
mail-scraper --niche "bookstores in Paris" --layout business --preset crm --format csv,xlsx

# Buyers for your product + outreach drafts
mail-scraper --buyers --niche "coloring books" --location "Paris" --verify \
  --pitch "I publish adult coloring books" --out-dir ./coloring-leads

# Custom columns
mail-scraper --url bookstore.com --fields business_name,email,phone,website --format csv

# Just personal emails as a text list
mail-scraper --niche "yoga studios Lyon" --preset emails --format csv,txt
```

## Interactive CLI

Run `mail-scraper`, `mail-scraper menu`, `mail-scraper ui`:

1. Find leads by niche
2. Find buyers for a product (e.g. coloring books → bookstores, gift shops...)
3. Scrape website(s)
4. AI AGENT deep search (AI hunts personal emails step-by-step)
5. Setup AI provider
6. Show configuration
7. Show AI providers & key env vars
8. Exit

## Development

```bash
go build -o mail-scraper.exe .
go test ./...
```
