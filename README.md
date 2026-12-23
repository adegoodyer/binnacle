# binnacle

[![Status: work in progress](https://img.shields.io/badge/status-work_in_progress-orange)](#status)
[![CI](https://github.com/adegoodyer/binnacle/actions/workflows/ci.yml/badge.svg)](https://github.com/adegoodyer/binnacle/actions/workflows/ci.yml)
[![Vulnerabilities](https://github.com/adegoodyer/binnacle/actions/workflows/vulnerabilities.yml/badge.svg)](https://github.com/adegoodyer/binnacle/actions/workflows/vulnerabilities.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/adegoodyer/binnacle)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/adegoodyer/binnacle.svg)](https://pkg.go.dev/github.com/adegoodyer/binnacle)
[![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue)](LICENSE)

binnacle is a self-hosted start page for a homelab. It shows your apps in one table, with a column for each environment (dev, testing, staging, prod), and the rest of your platform as grouped lists. Each link shows whether it is up, checked from the server. **Ctrl+K** searches everything at once: the links, a folder of markdown notes and a few scratch pads. The same binary is also a CLI, `bn`, which searches the same links and notes in the terminal.

- [Status](#status)
- [What It Does](#what-it-does)
- [How It Works](#how-it-works)
- [The Config](#the-config)
- [Running It](#running-it)
- [Settings](#settings)
- [Security](#security)
- [Contributing](#contributing)
- [Licence](#licence)

## Status
**Work in progress - nothing is released yet.** This repository holds the server's skeleton: the health, version and metrics endpoints, the security headers and the container image. The first release, v0.1, brings the dashboard. Each release after that adds one of the parts below, in this order:

| Release | Adds                                                                                                                                                         |
| ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| v0.1    | the dashboard: apps by environment, grouped lists, status checks, the Ctrl+K palette over links, `binnacle check` for the config and `binnacle import homer` |
| v0.3    | notes: a folder of markdown (such as a git repository of cheat sheets), searchable from the palette, every command with a copy button                        |
| v0.4    | scratch pads: a few named pads for throwaway text, saved on the server so every device sees them                                                             |
| v0.5    | `bn`: the same search in the terminal                                                                                                                        |
| v0.6    | `bn pad`: read and add to the pads from the terminal                                                                                                         |

## What It Does
| Feature             | What you get                                                                                                                                                                                          |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| apps by environment | one row per app and one column per environment, with each environment's admin and database links inside its cell, so an app with four environments is one row rather than a dozen tiles               |
| grouped lists       | everything else (dashboards, storage, networking, plain bookmarks) as short lists under headings, with a sidebar to jump between them and filter by tag                                               |
| status              | a dot for each environment and service you choose to check, from plain HTTP requests made by the server: no API tokens and no widgets                                                                 |
| Ctrl+K              | one search over links, notes and pads; words match exactly in any order and a leading `'` makes a word fuzzy. Type a site's key, a space and Tab to search that site instead (`argo myapp`, then Tab) |
| config in git       | the whole dashboard is one YAML file (plus any files it includes), checked by `binnacle check` and reloaded when it changes, with no restart                                                          |
| one binary          | no database and no external services; the templates and assets are inside the binary                                                                                                                  |

## How It Works
binnacle is one Go binary. `binnacle serve` reads its settings from environment variables and the dashboard from a YAML file, then serves the pages. Status checks run on the server every 30 seconds, so a browser never needs to reach your services directly. The pads, from v0.4, are markdown files in a data directory. Nothing else is stored: what you've opened recently and your theme stay in your browser.

## Running It
Until v0.1 there is no image or release to download, so run it from source with Go 1.27 or later, on Linux or macOS:

```bash
git clone https://github.com/adegoodyer/binnacle
cd binnacle

# the CSS and JavaScript, once - it downloads the Tailwind CLI the first time (no Node needed)
go run ./cmd/build

# serve the example lab on http://localhost:8080
BINNACLE_CONFIG=examples/config/binnacle.yaml go run ./cmd/binnacle serve

cd -
```

[examples/](examples/README.md) has the same lab for Docker Compose and Kubernetes, and a commented config to start yours from.

From v0.1 each release has, on its [releases page](https://github.com/adegoodyer/binnacle/releases):

| Download | For | `bn` |
| -------- | --- | ---- |
| `ghcr.io/adegoodyer/binnacle:<version>` | Docker, Compose, Kubernetes - amd64 and arm64, signed | - |
| `.deb`, `.rpm`, `.apk` | Debian and Ubuntu, Fedora and RHEL, Alpine | installed as a symlink |
| `.tar.gz` | Linux and macOS, amd64 and arm64 | add it yourself: `ln -s binnacle bn` next to the binary |


## The Config
The dashboard is one YAML file, plus any files it includes. Its format is described by a JSON Schema, [schema/binnacle.schema.json](schema/binnacle.schema.json): unknown fields are errors, so a typo can't quietly drop a link. To have an editor such as VS Code (with the YAML extension) complete and check it as you type, put this first line in the file:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/adegoodyer/binnacle/master/schema/binnacle.schema.json
```

`binnacle check` checks a config and everything it includes, against the schema and the rules a schema can't express: placeholders, duplicate names and keys, environment sets, links that aren't http or https. It prints every problem with its file and line, and exits 1 when there are any, so it can run in CI:

```bash
binnacle check binnacle.yaml
```

### Icons
Each entry gets an icon, all of them served by binnacle itself so the page never loads anything from another site:

- **built in**: about 200 homelab icons from [dashboard-icons](https://github.com/homarr-labs/dashboard-icons), with a version for dark backgrounds where the icon is drawn in black. An entry named like one gets it, so "Argo CD" gets `argo-cd`. `binnacle icons` lists them all, and `binnacle icons graf` the ones containing "graf"
- **your own**: `icons_dir` names a folder of `.svg`, `.png`, `.webp` and `.ico` files, relative to the config file. A file named like an entry (`ledger.svg` for ledger) beats a built-in icon, and `ledger-light.svg` beside it is used in the dark theme. On Kubernetes, put the icons in a ConfigMap of their own and mount it beside the config's, as [examples/](examples/) does, because a ConfigMap can't hold a folder
- **`icon:`** on an entry picks one by name or file name when the entry's name doesn't match, and `icon: link` or `icon: doc` picks a plain glyph
- **no match**: a link glyph, or a document glyph when the URL ends in `.md`, `.pdf` or `.txt`

### Moving From Homer
`binnacle import homer` turns a Homer `config.yml` into a binnacle config, written to stdout, with a line on stderr for everything it couldn't carry over:

```bash
binnacle import homer config.yml > binnacle.yaml
binnacle check binnacle.yaml
```

Homer's groups become groups, its items single-link entries and its top links a "Links" group. Each item's tag becomes a tag and its keywords `keywords:`, which the search finds but the page never shows. A logo from the dashboard-icons set becomes the matching built-in icon. binnacle never loads an icon from another site, so any other logo is noted beside its entry for you to put in `icons_dir`. Homer's theme, colours, message and Font Awesome icons have no equivalent and are left out. Try it on [examples/homer/config.yml](examples/homer/config.yml).

### Search
Press Ctrl+K, or `/` anywhere outside a text field, to open the search palette. It finds the dashboard's links as you type, with the rules of fzf's exact mode:

| You type | It finds |
| -------- | -------- |
| `led stag adm` | links with all three words anywhere, in any order: "ledger · staging · admin" |
| `'ldgr` | a fuzzy match: the letters in order with anything between |
| `ledger !prod` | ledger's links, leaving out any with "prod" |
| `^gra`, `site$` | a word that starts or ends a field |
| `@argo` | links only (refs and pads join later) |

Results you open often, and recently, rank higher. That history stays in your browser, and Settings can clear it. An entry with `keys:` and `search:` can search its own site: type its key, a space and what to look for, then press Tab or choose the "Search … for" row. With `search.web` set, the web search is offered too, and Enter opens it when nothing on the dashboard matches.

### Installing It as an App
On a phone or in Chrome or Edge, use the browser's "Install" or "Add to Home screen". It needs HTTPS (or localhost), because browsers allow the service worker that makes it work offline only there. With no connection the app opens the dashboard as you last saw it and says it's offline; the search and the statuses need the server. A page is always asked for from the server first, so a new release is never held back.

Behind a login proxy this works too: a sign-in page is never kept.

### Status Checks
binnacle checks entries itself and shows each as a dot: green for up, red with the word "down" beside it, and a hollow grey dot while it waits for the first answer. An entry is checked when its link's host matches one of `check.hosts` (globs such as `*.home.internal`), or when it has an explicit `check:` URL; `check: false` turns it off, and anything else has no dot.

- a check is a GET that follows no redirect, sends no cookie, reads at most 4 KB and gives up after `check.timeout` (3 s). At most eight run at once, so a host that never answers holds up nothing else
- a host match is up on 2xx or 3xx, because a login page's redirect still means the site answered. An explicit `check:` is up only on 2xx, so point it at a health endpoint
- the checks run every `check.interval` (30 s), spread across it, and the open page fetches the results again every half interval while its tab is visible
- a site behind a login proxy answers every request with a redirect to the login page, so its public name looks up even when the app behind it is down. Check its health endpoint directly with `check:` instead, such as a Kubernetes Service's `http://<service>.<namespace>.svc/healthz`

A full guide to the format comes with v0.1.

## Settings
Settings are environment variables. binnacle refuses to start, and names the variable, when one is wrong.

| Variable          | Default | Meaning                                            |
| ----------------- | ------- | -------------------------------------------------- |
| `BINNACLE_CONFIG` | (required) | the dashboard's YAML file. binnacle won't start if it doesn't load; after that it reloads the file and its includes whenever they change, and keeps the last good version (with a banner saying why) when a change doesn't load. It watches the files' folders, so a Kubernetes ConfigMap mounted as a folder updates it without a restart - don't mount it with `subPath`, which never updates |
| `BINNACLE_LISTEN` | `:8080` | the address to serve on, as `host:port` or `:port` |
| `BINNACLE_VERSION_FILE` | (none) | a JSON file, `{"release": "...", "commit": "..."}`, whose values replace the built-in ones - for a deploy tool that records what it deployed. binnacle refuses to start if it is set but can't be read |
| `BINNACLE_SW_OFF` | `false` | `true` replaces the service worker with one that removes itself and everything it kept, on each device's next visit - for repairing a worker that misbehaves |

| Endpoint   | Answers                                                                        |
| ---------- | ------------------------------------------------------------------------------ |
| `/healthz` | `200` while the process is up                                                  |
| `/readyz`  | `200` when ready for traffic, `503` while shutting down                        |
| `/version`, `/version.json` | the release and commit, as JSON |
| `/metrics` | Prometheus metrics: requests by route, durations, the build, the config (`binnacle_config_valid` is 0 while a change doesn't load) and the Go runtime |

## Security
binnacle has no login of its own, because a start page is for one person or one household. Put it behind something that signs you in, such as [Authentik](https://goauthentik.io/), [oauth2-proxy](https://oauth2-proxy.github.io/oauth2-proxy/) or a VPN, and don't publish it to the internet without one. Every response carries a strict Content Security Policy (no outside scripts, styles or images) and the usual security headers. The logs record the route and the status, never what you searched for or your address.

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Contributing
Ideas, bug reports and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md), and [DEVELOPMENT.md](DEVELOPMENT.md) for how to build and test it.

## Licence
[MIT](LICENSE).
