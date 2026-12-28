// The search palette: Ctrl+K (or Cmd+K), or "/" outside a text field, opens it from any page; Escape closes it.
// What is typed goes to POST /search at most once per 80 ms pause; the results come back grouped by kind. Enter opens
// the selected result where Settings says links open, and Ctrl+Enter always in a new tab. Tab hands the query to an
// entry's own search when its first word is that entry's key ("argo hub" + Tab is "Search Argo CD for hub"), and
// otherwise moves to the next result. A web address can be saved as a beacon. With search.web set, the web search is offered too, and is what Enter opens
// when nothing else matched. A note's or a pad's result has the lines that matched: Tab steps through them, Enter opens it
// at the one shown and Ctrl+Enter copies that line or its command.

import { refreshBeacons, saveBeacon } from "./beacons";
import { copy, say } from "./copy";
import { recordRid, renderRows, usageForSearch } from "./dashboard";
import { opensInNewTab } from "./settings";

type Icon = { Src?: string; Dark?: string; Glyph?: string };
type Line = { line: number; text: string; copy: string };
type Result = { rid: string; kind: string; label: string[]; url: string; where: string; icon: Icon; state?: string; lines?: Line[]; best?: number };
type Handoff = { rid: string; name: string; icon: Icon; template: string; rest: string };
type Response = { results: Result[]; handoff?: Handoff; web?: string; note?: string; error?: string };

// a row of the palette: what it shows and what Enter does with it
type Row = { id: string; rid?: string; url: string; build: (el: HTMLElement) => void; note?: NoteRow; act?: () => void };

// a note's or a pad's row: its matching lines, the one shown, and how to show another
type NoteRow = { lines: Line[]; at: number; show: () => void };

const PAUSE = 80;

let dialog: HTMLDialogElement;
let input: HTMLInputElement;
let list: HTMLElement;
let note: HTMLElement;
let tokenEl: HTMLElement;

let rows: Row[] = [];
let selected = 0;
let candidate: Handoff | undefined; // offered by the last answer: Tab takes it
let token: Handoff | undefined; // taken: the input holds only the rest of the query
let tokenKey = ""; // the key it was taken with, which Backspace puts back
let timer = 0;
let seq = 0;
let inflight: AbortController | undefined;
let waiting = false; // what is typed has no answer yet, so the rows are for an older query

export function initPalette(): void {
  const d = document.getElementById("palette");
  if (!(d instanceof HTMLDialogElement)) {
    return;
  }
  dialog = d;
  input = d.querySelector<HTMLInputElement>("#p-q")!;
  list = d.querySelector<HTMLElement>("#p-list")!;
  note = d.querySelector<HTMLElement>("#p-note")!;
  tokenEl = d.querySelector<HTMLElement>("#p-token")!;

  document.addEventListener("keydown", (e) => {
    // the page sees Ctrl+K only while it has focus, so the address bar keeps its own
    if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "k") {
      e.preventDefault();
      if (dialog.open) {
        dialog.close();
      } else {
        open();
      }
    } else if (e.key === "/" && !e.ctrlKey && !e.metaKey && !e.altKey && !dialog.open && !typing(e.target)) {
      e.preventDefault();
      open();
    }
  });
  document.querySelectorAll<HTMLElement>("[data-action=palette]").forEach((b) => b.addEventListener("click", () => open()));
  input.addEventListener("input", () => schedule());
  input.addEventListener("keydown", onKey);
  list.addEventListener("mousemove", (e) => {
    const el = (e.target as Element).closest<HTMLElement>("[role=option]");
    if (el) {
      select(Number(el.dataset.i));
    }
  });
  list.addEventListener("click", (e) => {
    const el = (e.target as Element).closest<HTMLElement>("[role=option]");
    if (el) {
      e.preventDefault();
      activate(Number(el.dataset.i), e.ctrlKey || e.metaKey ? "tab" : "open");
    }
  });
  // a click on the backdrop, outside the box, closes it
  dialog.addEventListener("click", (e) => {
    if (e.target === dialog) {
      dialog.close();
    }
  });
}

function typing(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  return !!el && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName));
}

function open(): void {
  input.value = "";
  setToken(undefined);
  dialog.showModal();
  input.focus();
  run();
}

function query(): string {
  return input.value;
}

function schedule(): void {
  waiting = true;
  window.clearTimeout(timer);
  timer = window.setTimeout(run, PAUSE);
}

