# The backend pin

The server drives the `proton` command line (`roman-16/proton-cli`,
MIT) as its backend. `backend.lock.json` pins one release. `tools/backendfetch`
downloads it and refuses anything whose SHA-256 differs from the lock.
It pins `linux/amd64`, `darwin/arm64` and `darwin/amd64` (each a `.tar.gz`, member `proton`) and `windows/amd64` (a `.zip`, member `proton.exe`; the server looks for `backend\proton.exe` there). The macOS entries are experimental.

Current pin: **v5.8.1** (published 2026-12-14, tag `v5.8.1` on commit
`a63b31df0bb86b1fdac2ff036eb12911abc652d9`).

## Fetching it

```sh
go run ./tools/backendfetch --target .     # installs ./backend/proton
```

The tool downloads `proton-cli_5.8.1_linux_amd64.tar.gz`, checks the archive
against the lock and against the release's own `checksums.txt`, extracts the one
member the lock names (`proton`), checks that against the lock too, and only then
installs it. It never runs the file and never reads `PATH`. The tests cover a
mismatch of the archive, of `checksums.txt` and of the member
(`tools/backendfetch`); `PROTON_MAIL_MCP_RELEASE_CHECK=1 go test -run Release
./internal/backendlock ./tools/backendfetch` repeats the check against the public
release.

## How the pin was verified (v5.8.1)

Done by hand on 2026-12-16, in empty directories, with a temporary GnuPG home:

1. The release exists, is not a draft or a pre-release (published 2026-12-14), and
   carries `checksums.txt` and `checksums.txt.sig`. The tag `v5.8.1` is annotated
   and unsigned, as `v5.8.0` was, and points at commit
   `a63b31df0bb86b1fdac2ff036eb12911abc652d9`; trust rests on the signature of
   `checksums.txt`.
2. `gpg --verify checksums.txt.sig checksums.txt` reports a good signature by the
   RSA-4096 key with fingerprint
   `90AD 153D B419 0D93 5361 6387 8B01 EDD0 48C0 91D0`.
3. The key did not change: `internal/selfmanage/release-key.asc` at the `v5.8.1` tag
   has the same SHA-256 as at `v5.8.0`
   (`a35c24cd39f3729e311ea7fb9c30f4906f372ce4ebeb90c365738082a3546b17`). As before,
   no other party certifies the key.
4. `sha256sum --check --ignore-missing checksums.txt` accepts every file of the
   release. The pinned archives are
   `proton-cli_5.8.1_linux_amd64.tar.gz`
   (`5a4c820da0bbb69233a057a8c3acc52ffa5110ed3950d35b4d0f7dd0cbfc311b`),
   `proton-cli_5.8.1_windows_amd64.zip`, `proton-cli_5.8.1_darwin_arm64.tar.gz` and
   `proton-cli_5.8.1_darwin_amd64.tar.gz`; the hashes are in `backend.lock.json`.
   The executable inside each archive (`proton`, `proton.exe`) hashes to the same
   value as the raw `proton-cli_<os>_<arch>` binary listed in `checksums.txt`, which
   is the lock's `binary_sha256`. The windows zip also holds a `proton-cli.exe`
   launcher, which the lock never names. The macOS binaries were never run.
5. `govulncheck@v1.11.0 -mode=binary` (database of 2026-12-11) reports no
   vulnerability on the linux/amd64 and windows/amd64 executables, so none of
   GO-2026-7037, 7038, 7039, 7049, 7051 and 7052, which it reported on v5.8.0.
   The release is built with Go 1.27.5 and golang.org/x/net 0.65.0.
6. `proton version` reports `Version: 5.8.1`, `Go: go1.27.5` and
   `Revision: a63b31df0bb8`; the help recorded from it differs from v5.8.0 only in
   `version.txt`, and the no-session fixtures are unchanged.
