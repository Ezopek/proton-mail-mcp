# Development

```sh
go build ./... && go vet ./... && test -z "$(gofmt -l .)" && go test ./...
```

The tests use recorded, sanitised responses from a dedicated test account and
synthetic responses for error cases, through a fake `proton` built from
`internal/fakebackend`; they never start the real backend or reach the network.
[decisions.md](decisions.md) records the design decisions,
[recording.md](recording.md) how fixtures are recorded.

## Building from source

You need Go (the version in `go.mod`). Build the server and fetch the pinned
backend next to it:

```sh
git clone https://github.com/Ezopek/proton-mail-mcp.git && cd proton-mail-mcp
go build -o proton-mail-mcp ./cmd/proton-mail-mcp
go run ./tools/backendfetch --target .
```

The second command downloads the one `proton-cli` release the server is pinned to
(`backend.lock.json`), checks it against the hashes in the lock and installs it as
`backend/proton` (`backend\proton.exe` on Windows), next to the server. The server
refuses to start if that file's SHA-256 is not the pinned one. After replacing the
backend, restart every running server. [backend.md](backend.md) says how the pin
was verified and how to move it. On Windows, build with
`go build -mod=readonly -o proton-mail-mcp.exe ./cmd/proton-mail-mcp` and run
`go run -mod=readonly ./tools/backendfetch --target .` in PowerShell. A build
from source reports the version `0.0.0-dev`.

## Releasing

Versioning rules, the release steps, the checklist and the notes template are in
[releasing.md](releasing.md).

## Live acceptance

Before each minor release, run [live-acceptance.md](live-acceptance.md) on each
supported OS, against two dedicated test accounts, never a personal one. You sign
both in yourself, one profile each; the run never asks for a password. It is not
part of CI. From a checkout with the backend fetched next to it (see above), on Linux:
`PMM_ACCEPT_PROFILE_A=NAME_A PMM_ACCEPT_PROFILE_B=NAME_B go test -tags live -count=1 -timeout 20m -v ./test/live`.
On Windows, in PowerShell:

```powershell
$env:PMM_ACCEPT_PROFILE_A = "NAME_A"; $env:PMM_ACCEPT_PROFILE_B = "NAME_B"
go test -tags live -count=1 -timeout 20m -v ./test/live
```

**Pass:** the last line is `ok  github.com/Ezopek/proton-mail-mcp/test/live`. Any
`FAIL`, or a message about something left on an account, is a finding. When a run
has passed, update the status line at the top of the install guide for that OS.

## What CI checks

Every pull request, every push to `main` and a weekly schedule on `main` run a job named `gate` on Linux and
a job named `test (windows)` (it counts as a gate only while it is a required check) that runs
`go test ./...` on Windows. `gate` is:

- `go build ./...`, `go vet ./...` (both also with `GOOS=windows GOARCH=amd64`), `gofmt -l .` (must print nothing) and
  `go test ./...`;
- **gosec** (pinned release, checked by SHA-256) over `./...`. A finding fails the gate; a
  reviewed false positive is suppressed in the code with
  `#nosec <rule> -- <reason>`, never by a rule exclusion in configuration;
- **gitleaks** (pinned release, checked by SHA-256) over the whole checked-out
  tree, `testdata/` included. A made-up test value that looks like a secret is
  allowed on its own line with `gitleaks:allow` and a reason;
- **govulncheck** (pinned module version) over `./...`. It fails on a known
  vulnerability that the code reaches, in this module's dependencies or in the
  standard library of the Go version in `go.mod`. The weekly run on `main` exists
  so that a new advisory is found in a quiet week; a red run there opens the
  "gate failed on main" issue like a failed push.

Dependabot proposes updates of Go modules and GitHub Actions every week. A
separate weekly workflow checks the pinned backend for known vulnerabilities and
a newer release and reports through one issue ([backend.md](backend.md)).
The mutation run is by hand and is not a check ([decisions.md](decisions.md)).

CodeQL code scanning is not on: it is not available while the repository is
private. Enable it when the repository goes public.
