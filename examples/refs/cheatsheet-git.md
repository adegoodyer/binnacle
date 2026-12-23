# Git

## Branches
```bash
# a new branch from main
git switch -c <branch> main

# delete a merged branch, here and on the remote
git branch -d <branch>
git push origin --delete <branch>
```

## Undo
```bash
# the last commit, keeping its changes staged
git reset --soft HEAD~1

# a file back to the last commit
git restore <file>
```
- `git reflog` lists where HEAD has been, so a reset can be undone too
