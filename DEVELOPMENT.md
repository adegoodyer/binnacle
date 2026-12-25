# Developing binnacle
- [Layout](#layout)
- [Tasks](#tasks)
- [Rules](#rules)
- [Releasing](#releasing)
- [Dependencies](#dependencies)

## Layout
```
cmd/binnacle/        the entry point: wiring only -> internal/cli
cmd/build/           the asset build: Tailwind's CSS and esbuild's JavaScript, fingerprinted into web/static/dist
cmd/icons/           fetches the built-in icons named in web/icons.txt, checked, into web/static/icons
internal/
  bn/                the terminal search: its config, screen, preview, and opening and copying
  cli/               the commands: serve, search, check, import, icons, version
  config/            settings from environment variables, checked at start-up
  dashboard/         the config: loads a file and its includes, checks them, works out every link
  homer/             binnacle import homer: a Homer config.yml as a binnacle config
  http/              the server: routes, the security headers and CSP, metrics, logging
  icons/             finds each entry's icon: built in, from icons_dir, or a glyph
  search/            the matcher and ranking, shared with bn: qr's query rules, the usage boost
  status/            the status checks: runs them, keeps each URL's latest answer
  live/              the dashboard being served: reloads the config when it changes, keeps the last good one
  version/           the release and commit stamped in at build time
web/
  templates/         the pages (html/template): layout.html, then one file per page
  tailwind.css       the styles' source - colours are variables, so the dark theme only redefines them
  ts/                the page script and sw.ts, the service worker (TypeScript, bundled by esbuild)
  icons.txt          the built-in icons' names
  static/            fonts, app/ (binnacle's own icon), icons/ and vendor/ (committed) and dist/ - the built CSS and JavaScript (git-ignored), all embedded
schema/              the config's JSON Schema - embedded for binnacle check, published for editors
examples/            a made-up homelab: a commented config, notes, Compose and Kubernetes - the tests load it too
Dockerfile           the container image
scripts/             the docs check, and what makes the README's pictures
tools/               go.mod of its own that pins govulncheck
.goreleaser.yaml     the release: tarballs, Linux packages with the bn symlink, checksums
.github/workflows/   CI, Vulnerabilities (daily), Release and Image (on a v* tag)
```

## Tasks
Needs [mise](https://mise.jdx.dev), which installs Go, Task, golangci-lint, gitleaks and GoReleaser at the versions in [mise.toml](mise.toml) (`mise install`), plus Python 3 for the docs check.

```bash
task check     # everything CI runs - before pushing
task test      # the tests, with the race detector
task lint      # formatting, go vet, golangci-lint and a tidy go.mod
task docs      # links between the docs; every picture has a light and a dark file
task vuln      # govulncheck, pinned in tools/go.mod
task secrets   # gitleaks over every commit
task assets    # the CSS and JavaScript into web/static/dist (task run and task build do it first)
task build     # bin/binnacle
task release:snapshot   # the release files in dist/, without publishing
task run       # serve this checkout on http://localhost:8080 with the example lab (BINNACLE_CONFIG to use another)
```

## Rules
- write the test first, and name the acceptance criterion it covers where there is one
- the tests use a stand-in build (`testWeb` in `internal/http`), so `go test ./...` needs neither `task assets` nor its download - `task check` runs the real build as well
- styles are Tailwind classes in the templates; the colours, fonts and text sizes are variables in `web/tailwind.css`, and colour is only for meaning - the accent for links and focus, green and red for status
- the Tailwind CLI is pinned in `cmd/build` with a checksum for each platform; to update it, change the version and copy the new lines from that release's `sha256sums.txt`
- every inline script in a template is allowed by its hash, which the server works out at start-up; an inline script must be static text, so pass values through `data-` attributes
- nothing personal in logs: the route, the method and the status, never a query string, typed text or a client's address
- settings are environment variables, checked at start-up; a bad one stops the start and names the variable
- results go to standard output, messages to standard error
- the config's shape lives in the JSON Schema only - a new field goes there first; Go checks what a schema can't
- test data and examples are made up - `example.internal`, `example.com`, invented app names. Never commit a real hostname, token or config

## Releasing
1. rename `[Unreleased]` in the changelog to the version, such as `## [0.1.0] - 2027-01-31`, then start a new `[Unreleased]` above it
2. merge, then tag `v0.1.0` and push the tag. Two workflows run:
   - **Release** runs `task check`, then GoReleaser: tarballs for Linux and macOS (amd64, arm64), `.deb`, `.rpm` and `.apk` packages that also install `bn` as a symlink, and `checksums.txt`, with that changelog section as the notes. The checksums are attested, so the downloads can be checked
   - **Image** builds `ghcr.io/adegoodyer/binnacle` for amd64 and arm64, tagged `0.1.0`, `0.1` and `latest`, signed with cosign and attested
3. check a download: `gh attestation verify <file> -R adegoodyer/binnacle`; check the image: `gh attestation verify oci://ghcr.io/adegoodyer/binnacle:0.1.0 -R adegoodyer/binnacle`

`task release:snapshot` builds the same files into `dist/` without publishing anything, and CI runs it on every push, so a broken release config shows before a tag does. A pull request or a push to `master` builds the image too, without pushing it.

## The README's Pictures
`task screenshots` makes them all again in about a minute, after a change to how the page looks. It needs only Docker. Everything comes from the example lab, with a stand-in server answering its status checks, so nothing real is ever in them.

| Files in `docs/images` | Made by |
| ---------------------- | ------- |
| `dashboard-*.png`, `phone-*.png` | `scripts/screenshots.mjs`, which opens the lab in a browser with Playwright |
| `search-*.gif` | the same script, which takes a picture after each key; ffmpeg joins them into a GIF |
| `check.gif` | `scripts/check.tape`, a recording script for [VHS](https://github.com/charmbracelet/vhs), which types the commands into a real terminal |

All but `check.gif` come in a light and a dark version, and GitHub shows the one that matches the reader's theme. The docs check fails when one is missing or has no description.

## Changing the Built-in Icons
The built-in icons are SVG files from [dashboard-icons](https://github.com/homarr-labs/dashboard-icons), committed in `web/static/icons` so a build never needs the network for them. To add or remove one, edit `web/icons.txt` (one name per line, as dashboard-icons names its files) and run:

```bash
go run ./cmd/icons
```

The tool fetches each icon, and its `-light` version for dark backgrounds when there is one, at the commit pinned in `cmd/icons/main.go`, and rewrites the folder with the set's licence. An icon drawn only in dark colours that has no `-light` version gets one made from it, in a single light colour. It refuses an icon that holds script, an event handler, a `foreignObject` or anything loaded from elsewhere, or that is over 64 KB, and lists every refusal so you can leave those out. Commit the list and the folder together. To move to a newer dashboard-icons, change the pinned commit and run it again.

## Vendored Scripts
`web/static/vendor` holds htmx, which refreshes the dashboard's statuses. The file is named after its version, so browsers keep it for a year, and its licence sits beside it. To move to a new release, download `dist/htmx.min.js` from its tag on GitHub, check it matches the copy in the npm package of the same version, name it `htmx-<version>.min.js`, then change the name in `web/templates/layout.html`, the tests and `/licences`.

## Dependencies
- [renovate.json](renovate.json) covers Go modules, `tools/go.mod`, `mise.toml`, the Dockerfile's base images and the GitHub Actions
- updates merge once CI passes, 3 days after the upstream release. Majors are merged by hand
- GitHub Actions are pinned to a commit, not a tag
