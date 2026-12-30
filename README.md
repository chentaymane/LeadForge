![LeadForge — Open-source lead discovery and email verification](docs/media/leadforge.svg)

<p align="center">
  <a href="https://github.com/chentaymane/LeadForge/actions/workflows/ci.yml"><img alt="CI status" src="https://github.com/chentaymane/LeadForge/actions/workflows/ci.yml/badge.svg?branch=master"></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/badge/license-MIT-283e24"></a>
  <a href="go.mod"><img alt="Go 1.26.12" src="https://img.shields.io/badge/Go-1.26.12-156781"></a>
  <a href="docs/setup.md"><img alt="Runs locally" src="https://img.shields.io/badge/runs-locally-21272c"></a>
</p>

**Turn overlapping searches into one contact list.** LeadForge finds business emails on public websites, merges duplicate addresses and lets you check where each contact came from. Run it locally in your browser with a single Go executable. Standard search works without an AI key.

<p align="center">
  <a href="#quick-start"><strong>Quick start</strong></a> ·
  <a href="docs/media/demo.mp4">Watch the 15-second demo</a> ·
  <a href="docs/setup.md">Setup guide</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

[![Search three types of shops, inspect a duplicate across reports and export the filtered list](docs/media/demo.gif)](docs/media/demo.mp4)

*The demo uses fictional businesses and simulated verification statuses. View full-size screenshots of [Discovery](docs/media/discovery.jpg), [Results](docs/media/results.jpg) and [duplicate review](docs/media/sources.jpg).*

## How it works

**Find potential stockists.** If you publish coloring books, use **Find buyers** to look for shops that might carry them. Or enter bookshops, gift shops and art stores on separate lines in **Multi-search**. Each query gets its own target and time budget.

**Review the overlap.** The demo starts with 26 matches across three reports. LeadForge keeps 20 distinct email addresses. Choose **Duplicates only** and expand **Found in** to see why one shop appeared in all three searches.

**Use the list.** Filter by name, email or status. Export every matching row across pages or choose **Verify matches**. You can also import an existing list and preview a personalized message for each eligible contact.

| Task | What you need |
| --- | --- |
| Search websites and export results | A network connection for discovery. Saved reports remain on your computer. |
| Check an existing list | A CSV, TSV, TXT or JSON file. Domain checks use DNS. SMTP checks are optional. |
| Get AI help | A local model through Ollama or LM Studio, or a supported hosted provider. |
| Preview email templates | A contact list, a From address and a template. |
| Send reviewed messages | Your own SMTP account and explicit confirmation in the browser. |

## Quick start

Install [Go 1.26.12](https://go.dev/dl/) or newer, then run the following commands.

```sh
git clone https://github.com/chentaymane/LeadForge.git
cd LeadForge
go run .
```

Your browser opens the local workspace. Keep the process running while you work. If the browser stays closed, open the URL printed at startup.

**Try a preview without an account.** In **Email sender**, choose [the sample CSV](docs/shops.csv) from your clone, enter `publisher@example.org` as the From address, click **Load example**, then **Preview messages**. In Activity, expand the two messages and check the skipped contact. No SMTP credentials are required for this preview.

## Setup and privacy

- [Install the launcher or upgrade an older version](docs/setup.md#installation).
- [Configure search, AI and email delivery](docs/setup.md#configure-the-workspace).
- [Find saved reports and understand what leaves your machine](docs/setup.md#files-and-privacy).
- [Troubleshoot searches and connections](docs/setup.md#troubleshooting).

A domain with mail routing can still reject a specific address. Verification and SMTP acceptance cannot guarantee inbox placement. Contact only people you have permission to email and honor opt-outs.

## Contribute

Run `go test ./...`, `go vet ./...` and `node --check web/app.js` before submitting changes. The tests use local fixtures and require no paid AI or SMTP account.

[Pick a first task](CONTRIBUTING.md) · [Report a bug](https://github.com/chentaymane/LeadForge/issues/new?template=bug.yml) · [Share the demo](docs/share.md) · [Changelog](CHANGELOG.md) · [Security](SECURITY.md) · [License](LICENSE) · [Third-party notices](third_party/)
