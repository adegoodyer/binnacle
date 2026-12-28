// The dashboard's behaviour: the recently used and pinned rows, and moving between rows with the keyboard.
//
// Usage lives in this browser only (localStorage, "binnacle.usage"): each link opened, by its id, with how often,
// when, and a count of opens that halves every week (score) - the search ranks by it, with the same formula as the
// server's search.Usage.Open. The recently used row is built from the links on the
// page, so a link that has gone from the config, or has changed, never shows stale. The pins are kept and shown the
// same way ("binnacle.pins": the ids of links and the addresses of notes, in the order they were pinned).

const USAGE = "binnacle.usage";
const PINS = "binnacle.pins";
const RECENT = 8;
const KEEP = 200; // usage entries kept, the least recent dropped first
const HALF_LIFE = 7 * 24 * 3600 * 1000; // search.HalfLife

type Usage = Record<string, { count: number; last: number; score?: number }>;

function loadUsage(): Usage {
  try {
    const v = JSON.parse(localStorage.getItem(USAGE) ?? "{}");
    return v && typeof v === "object" ? (v as Usage) : {};
  } catch {
    return {};
  }
}

// recordUse notes that a link with a data-rid was opened.
export function recordUse(a: HTMLAnchorElement): void {
  if (a.dataset.rid) {
    recordRid(a.dataset.rid);
  }
}

// recordRid notes that the result with this id was opened, on the page or from the palette.
export function recordRid(rid: string): void {
  const u = loadUsage();
  const prev = u[rid];
  const now = Date.now();
  const decayed = prev ? (prev.score ?? prev.count) * Math.pow(0.5, Math.max(0, now - prev.last) / HALF_LIFE) : 0;
  u[rid] = { count: (prev?.count ?? 0) + 1, last: now, score: decayed + 1 };
  const ids = Object.keys(u);
  if (ids.length > KEEP) {
    ids.sort((x, y) => u[x].last - u[y].last);
    for (const id of ids.slice(0, ids.length - KEEP)) {
      delete u[id];
    }
  }
  try {
    localStorage.setItem(USAGE, JSON.stringify(u));
  } catch {
    // storage off or full: nothing is remembered, which is all that goes wrong
  }
}

// usageForSearch is what the palette sends with a query: the 200 most used entries' scores and last opens.
export function usageForSearch(): Record<string, { score: number; last: number }> {
  const u = loadUsage();
  const out: Record<string, { score: number; last: number }> = {};
  Object.keys(u)
    .sort((x, y) => (u[y].score ?? u[y].count) - (u[x].score ?? u[x].count))
    .slice(0, KEEP)
    .forEach((rid) => {
      out[rid] = { score: u[rid].score ?? u[rid].count, last: u[rid].last };
    });
  return out;
}

// clearUsage forgets what this device has opened: the recently used row empties and the search stops ranking by it.
export function clearUsage(): void {
  try {
    localStorage.removeItem(USAGE);
  } catch {
    // storage off: there was nothing kept
  }
  renderRows();
}

function loadPins(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(PINS) ?? "[]");
    return Array.isArray(v) ? v.filter((id) => typeof id === "string") : [];
  } catch {
    return [];
  }
}

// togglePin pins the link with this id, or takes its pin out.
export function togglePin(id: string): void {
  const pins = loadPins();
  try {
    localStorage.setItem(PINS, JSON.stringify(pins.includes(id) ? pins.filter((p) => p !== id) : [...pins, id]));
  } catch {
    // storage off or full: the pin isn't kept, which is all that goes wrong
  }
  const focused = document.activeElement;
  renderRows();
  if (focused && !focused.isConnected) {
    // the link moved to the other row: the keyboard goes with it
    document.querySelector<HTMLElement>(`.recent button[data-pin="${CSS.escape(id)}"]`)?.focus();
  }
}

// source is the link on the page that an id belongs to: an entry's, or on the list of notes a page's, whose id is its
// address. Undefined when it is gone from the config, or not in what the page is filtered to.
function source(id: string): HTMLAnchorElement | undefined {
  const at = CSS.escape(id);
  return document.querySelector<HTMLAnchorElement>(`main a[data-rid="${at}"]:not(.recent a), .note-row > a[href="${at}"]`) ?? undefined;
}

// chip is a link in one of the rows, with its pin.
function chip(id: string, src: HTMLAnchorElement, pinned: boolean): HTMLElement {
  const a = document.createElement("a");
  a.href = src.href;
  if (src.dataset.rid) {
    a.dataset.rid = src.dataset.rid;
  }
  const label = src.dataset.label ?? id;
  const [name, ...rest] = label.split(" · ");
  // the entry's icon, its light and dark versions, copied from its row on the page
  const icons = src.closest("[data-row], .li")?.querySelectorAll(".ico, .glyph") ?? [];
  a.append(...Array.from(icons).slice(0, 2).map((ic) => ic.cloneNode(true)), name);
  if (rest.length > 0) {
    const k = document.createElement("span");
    k.className = "k";
    k.textContent = rest.join(" · ");
    a.append(k);
  }
  const b = document.createElement("button");
  b.type = "button";
  b.className = "pin";
  b.dataset.action = "pin";
  b.dataset.pin = id;
  b.setAttribute("aria-label", `Pin ${label}`);
  b.innerHTML = '<svg aria-hidden="true"><use href="#i-pin"/></svg>';
  press(b, pinned);
  const c = document.createElement("div");
  c.className = "chip";
  c.append(a, b);
  return c;
}

