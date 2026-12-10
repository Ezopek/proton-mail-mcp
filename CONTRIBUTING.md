# Contributing

Thank you for looking at proton-mail-mcp. This page says how to propose a change.

## Open an issue first

Please open an issue before you write code, so that we can agree on what is
worth building and how it fits. The issue forms ask for what is needed. Small
fixes, such as a typo or a broken link, may come straight as a pull request.

The maintainer may carry an agreed change in his own pull request, with the
contributor's authorship kept.

Pull requests must pass the `gate` check and the required review check; how to
build and test locally is in [docs/development.md](docs/development.md).
Security problems are not reported in a public issue; follow the security policy
of this account.

## AI-assisted contributions

Contributions written with the help of an AI tool are welcome, with a one-line
disclosure in the issue or the pull request. The contributor understands the
change and answers for it. Agents that open issues or pull requests without a
person reading each one are not accepted.

## Conduct

Be civil. The maintainer may hide comments or block accounts that are not.

## How this project is made

Most commits are written and reviewed by AI coding agents, under the
maintainer's direction and review rules. The maintainer decides what is built and
publishes each release, and each minor release is tested by hand against test
accounts.

## Scope of this repository

proton-mail-mcp is an MCP server for Proton Mail over the community
[`proton-cli`](https://github.com/roman-16/proton-cli) command line. It covers
reading, changing, drafting and sending messages and managing mail filters, on
`linux/amd64` and `windows/amd64`, and experimentally on macOS (`darwin/arm64`, `darwin/amd64`). The tools are in [docs/tools.md](docs/tools.md).

It deliberately does not:

- delete mail, a draft or a filter, empty the trash or spam, or change a setting
  other than the filters;
- touch Calendar, Contacts or Drive;
- let a tool that changes messages act on a search or a rule: those tools take
  full ids (only the account's filters act on mail without being named);
- ask for confirmation before a send, or limit how many messages it sends;
- take a command, a provider or an output path from the client.

The reasons are in [docs/limits.md](docs/limits.md). A change that adds one of
these needs an issue and a decision first.
