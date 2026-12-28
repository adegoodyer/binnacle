// binnacle's service worker (App Factory - Offline): the pages read lately, for an installed app with no network.
//
// - the network wins: a page is asked for first, and the kept copy is used only when there is no network, the
//   server answers 5xx or nothing comes in 3 seconds - so a bad worker can never hold anyone on an old release
// - never kept: a redirect (Authentik's login), an error, another origin's answer, the outpost, search, statuses
// - the release's files sit in a cache named by the build, which a new release replaces; pages read go in a cache of
//   their own
//
// The server serves this file as /sw.js with two constants first: BUILD, and PRECACHE - the offline page and the
// release's CSS, JavaScript and htmx.

/// <reference lib="webworker" />

declare const BUILD: string;
declare const PRECACHE: string[];

const sw = self as unknown as ServiceWorkerGlobalScope;
const SHELL = "binnacle-shell-" + BUILD;
const PAGES = "binnacle-pages";
const TIMEOUT = 3000;

// paths answered by the network only - live, private to the moment, or not the app's
const NEVER = ["/search", "/status", "/metrics", "/healthz", "/readyz", "/version", "/sw.js", "/outpost.goauthentik.io/"];

sw.addEventListener("install", (e) => {
  e.waitUntil(
    (async () => {
      const shell = await caches.open(SHELL);
      await shell.addAll(PRECACHE); // all or nothing: a release missing a file isn't installed
      // the dashboard as it is now, so the app opens offline even before a second visit - but never a login page
      try {
        const res = await fetch("/", { redirect: "manual" });
        if (keepable(res)) {
          await (await caches.open(PAGES)).put("/", res);
        }
      } catch {
        // offline at install: the dashboard is kept the next time it is opened
      }
      await sw.skipWaiting(); // a new release takes over at once
    })(),
  );
});

sw.addEventListener("activate", (e) => {
  e.waitUntil(
    (async () => {
      for (const name of await caches.keys()) {
        if (name.startsWith("binnacle-shell-") && name !== SHELL) {
          await caches.delete(name);
        }
      }
      await sw.clients.claim();
    })(),
  );
});

// keepable is an answer that may be kept: a 200 from the app itself, never a redirect or anything that followed one
function keepable(res: Response): boolean {
  return res.status === 200 && res.type === "basic" && !res.redirected;
}

sw.addEventListener("fetch", (e) => {
  const req = e.request;
  const url = new URL(req.url);
  if (req.method !== "GET" || url.origin !== sw.location.origin || NEVER.some((p) => url.pathname.startsWith(p))) {
    return; // the browser's own handling
  }
  if (url.pathname.startsWith("/static/dist/") || url.pathname.startsWith("/static/vendor/")) {
    e.respondWith(cacheFirst(req)); // a hashed or versioned name never changes
    return;
  }
  const shared = url.pathname === "/beacons" && (url.searchParams.has("text") || url.searchParams.has("url"));
  if (url.pathname === "/pads" || url.pathname.startsWith("/pads/") || url.pathname.startsWith("/beacons/") || shared) {
    // a pad is never kept: an old copy would look like the pad, and could be edited. Nor is what was shared to the app
    if (req.mode === "navigate") {
      e.respondWith(fetch(req).catch(async () => (await caches.match("/offline")) ?? Response.error()));
    }
    return;
  }
  if (req.mode === "navigate") {
    e.respondWith(page(req));
    return;
  }
  e.respondWith(networkFirst(req));
});

async function cacheFirst(req: Request): Promise<Response> {
  const hit = await caches.match(req);
  if (hit) {
    return hit;
  }
  const res = await fetch(req);
  if (keepable(res)) {
    await (await caches.open(SHELL)).put(req, res.clone());
  }
  return res;
}

// page asks the network first. The kept copy answers when there is no network, a 5xx or nothing in 3 seconds; with
// no kept copy a slow answer is waited for and a 5xx shown as it is, so only a missing network means "offline".
async function page(req: Request): Promise<Response> {
  const asked = fetch(req);
  let failed: Response | undefined;
  try {
    const res = await withTimeout(asked);
    if (res.type === "opaqueredirect" || res.redirected) {
      return res; // a login: shown, never kept
    }
    if (res.status < 500) {
      return await keep(PAGES, req, res);
    }
    failed = res;
  } catch {
    // no network, or nothing in 3 seconds
  }
  const kept = await caches.match(req, { cacheName: PAGES });
  if (kept) {
    return kept;
  }
  if (failed) {
    return failed;
  }
  try {
    return await keep(PAGES, req, await asked);
  } catch {
    return (await caches.match("/offline")) ?? Response.error();
  }
}

async function networkFirst(req: Request): Promise<Response> {
  const asked = fetch(req);
  try {
    return await keep(SHELL, req, await withTimeout(asked));
  } catch {
    return (await caches.match(req)) ?? asked;
  }
}

// keep stores a copy of an answer that may be kept, and passes it on. A full cache loses the copy, never the answer.
async function keep(cache: string, req: Request, res: Response): Promise<Response> {
  if (keepable(res)) {
    try {
      await (await caches.open(cache)).put(req, res.clone());
    } catch {
      // storage full
    }
  }
  return res;
}

function withTimeout(p: Promise<Response>): Promise<Response> {
  return new Promise((resolve, reject) => {
    const t = setTimeout(() => reject(new Error("timeout")), TIMEOUT);
    p.then(resolve, reject).finally(() => clearTimeout(t));
  });
}
