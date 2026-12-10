# Provenance

Parts of this repository were adapted, with changes, from an earlier private
project by the same owner, published under the MIT licence. No history, merge or
subtree of it is part of this repository; the files were copied and changed here.

Adapted:

- `internal/backendlock` and `lockdata.go`: the parser and validator of
  `backend.lock.json`. Only `linux/amd64`, `darwin/arm64`, `darwin/amd64` and `windows/amd64` are accepted; a function that checks a
  file against the lock was added.
- `tools/backendfetch`: the download, checksum and extraction tool, unchanged in
  behaviour except for names.
- `internal/redact`: the detection of secret shapes, reduced to what the fixture
  lint needs.
- `internal/fixtures`: the fixture manifest, the scrubber and the leak lint. The
  rules for what is a name, an identifier or an address were rewritten for mail
  (every JSON string is scrubbed except a short list of plain keys; the whole
  stdout of a body-only read is replaced), and the calendar-specific rules were
  removed.
- `scripts/capture-help.sh` and the structure of the `gate` workflow.

Written here: `internal/protoncmd`, `internal/protonerr`, `internal/fakebackend`,
the recorder in `tools/fixturerecord`, the server in `internal/server` and the
program in `cmd/proton-mail-mcp`.

Nothing else was brought over: no tools, scripts, configuration or documents of
that project's integrations.
