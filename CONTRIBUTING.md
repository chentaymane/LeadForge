# Contributing to LeadForge

Thanks for helping improve LeadForge. The Go server embeds the browser interface from `web/`. Rebuild or restart `go run .` after changing these files.

## Pick a first task

| Interest | Try this |
| --- | --- |
| Documentation | Follow the [quick start](README.md#quick-start) with the [sample list](docs/shops.csv). Clarify any step that made you guess. |
| Interface | Check long email addresses in [Results](web/app.js) on a narrow screen. Use fictional data for screenshots. |
| Contact handling | Add a duplicate or conflicting opt-out case to [results tests](results_test.go) or [sender tests](sender_test.go). |
| Diagnostics | [Report a reproducible bug](https://github.com/chentaymane/LeadForge/issues/new?template=bug.yml) with the relevant Activity error. Use [private reporting](SECURITY.md) for vulnerabilities. |

## Development setup

1. Install Go 1.26.12 or newer.
2. Clone the repository and run `go test ./...`.
3. Run `node --check web/app.js` with Node.js and check the workspace in a browser if you changed the interface.
4. Run `go vet ./...` and `gofmt -w` on changed Go files before opening a pull request.

## Pull requests

- Explain the user-facing problem and the behavior change.
- Add or update tests for parser, crawler, provider, agent, or output changes.
- Keep provider credentials, personal data, and generated exports out of commits.
- Prefer standard-library solutions unless a dependency has a clear long-term benefit.
- Keep network behavior bounded, identify the tool honestly, and respect site terms and applicable law.

## Commit guidance

Use a short imperative subject, for example `Add resilient provider retries`. Keep unrelated refactors separate from behavior changes.
