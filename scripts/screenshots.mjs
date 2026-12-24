// The README's screenshots: the example lab, light and dark. Run by `task screenshots`, in Playwright's container.
// The lab's addresses are invented, so a stand-in server answers its status checks: everything up but one.
import http from "node:http";
import { spawn } from "node:child_process";
import { cpSync, readFileSync, writeFileSync } from "node:fs";
import { chromium } from "playwright";

const releases = { ledger: ["8c1f04de", "v2.4.0", "v2.3.1"], pantry: ["51b7a90c", "v0.9.0", "v0.9.0"], garden: ["", "", "v1.0.2"], graphs: ["", "", "13.4.0"], logs: ["", "", "3.7.11"], secrets: ["", "", "2.2.2"] };
http.createServer((q, r) => {
  const [, app, env] = q.url.match(/^\/version\/([a-z]+)-?([a-z]*)/) ?? [];
  r.writeHead(q.url.includes("pantry-staging") ? 503 : 200);
  r.end(app ? JSON.stringify({ version: releases[app][{ dev: 0, staging: 1 }[env] ?? 2] }) : "");
}).listen(9000);
cpSync("/src/examples", "/tmp/lab", { recursive: true });
for (const f of ["binnacle.yaml", "apps.yaml"]) {
  const p = "/tmp/lab/config/" + f;
  // each entry on the lab's own hosts gets a check at the stand-in
  let name = "", envs = false;
  writeFileSync(p, readFileSync(p, "utf8").split("\n").flatMap((l) => {
    name = l.match(/^      - name: (.*)/)?.[1].toLowerCase().replace(/ /g, "-") ?? name;
    envs = l.includes("{env}");
    if (/^        version: /.test(l)) return [`        version: http://127.0.0.1:9000/version/${name}${envs ? "-{env}" : ""}`];
    return /^        url: .*example\.internal/.test(l) ? [l, `        check: http://127.0.0.1:9000/${name}${envs ? "-{env}" : ""}`] : [l];
  }).join("\n"));
}
const app = spawn("/src/.bin/binnacle-screenshots", ["serve"], { env: { BINNACLE_CONFIG: "/tmp/lab/config/binnacle.yaml", BINNACLE_LISTEN: "127.0.0.1:8080" }, stdio: ["ignore", "ignore", "inherit"] });
const browser = await chromium.launch();
await new Promise((r) => setTimeout(r, 3000)); // the first round of checks
for (const colorScheme of ["light", "dark"]) {
  const page = await browser.newPage({ viewport: { width: 1280, height: 680 }, deviceScaleFactor: 1.5, colorScheme });
  await page.goto("http://127.0.0.1:8080/", { waitUntil: "networkidle" });
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path: `/src/docs/images/dashboard-${colorScheme}.png` });
}
await browser.close();
app.kill();
process.exit(0);
