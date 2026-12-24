// A note's page: the copy buttons, and the line that a link's #L<n> points at.

async function copy(text: string): Promise<boolean> {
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

function onCopy(e: MouseEvent): void {
  const b = (e.target as Element | null)?.closest<HTMLButtonElement>("button[data-copy]");
  if (!b) {
    return;
  }
  void copy(b.dataset.copy ?? "").then((ok) => {
    b.focus();
    const label = b.querySelector("span");
    const said = document.getElementById("copied");
    if (label) {
      label.textContent = ok ? "Copied" : "Failed";
    }
    if (said) {
      said.textContent = ok ? "Copied" : "The browser didn't allow the copy";
    }
    b.classList.toggle("done", ok);
    window.setTimeout(() => {
      b.classList.remove("done");
      if (label) {
        label.textContent = "Copy";
      }
      if (said) {
        said.textContent = "";
      }
    }, 1500);
  });
}

// showLine marks the line in the address. A line in the middle of a paragraph has no element of its own, so the
// nearest one before it is marked.
function showLine(note: Element): void {
  note.querySelector(".at")?.classList.remove("at");
  const want = Number(/^#L(\d+)$/.exec(window.location.hash)?.[1]);
  if (!want) {
    return;
  }
  let best: Element | undefined;
  let line = 0;
  note.querySelectorAll('[id^="L"]').forEach((el) => {
    const n = Number(el.id.slice(1));
    if (n <= want && n > line) {
      best = el;
      line = n;
    }
  });
  // a heading's line is an empty mark inside it
  const el = best?.matches("span") ? best.parentElement : best;
  el?.closest("details")?.setAttribute("open", "");
  el?.classList.add("at");
  el?.scrollIntoView({ block: "center" });
}

export function initNote(): void {
  const note = document.getElementById("note");
  if (!note) {
    return;
  }
  document.addEventListener("click", onCopy);
  window.addEventListener("hashchange", () => {
    showLine(note);
  });
  showLine(note);
}
