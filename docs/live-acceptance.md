# Live acceptance

A run against two **dedicated test accounts** that shows the server working end to end
on one operating system. An OS counts as supported only after such a run, before each
minor release. It is by hand, is not part of the gate, and never touches a personal account.
The commands for Windows are in [development.md](development.md#live-acceptance); the Linux ones are below.

## What you need

- Go (the version in `go.mod`) and a checkout of this repository.
- The pinned backend in `backend/` (`go run -mod=readonly ./tools/backendfetch --target .`).
- Two test accounts, **test account A** and **test account B**, each with a profile you
  signed in to yourself (`proton-mail-mcp login --profile NAME`, with the program this repository builds, without `--state-dir`: the run uses the default state directory). The run never asks
  for or stores a password.
- On test account B, at least one folder and one label of its own (the run cannot make them).
  `PMM_ACCEPT_FOLDER` and `PMM_ACCEPT_LABEL` name others than the first of each.

## The command

Linux:

```sh
export PMM_ACCEPT_PROFILE_A=NAME_A PMM_ACCEPT_PROFILE_B=NAME_B
go test -tags live -count=1 -timeout 20m -v ./test/live
```

Windows (PowerShell, from the checkout; fetch the backend as in [development.md](development.md#building-from-source)):

```powershell
go run -mod=readonly ./tools/backendfetch --target .
$env:PMM_ACCEPT_PROFILE_A = "NAME_A"; $env:PMM_ACCEPT_PROFILE_B = "NAME_B"
go test -tags live -count=1 -timeout 20m -v ./test/live
```

**Pass** is `ok  github.com/Ezopek/proton-mail-mcp/test/live`, with the steps `read`,
`send and reply`, `drafts`, `labels and folders`, `filters` and the final cleanup all
without `FAIL`. Anything else is a finding: keep the output.

## What it does

The run builds the server into a directory of its own, installs the backend next to it and
starts one server per account. Everything it makes carries one token in its subject
(`pmm-accept-<time>`).

1. **read**: lists the inbox, the folders and labels and the addresses of both accounts.
2. **send and reply**: A sends to B; B reads it and replies.
3. **drafts**: A saves a draft to B, changes it, sends it.
4. **labels and folders**: on B, label and unlabel, mark read and unread, move into the
   folder and back, trash.
5. **filters**: on B, create, read, disable, enable, change and reorder a filter.

## Restoring the accounts

The cleanup runs after the steps, also after a failed one. It uses the backend directly
(the server has no delete, by design) and removes only what carries the token: unsent
drafts, filters, and every message, permanently. It then checks that each account's
filters, folders and labels are as before, and fails the run if not. If the run was
killed before the cleanup, delete by hand what has `pmm-accept-` in its subject or name.

## Notes

The server binary is built into a directory outside the test's temporary directory,
removed at the end with retries: Windows does not delete a program that is still running,
and the removal is only logged if it fails.

Proton's search lags a few seconds; the run polls for up to two minutes for each message.
