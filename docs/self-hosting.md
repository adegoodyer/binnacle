# Self-Hosting
This guide takes you from nothing to a binnacle you can use every day: installed, behind a login and watched. binnacle is the self-hosted start page in this repository. The guide is for anyone comfortable with a terminal, and with Docker or Kubernetes if that is where you'll run it. What goes in the dashboard itself is in [Configuration](configuration.md).

- [What It Needs](#what-it-needs)
- [Put a Login in Front](#put-a-login-in-front)
- [Docker Compose](#docker-compose)
- [Kubernetes](#kubernetes)
- [A Linux Package or Binary](#a-linux-package-or-binary)
- [Settings](#settings)
- [Moving or Keeping Your Pads](#moving-or-keeping-your-pads)
- [Using It as an App](#using-it-as-an-app)
- [Watching It](#watching-it)
- [Upgrading](#upgrading)
- [Checking a Download](#checking-a-download)
- [When Something Is Wrong](#when-something-is-wrong)

## What It Needs
binnacle is one program with no database. It needs a config file to read and a port to listen on, and a folder it can write to if you want [scratch pads](#settings), which are a few named notes kept on the server. It uses a few tens of megabytes of memory. Without pads it writes nothing to disk, so you can run several copies side by side. With them, run one copy, because only one may use the folder.

It runs on Linux (amd64 and arm64) as a container, a package or a plain binary, and on macOS as a binary.

## Put a Login in Front
**binnacle has no login of its own.** Anyone who can reach it can see the addresses of everything you run, so don't put it on the internet without something that signs people in first. These are common choices:

- a reverse proxy that asks a login service about each request, such as Traefik, Caddy or nginx with [Authentik](https://goauthentik.io), [Authelia](https://www.authelia.com) or [oauth2-proxy](https://oauth2-proxy.github.io/oauth2-proxy/)
- a VPN such as WireGuard or Tailscale, with binnacle reachable only through it

Send every path through the login. binnacle needs no exceptions, not even for its app manifest or service worker.

Serve it over HTTPS. Browsers only allow the parts that make it installable and usable offline on an HTTPS address or `localhost`.

## Docker Compose
[examples/compose.yaml](../examples/compose.yaml) runs the made-up lab in this repository:

```bash
git clone https://github.com/adegoodyer/binnacle
cd binnacle
docker compose -f examples/compose.yaml up
```

Open http://localhost:8080 and you'll see the Example Lab. Its links show as down, because its addresses are invented. Press Ctrl+C to stop it.

To make it yours, copy `examples/compose.yaml`, `examples/config/` and `examples/icons/` somewhere of your own and edit `config/binnacle.yaml`. Four details in the Compose file are worth keeping:

- it mounts the config's **folder**, not the file. Many editors save by replacing the file, and a container that mounted the file alone would go on reading the old one
- the port is published on `127.0.0.1` only, so nothing but your own machine and its proxy can reach it
- the container runs as a user with no privileges and a read-only file system, which is all binnacle needs
- the scratch pads are in a volume mounted at `/var/lib/binnacle`. The image has a folder there that belongs to binnacle's user, and a new volume takes that owner. If you mount a folder of your own instead, give it to that user first: `sudo chown 65532:65532 <folder>`

## Kubernetes
[examples/kustomization.yaml](../examples/kustomization.yaml) deploys the same lab to a namespace called `binnacle`:

```bash
kubectl apply -k examples
kubectl -n binnacle port-forward svc/binnacle 8080:80
```

Open http://localhost:8080 while the second command runs, and press Ctrl+C to stop it. For real use, replace the config with yours and add an Ingress or a Gateway route to the Service, through your login.

- **The config** is a ConfigMap mounted as a folder. An edit reaches the pod in about a minute and binnacle reloads it with no restart. Don't mount it with `subPath`, because Kubernetes never updates that kind of mount
- **Your icons** go in a second ConfigMap mounted beside the first, because a ConfigMap can't hold a folder
- **Status checks** leave from the pod. If your cluster uses NetworkPolicies, allow the pod out to each address it checks and into each service that is checked
- **Your scratch pads** are on a 1 GiB PersistentVolumeClaim, from your cluster's default storage class. The Deployment runs one copy and stops it before starting the next, because only one may use the folder, so an update is a gap of a few seconds. If you don't want pads, take out the claim, its volume and `BINNACLE_DATA_DIR`
- **Your beacons** are on the same claim. When you save one, the pod asks its page for a title, so if your cluster uses NetworkPolicies allow the pod out to the internet on ports 80 and 443, or set `BINNACLE_FETCH_TITLES` to `false`
- **Your notes** are fetched by a second container, `git-sync`, which checks a git repository every minute. Give it your own repository, or take it out along with `sources` in the config if you have no notes. The example's 128 MB memory limit is enough for about 2,000 notes (they take around 70 MB), so raise it if you have many more

## A Linux Package or Binary
Every release has packages and archives on the [releases page](https://github.com/adegoodyer/binnacle/releases). Download the one for your system:

| File | For | How to install it |
| ---- | --- | ----------------- |
| `.deb` | Debian, Ubuntu | `sudo apt install ./binnacle_*.deb` |
| `.rpm` | Fedora, RHEL | `sudo dnf install ./binnacle_*.rpm` |
| `.apk` | Alpine | `sudo apk add --allow-untrusted ./binnacle_*.apk` |
| `.tar.gz` | Linux and macOS | unpack it and put `binnacle` on your `PATH` |

The packages also install `bn`, a short name for the same program and its [terminal search](terminal.md). Start the server with the path of your config:

```bash
BINNACLE_CONFIG=/etc/binnacle/binnacle.yaml binnacle serve
```

For scratch pads and beacons, also set `BINNACLE_DATA_DIR` to a folder that the user running binnacle can write to.

The packages don't include a service, so to keep it running write one for systemd or whatever your system uses.

## Settings
Settings are environment variables. binnacle won't start with a wrong one, and says which it is.

| Variable | Default | What it does |
| -------- | ------- | ------------ |
| `BINNACLE_CONFIG` | none, it is required | the path of the dashboard's config |
| `BINNACLE_LISTEN` | `:8080` | the address to listen on: `:8080` for every address, `127.0.0.1:8080` for this machine only |
| `BINNACLE_VERSION_FILE` | none | a JSON file, `{"release": "...", "commit": "..."}`, reported in place of the built-in version. It is for deploy tools that record what they deployed |
| `BINNACLE_DATA_DIR` | none | a folder binnacle can write to, where it keeps the scratch pads and the beacons (web addresses saved for later). Without it there are neither. Only one copy of binnacle may use the folder at a time |
| `BINNACLE_FETCH_TITLES` | `true` | `false` saves a beacon without asking its page for a title and description, so binnacle never connects to the internet for one |
| `BINNACLE_SW_OFF` | `false` | `true` makes each browser delete its offline copy ([When Something Is Wrong](#when-something-is-wrong)) |

## Moving or Keeping Your Pads
The pads are plain markdown files in the `pads` folder of `BINNACLE_DATA_DIR`, so a backup of that folder holds all of them.

**Settings > Data** does the same by hand. **Export** saves every pad in a zip, and **Import** adds the pads in such a zip, on this binnacle or another. An import never replaces a pad that has text: if the name is taken, the new pad's name ends in `-imported`. You can also zip your own `.md` files and import those. Their names become the pads' names, so each must be 1 to 40 lower-case letters, digits and dashes.

**Delete all** removes every pad for good, including deleted ones that could still be brought back.

## Moving or Keeping Your Beacons
The beacons are in one file, `beacons/beacons.json` in `BINNACLE_DATA_DIR`, so a backup of that folder has them too. Don't edit the file while binnacle is running, because it reads it only when it starts and the next save would replace your edit.

**Settings > Data** has **Export**, which saves them in a JSON file, and **Import**, which adds the ones in such a file whose address isn't there yet. It never changes a beacon you have. **Delete all** removes every one for good.

## Using It as an App
On a phone, or in Chrome or Edge on a computer, the browser's menu has "Install" or "Add to Home screen". binnacle then opens in a window of its own.

On Android it is also in the Share menu once it is installed. Share a page to it and the beacons page opens with the address filled in, ready to save.

With no connection it opens the dashboard as you last saw it, with an "Offline" mark. The search and the status dots need the server. A page is always asked for from the server first, so the kept copy never hides a newer one, and a login page is never kept.

## Watching It
These addresses are for machines rather than people:

| Address | Answers |
| ------- | ------- |
| `/healthz` | 200 while the program is running. Use it to decide whether to restart it |
| `/readyz` | 200 when it can take requests, 503 while it is stopping |
| `/version` | the release and commit, as JSON |
| `/metrics` | measurements for [Prometheus](https://prometheus.io) |

If you collect metrics, the one to alert on is `binnacle_config_valid`. It is 1 normally and 0 when an edit to the config didn't load and binnacle is still showing the last good one.

Logs are JSON lines on standard output: each request's route, status and duration, and any change in a checked site's status. They never hold what you searched for or your address.

## Upgrading
Read the [changelog](../CHANGELOG.md), then change the image tag or install the new package. There is no data to migrate, and your scratch pads stay as they are. Until version 1.0, a new minor version such as 0.9 may change the config's format, and the changelog will say so.

The image has three kinds of tag. `0.9.0` never changes, `0.9` follows the fixes to 0.9, and `latest` follows every release.

Run the new version's `binnacle check` on your config before you switch:

```bash
docker run --rm -v "$PWD:/work:ro" ghcr.io/adegoodyer/binnacle:latest check /work/config/binnacle.yaml
```

Run it from the folder that holds `config/` and `icons/`. It prints `ok` when the new version can read the config.

## Checking a Download
Releases are built by this repository's GitHub Actions and signed there. With the [GitHub CLI](https://cli.github.com) you can prove that a file or image came from them:

```bash
gh attestation verify binnacle_0.9.0_linux_amd64.tar.gz -R adegoodyer/binnacle
gh attestation verify oci://ghcr.io/adegoodyer/binnacle:0.9.0 -R adegoodyer/binnacle
```

Each ends with a line saying that verification succeeded. If one fails, don't run what you downloaded.

## When Something Is Wrong
| What you see | What to do |
| ------------ | ---------- |
| it won't start and names a setting | set or correct that variable ([Settings](#settings)) |
| it won't start and lists problems in the config | fix each line it names. It needs one good config to start with |
| a red banner, "Config not loaded" | the last edit has a mistake and the page shows the version before it. Run `binnacle check` for the whole list |
| an edit doesn't show, and there is no banner | the container can't see the change. Mount the folder rather than the file, and don't use `subPath` |
| a dot is red but the site works | hold the pointer over the dot for the reason. The server does the asking, so test the address from where binnacle runs |
| a dot is green but the site is down | a login proxy is answering for it. Give the entry its own `check:` address ([Status Checks](configuration.md#status-checks)) |
| a browser keeps showing something old | set `BINNACLE_SW_OFF=true` and restart. Each browser deletes its offline copy the next time it opens binnacle. Take the setting off once they all have |

If none of these helps, [open an issue](https://github.com/adegoodyer/binnacle/issues) with the version from Settings > About and what the log says. Take your own host names out first.
