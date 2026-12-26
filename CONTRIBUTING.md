# Contributing

Ideas, bug reports and pull requests are welcome. It's early, so comments on what's planned (the [README](README.md#status) lists it) help most.

## Before you start
- search the [existing issues](https://github.com/adegoodyer/binnacle/issues) first
- for a new feature or a change in behaviour, open an issue to agree it before writing code
- for a security problem, follow [SECURITY.md](SECURITY.md) instead of opening an issue

## Guidelines
- one binary, no database and no external services: a feature that needs one is a conversation first
- the dashboard is a file in git. binnacle reads the config and the notes; it never writes to either
- colour means something: links and focus use the accent, green and red are for status, nothing is decorative
- every page works with the keyboard alone and on a 360 px phone screen
- use made-up DevOps names (`example.internal`, a cloud cost tracker called `ledger`) in examples, tests, screenshots and issues, never your real hostnames or anyone else's

## Pull requests
- one change each, on a branch named `<type>/<description>`, such as `fix/palette-tab-order`
- commit subjects: one line saying what it does, such as `Add the status filter`
- add a line under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md) for anything a user would notice
- run `task check` before pushing: see [DEVELOPMENT.md](DEVELOPMENT.md)

## Licence
Contributions are accepted under the [MIT licence](LICENSE).
