# Demo script (about 5 minutes)

Needs the stack running (`make up`) and, for a real analysis, `LLM_PROVIDER=gemini` with a key and model in `.env`.
Screenshots of the main views (fixture data) are in `docs/screenshots/`.

1. **Sign up** at <http://127.0.0.1:18081>, create a project. An empty project shows the three steps and a sample button.
2. **Analyze.** Press *Try with the sample purchase order document*. The Analysis tab shows stages, a progress bar and a live
   "Found so far: N entities, N roles, N screens" line. Cancel from the API with `POST /api/jobs/{id}/cancel` if needed.
3. **Explore.** Entities, roles, modules and permissions. Every item links to the quote it came from (the evidence drawer).
   Filter by *stated* or *assumed*.
4. **Review.** *Assumed items*: confirm, edit or reject; your decision survives the next analysis. *Gaps* lists what the
   documents leave open. *Decision history* shows every change; *Undo last decision* walks them back.
5. **Screens.** Pick a screen and switch *View as* to Storekeeper: price columns disappear (a field restriction found in the document).
6. **Ask and Artifacts.** Ask the backend agent a question; use *Generate all artifacts* for DDL, ER diagram, endpoints, UI specs and security findings.
   Export the model (.md), schema (.sql), OpenAPI (.json), all (.zip), or a diagram as SVG.
7. **Versions.** Upload another document, analyze again, and compare two versions.
8. **Keyboard.** `Ctrl+K` opens the command palette (sections, entities, screens). Dark mode is in the header.

Quality checks: `make test`, `make test-int`, `make e2e-web`, `make eval` (real model), `make secrets-scan`.