async function run(): Promise<void> {
  const mine = ++seq;
  waiting = true;
  window.clearTimeout(timer);
  inflight?.abort();
  inflight = new AbortController();
  let res: Response;
  try {
    const r = await fetch("/search", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ q: query(), usage: usageForSearch() }),
      signal: inflight.signal,
    });
    res = (await r.json()) as Response;
  } catch (err) {
    if ((err as Error).name === "AbortError") {
      return;
    }
    res = { results: [], error: "Search isn't answering - try again in a moment." };
  }
  if (mine !== seq) {
    return; // a newer query has been sent
  }
  waiting = false;
  render(res);
}

function setToken(h: Handoff | undefined): void {
  token = h;
  tokenEl.replaceChildren();
  tokenEl.hidden = !h;
  if (h) {
    tokenEl.append(icon(h.icon), h.name);
  }
}

function fill(template: string, q: string): string {
  return template.split("{q}").join(encodeURIComponent(q.trim()));
}

function render(res: Response): void {
  candidate = token ? undefined : res.handoff;
  rows = [];
  list.replaceChildren();
  const q = query().trim();

  if (token) {
    const h = token;
    const url = fill(h.template, q);
    addGroup("Search", [
      {
        id: "handoff",
        rid: h.rid,
        url,
        build: (el) => {
          el.append(icon(h.icon), main(`Search ${h.name} for “${q}”`, where(url)));
        },
      },
    ]);
  }
  const links = res.results.filter((r) => r.kind === "link");
  if (links.length > 0) {
    addGroup(q === "" && !token ? "Recently used" : "Links", links.map((r) => linkRow(r)));
  }
  const notes = res.results.filter((r) => r.kind === "ref");
  if (notes.length > 0) {
    addGroup(document.getElementById("palette")?.dataset.notes ?? "Notes", notes.map((r) => noteRow(r, glyph("#"))));
  }
  const pads = res.results.filter((r) => r.kind === "pad");
  if (pads.length > 0) {
    addGroup("Pads", pads.map((r) => noteRow(r, pencil())));
  }
  const beacons = res.results.filter((r) => r.kind === "beacon");
  if (beacons.length > 0) {
    addGroup("Beacons", beacons.map((r) => linkRow(r)));
  }
  const found = links.length + notes.length + pads.length + beacons.length;
  // an address, perhaps with a note after it: Enter saves it, unless it is one that was found
  const saveAt = rows.length;
  const save = !token && /^https?:\/\/\S+/i.test(q) && dialog.dataset.beacons !== undefined;
  if (save) {
    addGroup("Save", [
      {
        id: "save",
        url: "",
        build: (el) => el.append(glyph("+"), main("Save as a beacon", q)),
        act: () => {
          say("Saving…");
          void saveBeacon(q).then((done) => {
            say(typeof done === "string" ? done : done.exists ? `Already saved on ${done.when}: ${done.name}` : `Saved: ${done.name}`);
            void refreshBeacons();
          });
        },
      },
    ]);
  }
  // the hand-off on offer, as a row too, so a phone (with no Tab key) can choose it; Enter only opens it when chosen
  if (candidate) {
    const h = candidate;
    const url = fill(h.template, h.rest);
    addGroup("Search a site", [
      {
        id: "candidate",
        rid: h.rid,
        url,
        build: (el) => {
          el.append(icon(h.icon), main(`Search ${h.name} for “${h.rest}”`, where(url)));
          const side = document.createElement("div");
          side.className = "p-side desk-only";
          const k = document.createElement("kbd");
          k.className = "kbd";
          k.textContent = "Tab";
          side.append(k);
          el.append(side);
        },
      },
    ]);
  }
  const webAt = rows.length;
  if (res.web && !token) {
    const url = fill(res.web, q);
    addGroup("Web", [
      {
        id: "web",
        url,
        build: (el) => {
          const g = glyph("↗");
          el.append(g, main(`Search the web for “${q}”`, found ? where(url) : "Enter searches the web"));
        },
      },
    ]);
  }

  let msg = save ? "" : (res.error ?? res.note ?? ""); // a long address is over the most a search can be
  if (!msg && rows.length === 0) {
    msg = q === "" ? "Links you open show here." : q === "#" ? "Type a few words to search the notes." : q === "!" ? "There are no pads yet." : q === "*" ? "There are no beacons yet." : "No matches.";
  }
  note.textContent = msg;
  // Enter's default: the first link, note or pad, or with none the web search (UAT 1.21), never the offered hand-off
  select(found > 0 || token ? 0 : save ? saveAt : res.web ? webAt : 0);
}

