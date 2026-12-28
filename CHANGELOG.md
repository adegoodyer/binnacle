# Changelog

## [Unreleased]

### Added
- **beacons**: a page of web addresses saved for later, at `/beacons` and behind the new button in the top bar. Paste an address, with a note and `#tags` if you like, and binnacle fills in the page's title and description. The newest are first and a tag shows only its own. Each can be edited, and a deleted one can be brought back
- beacons in the search: after the pads, or alone after `*`. Type or paste a web address there and Enter saves it, on any page
- with binnacle installed on Android, it is in the Share menu, so a page can be saved from any app
- **Settings > Data** exports and imports beacons, or deletes them all
- `BINNACLE_FETCH_TITLES`: `false` saves beacons without asking their pages for a title. The request goes from the server, once, and only to addresses on the internet

### Changed
- whether everything is up is a button at the right of the top bar, in place of the line at the top of the dashboard. It says "All up", or how many links are down, and it is on every page. Click it for the links that are down with the reason for each, when the last check was and how often the links are checked. It says "Not updating" while the page can't reach Binnacle, as the last answer may be old
- on a phone, with notes and pads, the top bar has the logo without the title

### Upgrading
Beacons are kept in `BINNACLE_DATA_DIR`, beside the pads, so there is nothing to set up if you have pads. If your cluster uses NetworkPolicies, let the pod out to the internet on ports 80 and 443 for the titles, or set `BINNACLE_FETCH_TITLES` to `false`.

## [0.9.0] - 2026-12-28
Keep the links and notes you need at the top of the page with pins, and write lists in a pad without typing the bullets. A dashboard config and a `cli.yaml` written for 0.8 work unchanged.

### Added
- pin a link in the recently used row to keep it in a Pinned row below: point at it and its icon turns into a pin to click, and on a touch screen the pin is beside the name. The pin is on that link only, such as the dev copy of an app. Notes can be pinned from their list, which has a Pinned row at the top. Pins are kept in the browser, so each device has its own
- a new line in a pad starts with a bullet, as does the first line of an empty pad. A checklist or a numbered list carries on as it is. Pasted text goes in as it was copied. Press Enter on an empty bullet or Backspace after one to take it away, or Shift+Enter for a new line without one

### Upgrading
Change the image tag to `0.9`, or install the new package. There is nothing to change in your config, and the pads you have stay as they are.

## [0.8.0] - 2026-12-26
The dark theme is lighter and softer, and the button for the side menu is on the menu itself. A dashboard config and a `cli.yaml` written for 0.7 work unchanged.

### Changed
- the dark theme has a lighter, softer grey background. The light theme and the accent colours are the same
- the button that hides the side menu is at the top of the menu, where it was in the top bar. With the menu hidden, the button stays at the left edge of the page

### Upgrading
Change the image tag to `0.8`, or install the new package. There is nothing to change in your config.

## [0.7.0] - 2026-12-26
The links to your notes and pads look the same on every screen. A dashboard config and a `cli.yaml` written for 0.6 work unchanged.

### Added
- `page_links` in the config: set it to `words` to have the top bar name the notes and the pads on a wide screen, as 0.4 to 0.6 did

### Changed
- the top bar links to the notes and the pads with icons on every screen, where a wide one used words

### Upgrading
Change the image tag to `0.7`, or install the new package. To keep the words on a wide screen, add `page_links: words` to your config once 0.7 is running, because 0.6 refuses a setting it doesn't know. If you go back to 0.6 later, take `page_links` out first. If `bn` reads the same config, update it before you add the setting too.

## [0.6.0] - 2026-12-25
Open your dashboard from the terminal with `bn --web`. A dashboard config and a `cli.yaml` written for 0.5 work unchanged.

### Added
- `bn --web`, or `bn -w`, opens your dashboard in the browser. Give its address as `web:` in `cli.yaml`

### Changed
- web addresses with an IP address or a one-word host, such as `http://192.168.1.10`, are links in notes
- more languages and more parts of a line are coloured in code blocks

### Fixed
- a mistyped option is named, where `bn` and `binnacle` stopped without saying anything

### Upgrading
Change the image tag to `0.6`, or install the new package. Update `bn` before you add `web:` to `cli.yaml`, because `bn` 0.5 refuses a setting it doesn't know.

