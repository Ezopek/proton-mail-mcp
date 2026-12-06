# Installing on native Windows

**Status: live acceptance passed on Windows (2026-12-06).** The maintainer ran `go test -tags live -count=1 -timeout 20m -v ./test/live` on Windows 11 Pro 25H2 with Windows PowerShell 5.1, Go 1.27.4, the pinned `proton.exe` 5.6.0 and two test accounts, on `main` at f5dcefd: all five steps passed (`ok github.com/Ezopek/proton-mail-mcp/test/live 150.624s`), and afterwards neither account had a message or a filter with `pmm-accept`. The Windows build is also compiled and vetted in CI (`GOOS=windows GOARCH=amd64`). What still depends on publication: the `test (windows)` job on a hosted runner arrives with the hosted-runners change and becomes a required check once the maintainer has added it (see [publication.md](publication.md)); until then the tests do not run on Windows in CI. Anything that behaves differently from what is written here is a finding.

It is for Windows 10 or 11 on amd64 (the only Windows platform the lock pins), without WSL, in a normal console: `cmd.exe`, PowerShell or Windows Terminal. Commands below are PowerShell.

## What you need

- Git and Go (the version in `go.mod`), both on `PATH`;
- network access to GitHub (the backend is fetched from its official release);
- an MCP client that runs stdio servers, such as Claude Code;
- a dedicated Proton test account, not your everyday one.

## 1. Build the server

```powershell
$PMM_DIR = "$env:LOCALAPPDATA\Programs\proton-mail-mcp"
git clone https://github.com/Ezopek/proton-mail-mcp.git
cd proton-mail-mcp
New-Item -ItemType Directory -Force $PMM_DIR | Out-Null
go build -mod=readonly -o "$PMM_DIR\proton-mail-mcp.exe" ./cmd/proton-mail-mcp
```

## 2. Fetch the backend

The server looks for the backend at `backend\proton.exe`, next to its own executable. `tools/backendfetch` downloads the one `proton-cli` release the lock pins for `windows/amd64`, checks it against the hashes in `backend.lock.json` and installs it there. It never runs the file.

```powershell
go run -mod=readonly ./tools/backendfetch --target $PMM_DIR
```

The server checks the SHA-256 of `backend\proton.exe` against the lock every time it starts and refuses to start if it differs. After replacing the backend, restart every running server.

## 3. Sign in

Run this yourself in the console, not from a script and not through a client. The backend asks there for what the account needs (the login password, the mailbox password in two-password mode, the one-time code if two-factor authentication is on). Nothing you type passes through the server.

```powershell
& "$PMM_DIR\backend\proton.exe" account login --profile NAME
```

The backend keeps the session, not the server; the server passes its own environment on to the backend unchanged and creates no home directory or session file of its own. If a verification (CAPTCHA) page is needed, solve it in your web browser as the prompt says.

Not yet observed on a real Windows console: if typed characters are not shown after the login ends, close the window and open a new one, and report it.

## 4. The download directory

`--download-dir` must be an absolute path with a drive letter (`C:\Users\you\Downloads\proton-mail-mcp`) or a UNC path; the default is `Downloads\proton-mail-mcp` in your user profile. On Windows the directory is created without Unix permission bits: it takes the access of its parent. The default lies inside your profile, which other users cannot read by default; if you choose a directory elsewhere, check who can read it, because it will hold the attachments of your mail. Symbolic links in the path are resolved at start, as on Linux.

## 5. Register the server in a client

Use the absolute path to the executable. For Claude Code:

```powershell
claude mcp add --transport stdio --scope project proton-mail -- "$PMM_DIR\proton-mail-mcp.exe" --profile NAME
```

For a client that reads a JSON configuration, write the path with forward slashes or doubled backslashes:

```json
{
  "mcpServers": {
    "proton-mail": {
      "command": "C:/Users/you/AppData/Local/Programs/proton-mail-mcp/proton-mail-mcp.exe",
      "args": ["--profile", "NAME"]
    }
  }
}
```

Start the client in that project, approve the server and check that its tools are listed.

## 6. Live acceptance

Run this before each minor release, on two dedicated test accounts (**test account A** and **test account B**), never a personal one. You sign both in yourself (step 3, one profile each); the run never asks for a password. Test account B needs a folder and a label of its own. What the run does and how it restores both accounts is in [live-acceptance.md](live-acceptance.md).

From the checkout:

```powershell
go run -mod=readonly ./tools/backendfetch --target .
$env:PMM_ACCEPT_PROFILE_A = "NAME_A"; $env:PMM_ACCEPT_PROFILE_B = "NAME_B"
go test -tags live -count=1 -timeout 20m -v ./test/live
```

**Pass:** the last line is `ok  github.com/Ezopek/proton-mail-mcp/test/live`. Any `FAIL`, or a message about something left on an account, is a finding. When it has passed, change the status line at the top to say what was run and on which Windows version.
