## What changes

<!-- What this pull request does and why. Link the issue it closes, e.g. "Closes #12". -->

## How it was tested

<!-- Commands you ran and what you checked by hand. -->

## Checklist

- [ ] Exactly one label: `major`, `minor` or `patch` (without one, `patch` applies)
- [ ] `VERSION` and tags are unchanged; text that names a version uses `@@VERSION@@`
- [ ] `go vet ./...` and `go test ./... -race` pass; for changes in `web/` also `npm --prefix web test`
- [ ] Documentation in `docs/` is updated where behavior changed
- [ ] Every commit is signed off (`git commit -s`)
