import { clearUsage, onKey, recordUse, renderRecent, startPolling } from "./dashboard";

// binnacle's page script: the display settings, the theme toggle and the dashboard (./dashboard). The settings live in this browser only
// (localStorage, "binnacle.settings") and only what differs from the default is stored, so a later default reaches
// anyone who never chose. The inline script in the layout applies them before first paint; this keeps them in step
// after that.

type Settings = {
  theme?: "light" | "dark"; // absent = follow the system
  size?: "s" | "l" | "xl"; // absent = default
  font?: "serif" | "hyperlegible"; // absent = sans
  links?: "same"; // absent = a new tab
};

const KEY = "binnacle.settings";

// each setting's attribute on <html> - the CSS reads them
const ATTRS: Record<keyof Settings, string> = {
  theme: "data-theme",
  size: "data-text-size",
  font: "data-font",
  links: "data-links",
};

function load(): Settings {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "{}");
    if (!v || typeof v !== "object") {
      return {};
    }
    // "new" was the choice when the same tab was the default - a new tab is the default now, so it is dropped
    if (v.links === "new") {
      delete v.links;
    }
    return v as Settings;
  } catch {
    return {};
  }
}

function save(s: Settings): void {
  try {
    if (Object.keys(s).length > 0) {
      localStorage.setItem(KEY, JSON.stringify(s));
    } else {
      localStorage.removeItem(KEY);
    }
  } catch {
    // storage off or full: the choice still applies to this page
  }
}

function apply(s: Settings): void {
  const root = document.documentElement;
  for (const key of Object.keys(ATTRS) as (keyof Settings)[]) {
    const v = s[key];
    if (v) {
      root.setAttribute(ATTRS[key], v);
    } else {
      root.removeAttribute(ATTRS[key]);
    }
  }
  // the controls show what is chosen; "" is the default
  document.querySelectorAll<HTMLButtonElement>("button[data-setting]").forEach((b) => {
    const key = b.dataset.setting as keyof Settings;
    b.setAttribute("aria-pressed", String((s[key] ?? "") === (b.dataset.value ?? "")));
  });
}

function dark(s: Settings): boolean {
  return s.theme === "dark" || (!s.theme && window.matchMedia("(prefers-color-scheme: dark)").matches);
}

function onClick(e: MouseEvent): void {
  const target = e.target as Element | null;
  const control = target?.closest<HTMLElement>("[data-setting], [data-action]");
  if (control) {
    const s = load();
    if (control.dataset.action === "reset") {
      save({});
      apply({});
      return;
    }
    if (control.dataset.action === "clear-usage") {
      clearUsage();
      const done = document.getElementById("usage-cleared");
      if (done) {
        done.textContent = "Cleared - nothing opened on this device is remembered now.";
      }
      return;
    }
    if (control.dataset.action === "theme-toggle") {
      s.theme = dark(s) ? "light" : "dark";
    } else if (control.dataset.setting) {
      const key = control.dataset.setting as keyof Settings;
      const value = control.dataset.value ?? "";
      if (value) {
        (s as Record<string, string>)[key] = value;
      } else {
        delete s[key];
      }
    }
    save(s);
    apply(s);
    return;
  }
  // links to other sites open in a new tab unless Settings says this tab. The link gets a target just before the
  // browser follows it, so the browser opens the tab itself; a modified click keeps the browser's own meaning
  const a = target?.closest<HTMLAnchorElement>("a[href]");
  if (a) {
    recordUse(a);
  }
  if (a && a.origin !== window.location.origin && !e.ctrlKey && !e.metaKey && !e.shiftKey && e.button === 0) {
    if (load().links === "same") {
      a.removeAttribute("target");
    } else {
      a.target = "_blank";
      a.rel = "noopener";
    }
  }
}

apply(load());
document.addEventListener("click", onClick);
// a middle click opens a link too, in a new tab
document.addEventListener("auxclick", (e) => {
  const a = (e.target as Element | null)?.closest<HTMLAnchorElement>("a[href]");
  if (a && e.button === 1) {
    recordUse(a);
  }
});
document.addEventListener("keydown", onKey);
renderRecent();
startPolling();
// coming back to the tab (links open in a new one) shows what was just opened
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") {
    renderRecent();
  }
});
