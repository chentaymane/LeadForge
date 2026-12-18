# LeadForge 6.2 validation

## Delivered

The classic terminal menu is restored as the default. The full-screen workspace and its
platform-specific terminal handling have been removed. Verification is available from
menu option 9 and the standalone `verify` command. Source installers refresh the project
root and installed binaries together. No new dependencies were added.

Email-list verification accepts TXT, CSV and JSON, deduplicates inputs, retains malformed rows for review, caches domain lookups, and distinguishes domain routing from mailbox acceptance. Null MX, implicit MX, catch-all responses, policy blocks and network failures are handled separately. SMTP probes stop before DATA and send no message.

Discovery now searches several buyer segments, prioritizes retail evidence and published contact links, bounds failed-site requests, and reduces unnecessary reader retries. AI-proposed addresses require observed source evidence. Role mailboxes survive AI review when requested. Agent tools honor disabled pattern guessing. HTML inline fragments no longer create shortened email addresses.

## Earlier live coloring-book tests

These measurements were collected during the earlier implementation in this session;
they are historical observations, not a benchmark of every subsequent change.

The target was businesses that could stock coloring books. No location was specified.

| Run | Outcome |
| --- | --- |
| Initial broad search, 24 candidate sites | 39 raw contacts from 9 sites, including suppliers and irrelevant sites. Not a qualified-buyer count. |
| Repeat search after filtering changes | No results; search engines timed out or failed DNS resolution. |
| Direct crawl of 9 retail/museum-shop URLs found in the first run | 11 published contacts across 6 businesses in 98.56 seconds. Every contact has a source URL. All 11 had mail routes. |
| Standalone re-import of those 11 contacts with SMTP enabled | 1 catch-all and 10 unknown. Zero addresses claimed as mailbox-confirmed. |
| Approved live TokenRouter test, 8 agent steps | Provider responded and executed tools. Searches timed out, several sites yielded little or no usable content, and no contacts were retained. |

The direct-crawl test used eight pages per site, six workers, a six-second request timeout, a 180 ms delay, robots handling, role inboxes, DNS verification, and no AI/pattern guesses/per-site search. It used URLs already discovered during this session, not hardcoded application data. The broad and direct runs used different site sets and network conditions; their elapsed times are not a controlled speed comparison. Published contact information does not establish purchasing intent or mailbox deliverability.

Local artifacts (generated exports are intentionally gitignored):

- [Published contacts CSV](../leadforge-runs/coloring-book-benchmark/buyers.csv)
- [Published contacts with sources and timing](../leadforge-runs/coloring-book-benchmark/buyers.json)
- [SMTP verification CSV](../leadforge-runs/coloring-book-benchmark/verified-smtp.csv)
- [SMTP verification JSON](../leadforge-runs/coloring-book-benchmark/verified-smtp.json)

## Validation

- Full Go test suite, including local HTTP fixtures, AI evidence/review fixtures, classic-menu routing, imports, and verification classifications.
- Simulated SMTP exchange checks EHLO, MAIL FROM, RCPT TO, and QUIT only; no DATA/message is sent.
- Classic-menu smoke tests cover menu aliases, quitting, and the verification entry point.
- `go vet ./...` and Linux, Windows amd64, and macOS arm64 builds.
- Windows and macOS binaries were cross-compiled, not tested in native terminals.
- Race instrumentation could not run in this environment: cgo is disabled and no C compiler is installed.

## Run

```sh
./leadforge
./leadforge verify --file leadforge-runs/coloring-book-benchmark/buyers.json --out checked
```

Use `leadforge setup` to configure AI. AI-assisted runs send query/site/contact context to the configured provider. Use `--no-ai`, or decline AI assistance in the classic menu, for discovery without AI.
