# Publication checklist

Steps for the maintainer, in this order, to make the repository public and publish `v0.1.0`.
Each step says what to check afterwards. Nothing here is done by the automation.

1. **Merge the hosted-runners pull request** (#46: `ubuntu-24.04` runners and the
   `test (windows)` job; do it while the repository is still private, hosted runners run for it), then **remove the self-hosted runners** (Settings, Actions, Runners).
   Then add `test (windows)` to the required status checks of the `main` rule, next to
   `gate` and `xreview`; Windows counts as tested only while that check is required.
   - Check: no workflow contains `self-hosted` (`git grep self-hosted -- .github`); the next
     run of `gate` and `test (windows)` is green on a GitHub-hosted runner;
     `gh api repos/Ezopek/proton-mail-mcp/rules/branches/main --jq '[.[] | select(.type=="required_status_checks") | .parameters.required_status_checks[].context]'`
     lists `gate`, `xreview` and `test (windows)`.
2. **Delete the Actions runs from before the CI switch** (the runs on the self-hosted
   runners, which log paths and host names).
   - `gh run list --limit 200` for the old runs, then `gh run delete <id>` for each.
   - Check: `gh run list --limit 200` shows only runs you want public.
3. **Make the repository public** (Settings, General, Danger Zone).
   - Check: `gh repo view Ezopek/proton-mail-mcp --json visibility` says `PUBLIC`; open the
     repository logged out and see the README.
4. **Turn on CodeQL default setup and immutable releases** (Settings, Code security;
   Settings, General, Releases).
   - Check: a CodeQL run for Go completes on `main`; Settings shows immutable releases on.
5. **Run the live acceptance on Windows and on Linux**
   ([live-acceptance.md](live-acceptance.md)), on two dedicated test accounts. Then change the
   status line at the top of [windows.md](windows.md) and of [linux.md](linux.md) to say what
   was run, on which version and when, and merge that change.
   - Check: the last line of each run is `ok  github.com/Ezopek/proton-mail-mcp/test/live`
     and the accounts are left clean. If one run fails, that OS stays "experimental" in the
     README (it already says so) and in the release notes (step 6).
6. **Push `v0.1.0` and publish the draft release.**
   `git tag v0.1.0 <commit on main> && git push origin v0.1.0`; the `release` workflow
   creates a draft.
   - Check the draft before publishing: the two archives and `SHA256SUMS` are attached; the
     notes name an OS as "experimental" if its live run has not passed; after publishing,
     `gh attestation verify <archive> --repo Ezopek/proton-mail-mcp` succeeds and
     `sha256sum -c SHA256SUMS` is clean.
