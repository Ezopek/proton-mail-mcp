# AGENTS.md

Rules for anyone, human or automated, who changes this repository.

- Run the fast local checks before pushing. The full gate runs only in CI.
- `main` takes changes only through pull requests that pass the `gate` and `xreview` checks. Branches are named `<ISSUE-ID>-<slug>`.
- Nothing is deployed from this repository. Users install it themselves.
- This repository will become public. It never contains internal hostnames, internal tool or orchestrator names, assistant or persona names, private paths, credentials, or data from a real mailbox.
- Tests use only recorded, sanitised responses from a dedicated test account, or synthetic responses for error cases.
