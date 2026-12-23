# kubectl

## Looking Around
```bash
# everything in a namespace
kubectl -n <namespace> get all

# why a pod won't start
kubectl -n <namespace> describe pod <pod>
kubectl -n <namespace> logs <pod> --previous
```

## Changing Things
```bash
# restart a deployment's pods, one at a time
kubectl -n <namespace> rollout restart deployment/<name>
```
