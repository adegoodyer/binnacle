// The README's pictures of the example lab, light and dark: the dashboard, three phone screens, and the frames of the
// search demo. Run by `task screenshots`, in Playwright's container. The lab's addresses are invented, so a stand-in
// server answers its status checks: everything up but one.
import http from "node:http";
import { spawn } from "node:child_process";
import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { chromium } from "playwright";

const releases = { ledger: ["8c1f04de", "v2.4.0", "v2.3.1"], certs: ["51b7a90c", "v0.9.0", "v0.9.0"], runners: ["", "", "v1.0.2"], graphs: ["", "", "13.4.0"], logs: ["", "", "3.7.11"], secrets: ["", "", "2.2.2"] };
http.createServer((q, r) => {
  const [, app, env] = q.url.match(/^\/version\/([a-z]+)-?([a-z]*)/) ?? [];
  r.writeHead(q.url.includes("certs-staging") ? 503 : 200);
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
    if (l.includes("/data/refs/notes")) return [l.replace("/data/refs/notes", "/tmp/lab/refs")];
    if (/^        version: /.test(l)) return [`        version: http://127.0.0.1:9000/version/${name}${envs ? "-{env}" : ""}`];
    return /^        url: .*example\.internal/.test(l) ? [l, `        check: http://127.0.0.1:9000/${name}${envs ? "-{env}" : ""}`] : [l];
  }).join("\n"));
}
mkdirSync("/tmp/data");
const at = "http://127.0.0.1:8080";
const app = spawn("/src/.bin/binnacle-screenshots", ["serve"], { env: { BINNACLE_CONFIG: "/tmp/lab/config/binnacle.yaml", BINNACLE_DATA_DIR: "/tmp/data", BINNACLE_LISTEN: "127.0.0.1:8080" }, stdio: ["ignore", "ignore", "inherit"] });
const browser = await chromium.launch();
await new Promise((r) => setTimeout(r, 3000)); // the first round of checks

const pads = {
  "on-call": "certs staging is down: HTTP 503 since the last deploy\nthe restore test runs on Thursday\nsilence the node-2 alerts during the upgrade\n",
  "cluster-upgrade": "# Saturday\n- [x] back up etcd\n- [ ] drain node-2, then node-3\n- [ ] watch the ledger rollout\n\nkubectl drain node-2 --ignore-daemonsets --delete-emptydir-data\nkubectl uncordon node-2\n\nthe old kubelet config is in ~/backup/node-2\n",
};
for (const [name, text] of Object.entries(pads)) {
  await fetch(at + "/pads", { method: "POST", body: JSON.stringify({ name }) });
  const { version } = await (await fetch(`${at}/pads/${name}/state`)).json();
  const res = await fetch(`${at}/pads/${name}`, { method: "PUT", headers: { "If-Match": `"${version}"` }, body: text });
  if (!res.ok) throw new Error(`pad ${name}: ${res.status}`);
}

const open = async (colorScheme, width, height, deviceScaleFactor) => {
  const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor, colorScheme, locale: "en-GB", reducedMotion: "reduce", serviceWorkers: "block", bypassCSP: true, permissions: ["clipboard-read", "clipboard-write"] });
  const page = await context.newPage();
  await page.goto(at, { waitUntil: "networkidle" });
  await page.evaluate(() => document.fonts.ready);
  return page;
};
const type = async (page, q) => {
  const answer = page.waitForResponse((r) => r.url().endsWith("/search") && JSON.parse(r.request().postData()).q === q);
  await page.fill("#p-q", q);
  await answer;
  await page.waitForTimeout(100);
};

await Promise.all(["light", "dark"].flatMap((scheme) => [dashboard(scheme), demo(scheme), phones(scheme)]));
await browser.close();
app.kill();
process.exit(0);

async function dashboard(scheme) {
  const page = await open(scheme, 1280, 680, 1.5);
  // links opened before, and two of them pinned
  await page.evaluate(() => {
    const used = ["ledger|dev", "graphs", "ledger|prod", "deploys", "certs|staging", "logs"];
    localStorage.setItem("binnacle.usage", JSON.stringify(Object.fromEntries(used.map((id, i) => [id, { count: 1, last: Date.now() - i * 1000, score: 1 }]))));
    localStorage.setItem("binnacle.pins", JSON.stringify(["ledger|dev", "graphs"]));
  });
  await page.reload({ waitUntil: "networkidle" });
  await page.screenshot({ path: `/src/docs/images/dashboard-${scheme}.png`, fullPage: true });
}

