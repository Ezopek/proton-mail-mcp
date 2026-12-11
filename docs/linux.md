# Installing on Linux

**Status: live acceptance passed on Linux (Ubuntu) (2026-12-06).** `linux/amd64` also has a gate `go test` job and this guide, so Linux is supported.

## 1. Requirements

- x86-64 Linux (the only Linux platform the backend lock pins);
- an MCP client that runs stdio servers, such as Claude Code;
- a dedicated Proton test account, not your everyday one.

## 2. Download and verify

In every command below, replace `<ver>` with the version you downloaded, without the leading `v` (for tag `v0.2.0`, `0.2.0`). From the [Releases page](https://github.com/Ezopek/proton-mail-mcp/releases), download `proton-mail-mcp_<ver>_linux_amd64.tar.gz` and `SHA256SUMS` into a new, empty directory. Then, in that directory:

```sh
sha256sum --ignore-missing -c SHA256SUMS
gh attestation verify proton-mail-mcp_<ver>_linux_amd64.tar.gz -R Ezopek/proton-mail-mcp
```

The first command must print `OK` for the archive; the second needs the GitHub CLI and must report a successful verification.

## 3. Unpack

```sh
mkdir -p ~/.local/opt
tar -xzf proton-mail-mcp_<ver>_linux_amd64.tar.gz -C ~/.local/opt
```

This gives `~/.local/opt/proton-mail-mcp_<ver>_linux_amd64` with the server, the pinned backend under `backend/`, the licence files and `docs/`. The server checks the SHA-256 of `backend/proton` against its lock every time it starts and refuses to start if it differs.

To build from source instead, see [development.md](development.md#building-from-source).

## 4. Sign in

Sign in once with the server's `login` command, under a profile name of your choice, yourself in a terminal (not from a script and not through a client):

```sh
~/.local/opt/proton-mail-mcp_<ver>_linux_amd64/proton-mail-mcp login --profile NAME
```

The backend prompts for what the account needs: the login password, the mailbox password in two-password mode and the one-time code if two-factor authentication is on. The server runs the backend in a private state directory of its own (default `$XDG_STATE_HOME/proton-mail-mcp, else ~/.local/state/proton-mail-mcp`; `--state-dir DIR`, an absolute path, chooses another), so no other Proton program and none of your environment variables can change the backend's settings or session. Pass the same `--state-dir` to `login`, `logout` and the server: an MCP client may start the server with a different environment than the terminal you signed in from, and the server would then look for the session elsewhere. Nothing you type passes through the server. The session is kept by the backend, not the server. When it expires or is revoked, every tool returns an error telling you to sign in again. `~/.local/opt/proton-mail-mcp_<ver>_linux_amd64/proton-mail-mcp logout --profile NAME` ends a session. Coming from 0.1.0: see [Upgrading from 0.1.0](https://github.com/Ezopek/proton-mail-mcp#upgrading-from-010).

## 5. Configure

The server takes `--profile NAME` (the profile you signed in with; without it the backend uses its own profile `default`) `--state-dir DIR` (see step 4) and `--download-dir DIR` (where attachments are saved; an absolute path, `~` is not expanded; default `~/Downloads/proton-mail-mcp`). The download directory has its symlinks resolved when the server starts; if it does not exist it is created, mode `0700`, at the first download.

## 6. Connect a client

For Claude Code:

```sh
claude mcp add proton-mail -- ~/.local/opt/proton-mail-mcp_<ver>_linux_amd64/proton-mail-mcp --profile NAME
```

(Use the absolute path if your shell does not expand `~` there.) For a client that reads a JSON configuration:

```json
{
  "mcpServers": {
    "proton-mail": {
      "command": "/home/you/.local/opt/proton-mail-mcp_<ver>_linux_amd64/proton-mail-mcp",
      "args": ["--profile", "NAME"]
    }
  }
}
```

Start the client, approve the server and check that its tools are listed ([tools.md](tools.md)).

## 7. Update

Download, verify and unpack the new release next to the old one (steps 2 and 3), point the client at the new directory, and restart the client. The sign-in is kept by the backend, so you sign in again only if the release notes say so. Remove the old directory when you no longer need it.

## 8. Limits

What the server will not do is in [limits.md](limits.md).
