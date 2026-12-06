# Installing on Linux

**Status: live acceptance passed on Linux (Ubuntu) (2026-12-06).** `go test -tags live -count=1 -timeout 20m -v ./test/live` was run on Linux (Ubuntu) with the Go 1.27.3 SDK (`go.mod` asks for 1.27.4), the pinned backend 5.6.0 and two test accounts, on `main` at f5dcefd: all five steps passed (`ok github.com/Ezopek/proton-mail-mcp/test/live 160.010s`), and afterwards neither account had a message or a filter with `pmm-accept`. `linux/amd64` also has a gate `go test` job and this guide, so Linux is supported.

It is for x86-64 Linux (the only Linux platform the backend lock pins).

1. Install Go (the version in `go.mod`), then build the server and fetch the pinned
   backend: see [Install in the README](../README.md#install).
2. Sign in once with the backend, under a profile name of your choice: see
   [Sign in](../README.md#sign-in).
3. Register the server in your MCP client: see [Configure the MCP client](../README.md#configure-the-mcp-client).

Or download a release archive (`proton-mail-mcp_<version>_linux_amd64.tar.gz`): it holds
the server and the pinned backend under `backend/`; check it against `SHA256SUMS` or with
`gh attestation verify`.
