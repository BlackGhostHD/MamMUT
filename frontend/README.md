# MamMUT frontend

Vue 3 + TypeScript + Vite UI for the repository analyzer. The interface uses the
blueprint-only layout with a sticky report rail, a graph file search, and a
persisted high-contrast switch (also honoring `prefers-contrast: more`). Submit a public git
repository URL and the backend clones it, parses supported files with
tree-sitter, and returns per-language and per-file statistics plus a file-level
dependency graph.

The graph renders with Cytoscape from a deterministic spring simulation: import
edges act as springs, each Louvain community has a much stronger inward spring,
and short-range repulsion keeps connected blobs readable. The **Re-flow** action
re-seeds the simulation; community centroids repel each other so blobs do not
merge. Clicking a community in the sticky legend or the coupling table isolates
it and dims the rest. Community labels are AI-generated
when the backend has a model key, otherwise directory-derived. Language chips
filter the graph and recompute displayed degrees, cohesion, and modularity. The
coupling table shows every community's size, internal/external edges, and
cohesion; import cycles and the node inspector expose traceable evidence.

A deterministic **Fix first** quality report ranks the most actionable signals
from lint findings, hotspots, communities, import cycles, and parse errors.
Clicking a file-bearing row focuses that node in the graph. The report can be
exported as Markdown. A separate **Architecture read** derives layer traffic,
architecture shapes, pattern-name signals, and structural risks from paths and
resolved imports; it is explicitly heuristic and makes no model call.

History comes from the repository's past commits: total commits/date range,
recent commits, before/after `2025-03-01` period totals, churn hotspots, and
co-change pairs ("changes together"). Co-change ignores the newest 12 commits
shown as Recent commits so in-flight work does not dominate; the section labels
the exclusion. The per-file table shows the 200 largest
files; the rendered graph is capped at 300 connected files and 2,000 edges, with
a notice when capped. Communities, coupling, modularity, and cycles are computed
on the full import graph; only rendering is capped. Parsing and language stats
remain complete.

Semgrep findings render in a Code smells table with severity, rule, location, and
message, plus per-rule counts. If Semgrep is unavailable, the section reports the
install hint instead.

Completed analyses are kept in `localStorage` (last five per browser, deduplicated
by repository + commit). The Recent analyses list reopens a stored result without
re-running the backend; Clear removes the local history.

**Cached demos** live in `public/demo/`: Artemis, Django and Spring Framework.
Each has a full analysis and a cached AI assessment; the UI replays the initial
analysis steps and a short simulated assessment without cloning, calling a model,
or writing to history.

The on-demand LLM review receives the top actionable findings with exact paths
and line ranges, plus hotspots, communities, and cycles. The server rejects
invented paths and returns validated `evidence_paths`; the UI renders each as a
source link to the cited line.

Analysis runs through the async job API: the UI starts a job, opens an
`EventSource` on `/api/analyze/jobs/{id}/events`, and renders all analysis steps
up front. The current step has a spinner; completed steps are checked. No polling.

## Run

The Vite dev server proxies `/api` to `http://localhost:8888`, so start both:

```sh
# terminal 1
cd ../backend && go run .

# terminal 2
pnpm install
pnpm dev
```

`pnpm build` type-checks with `vue-tsc` and bundles to `dist/`.
`pnpm preview` also proxies `/api` to the backend.

## Generated API client

Huma exposes the OpenAPI document at `/openapi.json`. Code generation is driven
by the backend, so the spec cannot drift from the Go handlers:

```sh
pnpm gen:api
```

That command runs `backend/cmd/genspec`, writes `openapi.json`, and generates
`src/api/schema.d.ts` with `openapi-typescript`. `src/api/client.ts` wraps the
generated paths with `openapi-fetch`; the UI uses only that client. Rerun
`pnpm gen:api` after changing backend request or response types, then commit the
updated `openapi.json` and `src/api/schema.d.ts`.
