# Configuration
This guide explains the file that describes your dashboard: every field, what it does and the rules it follows. It is for anyone running binnacle, the self-hosted start page in this repository. By the end you'll be able to write a config from nothing, check it, and turn an existing Homer dashboard into one. Installing binnacle is covered in [Self-Hosting](self-hosting.md).

- [A First Config](#a-first-config)
- [Checking It](#checking-it)
- [The Top of the File](#the-top-of-the-file)
- [Groups](#groups)
- [Entries](#entries)
- [An App With Environments](#an-app-with-environments)
- [Icons](#icons)
- [Status Checks](#status-checks)
- [Search](#search)
- [Splitting It Into Files](#splitting-it-into-files)
- [Moving From Homer](#moving-from-homer)
- [What a Problem Looks Like](#what-a-problem-looks-like)

## A First Config
The dashboard is one [YAML](https://yaml.org) file. This one is complete: a group called Storage with two links in it.

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/adegoodyer/binnacle/master/schema/binnacle.schema.json
title: Example Lab
groups:
  - name: Storage
    entries:
      - name: TrueNAS
        description: The NAS
        url: https://nas.example.internal
      - name: Backups
        url: https://backups.example.internal
```

The first line is a comment that editors understand. VS Code with the YAML extension uses it to complete fields as you type and underline mistakes. TrueNAS gets its own logo without being asked, because binnacle has a built-in icon of that name.

binnacle reads the file named by the `BINNACLE_CONFIG` setting and reads it again whenever it changes, so an edit shows without a restart. If a change doesn't load, the page keeps the last good version and shows a banner with the first problem.

For a longer example with every feature in use, see [examples/config/](../examples/config/binnacle.yaml).

## Checking It
`binnacle check` reads a config and every file it includes, and prints each problem with its file and line:

```bash
binnacle check binnacle.yaml
```

It prints `ok` with the number of groups and entries when the config is good. It exits with 1 when there is a problem, so it can guard a git repository in CI. A field binnacle doesn't know is a problem too, because a misspelt field would otherwise be ignored without a word.

## The Top of the File
These fields sit at the top level. All are optional.

| Field | What it does |
| ----- | ------------ |
| `title` | the name in the top bar, the browser tab and the installed app. Without it the page is called "binnacle" |
| `subtitle` | a short line under the title at the top of every page, such as what the dashboard is for |
| `page_links` | how the top bar links to your notes and pads. `icons`, the default, shows an icon for each on every screen. `words` shows their names on a screen at least 1200 pixels wide, and icons on a narrower one |
| `footer` | a line at the bottom of every page |
| `privacy` | text added to the `/privacy` page about your deployment, such as how long logs are kept. A blank line starts a new paragraph |
| `icons_dir` | a folder of your own icons, relative to this file ([Icons](#icons)) |
| `envs` | named sets of environments ([An App With Environments](#an-app-with-environments)) |
| `check` | which links are checked, and how often ([Status Checks](#status-checks)) |
| `search` | `search.web` is a web search used when nothing on the dashboard matches ([Search](#search)) |
| `sources` | `sources.refs` lists folders of markdown notes. They are searched along with your links and each has a page ([Notes](#notes)) |
| `include` | more files that hold groups ([Splitting It Into Files](#splitting-it-into-files)) |
| `groups` | the dashboard itself |

## Groups
A group is a section of the page with a heading. It has a `name`, its `entries` and optionally an `icon` shown beside the heading. Groups appear in the order they are written, and the sidebar lists them.

Entries that have environments are shown as a table at the top of their group. The rest are shown as a list.

## Entries
An entry is a link, or an app with a link for each environment. Only `name` and `url` are required.

| Field | What it does |
| ----- | ------------ |
| `name` | what the page shows and the search finds. Every name must be different, ignoring case and punctuation |
| `url` | where it goes: an `http` or `https` address |
| `description` | a few words beside the name, searched too |
| `icon` | an icon to use when the name doesn't find the right one ([Icons](#icons)) |
| `tags` | words listed in the sidebar; choosing one shows only the entries that have it. Lower case letters, digits and hyphens |
| `keywords` | words the search finds the entry by, never shown on the page |
| `keys` | short names for the search. An app's first key is shown beside its name. Every key must be different |
| `search` | the site's own search address, with `{q}` where the words go. It needs a key ([Search](#search)) |
| `version` | an address that answers with the running version as JSON, shown on each environment's button, or beside a single link's dot ([Versions](#versions)) |
| `check` | the address to check instead of the link, or `false` for no check ([Status Checks](#status-checks)) |
| `envs`, `override`, `rows`, `links` | for an app with environments, next |

## An App With Environments
An app that runs in several places, such as dev, staging and prod, is one row with a column for each. First name the environments, then use `{env}` where the address differs:

```yaml
title: Example Lab
envs:
  standard: [dev, staging, prod]
groups:
  - name: Apps
    entries:
      - name: ledger
        description: Household accounts
        envs: standard
        url: https://ledger.{env}.example.internal
        override: { prod: https://ledger.example.com }
        rows:
          admin: https://ledger.{env}.example.internal/admin
        links:
          repo: https://git.example.com/lab/ledger
      - name: garden
        envs: [prod]
        url: https://garden.example.internal
```

This makes a table with the columns dev, staging and prod. ledger has a link in each, and garden has a dash under dev and staging because it only runs in prod.

- **`envs`** on an entry is the name of a set, or a list of its own. The columns come in the order the set lists them
- **`override`** gives the full address for an environment that doesn't follow the pattern
- **`rows`** adds another link under the main one in every environment. The name is yours to choose, such as `admin` or `database`, except `open`, which is the main link
- **`links`** are for things that aren't tied to an environment, such as a repository or a runbook. An app shows them in the last column of the table, and any other entry under its name

## Icons
binnacle serves every icon itself, so the page never loads one from another site. It looks for an entry's icon in this order:

1. the `icon:` field, when there is one
2. a file in `icons_dir` with the entry's name: `ledger.svg` for ledger
3. a built-in icon with the entry's name: "Argo CD" finds `argo-cd`
4. a plain link symbol, or a document symbol when the address ends in `.md`, `.pdf` or `.txt`

About 200 homelab icons from [dashboard-icons](https://github.com/homarr-labs/dashboard-icons) are built in. `binnacle icons` lists their names and `binnacle icons graf` lists the ones containing "graf".

`icon:` takes a built-in name, a file name from `icons_dir`, or `link` or `doc` for a plain symbol. Your own icons can be `.svg`, `.png`, `.webp` or `.ico`, up to 256 KB each. For an icon that is hard to see on a dark background, add a second file ending in `-light`: `ledger-light.svg` is used in the dark theme.

The folder is relative to the config file, and binnacle notices a new icon the next time the config changes.

## Status Checks
binnacle can ask each site whether it is up and show the answer as a dot: green for up, red with the word "down" for not, and hollow grey until the first answer. The dot pulses, slowly when up and fast when down, unless your device asks for reduced motion. The server does the asking, so your browser doesn't need to reach the site. An entry has a dot when either of these is true:

- its address matches one of the patterns in `check.hosts`
- it has a `check:` address of its own, which may use `{env}`

```yaml
title: Example Lab
check:
  hosts: ["*.example.internal"]
  interval: 30s
  timeout: 3s
groups:
  - name: Platform
    entries:
      - name: Grafana
        url: https://grafana.example.internal
      - name: Wiki
        url: https://wiki.example.com
        check: http://wiki.apps.svc/healthz
      - name: Printer
        url: http://printer.example.internal
        check: false
```

Grafana is checked because its host matches, Wiki through its own health address, and Printer not at all. `interval` is how often (30 seconds by default, 5 at least) and `timeout` is how long to wait (3 seconds by default). Both are written like `30s` or `1m`.

A check is a plain GET request. It sends no cookies, doesn't follow redirects and reads at most 4 KB. What counts as up depends on which kind it is:

| The entry is checked by | Up means |
| ----------------------- | -------- |
| `check.hosts` | any 2xx or 3xx answer, because a redirect to a login page still means the site answered |
| its own `check:` | a 2xx answer only, so point it at a health address |

**A site behind a login proxy needs its own `check:`.** The proxy answers every request with a redirect to its login page, even when the app behind it is down, so the public address always looks up. Give binnacle the app's own address instead, such as a Kubernetes Service: `http://<service>.<namespace>.svc/healthz`.

### Versions
binnacle can show which version of something is running. Give its entry a `version:` address that answers with JSON, holding the version in `release` or `version`:

```yaml
title: Example Lab
groups:
  - name: Apps
    entries:
      - name: Grafana
        url: https://grafana.example.internal
        version: https://grafana.example.internal/api/health
      - name: ledger
        envs: [staging, prod]
        url: https://ledger.{env}.example.internal
        check: http://web.ledger-{env}.svc/healthz
        version: http://web.ledger-{env}.svc/version.json
```

A single link shows its version beside the dot. An app with environments shows one under "Live" on each environment's button.

If the version is somewhere else in the answer, name its `field`, with a dot between the names. Prometheus answers `{"status": "success", "data": {"version": "3.17.0"}}`, so its field is `data.version`:

```yaml
title: Example Lab
groups:
  - name: Observability
    entries:
      - name: Prometheus
        url: https://prometheus.example.internal
        version:
          url: https://prometheus.example.internal/api/v1/status/buildinfo
          field: data.version
```

These addresses work without signing in on a standard install. binnacle sends no password or token, so software that asks for one can't show its version:

| Software | Address | Field |
| -------- | ------- | ----- |
| Alertmanager | `/api/v2/status` | `versionInfo.version` |
| Argo CD | `/api/version` | not needed |
| Grafana | `/api/health` | not needed |
| Jellyfin | `/System/Info/Public` | not needed |
| Loki | `/loki/api/v1/status/buildinfo` | not needed |
| Prometheus and Thanos Query | `/api/v1/status/buildinfo` | `data.version` |
| Tempo | `/api/status/buildinfo` | not needed |
| Vault | `/v1/sys/health?standbyok=true` | not needed |

- capital letters don't matter in a field's name
- an image tag such as `sha-fd0562f9` is shown without its `sha-`, and a full commit hash by its first eight characters
- the version is read as often as the status, without following redirects, and up to 64 KB of the answer
- nothing is shown when it can't be read, or while the link is down, because the last version read may no longer be the one that runs. An environment's button gives the reason instead, such as `HTTP 503`

## Notes
binnacle can search a folder of markdown files beside your links: cheat sheets, runbooks or any notes you keep. It reads the files and never changes them.

```yaml
title: Example Lab
sources:
  refs:
    - name: notes
      path: /data/refs/notes
      pages: "cheatsheet-*.md"
      edit: https://git.example.com/lab/notes/src/branch/main/{path}
```

| Field | What it does |
| ----- | ------------ |
| `name` | a short name for the folder, in lower-case letters, digits and dashes. It is part of each note's address, and when this is the only folder it is also what the page calls your notes: `quick-ref` shows as "Quick-ref" |
| `path` | the folder, as binnacle sees it. In a container that is the path inside the container |
| `pages` | which files the list at `/refs` shows, such as `cheatsheet-*.md`. The other files are still searched and still have a page |
| `edit` | the address for editing a file, with `{path}` where its path goes. It adds an edit link to each note |

Every markdown file in the folder has a page at `/refs/<name>/<file>`, with a copy button on each command. Pictures kept in the folder show on the page. One on another site becomes a link, because binnacle loads nothing from elsewhere.

binnacle notices when a file changes, with no restart. To keep the folder in step with a git repository, run something beside binnacle that fetches it: the [Kubernetes example](../examples/kubernetes/deployment.yaml) uses git-sync. Settings shows how many files were read and when they last changed.

Everyone who can open your dashboard can read every note in the folder, so keep passwords and keys out of it. [Search](#search) explains how to find a note and copy from it.

## Search
Ctrl+K, or `/` outside a text field, opens the search on any page. It follows the rules of [fzf](https://github.com/junegunn/fzf)'s exact mode:

| You type | It finds |
| -------- | -------- |
| `led stag adm` | links with all three, anywhere and in any order: "ledger · staging · admin" |
| `'ldgr` | a loose match: those letters in that order, with anything between |
| `ledger !prod` | ledger's links, leaving out any with "prod" |
| `^gra` | something that starts with "gra" |
| `page$` | something that ends with "page" |
| `@argo` | links only |
| `#git undo` | notes only, by their headings and every line under them |
| `! shopping` | pads only, by their names and every line in them. The space matters: `!shopping` leaves out anything with that word. `!` on its own lists every pad |

It looks at names, descriptions, keys, keywords, tags, environments and host names. What you open often and recently comes first. That history stays in your browser, and Settings can clear it.

With notes set up, a search with no prefix shows the links first and up to six notes after them. A note's result shows its best line. Tab steps through the other lines that match, Enter opens the note at the line shown and Ctrl+Enter copies its command.

Up to three [pads](self-hosting.md#settings) come after the notes, when binnacle has a folder to keep them in. They work in the same way as notes, except that Enter opens the pad with the caret at the end of the line shown.

An entry can also hand a search to its own site. Give it a key and a `search:` address, and typing the key, a space and some words offers "Search Argo CD for …":

```yaml
title: Example Lab
search:
  web: https://duckduckgo.com/?q={q}
groups:
  - name: Platform
    entries:
      - name: Argo CD
        url: https://argocd.example.internal
        keys: [argo]
        search: https://argocd.example.internal/applications?search={q}
```

Here `argo ledger` and Tab searches Argo CD for "ledger". `search.web` adds a web search under the results, and Enter opens it when nothing on the dashboard matches. Without it, nothing you type leaves binnacle.

## Splitting It Into Files
`include` names more files, relative to the main one. They hold `groups` and nothing else, and can't include others:

```yaml
include:
  - apps.yaml
```

The main file's groups come first, then each included file's in order. A group named in two files is shown as one. This is useful when a script writes some of the entries, because it can have a file of its own.

## Moving From Homer
[Homer](https://github.com/bastienwirtz/homer) is another start page. `binnacle import homer` reads its `config.yml` and writes the same dashboard as a binnacle config:

```bash
binnacle import homer config.yml > binnacle.yaml
binnacle check binnacle.yaml
```

Homer's title and subtitle are kept. Its groups become groups, its items entries and its top links a group called "Links". An item's `tag` becomes a tag, its `keywords` keywords and its `subtitle` the description. A logo from dashboard-icons becomes the built-in icon.

Everything it can't bring is listed as it runs: the theme, colours, message and Font Awesome icons have no equivalent. A logo from another site is noted beside its entry, for you to download into `icons_dir`. Try it on [examples/homer/config.yml](../examples/homer/config.yml).

## What a Problem Looks Like
Each problem names the file and line. These are the common ones and what to do about them:

| The message says | It means |
| ---------------- | -------- |
| `additional properties … not allowed` | binnacle has no such field. It is misspelt or in the wrong place. Compare it with the tables above |
| `the name is already used at` | two entries have the same name. Add something to one: "Grafana (Lab)" |
| `the key … is already used at` | two entries share a key. Change one |
| `no environment set … under envs` | `envs:` names a set that isn't at the top of the file |
| `uses {env} but has no envs` | the address has `{env}` in it but the entry has no `envs:` |
| `isn't an http or https URL` | the address is incomplete, or of a kind binnacle doesn't link to |
| `icon … isn't a built-in icon or a file in icons_dir` | look for the name with `binnacle icons`, or add the file |
