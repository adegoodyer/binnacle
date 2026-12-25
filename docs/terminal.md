# Searching from the Terminal
This page is for anyone who wants binnacle's search without leaving the terminal. By the end you'll have `bn` finding your links and notes, opening them and copying commands from them.

`bn` is the same program as the binnacle server, called by a shorter name. It reads your dashboard's config and your folders of notes straight from your machine, so it needs no server and works without a network. It finds the same things in the same order as Ctrl+K in the browser, because both use the same search code. Scratch pads are kept on the server, so `bn` doesn't search them.

This recording shows `bn` finding a command in the example lab's notes, stepping to its next match, changing tab and then finding a link:

<img src="images/bn.gif" alt="bn in a terminal: a search for undo finds the Git cheat sheet, with the matching command marked in a preview beside it, and then a search for ledger prod finds an app's links">

## Installing It
The Linux packages from the [releases page](https://github.com/adegoodyer/binnacle/releases) install both `binnacle` and `bn`. From a `.tar.gz`, put `binnacle` in a folder on your `PATH` and make the short name yourself, for example:

```bash
ln -s binnacle ~/.local/bin/bn
```

`binnacle search` does the same as `bn`, if you'd rather not have the second name.

## Telling It Where to Look
`bn` reads `~/.config/binnacle/cli.yaml`. This one names a dashboard's config and one folder of notes:

```yaml
config: ~/homelab/binnacle.yaml
refs:
  - name: notes
    path: ~/notes
    pages: "cheatsheet-*.md"
web: https://binnacle.example.internal
editor: code {root} --goto {path}:{line}
```

| Field | What it does |
| ----- | ------------ |
| `config` | the dashboard's config file, for its links. Leave it out to search only notes |
| `refs` | folders of markdown files, each with a `name` and a `path`. Use the same `name` as in the dashboard's config |
| `refs[].pages` | which files are listed on the first tab, as a pattern. Every file is still searched on the second. Leave it out to list them all |
| `web` | the address of your dashboard in a browser, which `bn --web` opens |
| `editor` | the command that opens a note. `{path}` is the file, `{line}` the line and `{root}` the folder of notes. Leave it out to use VS Code when it's installed, or else `$VISUAL` or `$EDITOR` |
| `theme` | colours for code, as the name of a [Chroma style](https://xyproto.github.io/splash/docs/). Leave it out to use your terminal's own colours |

A path can start with `~/`. One that starts with neither `~/` nor `/` is relative to the folder `cli.yaml` is in. If a file or folder isn't there, `bn` says so at the bottom of the screen and searches the rest.

## Searching
Type `bn` to browse, or `bn` and some words to start with a search. The words match exactly, in any order, and all of them must appear.

| Command | What it does |
| ------- | ------------ |
| `bn` | opens on your pages of notes and your links, with the ones you used last at the top |
| `bn rollout undo` | opens with that search typed |
| `bn git` | opens that page in your editor straight away, when only one page has the word in its name |
| `bn -a rollout` | opens on the second tab, which has every section of every note |
| `bn --web` or `bn -w` | opens your dashboard in the browser |

Some characters change what a word does, as they do in the browser:

| Type | To find |
| ---- | ------- |
| `'gst` | the letters in that order, with anything between them |
| `!prod` | only what doesn't have the word |
| `# undo` | notes only |
| `@ graphs` | links only |

## Keys

| Key | What it does |
| --- | ------------ |
| Tab, Shift+Tab | the next or previous matching line, then the next or previous result |
| Up, Down | the previous or next result |
| Enter | opens the note at the marked line, or the link in your browser |
| Ctrl+C | copies the marked command without its comment, or the link's address |
| Ctrl+Left, Ctrl+Right | changes tab and keeps the search |
| Shift+Up, Shift+Down | scrolls the preview |
| Esc | quits |

Over SSH, copying asks your terminal to put the text on the clipboard of the machine you're sitting at. Most terminals allow that, but some need it switched on, often under the name OSC 52. Inside tmux it needs `set -g set-clipboard on`.

## What It Remembers
`bn` counts what you open and copy so that the things you use most come first. The counts stay on your machine in `~/.local/state/binnacle/usage.json`, separate from the browser's. Delete that file to start again.

## Settings from the Environment

| Variable | What it changes |
| -------- | --------------- |
| `BINNACLE_CLI_CONFIG` | the path of `cli.yaml` |
| `BINNACLE_THEME` | the `theme`, for this run |
| `XDG_CONFIG_HOME`, `XDG_STATE_HOME` | the folders used in place of `~/.config` and `~/.local/state` |
