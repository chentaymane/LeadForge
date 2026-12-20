# Contributing to LeadForge

Thanks for helping improve LeadForge. The Go server embeds the browser interface from `web/`. Rebuild or restart `go run .` after changing these files.

## Development setup

1. Install Go 1.26.12 or newer.
2. Clone the repository and run `go test ./...`.
3. Run `go vet ./...` and `gofmt -w` on changed Go files before opening a pull request.

## Pull requests

- Explain the user-facing problem and the behavior change.
- Add or update tests for parser, crawler, provider, agent, or output changes.
- Keep provider credentials, personal data, and generated exports out of commits.
- Prefer standard-library solutions unless a dependency has a clear long-term benefit.
- Keep network behavior bounded, identify the tool honestly, and respect site terms and applicable law.

## Commit guidance

Use a short imperative subject, for example `Add resilient provider retries`. Keep unrelated refactors separate from behavior changes.
