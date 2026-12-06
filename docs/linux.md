# Installing on Linux

**Status: not yet released as supported.** `linux/amd64` has a gate `go test` job, this
guide, and a live acceptance procedure ([live-acceptance.md](live-acceptance.md)), but
no live run has been recorded yet. Until the live run has passed on Linux, Linux is
**experimental** like Windows. When it has passed, change this line to say what was run
and on which distribution and version.

It is for x86-64 Linux (the only Linux platform the backend lock pins).

1. Install Go (the version in `go.mod`), then build the server and fetch the pinned
   backend: see [Install in the README](../README.md#install).
2. Sign in once with the backend, under a profile name of your choice: see
   [Sign in](../README.md#sign-in).
3. Register the server in your MCP client: see [Configure the MCP client](../README.md#configure-the-mcp-client).

Or download a release archive (`proton-mail-mcp_<version>_linux_amd64.tar.gz`): it holds
the server and the pinned backend under `backend/`; check it against `SHA256SUMS` or with
`gh attestation verify`.
