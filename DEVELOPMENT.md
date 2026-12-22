# Developing binnacle
- [Layout](#layout)
- [Tasks](#tasks)
- [Rules](#rules)
- [Releasing](#releasing)
- [Dependencies](#dependencies)

## Layout
```
cmd/binnacle/        the entry point: wiring only -> internal/cli
internal/
  cli/               the commands (serve, version; check and import from v0.1)
  config/            settings from environment variables, checked at start-up
  http/              the server: routes, the security headers and CSP, metrics, logging
  version/           the release and commit stamped in at build time
web/
  templates/         the pages (html/template), embedded in the binary
  static/            CSS and other assets, embedded too
Dockerfile           the container image
scripts/             the docs check
tools/               go.mod of its own that pins govulncheck
.github/workflows/   CI (lint, tests, docs, gitleaks) and Vulnerabilities (govulncheck, daily)
```

## Tasks
Needs [mise](https://mise.jdx.dev), which installs Go, Task, golangci-lint and gitleaks at the versions in [mise.toml](mise.toml) (`mise install`), plus Python 3 for the docs check.

```bash
task check     # everything CI runs - before pushing
task test      # the tests, with the race detector
task lint      # formatting, go vet, golangci-lint and a tidy go.mod
task docs      # links between the docs; every picture has a light and a dark file
task vuln      # govulncheck, pinned in tools/go.mod
task secrets   # gitleaks over every commit
task build     # bin/binnacle
task run       # serve this checkout on http://localhost:8080
```

## Rules
- write the test first, and name the acceptance criterion it covers where there is one
- every inline script in a template is allowed by its hash, which the server works out at start-up; an inline script must be static text, so pass values through `data-` attributes
- nothing personal in logs: the route, the method and the status, never a query string, typed text or a client's address
- settings are environment variables, checked at start-up; a bad one stops the start and names the variable
- results go to standard output, messages to standard error
- test data and examples are made up. Never commit a real hostname, token or config

## Releasing
Releases start with v0.1. A `v*` tag will build the container image and the binaries; this section gets the steps when that workflow is in place.

## Dependencies
- [renovate.json](renovate.json) covers Go modules, `tools/go.mod`, `mise.toml`, the Dockerfile's base images and the GitHub Actions
- updates merge once CI passes, 3 days after the upstream release. Majors are merged by hand
- GitHub Actions are pinned to a commit, not a tag