## [0.5.0] - 2026-12-25
The search, in your terminal. `bn` finds the same links and notes as Ctrl+K, from your own files. A config written for 0.4 works unchanged.

### Added
- **`bn`, the terminal search**: it needs no server or network, because it reads your dashboard's config and your notes from your machine. A preview shows the note with the matching line marked, and Tab steps through the other matches. Enter opens the note in your editor at that line, or a link in your browser, and Ctrl+C copies the command or the address
- two tabs in `bn`: your pages of notes, each searched as a whole, and every section of every note in the browser's order
- `bn git` opens the page about git straight away, when it is the only page with that word in its name
- `binnacle search`, which is the same as `bn`
- a guide, [Searching from the Terminal](https://github.com/adegoodyer/binnacle/blob/v0.5.0/docs/terminal.md), and an example `cli.yaml`

### Changed
- a search with no prefix shows its notes in the same order as one that starts with `#`
- a heading that has every word you typed now selects the first command under it, ahead of a sentence that has the words too

### Fixed
- a double click on Create no longer asks for the new pad twice, which showed that the name was taken

### Upgrading
Change the image tag to `0.5`, or install the new package. The server needs nothing else.

To use `bn`, install a package or the archive on the machine whose terminal you use, then write `~/.config/binnacle/cli.yaml` as the guide shows. The Linux packages install the `bn` command. With the archive, link it yourself: `ln -s binnacle bn`. `bn` doesn't search scratch pads, because they are on the server.

## [0.4.0] - 2026-12-25
Scratch pads: a place for the text you need for an hour or a day, on every device and in the search. A config written for 0.3 works unchanged.

### Added
- **scratch pads**: up to 20 named pads for throwaway text, saved on the server so every device sees them. A pad saves as you type and keeps unsaved text in the browser until the server has it. When two devices change the same pad, you see both versions and choose. A deleted pad can be brought back with Undo for a few seconds, and stays in the server's trash for 30 days
- **pads in the search**: Ctrl+K finds pads by name and by the lines inside them, after the links and notes. `!` on its own lists them all, and `! word` searches only the pads. Enter opens the pad at the line found and Ctrl+Enter copies the line
- **export and import of pads**: Settings saves every pad in a zip of markdown files, and adds the pads in such a zip without ever replacing one of yours. It can also delete all the pads for good
- `BINNACLE_DATA_DIR`: the folder the pads are kept in. There are no pads without it. The Docker Compose and Kubernetes examples set it, with a volume for the pads

### Changed
- on a wide screen the top bar links to the notes and the pads with words, just before the search. A tablet and a phone keep the icons, and their side menu is closed until you open it. A phone's menu now has the sections and tags too
- when the config has one folder of notes, binnacle calls them by that folder's `name`. With more than one it says "Notes"
- on a phone, the code in notes and in a pad's preview wraps, so long commands and comments can be read without scrolling sideways. Drawings made of box characters still scroll, because wrapping would break them. The copy buttons no longer cover the text

### Fixed
- putting the side menu away no longer hides the status dots and the "1 of 2" hints in the search results. The dots are also centred in their rows
- Settings no longer scrolls sideways on a very narrow phone
- the Kubernetes example stays up when its notes can't be fetched. git-sync used to stop, which took the whole pod out of the Service. If you copied the example, add `--max-failures=-1` to git-sync's arguments

### Upgrading
Change the image tag to `0.4`, or install the new package. Everything works as before, and there are no pads until you give binnacle a folder for them:

- **Docker Compose:** set `BINNACLE_DATA_DIR: /var/lib/binnacle` and mount a named volume at that path, as the [example](https://github.com/adegoodyer/binnacle/blob/v0.4.0/examples/compose.yaml) does
- **Kubernetes:** add a volume and the `Recreate` strategy, as the [example](https://github.com/adegoodyer/binnacle/blob/v0.4.0/examples/kubernetes/deployment.yaml) does. Run one copy, because only one may use the folder. If the change is refused with `spec.strategy.rollingUpdate: Forbidden`, clear the old setting once and apply it again: `kubectl -n binnacle patch deployment binnacle --type=merge -p '{"spec":{"strategy":{"type":"Recreate","rollingUpdate":null}}}'`
- **A package or binary:** set `BINNACLE_DATA_DIR` to a folder that the user running binnacle can write to

Everyone who can open your dashboard can read and change the pads, so keep passwords and keys out of them.

## [0.3.0] - 2026-12-24
Your notes, beside your links. Give binnacle a folder of markdown and Ctrl+K searches it, down to the command you want to copy. A config written for 0.2 works unchanged.

### Added
- **notes in the search**: Ctrl+K finds your notes as well as your links, from the markdown folders in `sources.refs`. Each result shows its best line; Tab steps through the others, Enter opens the note at that line and Ctrl+Enter copies the command. Start with `#` to search only the notes
- **a page for every note**: `/refs`, and the book button at the top, lists the files that match `pages`. A note's page has its contents at the side, coloured code, an edit link and the commit it came from
- **copy buttons**: every command in a shell block copies on its own, without its trailing comment. A command that runs over several lines is copied whole, as is a block in any other language, and a line with one `code span` copies the span
- pictures beside your notes are shown, and links between notes open the other note's page. A picture on another site becomes a link to it, so a page never loads anything from elsewhere
- Settings shows each notes folder: its files, commit and when it last changed
- metrics for the notes: `binnacle_refs_files` and `binnacle_refs_indexed_timestamp_seconds`
- pages, scripts, styles and SVG icons are sent compressed (gzip) to browsers that accept it, with nothing to set up in your proxy

### Changed
- the dark theme has more depth: the page, panels, headings, top bar and buttons each have their own shade, with firmer lines and brighter text

### Fixed
- Enter pressed before the search results have arrived waits for them. It used to do nothing, or open a result of the previous query
- the Kubernetes example's git-sync container never fetched anything, because git refuses a folder that another user owns. It now uses a folder of its own
- a search request over 64 KB is refused with a message that says so. It used to say the request was not valid JSON

### Upgrading
Change the image tag to `0.3`, or install the new package. To add notes, put a folder of markdown where binnacle can read it and name it under `sources.refs`; the [configuration guide](https://github.com/adegoodyer/binnacle/blob/v0.3.0/docs/configuration.md#notes) shows how.

If your 0.2 config already has `sources.refs`, which 0.2 accepted and ignored, those notes become searchable as soon as you upgrade. Everyone who can open your dashboard can read them.

## [0.2.0] - 2026-12-24
Running versions on the dashboard, a line that says what is down and a new look. A config written for 0.1 works unchanged.

### Added
- **running versions**: give an entry a `version:` address that answers with JSON, and its version shows beside the link, or on each environment's button. When the version isn't in `release` or `version`, `field` says where it is, such as `data.version`. The configuration guide lists the addresses for Argo CD, Grafana, Prometheus, Vault and others
- **what is down, first**: a line at the top of the dashboard says whether everything is up, or names what is down with a link that shows only that
- **links under an entry's name**: an entry in a list shows its `links`, which only the search found before
- a button beside the title hides the side menu, and the browser remembers. The menu marks the section you are reading
- `subtitle` in the config: a short line under the title. `binnacle import homer` fills it from Homer's
- status dots pulse, slowly when up and fast when down. They stay still on a device set to reduce motion

### Changed
- an environment's button says "Live", "Down" or "Checking" instead of "Open", and gives the reason when it is down, such as "HTTP 503"
- the look has more depth: panels with headings and shadows, icons on plates, environments as buttons, and a light theme whose bar, page and panels each have their own shade
- the search field is at the right of the top bar
- on a tablet or in a narrow window each app is a block with its environments side by side, where the table's columns were squashed before. On a phone, a row's links take less room

### Fixed
- icons drawn only in dark colours, such as Memos and Ollama, can be seen in the dark theme

### Upgrading
Change the image tag to `0.2`, or install the new package. If you go back to 0.1 later, first take `subtitle` and `version` out of your config, because 0.1 refuses settings it doesn't know.

## [0.1.0] - 2026-12-23
The first release: the dashboard, its status checks and its search.

### Added
- binnacle installs as an app and opens without a connection: a service worker keeps the pages you've read lately and shows the kept copy when there is no network, the server answers with an error or nothing comes in 3 seconds. It never keeps a sign-in page, a search or a status. An "Offline" mark shows in the top bar, and the statuses are fetched again when the connection is back
- `BINNACLE_SW_OFF`: serves a service worker that removes itself and everything it kept, should one misbehave
- pages of their own for not found, server errors and offline, and `/privacy`, which says what is kept and where; `privacy:` in the config adds your deployment's own paragraphs
- Settings > About names the config's files
- `binnacle import homer <config.yml>`: writes the same dashboard as a binnacle config - groups, items as entries, the top links as a "Links" group, each item's tag as a tag and its keywords as keywords, its subtitle as the description and a dashboard-icons logo as the built-in icon - listing on stderr everything it leaves out, and always passing `binnacle check`
- `keywords:` on an entry: words the palette finds it by, never shown on the page
- the search palette: Ctrl+K, or `/` outside a text field, opens it on any page, as does the search field in the top bar. Results update as you type and are grouped by kind; Enter opens the selected one where Settings says links open and Ctrl+Enter in a new tab; `@` narrows to links; an empty query lists the links you opened last. A query whose first word is an entry's key offers that site's own search - Tab, or choose the row - and with `search.web` set the web search is offered too, and is what Enter opens when nothing matched
- search: `POST /search` finds the dashboard's links with qr's rules - each word anywhere, in any order, all required; `'word` fuzzy, `!word` excluded, `^word` and `word$` anchored - ranked by where the words match and by this device's usage, which halves every week; `binnacle_search_duration_seconds`
- Settings: Clear usage history, which empties the recently used row and stops search ranking by it
- status checks: a dot for each checked link (`check.hosts` or an explicit `check:`), from a GET that follows no redirect, sends no cookie, reads at most 4 KB and times out after `check.timeout`, eight at once and spread across `check.interval`; the tooltip gives the answer and when; the open page refreshes them with htmx while its tab is visible; `binnacle_status_*` metrics
- the dashboard: a sidebar with the status counts, the sections and the tags; each group's apps as a table with a column per environment and their other entries as a list, in up to three columns; tag and status filters in the URL; a recently used row; arrow keys between rows, `1`-`9` to open an environment and Enter the first; a phone layout with every control at least 44px tall
- icons: about 200 built-in homelab icons from dashboard-icons, with dark versions, matched by each entry's name; `icons_dir` for your own; `icon:` to pick one or a plain glyph; a link or document glyph when nothing matches - all served by binnacle, with a sandbox policy so an icon can't run anything
- `binnacle icons`: lists the built-in icons' names
- `/licences`: the fonts and icons binnacle includes and their licences, linked from Settings and the footer
- the look: neutral surfaces, one accent colour, the footer at the bottom of the window, self-hosted fonts, built with Tailwind and esbuild by `cmd/build` into fingerprinted files that browsers keep for a year
- Settings: theme (system, light or dark), text size, font (sans, serif or hyperlegible) and whether links to other sites open in a new tab (the default) or this one - kept in the browser, applied before the page first paints
- `examples/`: a made-up homelab to try binnacle with and copy - a commented config with an include, cheat sheets for the notes feature, Docker Compose and Kubernetes (with git-sync); the tests load it too
- `BINNACLE_CONFIG`: `binnacle serve` needs a config that loads, then reloads it whenever it changes - a change that doesn't load keeps the last good config, with a banner on the page and `binnacle_config_valid` at 0
- `binnacle check`: checks a config and the files it includes against the JSON Schema (`schema/binnacle.schema.json`) and the rules a schema can't express, and prints every problem with its file and line
- `binnacle serve`: the server's skeleton - `/healthz`, `/readyz`, `/version` and `/metrics`, a strict Content Security Policy and security headers on every response, logs that record the route and status but nothing you typed, and a clean shutdown on `SIGTERM`
- `binnacle version`: the release and commit
- `BINNACLE_VERSION_FILE`: take the release and commit from a file a deploy tool writes, served on `/version` and `/version.json`
- the container image, built from the `Dockerfile` on distroless, running as a non-root user
- the README, security policy, contributing and development guides, issue forms and Renovate settings
- CI on every push and pull request (lint, tests, the docs check and gitleaks over every commit) and a daily govulncheck
- releases from a `v*` tag: tarballs and Linux packages (the packages also install `bn`) with attested checksums, and a signed multi-arch image on `ghcr.io`
