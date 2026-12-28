// The scratch pads' page. The text saves itself a second after the last key and on leaving the field. Until the server
// has it, a copy waits in this browser, so a lost connection or a closed tab loses nothing.

import { bullets } from "./bullets";
import { undo } from "./copy";
import { onCopy } from "./note";

interface State {
  name: string;
  text: string;
  version: string;
  at: string;
}

interface Draft {
  text: string;
  version: string; // the version the edit started from
}

const WAIT = 1000; // after the last key
const RETRY = 10_000; // after a save that didn't get through
const DELETED = "binnacle.pad-deleted";

export function initPads(): void {
  document.querySelectorAll<HTMLTimeElement>(".pad-list time").forEach((t) => {
    t.textContent = when(t.dateTime);
  });
  const form = document.getElementById("pad-new");
  if (form) {
    form.addEventListener("submit", (e) => {
      e.preventDefault();
      void create();
    });
  }
  offerUndo();
  const pad = document.getElementById("pad");
  if (pad) {
    new Editor(pad);
  }
}

// when is a short time for the list: the hour today, otherwise the day.
function when(iso: string): string {
  const d = new Date(iso);
  return d.toDateString() === new Date().toDateString()
    ? d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
    : d.toLocaleDateString([], { day: "numeric", month: "short" });
}

// send makes a request and never follows a redirect: behind a login, one means the sign-in has run out.
async function send(path: string, method: string, body?: BodyInit, headers: Record<string, string> = {}, keepalive = false): Promise<Response> {
  return fetch(path, { method, body, headers, keepalive, cache: "no-store", redirect: "manual" });
}

async function problem(res: Response): Promise<string> {
  if (res.type === "opaqueredirect" || res.status === 401) {
    return "Your sign-in has run out - reload the page";
  }
  try {
    const said = ((await res.json()) as { error?: string }).error;
    if (said) {
      return said.charAt(0).toUpperCase() + said.slice(1);
    }
  } catch {
    // not binnacle's own answer
  }
  return "The server couldn't do that just now";
}

// creating is true from the first Create until its answer: a second click or Enter would be told the name is taken.
let creating = false;
window.addEventListener("pageshow", () => {
  creating = false; // back to a page the browser kept as it was
});

async function create(): Promise<void> {
  if (creating) {
    return;
  }
  creating = true;
  const input = document.getElementById("pad-name") as HTMLInputElement;
  const said = document.getElementById("pad-new-said") as HTMLElement;
  // a name as people type one, "K8s upgrade", becomes one a pad can have
  const name = input.value.trim().toLowerCase().replace(/[\s_]+/g, "-");
  try {
    const res = await send("/pads", "POST", JSON.stringify({ name }), { "Content-Type": "application/json" });
    if (res.ok) {
      window.location.assign("/pads/" + name);
      return;
    }
    said.textContent = await problem(res);
  } catch {
    said.textContent = "There is no connection";
  }
  creating = false; // it wasn't made, so it can be tried again
}

// offerUndo shows what was deleted on the page before this one, with a button that brings it back.
function offerUndo(): void {
  let gone: { id: string; name: string } | null = null;
  try {
    gone = JSON.parse(sessionStorage.getItem(DELETED) ?? "null") as { id: string; name: string } | null;
    sessionStorage.removeItem(DELETED);
  } catch {
    // no storage: the pad is still in the trash on the server
  }
  if (!gone) {
    return;
  }
  const { id, name } = gone;
  undo(`Deleted ${name}`, async () => {
    try {
      const res = await send("/pads/restore", "POST", JSON.stringify({ id }), { "Content-Type": "application/json" });
      if (res.ok) {
        window.location.assign("/pads/" + name);
        return "";
      }
      return await problem(res);
    } catch {
      return "There is no connection";
    }
  });
}

// initPadData wires up Settings > data: importing a zip of pads, and deleting them all.
export function initPadData(): void {
  const file = document.getElementById("pads-file") as HTMLInputElement | null;
  file?.addEventListener("change", () => {
    const zip = file.files?.[0];
    file.value = ""; // so that choosing the same file again counts as a choice
    if (zip) {
      void importPads(zip);
    }
  });
  const ask = document.getElementById("purge-ask") as HTMLDialogElement | null;
  ask?.addEventListener("click", (e) => {
    const what = (e.target as Element).closest<HTMLElement>("[data-ask]")?.dataset.ask;
    if (what) {
      ask.close();
    }
    if (what === "purge") {
      void purge();
    }
  });
}

