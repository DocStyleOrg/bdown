# CLAUDE.md

`bdown` is a Go CLI for the [Buttondown](https://buttondown.com) newsletter API (emails, subscribers, tags).

## Ground rules

- **Standard library first.** The approved dependencies are `charm.land/glamour/v2` (Markdown rendering) and what it brings in, plus `golang.org/x/term` and `github.com/charmbracelet/x/ansi`. Keep them in `internal/cli/render.go` and `App.OutTerm`. Don't add other third-party dependencies to `go.mod` without asking first.
- Module path is `github.com/DocStyleOrg/bdown`. The Go version comes from `go.mod`, and CI reads it from there.
- Run `make check` before committing (gofmt, `go vet`, `go test -race`). CI runs the same steps plus golangci-lint.

## Layout

- `main.go`: entry point. It wires up the interrupt signal and calls `cli.NewApp().Run`.
- `internal/api/`: a thin Buttondown REST client (`client.go`) and its request/response types (`types.go`).
  - Every request sends `X-API-Version` (`DefaultVersion`), which pins the API's request and response shapes.
    Changing it is a deliberate change: check Buttondown's changelog and update the README's default.
  - Retries 429/503. `Sleep` can be injected so tests don't wait.
- `internal/cli/`: commands. There is one file per resource (`emails.go`, `subscribers.go`, `tags.go`), and `app.go` does the dispatching.
  - `App` carries `Out`, `Err`, `In`, `Getenv`, `IsTTY` and `Now` so commands can be tested without real I/O. Use them, never `os.*` directly.
  - Usage errors wrap `errUsage` (use `usagef`) and exit with status 2.
  - `frontmatter.go` parses the Markdown front matter (`subject`/`title`, `description`, `slug`, `canonical_url`).
    Scheduling must **not** be read from files. That's a deliberate safety choice.
  - `Version` in `usage.go` is set at build time through `-ldflags -X github.com/DocStyleOrg/bdown/internal/cli.Version=...`.

## Conventions

- Flags use the standard library's `flag` package. Every subcommand supports `-h`, and most support `--json` (raw API output).
- Anything that sends mail to subscribers (`emails publish`) must ask for confirmation on a TTY.
- Tests use `httptest` servers against `internal/api` and drive `App` with buffers. Add a test with any new command.

## Releases

- CI (`.github/workflows/ci.yml`) runs on pushes to `main` and on PRs. It tests on Linux, macOS and Windows, runs golangci-lint and does a GoReleaser snapshot dry run.
- Pushing a `v*` tag runs `.github/workflows/release.yml`. GoReleaser (`.goreleaser.yaml`) builds linux, darwin and windows binaries for amd64 and arm64, then publishes a GitHub release with checksums and a changelog.
  - `git tag v0.1.0 && git push origin v0.1.0`
  - Tags with a suffix such as `v0.2.0-rc.1` are marked as prereleases.
  - GoReleaser also pushes a Homebrew cask to `DocStyleOrg/homebrew-tap` (`Casks/bdown.rb`). That needs the `HOMEBREW_TAP_TOKEN` repo secret, a fine-grained token with Contents read/write on the tap repo only. Never edit the cask by hand.
- Use Conventional Commit prefixes (`feat:`, `fix:`, `docs:`, `chore:`, …). The changelog is grouped by them, and `docs:`, `test:` and `chore:` are left out.
