# 07 — React application

## Scope
A real working UI over the API. Start the frontend scaffold after spec 01 so it grows with the backend.

## Setup
Vite + React 18 + TypeScript strict, TanStack Query, React Router, AG Grid Community, Mermaid, Vitest + React Testing Library. A typed API client module (one function per endpoint, response types in `src/api/types.ts`). Token kept in memory + `sessionStorage` fallback; 401 redirects to login.

## Pages and components
1. **Login / Register**.
2. **Projects**: list + create + delete.
3. **Project detail** with tabs:
   - **Documents**: upload (drag and drop, progress, duplicate/type/size errors), list, status, delete, chunk preview.
   - **Analysis**: "Analyze" button, live job progress (SSE: stage, batch x of y, warnings), version selector, summary (counts, assumed counts, tokens).
   - **Model**: AG Grid tables for entities (expand row = fields, relationships), roles, screens, modules, permissions matrix. Filter by `stated` / `assumed`. Click any item -> **Evidence drawer**.
   - **Agents**: agent picker (Backend, Frontend, Architecture, Security), chat-style Q&A with streamed tool activity, citations as clickable chips, "Run all" with progress.
   - **Artifacts**: ER diagram and module diagram (Mermaid, with zoom and export SVG), folder tree (collapsible, copy), DDL (copy/download), endpoints table, UI previews (renderer), security findings grid with severity filters.
   - **Versions**: pick two versions and view the diff (spec 08).
4. **Evidence drawer**: quote highlighted in the surrounding chunk text, document name, page/heading path, status badge (`stated`/`assumed` + reason).
5. **UI spec renderer** (`src/render/`): components for each block type in spec 06, driven only by JSON; unknown block types render a visible "unsupported" placeholder instead of crashing.

## Engineering requirements
- Every data view has loading, empty and error states; errors show the server message.
- SSE hook with reconnect and `Last-Event-ID`.
- Large tables use AG Grid virtualization; no render of more than a few hundred DOM rows.
- Mermaid rendering is sandboxed (`securityLevel: "strict"`) and errors are caught per diagram.
- Accessibility basics: labels on inputs, keyboard navigable tabs, focus management in the drawer.
- Never use `dangerouslySetInnerHTML` with model or document text.

## Acceptance criteria
- [ ] Full happy path in the browser: register, create project, upload sample, analyze with live progress, browse model, ask the Backend agent "how many entities?", open the evidence drawer from a citation.
- [ ] Vitest tests: renderer with fixture specs (all block types + unknown type), evidence drawer highlighting, SSE hook reconnect, model table filters.
- [ ] `npm run lint` and `npm run build` pass with no warnings.
- [ ] No console errors in the happy path.
