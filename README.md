# MamMUT

MamMUT turns a public git repository into an architecture field report. It clones a
shallow slice of history, parses supported source files with tree-sitter, builds a
file-level import graph with Louvain communities, and ranks quality evidence
around that graph.

## What you get

- Dependency map with import edges, communities, coupling, and cycles.
- A spring graph where each community is held together by strong springs; **Re-flow**
  re-seeds the simulation.
- Commit activity, churn hotspots, and files that change together.
- Semgrep code smells, parse health, and a deterministic **Fix first** ranking.
- Deterministic architecture/layer/pattern insights plus an optional evidence-only LLM review.
- Local report history, Markdown export, source links, graph file search, a sticky report rail,
  and a cached Artemis demo with simulated analysis/AI progress.
- Blueprint-only UI with a persisted high-contrast mode.

## Run

```sh
# backend
cd backend
go run .                 # 127.0.0.1:8888

# frontend
cd ../frontend
pnpm install
pnpm dev                 # :5173, proxies /api
```

`pnpm build` runs `vue-tsc` and Vite. `pnpm gen:api` regenerates the typed client from
the backend OpenAPI document. See `DELIVERABLE.md` for the three judged repositories,
cached demo artifacts and the three-minute demo flow. Start the backend and run
`make recache` to regenerate the cached analyses and reviews.

## Configuration

The backend loads a root `.env`. `CHECK24`, `MAMMUT_AI_API_KEY`, or `LLM_API_KEY`
enables AI community naming and the on-demand review. `GIPHY_API_KEY` is optional:
the progress screen uses Giphy's public web key by default, with a curated fallback.
`ADDR` overrides the listen address.

## Layout

- `backend/internal/analyzer` — clone, parallel parser, layout-independent graph and
  quality facts.
- `backend/internal/server` — Huma API, SSE jobs, AI review endpoint, GIF feed.
- `backend/internal/history` — history and co-change analysis.
- `frontend/src` — Vue 3 + TypeScript report UI.
