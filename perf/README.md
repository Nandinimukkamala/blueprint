# Performance test data

`stress-document.md` and `stress-document.edited.md` are **synthetic** documents for performance testing only.
They describe no real system and are not evaluation samples (`make eval` reads `sample/`, never this folder).

They are generated, deterministically, by `go run ./cmd/stressdoc` (from `backend/`). The edited file differs from the
original in one paragraph and is used to measure incremental re-analysis (`make perf-incremental`).