function linkRow(r: Result): Row {
  return {
    id: r.rid,
    rid: r.rid,
    url: r.url,
    build: (el) => {
      const side = document.createElement("div");
      side.className = "p-side";
      if (r.state) {
        const dot = document.createElement("span");
        dot.className = `dot ${r.state}`;
        dot.setAttribute("role", "img");
        dot.setAttribute("aria-label", r.state);
        side.append(dot);
      }
      el.append(icon(r.icon), main(r.label.join(" · "), r.where, true), side);
    },
  };
}

function noteRow(r: Result, sign: HTMLElement): Row {
  const lines = r.lines ?? [];
  const best = document.createElement("div");
  best.className = "best";
  const of = document.createElement("span");
  of.className = "of";
  const n: NoteRow = {
    lines,
    at: r.best ?? 0,
    show: () => {
      const text = document.createElement("span");
      mark(text, lines[n.at]?.text ?? "Empty", lines.length ? words() : []);
      best.replaceChildren(text);
      of.textContent = `${n.at + 1} of ${lines.length}`;
    },
  };
  return {
    id: r.rid,
    rid: r.rid,
    url: r.url,
    note: n,
    build: (el) => {
      const m = main(r.label[r.label.length - 1], "", true);
      m.querySelector(".s")?.remove();
      if (r.where) {
        const file = document.createElement("span");
        file.className = "file";
        mark(file, r.where, words());
        m.querySelector(".t")?.append(" · ", file);
      }
      n.show();
      m.append(best);
      el.append(sign, m);
      if (lines.length > 1) {
        const side = document.createElement("div");
        side.className = "p-side desk-only of-side";
        const k = document.createElement("kbd");
        k.className = "kbd";
        k.textContent = "Tab";
        side.append(of, k);
        el.append(side);
      }
    },
  };
}

// step moves through the selected note's lines, and says whether there was another in that direction.
function step(by: number): boolean {
  const n = rows[selected]?.note;
  if (!n || !n.lines[n.at + by]) {
    return false;
  }
  n.at += by;
  n.show();
  return true;
}

function addGroup(name: string, items: Row[]): void {
  const g = document.createElement("div");
  g.setAttribute("role", "group");
  g.setAttribute("aria-label", name);
  const h = document.createElement("div");
  h.className = "p-sec";
  h.setAttribute("aria-hidden", "true");
  const label = document.createElement("span");
  label.textContent = name;
  const count = document.createElement("span");
  count.textContent = items.length > 1 ? String(items.length) : "";
  h.append(label, count);
  g.append(h);
  for (const row of items) {
    const i = rows.length;
    rows.push(row);
    const el = document.createElement("div");
    el.className = "p-row";
    el.id = `p-opt-${i}`;
    el.dataset.i = String(i);
    el.setAttribute("role", "option");
    el.setAttribute("aria-selected", "false");
    row.build(el);
    g.append(el);
  }
  list.append(g);
}

// main is a row's text: its title, with the query's words marked, and the line under it.
function main(title: string, sub: string, marked = false): HTMLElement {
  const m = document.createElement("div");
  m.className = "main";
  const t = document.createElement("div");
  t.className = "t";
  if (marked) {
    mark(t, title, words());
  } else {
    t.textContent = title;
  }
  const s = document.createElement("div");
  s.className = "s";
  s.textContent = sub;
  m.append(t, s);
  return m;
}

