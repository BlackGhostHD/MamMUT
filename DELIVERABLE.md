# MamMUT challenge deliverable

## Three judged repositories

| Repository | Why it qualifies | Cached demo |
|---|---|---|
| [ls1intum/Artemis](https://github.com/ls1intum/Artemis) | Shared challenge repo; **1.89M parsed source lines** | `/demo/artemis.json` |
| [django/django](https://github.com/django/django) | 2+ years old; **496k parsed source lines**; no asset repository | `/demo/django.json` |
| [spring-projects/spring-framework](https://github.com/spring-projects/spring-framework) | 2+ years old; **1.43M parsed source lines**; no asset repository | `/demo/spring-framework.json` |

Each cached artifact contains the full deterministic analysis (graph, history,
hotspots, co-change, Semgrep, parse evidence, file paths) and a cached AI
assessment where available. The Artemis demo is the recommended 3-minute path:
open the app and click **Artemis demo**.

## What the judge sees

1. Repository → shallow clone → tree-sitter parse → import graph.
2. Louvain communities, cycles, coupling, hotspots, co-change, Semgrep. Communities,
   cohesion, modularity, and cycles use the full import graph; Cytoscape renders
   300 connected files / 2,000 edges.
3. Spring/community map with topology, file focus, community focus and search.
4. **Fix first** architecture-first ranking with source links and graph actions.
5. **Architecture read**: layers, shapes, pattern signals, structural risks.
6. **LLM judge** on a deterministic fact pack with top findings and line ranges;
   the server validates every cited path and attaches its evidence lines. Source
   text is never sent.
7. **Before/after March 2025** snapshot shift, normalized hotspot rates and
   co-change pairs; co-change ignores the 12 newest commits to avoid in-flight bias.

## Run

```sh
make install
make backend     # 127.0.0.1:8888
make frontend    # 127.0.0.1:5173
```

Offline demo: the three cached artifacts need only Vite. Live analysis requires
Go/CGO and git; Semgrep and the LLM are optional (analysis completes with a
visible availability status).

## Environment

Copy `.env.example` to `.env` for `CHECK24` / `MAMMUT_AI_API_KEY` (AI naming and
review) and optional `GIPHY_API_KEY`. Without an AI key, the UI remains fully
functional with heuristic names and no LLM review.

## Limits

- Parsed candidates: 20,000 files / 512 MiB; 16 MiB per file.
- Rendered graph: 300 connected files / 2,000 edges; structural analysis uses the full graph.
- Clone timeout 5 minutes; async job deadline 15 minutes.
- Architecture read is path/import heuristics, not proof of design intent.
- Test/generated source parser errors are not scored; authored-source errors remain.

## Refreshing the cached demos

Start the backend (`cd backend && go run .`) in one terminal, then run
`make recache` from the repository root. The script analyzes the three judged
repositories through the async job API, rebuilds the review fact packs, and
overwrites `frontend/public/demo/<slug>.json`. The review call needs the
CHECK24 key in `.env`; add `--skip-review` to refresh analyses only.
