// The beacons page: saving an address with its note, editing and deleting one, and Settings > data for them. After each
// change the list and the tags are fetched again and replaced, so the page is always what the server has.

import { say, undo } from "./copy";

export type Saved = { id: string; name: string; exists?: boolean; when?: string };

const LOST = "Not saved: binnacle can't be reached. Your text is still here, so try again in a moment.";

async function send(url: string, method: string, body?: BodyInit): Promise<Response> {
  return fetch(url, { method, body, headers: body ? { "Content-Type": "application/json" } : {}, redirect: "error" });
}

async function problem(res: Response): Promise<string> {
  try {
    const { error } = (await res.json()) as { error?: string };
    if (error) {
      return error[0].toUpperCase() + error.slice(1);
    }
  } catch {
    // not binnacle's own answer
  }
  return `Not saved: the server answered ${res.status}`;
}

// saveBeacon sends text with an address in it, and gives the beacon or what went wrong.
export async function saveBeacon(text: string): Promise<Saved | string> {
  try {
    const res = await send("/beacons", "POST", JSON.stringify({ text }));
    return res.ok ? ((await res.json()) as Saved) : await problem(res);
  } catch {
    return LOST;
  }
}

// refreshBeacons brings the list and the tags up to date, on the beacons page only.
export async function refreshBeacons(): Promise<void> {
  if (!document.getElementById("beacon-list")) {
    return;
  }
  try {
    const res = await fetch(window.location.pathname + window.location.search, { cache: "no-store" });
    const page = new DOMParser().parseFromString(await res.text(), "text/html");
    for (const id of ["beacon-list", "beacon-tags"]) {
      const fresh = page.getElementById(id);
      const old = document.getElementById(id);
      if (fresh && old) {
        old.replaceWith(document.adoptNode(fresh));
      }
    }
  } catch {
    // the change is saved; the list shows it the next time the page is opened
  }
}

export function initBeacons(): void {
  const form = document.getElementById("beacon-new") as HTMLFormElement | null;
  if (!form) {
    return;
  }
  const text = document.getElementById("beacon-text") as HTMLTextAreaElement;
  const said = document.getElementById("beacon-said") as HTMLElement;
  const button = form.querySelector("button") as HTMLButtonElement;
  if (text.value) {
    // from the phone's Share menu: opening this address again later mustn't fill the box again
    window.history.replaceState(null, "", "/beacons");
    text.focus();
    text.setSelectionRange(text.value.length, text.value.length);
  }
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    void (async () => {
      if (button.disabled) {
        return;
      }
      button.disabled = true;
      said.textContent = "Saving…";
      const done = await saveBeacon(text.value);
      button.disabled = false;
      if (typeof done === "string") {
        said.textContent = done;
        return;
      }
      if (done.exists) {
        said.textContent = `Already saved on ${done.when}: ${done.name}. To change its note, use its Edit button.`;
        return;
      }
      text.value = "";
      said.textContent = `Saved: ${done.name}`;
      await refreshBeacons();
    })();
  });
  // Ctrl+Enter saves, in the box and while editing
  document.addEventListener("keydown", (e) => {
    const f = (e.target as Element | null)?.closest<HTMLFormElement>("#beacon-new, .b-edit");
    if (f && e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      f.requestSubmit();
    } else if (f?.classList.contains("b-edit") && e.key === "Escape") {
      close(f);
    }
  });
  document.addEventListener("click", (e) => {
    const b = (e.target as Element | null)?.closest<HTMLElement>("[data-beacon]");
    const card = b?.closest<HTMLElement>(".beacon");
    if (!b || !card) {
      return;
    }
    const edit = card.querySelector<HTMLFormElement>(".b-edit")!;
    if (b.dataset.beacon === "edit") {
      card.querySelector<HTMLElement>(".b-show")!.hidden = true;
      edit.hidden = false;
      edit.querySelector<HTMLElement>("[name=note]")!.focus();
    } else if (b.dataset.beacon === "cancel") {
      close(edit);
    } else if (b.dataset.beacon === "delete") {
      void remove(card.dataset.id ?? "");
    }
  });
  document.addEventListener("submit", (e) => {
    const f = (e.target as Element).closest<HTMLFormElement>(".b-edit");
    if (f) {
      e.preventDefault();
      void change(f);
    }
  });
}

function close(f: HTMLFormElement): void {
  f.reset();
  f.hidden = true;
  const show = f.closest(".beacon")!.querySelector<HTMLElement>(".b-show")!;
  show.hidden = false;
  show.querySelector<HTMLElement>("[data-beacon=edit]")!.focus();
}

async function change(f: HTMLFormElement): Promise<void> {
  const card = f.closest<HTMLElement>(".beacon")!;
  const said = f.querySelector("[role=status]")!;
  const data = new FormData(f);
  said.textContent = "Saving…";
  try {
    const body = { version: card.dataset.version, title: data.get("title"), description: data.get("description"), note: data.get("note") };
    const res = await send(`/beacons/${card.dataset.id}`, "PUT", JSON.stringify(body));
    if (!res.ok) {
      said.textContent = await problem(res);
      return;
    }
  } catch {
    said.textContent = LOST;
    return;
  }
  await refreshBeacons();
  document.querySelector<HTMLElement>(`#b-${card.dataset.id} [data-beacon=edit]`)?.focus();
}

async function remove(id: string): Promise<void> {
  try {
    const res = await send(`/beacons/${id}`, "DELETE");
    if (!res.ok) {
      say(await problem(res));
      return;
    }
  } catch {
    say("Not deleted: binnacle can't be reached");
    return;
  }
  await refreshBeacons();
  undo("Deleted", async () => {
    try {
      const res = await send(`/beacons/${id}/restore`, "POST");
      if (!res.ok) {
        return await problem(res);
      }
    } catch {
      return "Not brought back: binnacle can't be reached";
    }
    say("Brought back");
    await refreshBeacons();
    return "";
  });
}

// initBeaconData wires up Settings > data: importing an exported file, and deleting every beacon.
export function initBeaconData(): void {
  const file = document.getElementById("beacons-file") as HTMLInputElement | null;
  const said = document.getElementById("beacons-said");
  file?.addEventListener("change", () => {
    const f = file.files?.[0];
    file.value = "";
    if (!f || !said) {
      return;
    }
    said.textContent = "Importing…";
    void (async () => {
      try {
        const res = await send("/beacons/import", "POST", f);
        if (!res.ok) {
          said.textContent = await problem(res);
          return;
        }
        const n = (await res.json()) as { added: number; same: number };
        said.textContent = `Added ${n.added}${n.same ? `, and ${n.same} were here already` : ""}.`;
      } catch {
        said.textContent = "Not imported: there is no connection, or the file can't be read";
      }
    })();
  });
  const ask = document.getElementById("beacons-ask") as HTMLDialogElement | null;
  ask?.addEventListener("click", (e) => {
    const what = (e.target as HTMLElement).dataset.ask;
    if (!what) {
      return;
    }
    ask.close();
    if (what === "purge") {
      void (async () => {
        const out = document.getElementById("beacons-purge-said")!;
        try {
          const res = await send("/beacons", "DELETE");
          out.textContent = res.ok ? "Deleted - there are no beacons now." : await problem(res);
        } catch {
          out.textContent = "Not deleted: binnacle can't be reached";
        }
      })();
    }
  });
}