export function chooseImport(): void {
  document.getElementById("pads-file")?.click();
}

export function askPurge(): void {
  (document.getElementById("purge-ask") as HTMLDialogElement | null)?.showModal();
}

async function importPads(zip: File): Promise<void> {
  const said = document.getElementById("pads-said") as HTMLElement;
  const button = document.querySelector<HTMLButtonElement>("[data-action=pads-import]");
  said.textContent = "Importing…";
  if (button) {
    button.disabled = true;
  }
  try {
    const res = await send("/pads/import", "POST", zip, { "Content-Type": "application/zip" });
    said.textContent = res.ok ? outcome(((await res.json()) as { pads: Import[] }).pads) : await problem(res);
  } catch {
    said.textContent = "Not imported: there is no connection, or the file can't be read";
  }
  if (button) {
    button.disabled = false;
  }
}

interface Import {
  from: string;
  name: string;
  same: boolean;
}

// outcome says what an import did: what was added, what got another name and what was here already.
function outcome(list: Import[]): string {
  const added = list.filter((p) => !p.same);
  const same = list.length - added.length;
  const pads = (n: number): string => (n === 1 ? "1 pad" : `${n} pads`);
  if (added.length === 0) {
    return same === 1 ? "Nothing to add: the pad in it is here already" : `Nothing to add: all ${same} pads in it are here already`;
  }
  const names = added.map((p) => p.name);
  const last = names.pop() as string;
  return `Added ${pads(added.length)}: ${names.length ? names.join(", ") + " and " : ""}${last}.` + (same ? ` ${pads(same)} ${same === 1 ? "was" : "were"} here already.` : "");
}

async function purge(): Promise<void> {
  const said = document.getElementById("purge-said") as HTMLElement;
  try {
    const res = await send("/pads", "DELETE");
    if (!res.ok) {
      said.textContent = await problem(res);
      return;
    }
    try {
      // text that was waiting to be saved goes too
      Object.keys(localStorage)
        .filter((k) => k.startsWith("binnacle.pad."))
        .forEach((k) => localStorage.removeItem(k));
      sessionStorage.removeItem(DELETED);
    } catch {
      // no storage
    }
    said.textContent = "Deleted. An empty scratch pad is there to start again with.";
  } catch {
    said.textContent = "Not deleted: there is no connection";
  }
}

class Editor {
  private readonly name: string;
  private readonly key: string;
  private readonly text = document.getElementById("pad-text") as HTMLTextAreaElement;
  private readonly preview = document.getElementById("pad-preview") as HTMLElement;
  private readonly clash = document.getElementById("pad-clash") as HTMLElement;
  private readonly said = document.getElementById("pad-said") as HTMLElement;
  private version: string;
  private saved: string; // the text the server has at that version
  private theirs: State | null = null; // set while two versions are shown
  private saving: Promise<void> | null = null;
  private timer = 0;

