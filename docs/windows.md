# Installing on native Windows

**Status: live acceptance passed on Windows (2026-12-06).** The Windows build is also compiled and vetted in CI (`GOOS=windows GOARCH=amd64`), and the `test (windows)` job runs `go test ./...` on a GitHub-hosted `windows-latest` runner. Anything that behaves differently from what is written here is a finding.

## 1. Requirements

- Windows 10 or 11 on amd64 (the only Windows platform the lock pins), without WSL, in a normal console: `cmd.exe`, PowerShell or Windows Terminal. Commands below are PowerShell;
- an MCP client that runs stdio servers, such as Claude Code;
- a dedicated Proton test account, not your everyday one.

## 2. Download and verify

In every command below, replace `<ver>` with the version you downloaded, without the leading `v` (for tag `v0.2.0`, `0.2.0`). From the [Releases page](https://github.com/Ezopek/proton-mail-mcp/releases), download `proton-mail-mcp_<ver>_windows_amd64.zip` and `SHA256SUMS` into a new, empty folder. Then, in PowerShell in that folder:

```powershell
Get-FileHash -Algorithm SHA256 proton-mail-mcp_<ver>_windows_amd64.zip
Select-String windows_amd64 SHA256SUMS
gh attestation verify proton-mail-mcp_<ver>_windows_amd64.zip -R Ezopek/proton-mail-mcp
```

The hash printed by the first command must equal the one on the line printed by the second (ignore the lines of other files in `SHA256SUMS`). The third needs the GitHub CLI and must report a successful verification.

## 3. Unpack

```powershell
$PMM_DIR = "$env:LOCALAPPDATA\Programs\proton-mail-mcp_<ver>_windows_amd64"
New-Item -ItemType Directory -Force "$env:LOCALAPPDATA\Programs" | Out-Null
Expand-Archive proton-mail-mcp_<ver>_windows_amd64.zip -DestinationPath "$env:LOCALAPPDATA\Programs"
```

This gives `$PMM_DIR` with `proton-mail-mcp.exe`, the pinned backend under `backend\proton.exe`, the licence files and `docs\`. The server checks the SHA-256 of `backend\proton.exe` against its lock every time it starts and refuses to start if it differs.

To build from source instead, see [development.md](development.md#building-from-source).

## 4. Sign in

Run this yourself in the console, not from a script and not through a client. The backend asks there for what the account needs (the login password, the mailbox password in two-password mode, the one-time code if two-factor authentication is on). Nothing you type passes through the server.

```powershell
& "$PMM_DIR\proton-mail-mcp.exe" login --profile NAME
```

The server runs the backend in a private state directory of its own (default `%LOCALAPPDATA%\proton-mail-mcp`; `--state-dir DIR`, an absolute path, chooses another), so no other Proton program and none of your environment variables can change the backend's settings or session. Pass the same `--state-dir` to `login`, `logout` and the server: an MCP client may start the server with a different environment than the console you signed in from, and the server would then look for the session elsewhere. The backend keeps the session, not the server. When it expires or is revoked, every tool returns an error telling you to sign in again. `& "$PMM_DIR\proton-mail-mcp.exe" logout --profile NAME` ends a session. Coming from 0.1.0: see [Upgrading from 0.1.0](https://github.com/Ezopek/proton-mail-mcp#upgrading-from-010). If a verification (CAPTCHA) page is needed, solve it in your web browser as the prompt says. Not yet observed on a real Windows console: if typed characters are not shown after the login ends, close the window and open a new one, and report it.

## 5. Configure

The server takes `--profile NAME` (the profile you signed in with; without it the backend uses its own profile `default`) `--state-dir DIR` (see step 4) and `--download-dir DIR`, which must be an absolute path with a drive letter (`C:\Users\you\Downloads\proton-mail-mcp`) or a UNC path; the default is `Downloads\proton-mail-mcp` in your user profile. On Windows the directory is created without Unix permission bits: it takes the access of its parent. The default lies inside your profile, which other users cannot read by default; if you choose a directory elsewhere, check who can read it, because it will hold the attachments of your mail. Symbolic links in the path are resolved at start.

## 6. Connect a client

Use the absolute path to the executable. For Claude Code:

```powershell
claude mcp add --transport stdio --scope project proton-mail -- "$PMM_DIR\proton-mail-mcp.exe" --profile NAME
```

For a client that reads a JSON configuration, write the path with forward slashes or doubled backslashes:

```json
{
  "mcpServers": {
    "proton-mail": {
      "command": "C:/Users/you/AppData/Local/Programs/proton-mail-mcp_<ver>_windows_amd64/proton-mail-mcp.exe",
      "args": ["--profile", "NAME"]
    }
  }
}
```

Start the client in that project, approve the server and check that its tools are listed ([tools.md](tools.md)).

## 7. Update

Download, verify and unpack the new release next to the old one (steps 2 and 3), point the client at the new folder, and restart the client. The sign-in is kept by the backend, so you sign in again only if the release notes say so. Remove the old folder when you no longer need it.

## 8. Limits

What the server will not do is in [limits.md](limits.md).