function press(b: HTMLButtonElement, pinned: boolean): void {
  b.setAttribute("aria-pressed", String(pinned));
  b.title = pinned ? "Unpin" : "Pin";
}

function fill(section: string, ids: string[], most: number, pinned: boolean): void {
  const sec = document.getElementById(section);
  const row = sec?.querySelector(".recent");
  if (!sec || !row) {
    return;
  }
  const chips: HTMLElement[] = [];
  for (const id of ids) {
    const src = source(id);
    if (src) {
      chips.push(chip(id, src, pinned));
    }
    if (chips.length >= most) {
      break;
    }
  }
  row.replaceChildren(...chips);
  sec.hidden = chips.length === 0;
}

// renderRows fills the pinned row, and the recently used one with the last links opened that aren't pinned. Both hold
// only links that are still on the page.
export function renderRows(): void {
  const pins = loadPins();
  const u = loadUsage();
  const recent = Object.keys(u).filter((id) => !pins.includes(id)).sort((x, y) => u[y].last - u[x].last);
  fill("recent", recent, RECENT, false);
  fill("pinned", pins, Infinity, true);
  document.querySelectorAll<HTMLButtonElement>(".note-row button[data-pin]").forEach((b) => press(b, pins.includes(b.dataset.pin ?? "")));
}

// startPolling asks htmx to fetch the statuses again every check.interval while the tab is visible, and straight
// away when it becomes visible again - nothing is fetched while it is hidden.
export function startPolling(): void {
  const poll = document.getElementById("status-poll");
  const htmx = (window as unknown as { htmx?: { trigger(el: Element, name: string): void } }).htmx;
  if (!poll || !htmx) {
    return;
  }
  const every = Math.max(5, Number(poll.dataset.every) || 30) * 1000;
  let last = Date.now();
  // a page that can't fetch says so in the top bar, as its last answer may be old. A sign-in page is no answer either
  const mark = document.querySelector(".health-btn");
  const stale = (is: boolean) => mark?.toggleAttribute("data-stale", is);
  poll.addEventListener("htmx:afterRequest", (e) => {
    const { successful, xhr } = (e as CustomEvent<{ successful: boolean; xhr: XMLHttpRequest }>).detail;
    stale(!successful || !xhr.responseText.includes('id="health"'));
  });
  window.addEventListener("offline", () => stale(true));
  stale(!navigator.onLine);
  const fetchNow = () => {
    last = Date.now();
    htmx.trigger(poll, "poll");
  };
  window.setInterval(() => {
    if (document.visibilityState === "visible") {
      fetchNow();
    }
  }, every);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible" && Date.now() - last > every) {
      fetchNow();
    }
  });
  // the connection is back: the kept page's statuses are old
  window.addEventListener("online", fetchNow);
}

// syncPulses keeps the status dots' rings in step: each fetch replaces the dots, which would restart every ring. All of
// them are counted from the page's own start instead, so a new dot joins where the old one was.
export function syncPulses(): void {
  document.addEventListener("animationstart", (ev) => {
    if (ev.animationName === "pulse") {
      (ev.target as Element).getAnimations({ subtree: true }).forEach((a) => (a.startTime = 0));
    }
  });
}

function typing(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  return !!el && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName));
}

// onKey moves between rows with the arrow keys; on an app row 1-9 opens that environment and Enter the first.
export function onKey(e: KeyboardEvent): void {
  if (e.ctrlKey || e.metaKey || e.altKey || typing(e.target)) {
    return;
  }
  const rows = Array.from(document.querySelectorAll<HTMLElement>("[data-row]")).filter((r) => r.offsetParent !== null);
  if (rows.length === 0) {
    return;
  }
  const current = (document.activeElement as HTMLElement | null)?.closest<HTMLElement>("[data-row]") ?? null;
  const at = current ? rows.indexOf(current) : -1;
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    const next = e.key === "ArrowDown" ? Math.min(at + 1, rows.length - 1) : Math.max(at - 1, 0);
    rows[at === -1 ? 0 : next].focus();
    e.preventDefault();
    return;
  }
  if (!current || current.tagName !== "TR") {
    return; // a list row is a link: Enter opens it already
  }
  const cells = current.querySelectorAll<HTMLElement>("td.env");
  let link: HTMLAnchorElement | null = null;
  if (e.key === "Enter" && document.activeElement === current) {
    link = current.querySelector<HTMLAnchorElement>("td.env a.main");
  } else if (/^[1-9]$/.test(e.key)) {
    link = cells[Number(e.key) - 1]?.querySelector<HTMLAnchorElement>("a.main") ?? null;
  }
  if (link) {
    link.click(); // through the click handler, so it opens where Settings says and counts as used
    e.preventDefault();
  }
}

// markSection marks, in the side menu, the section being read: the last one whose top has passed under the top bar.
export function markSection(): void {
  const links = Array.from(document.querySelectorAll<HTMLAnchorElement>(".sections-nav a"));
  const places = links.map((a) => document.getElementById(decodeURIComponent(a.hash.slice(1))));
  let queued = false;
  const mark = () => {
    queued = false;
    let at = 0;
    let top = -Infinity;
    places.forEach((sec, i) => {
      const y = sec?.getBoundingClientRect().top ?? Infinity;
      if (y < 120 && y > top) {
        top = y;
        at = i;
      }
    });
    links.forEach((a, i) => {
      a.classList.toggle("here", i === at);
    });
  };
  if (links.length > 1) {
    window.addEventListener("scroll", () => {
      if (!queued) {
        queued = true;
        requestAnimationFrame(mark);
      }
    }, { passive: true });
    mark();
  }
}