  constructor(private readonly pad: HTMLElement) {
    this.name = pad.dataset.name ?? "";
    this.key = "binnacle.pad." + this.name;
    this.version = pad.dataset.version ?? "";
    this.saved = this.text.value;
    this.text.addEventListener("input", () => {
      this.keepDraft();
      this.say("Typing…");
      this.later(WAIT);
    });
    bullets(this.text);
    this.text.addEventListener("blur", () => void this.save());
    window.addEventListener("online", () => void this.save());
    window.addEventListener("pagehide", () => this.leave());
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") {
        void this.refresh();
      } else {
        void this.save();
      }
    });
    window.addEventListener("pageshow", (e) => {
      if (e.persisted) {
        void this.refresh(); // the back button showed the page as it was
      }
    });
    pad.addEventListener("click", (e) => {
      onCopy(e);
      this.click((e.target as Element).closest<HTMLElement>("[data-pad]")?.dataset.pad);
    });
    window.addEventListener("hashchange", () => this.goTo());
    this.pickUp();
    this.goTo();
  }

  // goTo shows the line that a search result opened the pad at, "#L12", with the caret at its end.
  private goTo(): void {
    const n = Number(/^#L(\d+)$/.exec(window.location.hash)?.[1] ?? 0);
    const lines = this.text.value.split("\n");
    const line = lines[n - 1];
    if (line === undefined || this.theirs) {
      return;
    }
    if (this.text.hidden) {
      void this.view("edit");
    }
    const start = lines.slice(0, n - 1).reduce((sum, l) => sum + l.length + 1, 0);
    this.text.focus({ preventScroll: true });
    this.text.setSelectionRange(start + line.length, start + line.length);
    // a textarea doesn't say where a line is, so a copy of it, wrapped the same way, is measured
    const style = getComputedStyle(this.text);
    const copy = document.createElement("div");
    copy.className = "pad-copy";
    copy.setAttribute("aria-hidden", "true");
    copy.style.width = `${this.text.clientWidth}px`;
    copy.style.padding = style.padding;
    copy.style.font = style.font;
    const at = document.createElement("span");
    at.textContent = line || " ";
    copy.append(lines.slice(0, n - 1).map((l) => l + "\n").join(""), at);
    const box = this.text.parentElement as HTMLElement;
    box.append(copy);
    const { offsetTop: top, offsetHeight: height } = at;
    copy.remove();
    this.text.scrollTop = Math.max(0, top - this.text.clientHeight / 3);
    const mark = document.createElement("div");
    mark.className = "pad-mark";
    mark.style.top = `${top - this.text.scrollTop}px`;
    mark.style.height = `${height}px`;
    box.querySelector(".pad-mark")?.remove();
    box.append(mark);
    mark.scrollIntoView({ block: "center" });
    const done = (): void => mark.remove();
    window.setTimeout(done, 4000);
    this.text.addEventListener("input", done, { once: true });
    // its own scroll, just asked for, arrives a moment later and isn't the reader's
    window.setTimeout(() => this.text.addEventListener("scroll", done, { once: true }), 200);
  }

  private dirty(): boolean {
    return this.text.value !== this.saved;
  }

  private say(what: string, warn = false): void {
    this.said.textContent = what;
    this.said.classList.toggle("warn", warn);
  }

  private later(ms: number): void {
    window.clearTimeout(this.timer);
    this.timer = window.setTimeout(() => void this.save(), ms);
  }

  // pickUp goes on with text that never reached the server: saved if the pad is as it was, otherwise both are shown.
  private pickUp(): void {
    let draft: Draft | null = null;
    try {
      draft = JSON.parse(localStorage.getItem(this.key) ?? "null") as Draft | null;
    } catch {
      // no storage
    }
    if (!draft || draft.text === this.saved) {
      this.dropDraft();
      return;
    }
    const now: State = { name: this.name, text: this.saved, version: this.version, at: "" };
    this.text.value = draft.text;
    if (draft.version === this.version) {
      void this.save();
    } else {
      this.showClash(now);
    }
  }

  private keepDraft(): void {
    try {
      localStorage.setItem(this.key, JSON.stringify({ text: this.text.value, version: this.version } satisfies Draft));
    } catch {
      // full or not allowed: the text is still on the page
    }
  }

  private dropDraft(): void {
    try {
      localStorage.removeItem(this.key);
    } catch {
      // no storage
    }
  }

  // save sends the text once at a time; what is typed meanwhile goes in the next one.
  private async save(): Promise<void> {
    window.clearTimeout(this.timer);
    if (this.saving) {
      await this.saving;
    }
    if (!this.dirty() || this.theirs || this.saving) {
      if (!this.dirty() && !this.theirs) {
        this.dropDraft();
        this.say("Saved");
      }
      return;
    }
    this.saving = this.put(this.text.value).finally(() => {
      this.saving = null;
    });
    await this.saving;
  }

  private async put(text: string): Promise<void> {
    this.say("Saving…");
    let res: Response;
    try {
      res = await send("/pads/" + this.name, "PUT", text, { "Content-Type": "text/plain; charset=utf-8", "If-Match": `"${this.version}"` });
      if (res.ok) {
        const now = (await res.json()) as State;
        this.version = now.version;
        this.saved = text;
        if (this.dirty()) {
          this.keepDraft();
          this.later(WAIT);
        } else {
          this.dropDraft();
          this.say("Saved");
        }
        return;
      }
      if (res.status === 409) {
        this.showClash((await res.json()) as State);
        return;
      }
    } catch {
      this.say("Not saved: no connection. Your text is kept in this browser and will be sent again", true);
      this.later(RETRY);
      return;
    }
    if (res.status === 404) {
      this.say("This pad was deleted somewhere else. Copy your text into another pad", true);
      return;
    }
    this.say("Not saved: " + (await problem(res)), true);
    if (res.status >= 500) {
      this.later(RETRY);
    }
  }

  // leave sends what is left as the page closes. The draft stays until the next visit finds the server has it.
  private leave(): void {
    if (this.dirty() && !this.theirs && !this.saving) {
      send("/pads/" + this.name, "PUT", this.text.value, { "Content-Type": "text/plain; charset=utf-8", "If-Match": `"${this.version}"` }, true).catch(() => {
        // too long for a closing page, or no connection: the draft has it
      });
    }
  }

  // refresh brings in what another device saved, when there is nothing here to lose.
  private async refresh(): Promise<void> {
    if (this.dirty() || this.saving || this.theirs) {
      void this.save();
      return;
    }
    try {
      const res = await send("/pads/" + this.name + "/state", "GET");
      if (!res.ok) {
        return;
      }
      const now = (await res.json()) as State;
      if (now.version !== this.version && !this.dirty() && !this.saving) {
        this.take(now);
        if (!this.preview.hidden) {
          void this.view("preview");
        }
      }
    } catch {
      // no connection: the next save says so
    }
  }

  private take(now: State): void {
    this.text.value = now.text;
    this.saved = this.text.value; // as the browser holds it: it may change the line ends
    this.version = now.version;
    this.dropDraft();
    this.say("Saved");
  }

  private showClash(now: State): void {
    this.theirs = now;
    this.keepDraft();
    this.say("Not saved", true);
    const at = document.getElementById("pad-when");
    if (at) {
      at.textContent = now.at ? "saved " + when(now.at) : "saved on the server";
    }
    differ("pad-mine", this.text.value, now.text);
    differ("pad-theirs", now.text, this.text.value);
    this.text.hidden = true;
    this.preview.hidden = true;
    this.clash.hidden = false;
    this.tools(true);
  }

  private tools(off: boolean): void {
    this.pad.querySelectorAll<HTMLButtonElement>(".pad-tools button").forEach((b) => {
      b.disabled = off;
    });
  }

  private click(what: string | undefined): void {
    if (what === "edit" || what === "preview") {
      void this.view(what);
    } else if (what === "delete") {
      void this.remove();
    } else if ((what === "mine" || what === "theirs") && this.theirs) {
      const now = this.theirs;
      this.theirs = null;
      this.clash.hidden = true;
      this.tools(false);
      void this.view("edit");
      if (what === "theirs") {
        this.take(now);
      } else {
        this.saved = now.text;
        this.version = now.version;
        this.keepDraft();
        void this.save();
      }
      this.text.focus();
    }
  }

  private async view(which: "edit" | "preview"): Promise<void> {
    if (which === "preview") {
      try {
        const res = await send("/pads/preview", "POST", this.text.value, { "Content-Type": "text/plain; charset=utf-8" });
        if (!res.ok) {
          this.say(await problem(res), true);
          return;
        }
        this.preview.innerHTML = await res.text(); // sanitised by the server, as a note's page is
      } catch {
        this.say("No preview: there is no connection", true);
        return;
      }
    }
    this.text.hidden = which === "preview";
    this.preview.hidden = which === "edit";
    this.pad.querySelectorAll<HTMLButtonElement>(".seg [data-pad]").forEach((b) => {
      b.setAttribute("aria-pressed", String(b.dataset.pad === which));
    });
  }

  private async remove(): Promise<void> {
    await this.save(); // so that Undo brings back the last of it
    if (this.dirty() || this.theirs) {
      return; // the save says why
    }
    try {
      const res = await send("/pads/" + this.name, "DELETE");
      if (!res.ok) {
        this.say(await problem(res), true);
        return;
      }
      const { id } = (await res.json()) as { id: string };
      try {
        sessionStorage.setItem(DELETED, JSON.stringify({ id, name: this.name }));
      } catch {
        // no Undo button, but the pad is in the trash
      }
      window.location.assign("/pads");
    } catch {
      this.say("Not deleted: there is no connection", true);
    }
  }
}

// differ shows one version with the lines that the other doesn't have marked.
function differ(id: string, text: string, other: string): void {
  const el = document.getElementById(id);
  if (!el) {
    return;
  }
  const has = new Set(other.split("\n"));
  el.replaceChildren(
    ...text.split("\n").flatMap((l) => {
      if (l === "" || has.has(l)) {
        return [l + "\n"];
      }
      const ins = document.createElement("ins");
      ins.textContent = l;
      return [ins, "\n"];
    }),
  );
}
