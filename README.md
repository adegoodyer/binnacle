# binnacle

[![Status: work in progress](https://img.shields.io/badge/status-work_in_progress-orange)](#status)
[![CI](https://github.com/adegoodyer/binnacle/actions/workflows/ci.yml/badge.svg)](https://github.com/adegoodyer/binnacle/actions/workflows/ci.yml)
[![Vulnerabilities](https://github.com/adegoodyer/binnacle/actions/workflows/vulnerabilities.yml/badge.svg)](https://github.com/adegoodyer/binnacle/actions/workflows/vulnerabilities.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/adegoodyer/binnacle)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/adegoodyer/binnacle.svg)](https://pkg.go.dev/github.com/adegoodyer/binnacle)
[![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue)](LICENSE)

binnacle is a self-hosted start page for a homelab. It shows your apps in one table, with a column for each environment (dev, testing, staging, prod), and the rest of your platform as grouped lists. Each link shows whether it is up, checked from the server, and which version is running if the software says so. **Ctrl+K** searches all of it, along with your own markdown notes, and copies the command you were looking for. Scratch pads hold the text you need for an hour or a day, and beacons the web pages you want to find again, on every device. The same search works in a terminal, as `bn`.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/dashboard-dark.png">
  <img src="docs/images/dashboard-light.png" alt="The Example Lab dashboard: a line saying that one link is down, a row of recently used links and a row of pinned ones, lists of links under headings with their versions, and a table of three apps with a button for dev, staging and prod that shows whether each is live or down and its version">
</picture>

- [A Quick Look](#a-quick-look)
- [Status](#status)
- [What It Does](#what-it-does)
- [Trying It](#trying-it)
- [Running It for Real](#running-it-for-real)
- [How It Works](#how-it-works)
- [Security](#security)
- [Contributing](#contributing)
- [Licence](#licence)

## A Quick Look
These pictures show the made-up lab from [examples/](examples/README.md), so none of the names or addresses are real.

### Finding Something
Press **Ctrl+K** on any page and type a few letters of what you want. Here `led stag` finds the staging copy of an app called ledger. Starting with `#` searches your notes and `!` your scratch pads, and Ctrl+Enter copies the command that was found without opening anything.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/search-dark.gif">
  <img src="docs/images/search-light.gif" alt="The search in use: led stag finds the staging link of an app, #undo commit finds a git command in a note and copies it, and ! drain node finds a line in a scratch pad and opens the pad there">
</picture>

### On a Phone
The same page fits a phone, and your browser can install it as an app. A pad typed on one device is there on the others.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/phone-dark.png">
  <img src="docs/images/phone-light.png" alt="Three phone screens: the dashboard with its lists, the search with the links of one app, and a scratch pad holding a checklist and two commands">
</picture>

### Checking a Change
The dashboard is a YAML file. `binnacle check` reports every mistake in it with its file and line, so a wrong name is found before it is on the page. If a broken file does get through, the running dashboard keeps the last good one and says so at the top.

<img src="docs/images/check.gif" alt="A terminal: binnacle check lists three problems with their line numbers, and after they are fixed it says ok, 5 groups and 12 entries from 2 files">

### In a Terminal
`bn` is the same search over the same links and notes, read from your own files with no server or network. Enter opens a note in your editor at the marked line, and Ctrl+C copies the command. [Searching from the Terminal](docs/terminal.md) shows how to set it up.

<img src="docs/images/bn.gif" alt="bn in a terminal: a search for undo finds the Git cheat sheet, with the matching command marked in a preview beside it, and then a search for ledger prod finds an app's links">

## Status
binnacle is young. The dashboard, the notes, the scratch pads and the terminal search are finished. The releases in bold are out, and the others follow in this order:

| Release | Adds |
| ------- | ---- |
| **v0.1** | the dashboard: apps by environment, grouped lists, status checks, the Ctrl+K search over links, an installable app that opens offline, `binnacle check` and `binnacle import homer` |
| **v0.2** | running versions, a line at the top that says what is down, a new look |
| **v0.3** | notes: a folder of markdown (such as a git repository of cheat sheets) in the search, a page for each note, every command with a copy button |
| **v0.4** | scratch pads: a few named pads for throwaway text, saved on the server so every device sees them, and found by the search |
| **v0.5** | `bn`: the same search in the terminal, with a preview of the note |
| **v0.6** | `bn --web`: open the dashboard from the terminal |
| **v0.7** | the notes and pads links are icons on every screen, or words on a wide one with `page_links: words` |
| **v0.8** | a lighter, softer dark theme, and the side menu's button at the top of the menu |
| **v0.9** | pins for the links and notes you want at the top of the page, and new lines in a pad start with a bullet |
| v0.10 (next) | beacons: web addresses saved for later, with their titles, notes and tags, in the search |
| v0.11 | `bn pad`: read and add to the pads from the terminal |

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
| scratch pads       | up to 20 named pads that save as you type. Each new line starts with a bullet, and pasted text stays as it was copied. When two devices change the same pad you see both versions and choose, and a deleted pad can be brought back. They need a folder to be kept in ([Settings](docs/self-hosting.md#settings)) |
| beacons             | save a web address from the page, the search or a phone's Share menu. binnacle fills in its title and description, and your note can hold `#tags`. Start a search with `*` to look only here |
| pins                | pin a link you opened recently, or a note, to keep it at the top of the page. Pins are kept in your browser |
| terminal search     | `bn` finds the same links and notes from the command line, opens them and copies commands ([Searching from the Terminal](docs/terminal.md)) |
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
- [Searching from the Terminal](docs/terminal.md) covers `bn`, the same search on the command line
- [examples/](examples/README.md) has the made-up lab to copy from

## How It Works
binnacle is one Go binary. `binnacle serve` reads its settings from environment variables and the dashboard from a YAML file, then serves the pages. Status checks run on the server every 30 seconds, so a browser never needs to reach your services directly. `bn` is the same binary called by a shorter name. It uses the same search code on your own files and never talks to the server. What you've opened recently, your pins and your theme stay in your browser. The only things kept on the server are your scratch pads, as plain markdown files, and your beacons, in one JSON file.

## Security
binnacle has no login of its own, because a start page is for one person or one household. Put it behind something that signs you in, such as [Authentik](https://goauthentik.io/), [oauth2-proxy](https://oauth2-proxy.github.io/oauth2-proxy/) or a VPN, and don't publish it to the internet without one. Every response carries a strict Content Security Policy (no outside scripts, styles or images) and the usual security headers. When you save a beacon the server asks its page for a title, and it refuses to connect to anything that isn't on the internet. The logs record the route and the status, never what you searched for or your address.

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Contributing
Ideas, bug reports and pull requests are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md), and [DEVELOPMENT.md](DEVELOPMENT.md) for how to build and test it.

## Licence
[MIT](LICENSE).
