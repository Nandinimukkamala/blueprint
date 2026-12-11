---
name: go-folder-conventions
description: Conventions for proposing a Go service folder structure per module and entity. Load when the backend agent is asked for a folder structure or project layout.
agents: [backend]
---

# Go folder structure conventions

```
cmd/api/main.go
internal/<module>/
  model.go        entities and enums for the module
  repo.go         database access interface and implementation
  service.go      business rules and state transitions
  handler.go      HTTP handlers and request/response types
migrations/       numbered SQL migrations
```
- One package per module (lowercase, singular: `procurement`, `inventory`).
- Entities that only exist inside another (lines under a header) live in the owner's package.
- Cross-module calls go through service interfaces, not direct table access.
- Domain actions that change state (`submit`, `approve`, `reject`, `close`) are service methods plus one handler each.
- Shared code only in `internal/platform/` (auth, config, logging, database).