// demo writes the search demo as frames and a list of how long each one shows, which ffmpeg turns into a GIF
async function demo(scheme) {
  const dir = `/src/.bin/demo-${scheme}`;
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir, { recursive: true });
  const page = await open(scheme, 960, 600, 1.5);
  let n = 0;
  let list = "";
  const frame = async (seconds) => {
    const f = `${String(n++).padStart(3, "0")}.png`;
    await page.screenshot({ path: `${dir}/${f}` });
    list += `file ${f}\nduration ${seconds}\n`;
  };
  // what is pressed, over everything: a popover shown after the search box is above it
  const say = (keys, text) =>
    page.evaluate(([keys, text, dark]) => {
      document.getElementById("demo-keys")?.remove();
      if (!text) return;
      const el = document.createElement("div");
      el.id = "demo-keys";
      el.popover = "manual";
      el.style.cssText = "position:fixed;inset:auto 0 26px;margin:auto;width:max-content;padding:10px 18px;border:0;border-radius:12px;font:500 17px var(--f-ui);box-shadow:0 6px 24px #0006;" + (dark ? "background:#eef2f4;color:#10161b" : "background:#10161b;color:#f3f6f8");
      for (const k of keys) {
        const kbd = document.createElement("kbd");
        kbd.textContent = k;
        kbd.style.cssText = "display:inline-block;margin-right:7px;padding:2px 9px;border:1px solid #8b98a0;border-bottom-width:3px;border-radius:6px;font:500 15px var(--font-mono)";
        el.append(kbd);
      }
      el.append(text);
      document.body.append(el);
      el.showPopover();
    }, [keys, text, scheme === "dark"]);
  const write = async (q, from = 1) => {
    for (let i = from; i <= q.length; i++) {
      await type(page, q.slice(0, i));
      await frame(i === q.length ? 0.3 : 0.09);
    }
  };

  await frame(1);
  await say(["Ctrl", "K"], "opens the search");
  await frame(1.2);
  await page.keyboard.press("Control+k");
  await page.waitForTimeout(150);
  await say(["Ctrl", "K"], "opens the search");
  await frame(0.5);
  await say([], "Your links, by any part of their names");
  await write("led stag");
  await say(["Enter"], "opens the link");
  await frame(1.8);

  await say(["#"], "searches your notes, down to the line");
  await type(page, "#");
  await frame(0.5);
  await write("#undo commit", 2);
  await say(["Ctrl", "Enter"], "copies the command");
  await frame(1.8);
  await page.keyboard.press("Control+Enter");
  await page.waitForTimeout(250);
  await say();
  await frame(1.8);

  await page.keyboard.press("Control+k");
  await page.waitForTimeout(150);
  await say(["!"], "searches your scratch pads");
  await type(page, "!");
  await frame(1);
  await write("! drain node", 2);
  await say(["Enter"], "opens the pad at that line");
  await frame(1.6);
  await page.keyboard.press("Enter");
  await page.waitForSelector(".pad-mark");
  await page.waitForTimeout(200);
  await frame(2.6);
  writeFileSync(`${dir}/frames.txt`, "ffconcat version 1.0\n" + list + `file ${String(n - 1).padStart(3, "0")}.png\n`);
}

// phones puts three phone screens side by side on a transparent background
async function phones(scheme) {
  const page = await open(scheme, 390, 800, 2);
  const shots = [];
  const shot = async () => shots.push((await page.screenshot()).toString("base64"));
  await shot();
  await page.click(".search-icon");
  await type(page, "ledger");
  await shot();
  await page.goto(at + "/pads/cluster-upgrade", { waitUntil: "networkidle" });
  await shot();
  const sheet = await browser.newPage({ viewport: { width: 1290, height: 850 }, deviceScaleFactor: 1.5 });
  const edge = scheme === "dark" ? "#3b4851" : "#aebbc0";
  await sheet.setContent(`<style>body{margin:0;display:flex;justify-content:space-between;padding:16px 20px}img{width:380px;border:5px solid ${edge};border-radius:38px;box-shadow:0 8px 18px #0003}</style>` + shots.map((b) => `<img src="data:image/png;base64,${b}">`).join(""));
  await sheet.waitForTimeout(200);
  await sheet.screenshot({ path: `/src/docs/images/phone-${scheme}.png`, omitBackground: true });
}
