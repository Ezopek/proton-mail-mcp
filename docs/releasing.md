# Releasing

## Versioning

Versions follow SemVer, with a rule for 0.x. The public contract is: the MCP tool
names, parameters and result shapes; the configuration keys and their meaning,
the flags, the environment variables and the default mode (for example
read-only); the archive layout and the paths the install guides rely on; the list
of supported platforms; and the need to sign in again or to migrate state by hand.

| Change | Before 1.0 | From 1.0 |
|---|---|---|
| Bug fix, security fix, Go or dependency bump, documentation fix in the archive; contract unchanged | patch | patch |
| Backend pin move with no user-visible behaviour change | patch | patch |
| New tool, new optional parameter, new platform (also an experimental one), backend pin move with a change in behaviour | minor | minor |
| Breaking the contract: removing or renaming a tool or a configuration key, changing the default mode, dropping a supported platform, requiring a new sign-in | minor, with a **Breaking** line in the notes | major |

When in doubt, pick the higher number. A minor release needs live acceptance. A
patch release needs the gate and the smoke test; if it moves the backend pin, it
needs live acceptance too. Experimental platforms are not part of the contract
(removing one is a minor release).

For a user before 1.0: a patch release is a safe drop-in replacement; for a minor
release, read the notes and follow any Breaking steps. Version 1.0 is decided once
for the project, when (a) the public contract is documented in `docs/`, (b) every
supported platform has passed live acceptance on the current minor release and
(c) no breaking change is planned.

## Steps

1. Run the live acceptance first when the release is a minor one or moves the
   backend pin ([development.md](development.md#live-acceptance)).
2. Tag a commit of `main` whose gate is green, with a strict `vX.Y.Z` tag, and push it:

   ```sh
   git tag vX.Y.Z <commit on main> && git push origin vX.Y.Z
   ```

   The `release` workflow starts on the tag push only, on a GitHub-hosted runner.
3. The workflow builds the archives with `scripts/release.sh`. The binary reports
   the tag without the `v` as its version (tag `v0.2.0`, version `0.2.0`): the
   script sets it with `-ldflags "-X …/internal/server.Version=0.2.0"`, and the
   source default is `0.0.0-dev`. The assets are
   `proton-mail-mcp_<version>_<os>_<arch>.<tar.gz|zip>` (zip for Windows, tar.gz
   otherwise; the macOS archives are unsigned and not notarised), each holding one directory of the same name with the binary,
   `backend/`, `LICENSE`, `README.md`, `THIRD_PARTY_NOTICES` and `docs/`, plus
   `SHA256SUMS` beside them. The workflow smoke-tests the Linux archive
   (`scripts/smoke-archive.sh <archive> <version>`, which fails unless
   `serverInfo.version` in the `initialize` reply is exactly the version),
   attests the build provenance of the archives and creates a **draft** release
   whose body is a placeholder containing `TODO`. It never publishes.
   `scripts/release.sh <version> <empty dir>` builds the same archives locally.
4. Write the notes in the draft (template below) and go through the checklist.
5. Publish the draft on the Releases page. A release is immutable: a mistake is
   fixed by the next patch release, not by editing. A failed workflow run leaves
   no release; delete the tag, fix the cause and tag again.

## Checklist before publishing

- The gate is green on the tagged commit.
- Live acceptance is done, if the release is a minor one or moves the backend pin.
- All assets and attestations are present, and the smoke test passed, including
  the version check.
- The notes contain no `TODO` and no internal names (task identifiers, tool or
  assistant names, hostnames).
- The links in the notes point at the tag.
- The number matches the versioning rules above.
- On a minor release: the "Versioning" section of this file still matches the
  maintainer's general standard.

## Notes template

Notes are written by hand, in English, short, with no `#` headings:

```
<One sentence: what this release is.>

**Changes**
- Breaking: … (only if any; before 1.0 this is a minor release)
- New: …
- Fixed: …
- Security: … (advisory IDs, e.g. GO-2026-7052)

**Backend:** proton-cli <version as in backend.lock.json> (<unchanged | changed: one line on what users notice>)
**Platforms:** <supported platforms> (supported); <experimental platforms, if any> (experimental)
**Update:** <"Replace the folder" or the manual steps>

**Verify a download**
- `sha256sum --ignore-missing -c SHA256SUMS` (macOS: `grep <file> SHA256SUMS | shasum -a 256 -c`; Windows: compare `Get-FileHash -Algorithm SHA256 <file>` with its line)
- `gh attestation verify <archive> -R Ezopek/proton-mail-mcp`

**Install:** [Linux](https://github.com/Ezopek/proton-mail-mcp/blob/vX.Y.Z/docs/linux.md) · [macOS, experimental](https://github.com/Ezopek/proton-mail-mcp/blob/vX.Y.Z/docs/macos.md) · [Windows](https://github.com/Ezopek/proton-mail-mcp/blob/vX.Y.Z/docs/windows.md)

This is a community project, not affiliated with or endorsed by Proton AG. Proton is a trademark of Proton AG.
```