// words are the query's words to mark: not the excluded ones, without their ' ^ $
function words(): string[] {
  return query()
    .replace(/^[@#*]/, "")
    .toLowerCase()
    .split(/\s+/)
    .filter((w) => w && !w.startsWith("!"))
    .map((w) => w.replace(/^['^]/, "").replace(/\$$/, ""))
    .filter((w) => w.length > 0);
}

function mark(el: HTMLElement, text: string, ws: string[]): void {
  const lower = text.toLowerCase();
  const hit = new Array<boolean>(text.length).fill(false);
  for (const w of ws) {
    for (let i = lower.indexOf(w); i >= 0; i = lower.indexOf(w, i + w.length)) {
      for (let j = i; j < i + w.length; j++) {
        hit[j] = true;
      }
    }
  }
  let i = 0;
  while (i < text.length) {
    let j = i;
    while (j < text.length && hit[j] === hit[i]) {
      j++;
    }
    const part = text.slice(i, j);
    if (hit[i]) {
      const m = document.createElement("mark");
      m.textContent = part;
      el.append(m);
    } else {
      el.append(part);
    }
    i = j;
  }
}

function icon(ic: Icon): HTMLElement {
  if (ic.Src && ic.Src.startsWith("/")) {
    const wrap = document.createElement("span");
    wrap.className = "p-ico";
    const img = document.createElement("img");
    img.className = ic.Dark ? "ico ico-l" : "ico";
    img.src = ic.Src;
    img.alt = "";
    wrap.append(img);
    if (ic.Dark && ic.Dark.startsWith("/")) {
      const dark = document.createElement("img");
      dark.className = "ico ico-d";
      dark.src = ic.Dark;
      dark.alt = "";
      wrap.append(dark);
    }
    return wrap;
  }
  return glyph(ic.Glyph === "doc" ? "▤" : "↗");
}

function glyph(ch: string): HTMLElement {
  const g = document.createElement("span");
  g.className = "glyph";
  g.setAttribute("aria-hidden", "true");
  g.textContent = ch;
  return g;
}

// pencil is the icon of the top bar's pads button.
function pencil(): HTMLElement {
  const g = glyph("");
  const svg = document.querySelector('header a[href="/pads"] svg')?.cloneNode(true) as Element | undefined;
  if (svg) {
    svg.removeAttribute("class");
    g.append(svg);
  }
  return g;
}

function where(url: string): string {
  try {
    const u = new URL(url);
    return u.host + u.pathname.replace(/\/$/, "") + u.search;
  } catch {
    return url;
  }
}

function select(i: number): void {
  if (rows.length === 0) {
    input.removeAttribute("aria-activedescendant");
    return;
  }
  selected = ((i % rows.length) + rows.length) % rows.length;
  list.querySelectorAll<HTMLElement>("[role=option]").forEach((el) => {
    const on = Number(el.dataset.i) === selected;
    el.classList.toggle("sel", on);
    el.setAttribute("aria-selected", String(on));
    if (on) {
      el.scrollIntoView({ block: "nearest" });
    }
  });
  input.setAttribute("aria-activedescendant", `p-opt-${selected}`);
}

function onKey(e: KeyboardEvent): void {
  switch (e.key) {
    case "ArrowDown":
      e.preventDefault();
      select(selected + 1);
      break;
    case "ArrowUp":
      e.preventDefault();
      select(selected - 1);
      break;
    case "Enter":
      e.preventDefault();
      void enter(e.ctrlKey || e.metaKey);
      break;
    case "Tab":
      if (candidate && !e.shiftKey) {
        // hand the rest of the query to the entry's own search
        e.preventDefault();
        const h = candidate;
        tokenKey = input.value.trim().split(/\s+/)[0] ?? "";
        setToken(h);
        input.value = h.rest;
        run();
      } else if (step(e.shiftKey ? -1 : 1)) {
        e.preventDefault();
      } else if (rows.length > 1) {
        e.preventDefault();
        select(selected + (e.shiftKey ? -1 : 1));
      }
      break;
    case "Backspace":
      // with the caret at the start, Backspace takes the hand-off back, leaving the key in the query
      if (token && input.selectionStart === 0 && input.selectionEnd === 0) {
        e.preventDefault();
        const rest = input.value;
        setToken(undefined);
        input.value = `${tokenKey} ${rest}`.trimEnd();
        input.setSelectionRange(tokenKey.length + 1, tokenKey.length + 1);
        run();
      }
      break;
  }
}

// enter acts on the selected row. Pressed before the answer to what was typed, it waits for it: the rows still showing
// are for something else.
async function enter(ctrl: boolean): Promise<void> {
  if (waiting) {
    await run();
    if (waiting || !dialog.open) {
      return; // typed on, or closed, meanwhile
    }
  }
  const row = rows[selected];
  if (row) {
    activate(selected, !ctrl ? "open" : row.note?.lines.length ? "copy" : "tab");
  }
}

function activate(i: number, how: "open" | "tab" | "copy"): void {
  const row = rows[i];
  if (!row) {
    return;
  }
  if (row.rid) {
    recordRid(row.rid);
    renderRows();
  }
  dialog.close();
  if (row.act) {
    row.act();
    return;
  }
  const line = row.note?.lines[row.note.at];
  if (how === "copy") {
    const text = line?.copy ?? "";
    void copy(text).then((ok) => {
      say(ok ? `Copied: ${text.split("\n")[0]}` : "The browser didn't allow the copy");
    });
    return;
  }
  const url = line?.line ? `${row.url}#L${line.line}` : row.url;
  // notes and pads are binnacle's own pages, so the setting for links to other sites doesn't apply to them
  if (how === "tab" || (!row.note && opensInNewTab())) {
    window.open(url, "_blank", "noopener");
  } else if (new URL(url, window.location.href).href === window.location.href) {
    window.dispatchEvent(new HashChangeEvent("hashchange")); // already there: show the line again
  } else {
    window.location.assign(url);
  }
}
