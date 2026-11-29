# MamMUT backend

Go API built with [Huma v2](https://huma.rocks/) on the standard library
`http.ServeMux`. It clones a public git repository, parses source files with
tree-sitter community grammars, and returns aggregate and per-file statistics.

## Run

```sh
go run .            # listens on 127.0.0.1:8888; override with ADDR=:9000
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

Returns totals, duration, per-language rows, the 200 largest parsed files, and a
file-level dependency graph. `file_list_truncated` reports when the per-file
list is capped. Each graph node has lines, bytes, AST nodes, and in/out/degree
counts; edges point from importer to imported file.

For progress, use the async job API:

```text
POST /api/analyze/jobs                -> 202 {"id":"..."}
GET  /api/analyze/jobs/{id}/events    -> text/event-stream status events
GET  /api/analyze/jobs/{id}           -> one-off status snapshot
```

The SSE stream emits `status` events containing the same payload as the
snapshot endpoint, sends a heartbeat comment every 15 seconds, and closes after
`complete` or `error`. `state` moves through `queued`, `cloning`, `scanning`,
`parsing`, `history`, `linting`, `graphing`, `naming`, `finalizing`, then
`complete` or `error`. `files_total`/`files_done` count supported source files;
`files_skipped` in progress is parse-phase skips. The completed `result` is the
same object as the synchronous endpoint.

The graph is partitioned with Louvain modularity optimization over the full
resolved import topology (deterministic seed). `modularity` reports Q; each
community includes its size, internal/external edge counts, cohesion
(`internal / (internal + external)`), and a representative `example_path`.
Community labels come from the configured LLM when available, otherwise from
dominant directories. Strongly connected import cycles are computed on the full
graph and returned in `graph.cycles` (largest first, capped at 50);
`total_cycles` reports the uncapped count. Each file node carries up to 12
declaration names in `symbols` for naming and inspection. Files with no resolved
imports are omitted and counted in `isolated_nodes`; node instability is
`out_degree / degree`.

Edges are extracted from imports/includes/requires/uses in the parsed AST and
resolved against the repository's files. Go package imports, Java wildcard
imports, and C# namespace imports are collapsed to one representative file per
package/namespace so a package import does not fan out into every file. Only the
rendered node/edge sets are capped at 300 connected files (highest degree first)
and 2,000 edges; communities, coupling, modularity, and cycles always use the
full graph. `truncated`, `total_edges`, `total_nodes`, and `isolated_nodes`
report the rendering reduction. Parsing and language stats remain complete.

Invalid or non-public URLs return 400, clone failures 422, timeouts 504.

## Grammars

Go, JavaScript, TypeScript, TSX, Python, Rust, Java, C, C++, C#, Ruby, PHP, and
Bash, from the official `tree-sitter/tree-sitter-*` grammar modules.

## Parsing

Supported files are parsed in parallel by a bounded worker pool with a parser per
worker. Template sources (`*.tera.rs`, Jinja, Handlebars, and Tera block-tag
content) are skipped instead of counted as syntax errors. Files under
`testdata`, `fixtures`, or `tests/data` are skipped only when their parse produces
ERROR/MISSING nodes, so intentionally invalid parser fixtures do not poison the
report. Test sources and generated binding sources remain in the graph but their
parser ERROR nodes are not scored, since those files may deliberately exercise
invalid syntax.

## History and hotspots

The clone keeps the default branch's commit history since `2024-01-01` with
`--filter=blob:none --shallow-since=2024-01-01` (enough for the March 2025
before/after split without fetching years of unused history). `history` includes total commit count, date range, recent
commits, before/after `2025-03-01` period totals, per-file churn hotspots, and
co-change pairs (two files that appeared in the same non-merge commit). The pair
count is shared commits, not causality; the UI shows the smaller-history share
where it can derive file commit totals. Co-change ignores the newest 12 commits
(the same set shown as Recent commits) so in-flight work does not dominate the
coupling signal; `co_change_excluded` reports that count. Only current parsed
files are included in hotspot and co-change results. Analysis uses `--name-only`
so historical blob fetches are avoided.

## AI cluster naming

When an API key is available, the backend sends only cluster paths and extracted
declaration names to the CHECK24 LLM gateway. Endpoint:
`https://llm.hackatum.check24.de/api/v1/proxy/openai/auto/v1/chat/completions`;
model: `deepseek-v4-flash-0731`. The key is read from `CHECK24`,
`MAMMUT_AI_API_KEY`, or `LLM_API_KEY`; a root `.env` is loaded on startup. This is
parallel bounded batches per analysis (up to 48 communities, batches of 8 in 3
workers, with retries). A second pass retries the largest communities that still
have no name. Failure is non-fatal and falls back to directory-derived names;
generic roots such as `src` or `src/main` are replaced by the dominant feature
directory (for example `course + exercise`). `graph.naming_source` and each
community's `naming_source` report `ai` vs `heuristic`.

## AI architecture review

`POST /api/analyze/review` accepts a deterministic fact pack: aggregate metrics,
the top actionable findings with rule, path, line, and message, hotspots,
communities, and cycles. It returns a short assessment with evidence-backed
risks. The server attaches validated `evidence_paths` (path plus line range) to
each risk; paths returned by the model are accepted only when they match a fact.
The prompt explicitly forbids claims outside those facts; source text is never
sent. The UI exposes this as an on-demand **Ask the model** action on a completed
report.

## Progress memes

`GET /api/memes` returns up to 100 trending Giphy GIFs. `GIPHY_API_KEY`
overrides the public key used by Giphy's own web client; network failures fall
back to a curated Giphy coding pack. The original text memes are always the
progress caption.

## Semgrep code smells

After parsing, the backend runs the 163 bundled rules in
`internal/semgrep/rules.yml` with Semgrep. Semgrep's CLI does not ship a rule
registry by default; fetching `auto`/registry packs needs network and makes runs
non-deterministic, so MamMUT keeps a versioned local rule set for offline,
repeatable analysis. It uses `semgrep` from `PATH`, falling back to `uvx semgrep`.
It scans the parsed file list directly when it fits a safe argv budget, excludes
generated/minified trees, uses a 3s per-file timeout, and caps jobs at 8. If tooling is unavailable, analysis still completes and
`lint.available` is false with an install hint. Findings are capped at 200;
`lint.total` and `lint.rules` retain full counts. SSE reports live `linting`
status with elapsed time, and the final files_done/files_total count.

## Safety

- HTTPS/HTTP URLs only; the host is resolved and private, loopback, link-local,
  and carrier-grade-NAT addresses are rejected. The resolved public address is
  pinned with `http.curloptResolve`, redirects are disabled, and only the
  `http`/`https` protocols are allowed.
- Partial clone with history since `2024-01-01`
  (`--filter=blob:none --shallow-since=2024-01-01`), 5 minute clone timeout,
  prompts and LFS downloads disabled. The temporary clone is always removed.
- Source candidates are capped at 20,000 files / 512 MiB, with a 16 MiB
  per-file limit. The response lists the 200 largest files and renders at most
  300 connected files / 2,000 edges.
- Hidden directories, `node_modules`, `vendor`, `dist`, `build`, `target`, and
  `third_party` are skipped. Binaries and unsupported extensions count as
  skipped, not parsed.
- Every async job has a 15 minute deadline; the synchronous endpoint keeps a
  2 minute request timeout. Analyses and AI reviews share one two-slot gate.
