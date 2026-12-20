## What changes for users

Before:

After:

## How

## Checklist

- [ ] Tests added or updated (fault, healthy case, near miss)
- [ ] Seeded fault and golden report updated if a check changed (`go test ./internal/demo -update`)
- [ ] `make docs` run if findings or output changed
- [ ] No new network use, telemetry, or machine change without confirmation and undo
- [ ] Commits signed off (`git commit -s`)
