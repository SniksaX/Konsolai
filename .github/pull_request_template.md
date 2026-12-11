## What and why

Describe the change and the problem it solves. Link the issue or backlog item
when there is one.

## Verification

Paste the real command output (not a summary) for the checks that matter:

```sh
go vet ./...
go test ./... -count=1
```

For web changes:

```sh
cd web && npx tsc --noEmit && npm test && npm run build
```

## Checklist

- [ ] No config, secret or migration change. An additive migration is listed above and pinned in `scripts/check-v051-freeze.py`.
- [ ] Commit titles are `[TYPE|SIZE] Title` with a first line of at most 72 characters.
- [ ] `scripts/check-commit-msg.sh --range <base>..HEAD` passes.
- [ ] `scripts/check-v051-freeze.py` passes.
- [ ] Docs updated when behavior, flags, settings or the API changed.
- [ ] `agents.enabled` keeps its default `false` (scouts stay opt-in).
- [ ] The verification section above contains real command output.
