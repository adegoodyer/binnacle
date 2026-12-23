// The display settings: kept in this browser only (localStorage, "binnacle.settings"), and only what differs from the
// default is stored, so a later default reaches anyone who never chose.

export type Settings = {
  theme?: "light" | "dark"; // absent = follow the system
  size?: "s" | "l" | "xl"; // absent = default
  font?: "serif" | "hyperlegible"; // absent = sans
  links?: "same"; // absent = a new tab
  menu?: "hidden"; // absent = the side menu shows
};

export const KEY = "binnacle.settings";

// each setting's attribute on <html> - the CSS reads them
export const ATTRS: Record<keyof Settings, string> = {
  theme: "data-theme",
  size: "data-text-size",
  font: "data-font",
  links: "data-links",
  menu: "data-menu",
};

export function load(): Settings {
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

export function save(s: Settings): void {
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

// opensInNewTab is whether a link to another site opens in a new tab - the default (ADR 0021) unless Settings says
// this tab.
export function opensInNewTab(): boolean {
  return load().links !== "same";
}