7. Source diff `v5.8.0..v5.8.1`:
   - Mail: no file under `internal/service/mail` or `internal/cli/mail` changed, and
     in `openapi.yaml` the `/mail/...` paths are identical. The one change near the
     Mail endpoints is in `/core/v4/addresses` (a new `UpdateSsoLogin` field on
     address creation and a changed `SignedKeyList` requirement on
     `/addresses/{id}/type`); the server uses neither.
   - Sign-in: the only code change on the sign-in path is `/core/v4/auth/info` to
     `/auth/v4/info` and `/core/v4/auth/2fa` to `/auth/v4/2fa` (`internal/proton/auth.go`).
     The login protocol, the stored session and the flags are unchanged. Calendar
     settings moved to `/calendar/v1/user-settings`; the server does not use
     Calendar.
   - The set of environment variables the backend reads (`os.Getenv` and
     `os.LookupEnv` in non-test code) is identical to v5.8.0, and its directory still
     comes from `os.UserConfigDir()` (one call site in both), so the private
     backend directory still contains it.
   - Dependencies: `go.mod` moves the toolchain to go1.27.5 and `x/net`, `x/crypto`,
     `x/sys`, `x/text` and a few others to newer releases. Nothing else changed.
   Result: no fork is needed and the server needs no code change.

The pin was moved from v5.8.0 (commit `a78b101e8f59`, verified on 2026-12-10 with
the same key and the same checks).

## Recorded texts of the pinned version

`scripts/capture-help.sh PATH/TO/proton testdata/backend/v5.8.1` records, with no
account, from the real binary, in an empty home, with `PROTON_API_URL` pointing
at a port nothing listens on and inside a network namespace (`unshare -rn`):

- `version.txt`, `root.txt` (the global flags are listed only there) and the
  `--help` of every command of the server's command map;
- `nosession/fixtures`: the answers of the backend with no session, one for each
  argument list shape the server builds (exit 2 and an `Error:` line each),
  scrubbed and linted by the recorder.

`go test` reads these files; the gate never downloads or runs `proton`. A test
checks that every flag the argument builder emits appears in the recorded help of
the pinned version.

## The weekly check

Nothing else watches the pinned backend: Dependabot covers Go modules and GitHub
Actions only, and the gate's govulncheck scans this repository's own code. The
workflow `.github/workflows/backend-watch.yml` runs every Monday (05:17 UTC) and
by hand. It installs the pinned backend with `tools/backendfetch`, runs
`govulncheck -mode=binary` on the installed file, reads the latest non-draft,
non-pre-release upstream release and compares its tag with the `tag` in
`backend.lock.json`. It never changes the pin, pushes or opens a pull request.

The result is one GitHub issue titled "Pinned backend: newer release or known
vulnerability". A difference of tags or a govulncheck finding creates it, or
updates its body when it is open, and when the result is new (a different
latest release or vulnerability list than the open issue records) it also
posts one short comment with the run link, because an edit notifies nobody; an
unchanged result adds no comment. A clean run closes an open one with a comment
linking the run. If the fetch, a hash check, the release lookup or govulncheck
itself fails, the run fails and the issue is left alone.

By hand: Actions, "backend-watch", "Run workflow". The decision and the text of
the issue are `tools/backendwatch`; it needs no GitHub, so
`go test ./tools/backendwatch` exercises it, and
`go run ./tools/backendwatch --latest-tag TAG --latest-url URL --govulncheck FILE
--issue-open=false --body-file OUT` prints the action (`create`, `update`,
`close` or `none`) for a recorded `govulncheck -mode=binary -format json` file.

When the issue opens, the pin is moved only by the operator:

- a newer release: follow "Moving the pin" below;
- a vulnerability: check whether an upstream release fixes it (the issue links
  each finding on pkg.go.dev) and file the pin move.

## Moving the pin

1. Download the new release's archive, `checksums.txt` and `checksums.txt.sig`
   into empty directories; verify the signature and the checksums as above.
2. Update `backend.lock.json` (archive and executable hashes, tag, version).
3. Run `go run ./tools/backendfetch --target .`, then
   `scripts/capture-help.sh backend/proton testdata/backend/<tag>`, and review the
   diff of the recorded help. The `internal/server` tests read
   `testdata/backend/<tag>/recorded*`: move those directories with `git mv` to the new
   tag's directory (or re-record them), and leave nothing behind for the old tag. Some
   tests hard-code the version and must follow the lock: `internal/backendlock`,
   `tools/backendwatch` and the fake backend (`internal/fakebackend`).
4. Run the tests, including the opt-in release check, and review the findings
   F1 to F15 in [decisions.md](decisions.md) against the new source. Check that the
   backend still derives its directory from `os.UserConfigDir()` and reads no new
   environment variable: the private backend directory ("Private backend
   directory" in decisions.md) replaces only `HOME`, `XDG_CONFIG_HOME` and `APPDATA`
   and strips `PROTON_*`.
