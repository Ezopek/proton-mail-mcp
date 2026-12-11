# Installing on macOS

**Status: experimental.** The `darwin/arm64` and `darwin/amd64` archives are built by the release workflow and `go test` runs on a hosted macOS (Apple silicon) runner. The maintainers have never run the server or the backend on a Mac, and no live acceptance has been done. Bug reports are welcome; see the issue tracker. The archives are not signed with an Apple Developer ID and not notarised, so macOS blocks them on first start (step 4).

## 1. Requirements

- a Mac with Apple silicon (`arm64`) or an Intel processor (`amd64`); `uname -m` prints `arm64` or `x86_64`;
- an MCP client that runs stdio servers, such as Claude Code;
- a dedicated Proton test account, not your everyday one.

## 2. Download and verify

In every command below, replace `<ver>` with the version you downloaded, without the leading `v` (for tag `v0.2.0`, `0.2.0`), and `<arch>` with `arm64` or `amd64`. From the [Releases page](https://github.com/Ezopek/proton-mail-mcp/releases), download `proton-mail-mcp_<ver>_darwin_<arch>.tar.gz` and `SHA256SUMS` into a new, empty directory. Then, in that directory:

```sh
grep "darwin_<arch>.tar.gz" SHA256SUMS | shasum -a 256 -c
gh attestation verify proton-mail-mcp_<ver>_darwin_<arch>.tar.gz -R Ezopek/proton-mail-mcp
```

The first command must print `OK` for the archive; the second needs the GitHub CLI and must report a successful verification.

## 3. Unpack

```sh
mkdir -p ~/.local/opt
tar -xzf proton-mail-mcp_<ver>_darwin_<arch>.tar.gz -C ~/.local/opt
```

This gives `~/.local/opt/proton-mail-mcp_<ver>_darwin_<arch>` with the server, the pinned backend under `backend/`, the licence files and `docs/`. The server checks the SHA-256 of `backend/proton` against its lock every time it starts and refuses to start if it differs.

To build from source instead, see [development.md](development.md#building-from-source).

## 4. Allow the unsigned binaries

Gatekeeper blocks a binary that is neither signed nor notarised when it carries the quarantine mark that a browser sets on a download (a download with `curl` or `gh` usually does not set it). Both programs are affected: the server, `proton-mail-mcp`, and the bundled backend, `backend/proton`. The block shows as a dialog saying the program "cannot be opened" or "could not be verified", or, when a client starts the server, as a server that fails to start.

Either remove the quarantine mark from the whole directory, once, after you have verified the archive in step 2:

```sh
xattr -dr com.apple.quarantine ~/.local/opt/proton-mail-mcp_<ver>_darwin_<arch>
```

or run each program once from the Terminal, then open System Settings, Privacy & Security, and choose **Open Anyway** for it. Do this for the server and for the backend. This is how Apple's own guidance works for software outside the App Store; it has not been tried on this project's binaries.

## 5. Sign in

Sign in once with the server's `login` command, under a profile name of your choice, yourself in a terminal (not from a script and not through a client):

```sh
~/.local/opt/proton-mail-mcp_<ver>_darwin_<arch>/proton-mail-mcp login --profile NAME
```

The backend prompts for what the account needs: the login password, the mailbox password in two-password mode and the one-time code if two-factor authentication is on. The server runs the backend in a private state directory of its own (default `$XDG_STATE_HOME/proton-mail-mcp, else ~/.local/state/proton-mail-mcp`; `--state-dir DIR`, an absolute path, chooses another), so no other Proton program and none of your environment variables can change the backend's settings or session. Pass the same `--state-dir` to `login`, `logout` and the server: an MCP client may start the server with a different environment than the terminal you signed in from, and the server would then look for the session elsewhere. Nothing you type passes through the server. The session is kept by the backend, not the server. When it expires or is revoked, every tool returns an error telling you to sign in again. `~/.local/opt/proton-mail-mcp_<ver>_darwin_<arch>/proton-mail-mcp logout --profile NAME` ends a session. Coming from 0.1.0: see [Upgrading from 0.1.0](https://github.com/Ezopek/proton-mail-mcp#upgrading-from-010).

## 6. Configure

The server takes `--profile NAME` (the profile you signed in with; without it the backend uses its own profile `default`) `--state-dir DIR` (see step 5) and `--download-dir DIR` (where attachments are saved; an absolute path, `~` is not expanded; default `~/Downloads/proton-mail-mcp`). The download directory has its symlinks resolved when the server starts; if it does not exist it is created, mode `0700`, at the first download.

## 7. Connect a client

For Claude Code:

```sh
claude mcp add proton-mail -- ~/.local/opt/proton-mail-mcp_<ver>_darwin_<arch>/proton-mail-mcp --profile NAME
```

(Use the absolute path if your shell does not expand `~` there.) For a client that reads a JSON configuration:

```json
{
  "mcpServers": {
    "proton-mail": {
      "command": "/Users/you/.local/opt/proton-mail-mcp_<ver>_darwin_<arch>/proton-mail-mcp",
      "args": ["--profile", "NAME"]
    }
  }
}
```

Start the client, approve the server and check that its tools are listed ([tools.md](tools.md)).

## 8. Update

Download, verify and unpack the new release next to the old one (steps 2 and 3), allow the new binaries (step 4), point the client at the new directory, and restart the client. The sign-in is kept by the backend, so you sign in again only if the release notes say so. Remove the old directory when you no longer need it.

## 9. Limits

What the server will not do is in [limits.md](limits.md).
