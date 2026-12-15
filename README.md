# bdown

[![CI](https://github.com/DocStyleOrg/bdown/actions/workflows/ci.yml/badge.svg)](https://github.com/DocStyleOrg/bdown/actions/workflows/ci.yml)

A small CLI for managing a [Buttondown](https://buttondown.com) newsletter: emails, subscribers and tags.
It's a single Go binary that uses only the standard library.

## Install

With Homebrew (macOS or Linux):

```sh
brew install docstyleorg/tap/bdown
```

You can download a prebuilt binary for Linux, macOS or Windows from [Releases](https://github.com/DocStyleOrg/bdown/releases), or build it with Go:

```sh
go install github.com/DocStyleOrg/bdown@latest
# or, from this folder:
make install
```

## Configure

```sh
export BUTTONDOWN_API_KEY=...        # https://buttondown.com/keys
```

With 1Password, keep the key out of your shell history and environment:

```sh
op run --env-file=.env.op -- bdown emails list
# .env.op: BUTTONDOWN_API_KEY=op://Private/Buttondown/credential
```

Optional settings:

- `BUTTONDOWN_API_VERSION`, which defaults to `2026-11-10`.
- `BUTTONDOWN_BASE_URL`, which defaults to `https://api.buttondown.com/v1`.

## Usage

```sh
bdown ping

# Emails
bdown emails list --status draft,scheduled
bdown emails create post.md                      # always creates a draft
bdown emails update em_123 post.md               # replace body + front matter fields
bdown emails edit em_123                         # open in $EDITOR, review, confirm, save
bdown emails test em_123 --to me@example.com     # test send, subscribers don't get it
bdown emails publish em_123 --at "2026-12-20 09:00"   # local time; asks to confirm
bdown emails publish em_123                      # send now; asks to confirm
bdown emails stats em_123
bdown emails get em_123 --body > post.md

# Subscribers
bdown subs list --type regular --tag beta --csv > subs.csv
bdown subs count --type regular
bdown subs add alice@example.com --tag beta
bdown subs add - --tag import-2026 < emails.txt
bdown subs update alice@example.com --add-tag vip --remove-tag beta
bdown subs unsubscribe alice@example.com

# Tags
bdown tags list
bdown tags create "Beta testers" --color "#2563EB"
bdown tags delete "Beta testers"
```

Every command accepts `-h`. Most commands also take `--json`, which prints the raw API response.

### Markdown files

`create` and `update` accept a Markdown file with optional front matter:

```markdown
---
subject: December update
description: What shipped in DocStyle this month
slug: december-update
---

# Hello

Body in Markdown…
```

Recognized keys are `subject` (or `title`), `description`, `slug` and `canonical_url`.
Flags override front matter. Scheduling is deliberately **not** read from the file.
Use `--schedule` or `publish --at`, so that creating or updating an email never sends it by accident.

### Editing in your editor

`bdown emails edit em_123` downloads the email as a Markdown file with front matter and opens it in `$VISUAL` or `$EDITOR` (`vi` by default, `notepad` on Windows).
When you close the editor it lists what changed and asks before saving. Only changed fields are sent.

- To clear a field, leave its value empty. Deleting the line leaves the field as it is.
- Buttondown's format marker (`<!-- buttondown-editor-mode: ... -->`) is kept out of the file and put back when you save. To change the format, start the body with your own marker.
- If the email changed on Buttondown while you were editing, nothing is saved.
- If you decline, or saving fails, your edits stay in a temporary file and `bdown` prints the `emails update` command that applies them.
- `edit` never schedules or sends, and it needs a terminal. In scripts, use `emails get --body` and `emails update`.

## Safety

- `emails create` always makes a draft unless you pass `--schedule`.
- These commands ask for confirmation:
  - `publish`
  - `emails edit` (before saving)
  - `create --schedule`
  - `delete`
  - `unsubscribe`
  - `tags delete`
- Without a terminal (in scripts or CI), those commands refuse to run unless you pass `--yes`.
- `subs add` sends Buttondown's double opt-in email. Use `--skip-optin` only for people who already agreed to subscribe.
- `subs add --merge` adds tags and notes to existing subscribers instead of failing.
- The client retries rate-limited requests (HTTP 429 and 503) up to 3 times and honors `Retry-After`.

## Development

```sh
make test     # go vet + go test
make build    # ./bin/bdown
```

Tests run against an `httptest` fake. Nothing calls the real API.

## Releasing

Push a `v*` tag, for example `git tag v0.1.0 && git push origin v0.1.0`.
GoReleaser then builds the binaries and publishes a GitHub release.

## License

[MIT](LICENSE)
