// copy puts text on the clipboard, and says whether it could.
export async function copy(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // browsers give no clipboard to a page served over plain http, as many homelabs are: the old way still works there
    const t = document.createElement("textarea");
    t.value = text;
    t.setAttribute("readonly", "");
    t.className = "sr-only";
    document.body.append(t);
    t.select();
    const ok = document.execCommand("copy");
    t.remove();
    return ok;
  }
}

let hide = 0;

// say shows a short message at the bottom of the page, which a screen reader reads out too.
export function say(text: string): void {
  const el = document.getElementById("toast");
  if (!el) {
    return;
  }
  el.textContent = text;
  window.clearTimeout(hide);
  hide = window.setTimeout(() => {
    el.textContent = "";
  }, 2000);
}

// undo shows a message with an Undo button for ten seconds. act does it, and returns what went wrong if anything did.
export function undo(text: string, act: () => Promise<string>): void {
  const el = document.getElementById("toast");
  if (!el) {
    return;
  }
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = "Undo";
  b.addEventListener("click", () => {
    void act().then((wrong) => {
      if (wrong) {
        say(wrong);
      }
    });
  });
  el.replaceChildren(text, b);
  window.clearTimeout(hide);
  hide = window.setTimeout(() => {
    el.textContent = "";
  }, 10_000);
}
