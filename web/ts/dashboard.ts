// The dashboard's behaviour: the recently used and starred rows, and moving between rows with the keyboard.
//
// Usage lives in this browser only (localStorage, "binnacle.usage"): each link opened, by its id, with how often,
// when, and a count of opens that halves every week (score) - the search ranks by it, with the same formula as the
// server's search.Usage.Open. The recently used row is built from the links on the
// page, so a link that has gone from the config, or has changed, never shows stale. The stars are kept and shown the
// same way ("binnacle.stars": the ids of entries and the addresses of notes, in the order they were starred).

const USAGE = "binnacle.usage";
const STARS = "binnacle.stars";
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
  renderRecent();
}

// iconsOf copies an entry's icon, its light and dark versions, from the entry's row on the page.
function iconsOf(el: Element): Node[] {
  const icons = el.closest("[data-row], .li")?.querySelectorAll(".ico, .glyph") ?? [];
  return Array.from(icons).slice(0, 2).map((ic) => ic.cloneNode(true));
}

// renderRecent fills the recently used row with the last links opened that are still on the page.
export function renderRecent(): void {
  const sec = document.getElementById("recent");
  const row = sec?.querySelector(".recent");
  if (!sec || !row) {
    return;
  }
  const u = loadUsage();
  const ids = Object.keys(u).sort((x, y) => u[y].last - u[x].last);
  row.replaceChildren();
  for (const rid of ids) {
    const src = document.querySelector<HTMLAnchorElement>(`main a[data-rid="${CSS.escape(rid)}"]:not(.recent a)`);
    if (!src) {
      continue;
    }
    const a = document.createElement("a");
    a.href = src.href;
    a.dataset.rid = rid;
    const [name, ...rest] = (src.dataset.label ?? rid).split(" · ");
    a.dataset.label = src.dataset.label ?? rid;
    a.append(...iconsOf(src), name);
    if (rest.length > 0) {
      const k = document.createElement("span");
      k.className = "k";
      k.textContent = rest.join(" · ");
      a.append(k);
    }
    row.append(a);
    if (row.children.length >= RECENT) {
      break;
    }
  }
  sec.hidden = row.children.length === 0;
}

function loadStars(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(STARS) ?? "[]");
    return Array.isArray(v) ? v.filter((id) => typeof id === "string") : [];
  } catch {
    return [];
  }
}

// toggleStar stars the entry with this id, or takes its star away.
export function toggleStar(id: string): void {
  const stars = loadStars();
  const next = stars.includes(id) ? stars.filter((s) => s !== id) : [...stars, id];
  try {
    localStorage.setItem(STARS, JSON.stringify(next));
  } catch {
    // storage off or full: the star isn't kept, which is all that goes wrong
  }
  renderStars();
}

// renderStars presses the starred buttons on the page, the dashboard or the list of notes, and fills its starred row. An entry with one
// address is a link; an app with more is its name with a link for each environment.
export function renderStars(): void {
  const sec = document.getElementById("starred");
  const row = sec?.querySelector(".recent");
  if (!sec || !row) {
    return;
  }
  const stars = loadStars();
  const buttons = new Map<string, HTMLButtonElement>();
  document.querySelectorAll<HTMLButtonElement>("button[data-star]").forEach((b) => {
    const id = b.dataset.star ?? "";
    buttons.set(id, b);
    const on = stars.includes(id);
    b.setAttribute("aria-pressed", String(on));
    b.title = on ? "Remove star" : "Star";
  });
  row.replaceChildren();
  for (const id of stars) {
    const b = buttons.get(id);
    if (!b) {
      continue; // gone from the config, or not in what the page is filtered to
    }
    const links = Array.from(b.closest("tr, .li, .note-row")?.querySelectorAll<HTMLAnchorElement>("a.main, a.row, .note-row > a") ?? []).map((src) => {
      const a = document.createElement("a");
      a.href = src.href;
      if (src.dataset.rid) {
        a.dataset.rid = src.dataset.rid;
      }
      return a;
    });
    const name = b.dataset.name ?? id;
    if (links.length === 1) {
      links[0].append(...iconsOf(b), name);
      row.append(links[0]);
    } else if (links.length > 1) {
      const app = document.createElement("div");
      app.className = "star-app";
      app.setAttribute("role", "group");
      app.setAttribute("aria-label", name);
      app.append(...iconsOf(b), name);
      for (const a of links) {
        const env = (a.dataset.rid ?? "").split("|")[1] ?? "";
        a.textContent = env;
        a.setAttribute("aria-label", `${name} ${env}`);
        app.append(a);
      }
      row.append(app);
    }
  }
  sec.hidden = row.children.length === 0;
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
