# Examples
A made-up homelab, "Example Lab", to try binnacle with and to copy as a start for your own. Every name and host in it is invented: `example.internal` is reserved for examples and never resolves.

| File | What it is |
| ---- | ---------- |
| [config/binnacle.yaml](config/binnacle.yaml) | the config: an environment set, status checks, web search, a notes source and the platform's groups - each setting commented |
| [config/apps.yaml](config/apps.yaml) | the lab's own apps, included by the main file - three apps with environments, extra rows and links |
| [icons/](icons/) | an icon of the lab's own, for ledger - the config's `icons_dir`, mounted beside the config in Compose and as a second ConfigMap on Kubernetes |
| [homer/config.yml](homer/config.yml) | a Homer config of the same lab, for trying `binnacle import homer` |
| [refs/](refs/) | two cheat sheets, the notes the config searches - try `#undo` in Ctrl+K |
| [cli.yaml](cli.yaml) | the settings of `bn`, the terminal search, for this lab - `BINNACLE_CLI_CONFIG=examples/cli.yaml bn undo` |
| [compose.yaml](compose.yaml) | the lab with Docker Compose |
| [kustomization.yaml](kustomization.yaml) and [kubernetes/](kubernetes/) | the lab on Kubernetes, with git-sync keeping the notes up to date |

The tests load this config too, so it always works with the code beside it.

## Docker Compose
From the repository's root:

```bash
docker compose -f examples/compose.yaml up
```

Then open http://localhost:8080. The scratch pads and beacons are kept in a Docker volume called `pads`, so they are still there after `docker compose down`; adding `-v` to that deletes them. The links show as down, because the addresses are invented. Edit `examples/config/binnacle.yaml` while it runs and the page reloads the config within a second; a mistake shows a banner naming the problem and keeps the last good config.

## Kubernetes
From the repository's root:

```bash
kubectl apply -k examples
kubectl -n binnacle port-forward svc/binnacle 8080:80
```

Then open http://localhost:8080. The config is a ConfigMap with a fixed name, mounted as a folder, so `kubectl apply -k examples` after an edit reaches the pod in about a minute with no restart. The scratch pads and beacons are kept on a 1 GiB volume from your cluster's default storage class. The example's notes address is invented, so there are no notes until you give git-sync your own repository. Before using it for real, do that and add a route to the Service behind something that signs you in - binnacle has no login of its own.

## Checking a Config
`binnacle check examples/config/binnacle.yaml` - or `go run ./cmd/binnacle check ...` from a checkout - prints every problem in a config and the files it includes, each with its line.
