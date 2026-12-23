// The installed app's side of being offline: registers the service worker (./sw), shows a mark in the top bar while
// there is no connection, and opens the page again from the offline page once there is one.

export function initOffline(): void {
  // browsers allow a worker on https and localhost only; anywhere else the app simply has no offline copy
  if ("serviceWorker" in navigator) {
    navigator.serviceWorker.register("/sw.js").catch(() => {
      // refused (a private window, a sign-in page in place of the script): the app works as before, online
    });
  }
  const mark = document.getElementById("offline-mark");
  const show = () => {
    if (mark) {
      mark.hidden = navigator.onLine;
    }
  };
  show();
  window.addEventListener("offline", show);
  window.addEventListener("online", show);
  if (document.querySelector("[data-offline-page]") && window.location.pathname !== "/offline") {
    waitForServer(); // the offline page is standing in for this address
  }
}

// waitForServer opens the page again once the server answers: asked when the browser says it is online and every 5
// seconds, because the first request after "online" often still fails. A redirect is an answer too - a sign-in.
function waitForServer(): void {
  let asking = false;
  const ask = async () => {
    if (asking) {
      return;
    }
    asking = true;
    try {
      const res = await fetch("/healthz", { cache: "no-store", redirect: "manual" });
      if (res.ok || res.type === "opaqueredirect") {
        window.location.reload();
        return;
      }
    } catch {
      // not yet
    }
    asking = false;
  };
  window.addEventListener("online", ask);
  window.setInterval(ask, 5000);
}
