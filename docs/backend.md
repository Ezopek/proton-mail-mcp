# The backend pin

The server drives the `proton` command line (`roman-16/proton-cli`,
MIT) as its backend. `backend.lock.json` pins one release. `tools/backendfetch`
downloads it and refuses anything whose SHA-256 differs from the lock.
It pins `linux/amd64`, `darwin/arm64` and `darwin/amd64` (each a `.tar.gz`, member `proton`) and `windows/amd64` (a `.zip`, member `proton.exe`; the server looks for `backend\proton.exe` there). The macOS entries are experimental.

Current pin: **v5.10.1** (published 2026-12-20, tag `v5.10.1` on commit
`0636a884a7e92cfc85e053ec6c9560349414b83d`).

## Fetching it

```sh
go run ./tools/backendfetch --target .     # installs ./backend/proton
```

The tool downloads `proton-cli_5.10.1_linux_amd64.tar.gz`, checks the archive
against the lock and against the release's own `checksums.txt`, extracts the one
member the lock names (`proton`), checks that against the lock too, and only then
installs it. It never runs the file and never reads `PATH`. The tests cover a
mismatch of the archive, of `checksums.txt` and of the member
(`tools/backendfetch`); `PROTON_MAIL_MCP_RELEASE_CHECK=1 go test -run Release
./internal/backendlock ./tools/backendfetch` repeats the check against the public
release.

## How the pin was verified (v5.10.1)

Done by hand on 2026-12-21, in empty directories, with a temporary GnuPG home:

1. The release exists, is not a draft or a pre-release (published 2026-12-20), and
   carries `checksums.txt` and `checksums.txt.sig`. The tag `v5.10.1` is annotated
   and unsigned, as earlier tags were, and points at commit
   `0636a884a7e92cfc85e053ec6c9560349414b83d`; trust rests on the signature of
   `checksums.txt`.
2. `gpg --verify checksums.txt.sig checksums.txt` reports a good signature by the
   RSA-4096 key with fingerprint
   `90AD 153D B419 0D93 5361 6387 8B01 EDD0 48C0 91D0`.
3. The key did not change: `internal/selfmanage/release-key.asc` at the `v5.10.1` tag
   has the SHA-256
   `a35c24cd39f3729e311ea7fb9c30f4906f372ce4ebeb90c365738082a3546b17`, the same as at
   v5.8.0 and v5.8.1. As before, no other party certifies the key.
4. `sha256sum --check --ignore-missing checksums.txt` accepts every file downloaded.
   The pinned archives are `proton-cli_5.10.1_linux_amd64.tar.gz`
   (`8f99873cc97515a0edbe05bb619b91f985e6a39123a89315df8ef4795dbe88d8`),
   `proton-cli_5.10.1_windows_amd64.zip`, `proton-cli_5.10.1_darwin_arm64.tar.gz` and
   `proton-cli_5.10.1_darwin_amd64.tar.gz`; the hashes are in `backend.lock.json`.
   The executable inside each archive (`proton`, `proton.exe`) hashes to the same
   value as the raw `proton-cli_<os>_<arch>` binary listed in `checksums.txt`, which
   is the lock's `binary_sha256`. The macOS binaries were never run.
5. `govulncheck@v1.11.0 -mode=binary` reports no vulnerability on the linux/amd64
   executable. The release is built with Go 1.27.5.
6. `proton version` reports `Version: 5.10.1`, `Go: go1.27.5` and
   `Revision: 0636a884a7e9`. The help recorded from it differs from v5.8.1 only in
   `version.txt` and in `root.txt` (the new global flags `--upload-limit` and
   `--download-limit`); the help of every command of the server's command map and the
   no-session fixtures are unchanged.
7. Source diff `v5.8.1..v5.10.1` (data: read in the source, not taken from the notes):
   - **Directory and environment.** The backend still derives its directory from
     `os.UserConfigDir()` (`internal/config/config.go`, one call site), so the private
     backend directory still contains it; the new `sync` and `installation` files are
     written below that directory too. The set of environment variables it reads
     (`os.Getenv` and `os.LookupEnv` in non-test code) has one addition,
     `XDG_DATA_HOME` (`internal/localtrash/trash_freedesktop.go`): it is read only to
     find the Linux trash for a file that `drive sync` removes. Mail never reaches it,
     it does not affect where the session or configuration lives, and the private
     backend directory does not replace it. The checkpoint holds for what it protects
     (directory and session); the server does not need to change `backendenv`.
   - **Sessions.** `internal/account/session` changed only by dropping `DropLock`, and
     `internal/secret`, `internal/profile` and the sign-in code in `internal/proton/auth.go`
     did not change, so the session file stays readable and existing sessions keep
     working without a new sign-in.
   - **Exit 9** (`internal/errs/errs.go`, `internal/proton/errors.go`
     `Unconfirmed`, `internal/service/mail/send.go` `Unconfirmed`): a change that may have
     reached Proton without an answer exits 9 instead of 5, and a send whose answer was
     lost no longer deletes the message. Handled in `internal/protonerr`: exit 9 of a
     send, reply or `drafts send` is an unknown outcome (as exit 5 was), and exit 9 of any
     other change is its own kind, `unconfirmed`, whose text says the change may or may
     not have been made and must be checked before trying again. The server never
     repeats a run.
   - **Confirmation policy** (`internal/cli/kit/consent.go`, `invoke.go`): under a
     policy that asks, `send`, `reply`, `forward` and every `create` now ask too. A
     question is asked only when `CanPrompt()` is true; with `--no-input` (every run of
     the server carries it) and no terminal, the command fails at once with a message
     that asks for `--yes` (exit 1), and `--yes` is never passed. In addition, the
     private backend environment strips every `PROTON_*` variable (`PROTON_CONFIRM`,
     `PROTON_CONFIG`) and the configuration file lives in the private directory, so the
     policy is the default one. The server cannot hang on a prompt under any policy.
   - **Downloads** (`internal/localfile/mode_unix.go`): a file the backend writes now
     gets the default permissions of its folder (0644 under the usual umask) instead of
     0600. The server restricts every attachment it downloads to 0600 itself
     (`internal/server/download.go`). Windows is unchanged.
   - **Dry run and replies**: `--dry-run` and the result of send, reply, forward and
     drafts create now carry `from`, `to`, `cc` and `bcc` as extra fields; the server's
     result parsing ignores unknown fields and builds its own answer from a read of
     the draft. `reply --everyone` leaves out every address of the account; the
     description of `reply_to_message` says so.
   - **Attachment download** looks the attachment up in the message first; the
     server passes the id it read from the message, so nothing changes for it.
   - Drive sync, speed caps and the other changes of v5.9.0 to v5.10.1 add commands
     and global flags the server never builds. `/mail/...` paths are unchanged in
     behaviour for the commands of the server's command map; the recordings under
     `testdata/backend/v5.10.1/recorded*` stay valid (their mail JSON shapes did not
     change; not re-recorded without a test account).
   Result: no fork is needed. The server changes are the ones listed above.

Earlier pins (v5.8.1, v5.8.0) were verified with the same key and the same checks.

## Recorded texts of the pinned version

`scripts/capture-help.sh PATH/TO/proton testdata/backend/v5.10.1` records, with no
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
