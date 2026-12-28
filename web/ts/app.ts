import { clearUsage, markSection, onKey, recordUse, renderRows, startPolling, syncPulses, togglePin } from "./dashboard";
import { initBeaconData, initBeacons } from "./beacons";
import { initOffline } from "./offline";
import { initNote } from "./note";
import { askPurge, chooseImport, initPads, initPadData } from "./pads";
import { initPalette } from "./palette";
import { ATTRS, load, menuShown, PHONE, save, type Settings, WIDE } from "./settings";

// binnacle's page script: the display settings (./settings), the theme toggle, the dashboard (./dashboard) and the
// search palette (./palette). The inline script in the layout applies the settings before first paint; this keeps
// them in step after that.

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
  // the browser's and phone's own bars take the theme's colour: a chosen theme sets both, the system's its own
  document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]').forEach((m) => {
    const forDark = s.theme ? s.theme === "dark" : m.media.includes("dark");
    m.content = forDark ? "#21252b" : "#cfdadd";
  });
  document.querySelectorAll("[data-action=menu]").forEach((b) => b.setAttribute("aria-expanded", String(menuShown(s))));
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
    if (control.dataset.action === "pin") {
      togglePin(control.dataset.pin ?? "");
      return;
    }
    if (control.dataset.action === "pads-import") {
      chooseImport();
      return;
    }
    if (control.dataset.action === "pads-purge") {
      askPurge();
      return;
    }
    if (control.dataset.action === "beacons-import") {
      document.getElementById("beacons-file")?.click();
      return;
    }
    if (control.dataset.action === "beacons-purge") {
      (document.getElementById("beacons-ask") as HTMLDialogElement | null)?.showModal();
      return;
    }
    if (control.dataset.action === "menu") {
      const show = !menuShown(s);
      if (PHONE.matches) {
        document.documentElement.toggleAttribute("data-menu-open", show);
      } else if (show === WIDE.matches) {
        delete s.menu; // as it is by default at this width
      } else {
        s.menu = show ? "shown" : "hidden";
      }
    } else if (control.dataset.action === "theme-toggle") {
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
for (const width of [WIDE, PHONE]) {
  width.addEventListener("change", () => apply(load())); // a turned tablet, or a window made narrower
}
// a middle click opens a link too, in a new tab
document.addEventListener("auxclick", (e) => {
  const a = (e.target as Element | null)?.closest<HTMLAnchorElement>("a[href]");
  if (a && e.button === 1) {
    recordUse(a);
  }
});
document.addEventListener("keydown", onKey);
renderRows();
startPolling();
syncPulses();
markSection();
initPalette();
initNote();
initPads();
initPadData();
initBeacons();
initBeaconData();
initOffline();
// coming back to the tab (links open in a new one) shows what was just opened, and pins changed in another tab
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") {
    renderRows();
  }
});
