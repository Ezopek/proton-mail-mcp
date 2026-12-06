# Development

```sh
go build ./... && go vet ./... && test -z "$(gofmt -l .)" && go test ./...
```

The tests use recorded, sanitised responses from a dedicated test account and
synthetic responses for error cases, through a fake `proton` built from
`internal/fakebackend`; they never start the real backend or reach the network.
[decisions.md](decisions.md) records the design decisions,
[recording.md](recording.md) how fixtures are recorded.

## Releasing

A release is a strict `vX.Y.Z` tag on a commit of `main`; the first is `v0.1.0`. Run the live acceptance first (next section). Then tag and push:

```sh
git tag v0.1.0 <commit on main> && git push origin v0.1.0
```

The `release` workflow (GitHub-hosted runner only) builds `proton-mail-mcp_<version>_linux_amd64.tar.gz` and `..._windows_amd64.zip` with `scripts/release.sh`. Each holds the server, the pinned backend from `backend.lock.json` under `backend/`, `LICENSE`, `README.md` and a generated `THIRD_PARTY_NOTICES`. It smoke-tests the Linux archive (`scripts/smoke-archive.sh`), attests the build provenance of both archives, and creates a **draft** release with the archives and `SHA256SUMS`. It never publishes. Check the draft (the files, the generated notes) and publish it on the Releases page; verify an archive with `gh attestation verify <archive> --repo Ezopek/proton-mail-mcp`. A failed run leaves no release; delete the tag, fix and tag again. `scripts/release.sh <version> <empty dir>` builds the same archives locally.

## Live acceptance

Before each minor release, run [live-acceptance.md](live-acceptance.md) on each
supported OS (on Windows, the last section of [windows.md](windows.md)), against
two dedicated test accounts. It is not part of CI. On Linux:
`PMM_ACCEPT_PROFILE_A=NAME_A PMM_ACCEPT_PROFILE_B=NAME_B go test -tags live -count=1 -timeout 20m -v ./test/live`.

## What CI checks

Every pull request, and every push to `main`, runs a job named `gate` on Linux and
a job named `test (windows)` (it counts as a gate only once it is a required check, see
[publication.md](publication.md)) that runs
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
  standard library of the Go version in `go.mod`.

Dependabot proposes updates of Go modules and GitHub Actions every week. A
separate weekly workflow checks the pinned backend for known vulnerabilities and
a newer release and reports through one issue ([backend.md](backend.md)).
The mutation run is by hand and is not a check ([decisions.md](decisions.md)).

CodeQL code scanning is not on: it is not available while the repository is
private. Enable it when the repository goes public.
