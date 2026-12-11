# UI spec fixtures (shared contract)

Used by the backend tests (`backend/internal/render`) and, from spec 07 on, by the React renderer tests.

- `valid/*.json` must pass `render.Validate` and be drawn by the renderer without errors.
- `invalid/*.json` must fail validation. The renderer should still show a visible "unsupported" placeholder for
  an unknown block type (`unknown-block.json`) instead of crashing.

If you change the schema in `backend/internal/render/schema.go`, change these files in the same step.
