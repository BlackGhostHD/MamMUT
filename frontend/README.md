# MamMUT frontend

Vue 3 + TypeScript + Vite UI for the repository analyzer. Submit a public git
repository URL and the backend clones it, parses supported files with
tree-sitter, and returns per-language and per-file statistics plus a file-level
dependency graph.

The graph renders with Cytoscape (lazy-loaded), using a force layout. Node size
grows with import connections; color marks a Louvain community detected from the
import topology. Community labels are directory-derived for readability. Language
chips filter the graph to a subset of languages and recompute displayed degrees,
cohesion, and modularity. The legend shows community size and cohesion; the node
panel shows in/out degrees and instability (`out / total`). Isolated files (no
resolved imports) are omitted and reported below the graph.

The per-file table shows the 200 largest files. The rendered graph is capped at
300 connected files and 2,000 edges, with a notice when capped; parsing and
language stats remain complete.

Analysis runs through the async job API: the UI starts a job, opens an
`EventSource` on `/api/analyze/jobs/{id}/events`, and updates the progress bar
and current file from SSE `status` events. No polling. The stream closes after
the terminal `complete` or `error` event; EventSource reconnects automatically if
the connection drops.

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
