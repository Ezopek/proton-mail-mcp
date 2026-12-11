# The backend pin

The server drives the `proton` command line (`roman-16/proton-cli`,
MIT) as its backend. `backend.lock.json` pins one release. `tools/backendfetch`
downloads it and refuses anything whose SHA-256 differs from the lock.
It pins `linux/amd64`, `darwin/arm64` and `darwin/amd64` (each a `.tar.gz`, member `proton`) and `windows/amd64` (a `.zip`, member `proton.exe`; the server looks for `backend\proton.exe` there). The macOS entries are experimental.

Current pin: **v5.8.0** (published 2026-12-05, tag `v5.8.0` on commit
`a78b101e8f5993bfc9947c7ecf1e39a7ce96eece`).

## Fetching it

```sh
go run ./tools/backendfetch --target .     # installs ./backend/proton
```

The tool downloads `proton-cli_5.8.0_linux_amd64.tar.gz`, checks the archive
against the lock and against the release's own `checksums.txt`, extracts the one
member the lock names (`proton`), checks that against the lock too, and only then
installs it. It never runs the file and never reads `PATH`. The tests cover a
mismatch of the archive, of `checksums.txt` and of the member
(`tools/backendfetch`); `PROTON_MAIL_MCP_RELEASE_CHECK=1 go test -run Release
./internal/backendlock ./tools/backendfetch` repeats the check against the public
release.

## How the pin was verified (v5.8.0)

Done by hand on 2026-12-10, in empty directories, with a temporary GnuPG home:

1. The release exists, is not a draft or a pre-release (published 2026-12-05), and
   carries `checksums.txt` and `checksums.txt.sig`. The tag `v5.8.0` is annotated
   and unsigned, as `v5.6.0` was, and points at commit
   `a78b101e8f5993bfc9947c7ecf1e39a7ce96eece`; trust rests on the signature of
   `checksums.txt`.
2. `checksums.txt.sig` is a detached OpenPGP signature over `checksums.txt`.
   `gpg --verify checksums.txt.sig checksums.txt` reports a good signature by the
   RSA-4096 key with fingerprint
   `90AD 153D B419 0D93 5361 6387 8B01 EDD0 48C0 91D0`.
3. The key did not change: `internal/selfmanage/release-key.asc` at the `v5.8.0` tag
   has the same SHA-256 as at `v5.6.0`
   (`a35c24cd39f3729e311ea7fb9c30f4906f372ce4ebeb90c365738082a3546b17`). As before,
   no other party certifies the key, so the signature proves the files came from
   whoever holds that key, not who that is.
4. `sha256sum --check --ignore-missing checksums.txt` accepts the archive
   (`745a57279fffdbad49e59db6c9d9b6860036161ed8e1094a835c5b1074df0e86`) and the
   raw `proton-cli_linux_amd64` binary
   (`ed5ae98824e0b7036d802959b4bbd2d54b98bab078054b77f6804c52e4e821ec`). The
   `proton` inside the archive hashes to the same value, which is the lock's
   `binary_sha256`.
5. The same signed `checksums.txt` accepts `proton-cli_5.8.0_windows_amd64.zip`
   (`bf88476a7fef7de6794cb20b86623450958c2ff249a37a0830a3042e78e1fe20`) and the
   raw `proton-cli_windows_amd64.exe`
   (`40428aefa2abe2a6a3afffeb35b54bb27884ac0c0360bf21a8e61e6107ff4ce6`); the
   `proton.exe` inside the zip hashes to the same value. The zip also holds a
   `proton-cli.exe` launcher, which the lock never names.
6. The same signed `checksums.txt` accepts `proton-cli_5.8.0_darwin_arm64.tar.gz`
   (`43b22a033e58550ac52f90c0c649d844b25ddd7b0d54d132e6e5971da61a6031`) and
   `proton-cli_5.8.0_darwin_amd64.tar.gz`
   (`75b5b780e054a0464930117ab8650baf17ccd624d56a48d485654c7915fb61c9`), and the
   `proton` inside each (`e09426e9…1011`, `1c2002ff…0dda`) hashes to the raw
   `proton-cli_darwin_arm64` and `proton-cli_darwin_amd64` binaries listed there.
   The macOS binaries were never run (the pin was checked on Linux).
7. `proton version` reports `Version: 5.8.0` and `Revision: a78b101e8f59`; the help
   recorded from it differs from v5.6.0 only in `version.txt`.

The pin was moved from v5.6.0 (commit `d1de5377e973`, verified on 2026-11-25 with
the same key and the same checks).

## Recorded texts of the pinned version

`scripts/capture-help.sh PATH/TO/proton testdata/backend/v5.8.0` records, with no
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
