# MamMUT backend

Go API built with [Huma v2](https://huma.rocks/) on the standard library
`http.ServeMux`. It clones a public git repository, parses source files with
tree-sitter community grammars, and returns aggregate and per-file statistics.

## Run

```sh
go run .            # listens on :8888; override with ADDR=:9000
go run ./cmd/genspec -out ../frontend/openapi.json
```

Huma serves interactive docs at `/docs` and the OpenAPI document at
`/openapi.json`.

Requires a C toolchain because the tree-sitter bindings use cgo, plus `git`.

## API

`POST /api/analyze`

```json
{ "repo_url": "https://github.com/tree-sitter/tree-sitter-go" }
```

Returns totals, duration, per-language rows, every parsed file, and a file-level
dependency graph. Each graph node has lines, bytes, AST nodes, and in/out/degree
counts; edges point from importer to imported file.

For progress, use the async API:

```text
POST /api/analyze/jobs          -> 202 {"id":"..."}
GET  /api/analyze/jobs/{id}     -> state, counters, current file, result/error
```

`state` moves through `queued`, `cloning`, `scanning`, `parsing`, `finalizing`,
then `complete` or `error`. `files_total`/`files_done` count supported source
files; `files_skipped` in progress is parse-phase skips. The completed `result`
is the same object as the synchronous endpoint.

The graph is partitioned with Louvain modularity optimization over the import
topology (deterministic seed). `modularity` reports Q; each community includes
its size, internal/external edge counts, and cohesion
(`internal / (internal + external)`). Community labels are derived from the
members' dominant directories for readability; the coloring is topological, not
directory-based. Files with no resolved imports are omitted and counted in
`isolated_nodes`; node instability is `out_degree / degree`.

Edges are extracted from imports/includes/requires/uses in the parsed AST and
resolved against the repository's files. Go package imports, Java wildcard
imports, and C# namespace imports are collapsed to one representative file per
package/namespace so a package import does not fan out into every file. All
connected nodes and edges are returned; there is no graph size cap.

Invalid or non-public URLs return 400, clone failures 422, timeouts 504.

## Grammars

Go, JavaScript, TypeScript, TSX, Python, Rust, Java, C, C++, C#, Ruby, PHP, and
Bash, from the official `tree-sitter/tree-sitter-*` grammar modules.

## Safety

- HTTPS/HTTP URLs only; the host is resolved and private, loopback, link-local,
  and carrier-grade-NAT addresses are rejected.
- Shallow clone (`--depth 1`), 90 second clone timeout, prompts and LFS downloads
  disabled. The temporary clone is always removed.
- No file-count, file-size, per-file-result, or graph-size caps: every supported
  file is parsed and returned.
- Hidden directories, `node_modules`, `vendor`, `dist`, `build`, `target`, and
  `third_party` are skipped. Binaries and unsupported extensions count as
  skipped, not parsed.
- The async job endpoint has no overall deadline; the synchronous endpoint keeps
  a 2 minute request timeout. At most two analyses run at once.
