# binnacle

[![Status: work in progress](https://img.shields.io/badge/status-work_in_progress-orange)](#status)
[![CI](https://github.com/adegoodyer/binnacle/actions/workflows/ci.yml/badge.svg)](https://github.com/adegoodyer/binnacle/actions/workflows/ci.yml)
[![Vulnerabilities](https://github.com/adegoodyer/binnacle/actions/workflows/vulnerabilities.yml/badge.svg)](https://github.com/adegoodyer/binnacle/actions/workflows/vulnerabilities.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/adegoodyer/binnacle)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/adegoodyer/binnacle.svg)](https://pkg.go.dev/github.com/adegoodyer/binnacle)
[![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue)](LICENSE)

binnacle is a self-hosted start page for a homelab. It shows your apps in one table, with a column for each environment (dev, testing, staging, prod), and the rest of your platform as grouped lists. Each link shows whether it is up, checked from the server, and which version is running if the software says so. **Ctrl+K** searches all of it, along with your own markdown notes, and copies the command you were looking for. Scratch pads and a terminal version of the search come in later releases.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/dashboard-dark.png">
  <img src="docs/images/dashboard-light.png" alt="The Example Lab dashboard: a line saying that one link is down, lists of links under headings with their versions, a table of apps with the state and version of dev, staging and prod, and a sidebar counting what is up and down">
</picture>

- [Status](#status)
- [What It Does](#what-it-does)
- [Trying It](#trying-it)
- [Running It for Real](#running-it-for-real)
- [How It Works](#how-it-works)
- [Security](#security)
- [Contributing](#contributing)
- [Licence](#licence)

## Status
binnacle is young. The dashboard and the notes are finished and in daily use, and the next releases add the rest in this order:

| Release | Adds |
| ------- | ---- |
| **v0.1** | the dashboard: apps by environment, grouped lists, status checks, the Ctrl+K search over links, an installable app that opens offline, `binnacle check` and `binnacle import homer` |
| **v0.2** | running versions, a line at the top that says what is down, a new look |
| **v0.3** | notes: a folder of markdown (such as a git repository of cheat sheets) in the search, a page for each note, every command with a copy button |
| v0.4 | scratch pads: a few named pads for throwaway text, saved on the server so every device sees them |
| v0.5 | `bn`: the same search in the terminal |
| v0.6 | `bn pad`: read and add to the pads from the terminal |

Until 1.0 a minor release may change the config's format. The [changelog](CHANGELOG.md) says when one does.

## What It Does
| Feature             | What you get                                                                                                                                                                                          |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| apps by environment | one row per app and one column per environment, with each environment's admin and database links inside its cell, so an app with four environments is one row rather than a dozen tiles               |
| grouped lists       | everything else (dashboards, storage, networking, plain bookmarks) as short lists under headings, with a sidebar to jump between them and filter by tag                                               |
| status              | a dot for each environment and service you choose to check, from plain HTTP requests made by the server: no API tokens and no widgets                                                                 |
| versions            | the version that runs, beside a link or on each environment's button, read from an address you give, such as Grafana's `/api/health` ([Versions](docs/configuration.md#versions)) |
| Ctrl+K              | one search over every link; words match exactly in any order and a leading `'` makes a word fuzzy. Type a site's key, a space and Tab to search that site instead (`argo myapp`, then Tab) |
| notes               | a folder of markdown files in the same search, down to the matching line. Enter opens the note there and Ctrl+Enter copies the command; start with `#` to search only notes ([Notes](docs/configuration.md#notes)) |
| config in git       | the whole dashboard is one YAML file (plus any files it includes), checked by `binnacle check` and reloaded when it changes, with no restart                                                          |
| one binary          | no database and no external services; the templates and assets are inside the binary                                                                                                                  |

## Trying It
With Docker, this runs a made-up homelab at http://localhost:8080:

```bash
git clone https://github.com/adegoodyer/binnacle
cd binnacle
docker compose -f examples/compose.yaml up
```

Its links show as down because the addresses are invented. Press Ctrl+K and type `#undo` to search its two cheat sheets. Press Ctrl+C to stop it. While it runs, edit `examples/config/binnacle.yaml` and reload the page to see the change.

Coming from [Homer](https://github.com/bastienwirtz/homer)? `binnacle import homer config.yml` turns its config into one for binnacle.

## Running It for Real
- [Configuration](docs/configuration.md) explains the dashboard's file: groups, environments, icons, status checks, notes and search
- [Self-Hosting](docs/self-hosting.md) covers Docker, Kubernetes and Linux packages, putting a login in front, watching it and upgrading
- [examples/](examples/README.md) has the made-up lab to copy from

## How It Works
binnacle is one Go binary. `binnacle serve` reads its settings from environment variables and the dashboard from a YAML file, then serves the pages. Status checks run on the server every 30 seconds, so a browser never needs to reach your services directly. Nothing is stored on the server: what you've opened recently and your theme stay in your browser.

## Security
binnacle has no login of its own, because a start page is for one person or one household. Put it behind something that signs you in, such as [Authentik](https://goauthentik.io/), [oauth2-proxy](https://oauth2-proxy.github.io/oauth2-proxy/) or a VPN, and don't publish it to the internet without one. Every response carries a strict Content Security Policy (no outside scripts, styles or images) and the usual security headers. The logs record the route and the status, never what you searched for or your address.

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Contributing
Ideas, bug reports and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md), and [DEVELOPMENT.md](DEVELOPMENT.md) for how to build and test it.

## Licence
[MIT](LICENSE).
