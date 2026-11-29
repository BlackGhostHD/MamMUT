#!/usr/bin/env python3
"""Regenerate the cached demo analyses and AI reviews.

Start the backend first:

    cd backend && go run .

Then run from the repository root:

    python3 scripts/recache-demos.py

The script uses the backend's async job API, runs at most two analyses at a
time, and writes ``frontend/public/demo/<slug>.json``. The review fact pack
mirrors ``frontend/src/quality.ts``: generated, vendored, example, test, and
build-tooling paths are excluded, and intentional eval calls in
wrappers/shells/scripts are suppressed. Keep both copies in sync when changing
the ranking policy.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
from pathlib import Path

REPOS = {
    "artemis": "https://github.com/ls1intum/Artemis",
    "django": "https://github.com/django/django",
    "spring-framework": "https://github.com/spring-projects/spring-framework",
}

TEST_SEGMENTS = {
    "test", "tests", "__tests__", "spec", "specs", "__specs__", "testdata",
    "test-data", "fixtures", "__fixtures__", "e2e", "cypress", "playwright",
    "test_utils", "test-utils", "testing", "mocks", "__mocks__",
}
GENERATED_SEGMENTS = {
    "node_modules", "vendor", "dist", "build", "target", "third_party",
    "third-party", "__pycache__", "generated", "__generated__", "gen", "out",
    "coverage", ".next", ".nuxt", ".gradle",
}
EXAMPLE_SEGMENTS = {
    "example", "examples", "sample", "samples", "demo", "demos", "playground",
    "benchmark", "benchmarks",
}
TOOLING_SEGMENTS = {
    "scripts", "supporting_scripts",
}
GENERATED_BASENAMES = {
    "gradlew", "gradlew.bat", "parser.c", "parser.h", "binding.c", "binding.cc",
}
TEST_SUFFIX_RE = re.compile(
    r"(^test_.*\.py$|.*_test\.py$|.*_test\.go$|.*\.test\.[cm]?[jt]sx?$|"
    r".*\.spec\.[cm]?[jt]sx?$|(^|.*/)(test|tests|it)\.java$|.*_spec\.rb$)",
    re.IGNORECASE,
)


def segments(path: str) -> list[str]:
    return [part for part in path.lower().split("/") if part]


def is_test_path(path: str) -> bool:
    return (
        any(part in TEST_SEGMENTS for part in segments(path))
        or TEST_SUFFIX_RE.search(path) is not None
    )


def is_generated_path(path: str) -> bool:
    lower = path.lower()
    parts = segments(path)
    base = parts[-1] if parts else ""
    if any(part in GENERATED_SEGMENTS for part in parts):
        return True
    if base in GENERATED_BASENAMES:
        return True
    if re.search(r"\.(min|generated|g|freezed)\.(js|css|mjs|cjs|cs|dart)$", base):
        return True
    if lower.startswith("src/") and base in {"parser.c", "parser.h"}:
        return True
    return "/tree_sitter/" in lower or lower.startswith("tree_sitter/")


def is_example_path(path: str) -> bool:
    return any(part in EXAMPLE_SEGMENTS for part in segments(path))


def is_tooling_path(path: str) -> bool:
    return any(part in TOOLING_SEGMENTS for part in segments(path))


def is_suppressed_path(path: str) -> bool:
    return is_test_path(path) or is_generated_path(path) or is_example_path(path) or is_tooling_path(path)


def is_intentional_eval(finding: dict) -> bool:
    rule = finding["rule_id"].lower()
    path = finding["path"].lower()
    base = path.rsplit("/", 1)[-1]
    if rule.find("bash-eval") >= 0 and (
        base in {"gradlew", "gradlew.bat"} or "gradle/wrapper" in path
    ):
        return True
    if rule.find("script-engine-eval") >= 0 and (
        "/scripting/" in path or re.search(r"script(evaluator|utils|template|engine)", base)
    ):
        return True
    if rule.find("python-eval") >= 0 and (
        base in {"shell.py", "manage.py", "console.py", "questioner.py"}
        or path.startswith("scripts/")
        or "/scripts/" in path
        or "/management/commands/" in path
    ):
        return True
    return False


def is_rankable(finding: dict) -> bool:
    return not is_suppressed_path(finding["path"]) and not is_intentional_eval(finding)


def production_community_path(analysis: dict, community: dict) -> str | None:
    example = community.get("example_path", "")
    if example and not is_suppressed_path(example):
        return example
    nodes = [
        node
        for node in analysis["graph"]["nodes"]
        if node["community"] == community["id"] and not is_suppressed_path(node["path"])
    ]
    nodes.sort(key=lambda node: (-node["degree"], node["path"]))
    return nodes[0]["path"] if nodes else None


def build_facts(analysis: dict) -> dict:
    severity_order = {"error": 0, "warning": 1, "info": 2}
    actionable = [
        finding
        for finding in analysis["lint"]["findings"]
        if is_rankable(finding) and finding["severity"].lower() != "info"
    ]
    actionable.sort(
        key=lambda finding: (
            severity_order.get(finding["severity"].lower(), 9),
            finding["path"],
            finding["start_line"],
            finding["rule_id"],
        )
    )
    actionable_rules = {finding["rule_id"] for finding in actionable}
    lint_errors = sum(
        rule["count"]
        for rule in analysis["lint"]["rules"]
        if rule["severity"].lower() == "error"
    )
    if not analysis["lint"]["rules"]:
        lint_errors = sum(
            1
            for finding in analysis["lint"]["findings"]
            if finding["severity"].lower() == "error"
        )
    hotspots = [
        hotspot
        for hotspot in analysis["history"]["hotspots"]
        if not is_suppressed_path(hotspot["path"])
    ][:3]
    communities = sorted(
        analysis["graph"]["communities"],
        key=lambda community: (
            -community["external_edges"],
            community["cohesion"],
            community["id"],
        ),
    )[:4]
    cycles = [
        [path for path in cycle["files"] if not is_suppressed_path(path)]
        for cycle in analysis["graph"]["cycles"]
    ]
    cycles = [cycle for cycle in cycles if cycle][:3]
    return {
        "repo_url": analysis["repo_url"],
        "commit": analysis["commit"],
        "files_parsed": analysis["files_parsed"],
        "total_lines": analysis["total_lines"],
        "error_nodes": analysis["error_nodes"],
        "languages": [language["name"] for language in analysis["languages"][:5]],
        "before_commits": analysis["history"]["before"]["commits"],
        "before_files": analysis["history"]["before"]["files_changed"],
        "after_commits": analysis["history"]["after"]["commits"],
        "after_files": analysis["history"]["after"]["files_changed"],
        "lint_total": analysis["lint"]["total"],
        "lint_errors": lint_errors,
        "lint_rules": [
            {
                "rule_id": rule["rule_id"],
                "count": rule["count"],
                "severity": rule["severity"],
            }
            for rule in analysis["lint"]["rules"]
            if rule["rule_id"] in actionable_rules
        ][:5],
        "findings": [
            {
                "rule_id": finding["rule_id"],
                "message": finding["message"],
                "severity": finding["severity"],
                "category": finding.get("category", ""),
                "path": finding["path"],
                "line": finding["start_line"] if finding["start_line"] > 0 else 1,
                "end_line": finding["end_line"]
                if finding["end_line"] > finding["start_line"]
                else 0,
            }
            for finding in actionable[:12]
        ],
        "hotspots": [
            {
                "path": hotspot["path"],
                "commits": hotspot["commits"],
                "before": hotspot["before"],
                "after": hotspot["after"],
            }
            for hotspot in hotspots
        ],
        "communities": [
            {
                "label": community["label"],
                "size": community["size"],
                "cohesion": community["cohesion"],
                "external_edges": community["external_edges"],
                "example_path": production_community_path(analysis, community) or "",
            }
            for community in communities
        ],
        "cycles": cycles,
    }


class Api:
    def __init__(self, base: str) -> None:
        self.base = base.rstrip("/")

    def request(self, path: str, body: dict | None = None, method: str | None = None):
        data = None
        headers = {}
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        request = urllib.request.Request(
            self.base + path, data=data, headers=headers, method=method
        )
        with urllib.request.urlopen(request, timeout=120) as response:
            return json.load(response)

    def analyze(self, slug: str, url: str) -> dict:
        while True:
            try:
                job = self.request("/api/analyze/jobs", {"repo_url": url}, "POST")
                break
            except urllib.error.HTTPError as error:
                if error.code != 429:
                    raise
                time.sleep(5)
        job_id = job["id"]
        print(f"[{slug}] job {job_id} started", flush=True)
        previous = None
        while True:
            try:
                status = self.request(f"/api/analyze/jobs/{job_id}")
            except urllib.error.HTTPError as error:
                if error.code != 404:
                    raise
                time.sleep(3)
                continue
            state = status["state"]
            if state != previous:
                print(
                    f"[{slug}] {state} "
                    f"{status['files_done']}/{status['files_total']} "
                    f"{status.get('current_file', '')}",
                    flush=True,
                )
                previous = state
            if state == "error":
                raise RuntimeError(f"[{slug}] analysis failed: {status.get('error')}")
            if state == "complete":
                result = status.get("result")
                if not result:
                    raise RuntimeError(f"[{slug}] completed without a result")
                return result
            time.sleep(4)

    def review(self, facts: dict) -> dict:
        try:
            return self.request("/api/analyze/review", facts, "POST")
        except urllib.error.HTTPError as error:
            body = error.read().decode("utf-8", "replace")
            raise RuntimeError(f"review failed {error.code}: {body}") from error


def review_score(review: dict) -> int:
    risks = review.get("risks") or []
    return sum(len(risk.get("evidence_paths") or []) for risk in risks) + len(risks)


def choose_review(api: Api, facts: dict, slug: str) -> dict:
    best = None
    best_score = -1
    for attempt in range(3):
        review = api.review(facts)
        score = review_score(review)
        print(f"[{slug}] review attempt {attempt + 1}: score {score}", flush=True)
        if score > best_score:
            best = review
            best_score = score
        if best_score >= 3:
            break
    if not best or not best.get("summary") or not best.get("risks"):
        raise RuntimeError(f"[{slug}] review returned no traceable risks")
    return best


def load_or_analyze(api: Api, slug: str, url: str, analysis_dir: Path | None) -> dict:
    if analysis_dir is not None:
        cached = analysis_dir / f"mammut-{slug}.json"
        if cached.exists():
            print(f"[{slug}] reusing {cached}", flush=True)
            return json.loads(cached.read_text())
    return api.analyze(slug, url)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api", default=os.environ.get("MAMMUT_API", "http://127.0.0.1:8888"))
    parser.add_argument("--out", type=Path, default=Path(__file__).resolve().parent.parent / "frontend/public/demo")
    parser.add_argument(
        "--analysis-dir",
        type=Path,
        default=None,
        help="Reuse mammut-<slug>.json analysis files from this directory when present.",
    )
    parser.add_argument("--only", default="", help="Comma-separated slugs to recache.")
    parser.add_argument("--skip-review", action="store_true", help="Write analysis without an AI review.")
    args = parser.parse_args()

    selected = [slug for slug in REPOS if not args.only or slug in args.only.split(",")]
    if not selected:
        parser.error("--only matched no repository")
    api = Api(args.api)
    args.out.mkdir(parents=True, exist_ok=True)

    analyses = {}
    with ThreadPoolExecutor(max_workers=2) as pool:
        futures = {
            slug: pool.submit(load_or_analyze, api, slug, REPOS[slug], args.analysis_dir)
            for slug in selected
        }
        for slug, future in futures.items():
            analyses[slug] = future.result()
            print(f"[{slug}] analysis ready", flush=True)

    for slug in selected:
        analysis = analyses[slug]
        review = None if args.skip_review else choose_review(api, build_facts(analysis), slug)
        output = {
            "repo": REPOS[slug],
            "generated_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
            "analysis": analysis,
            "review": review,
        }
        target = args.out / f"{slug}.json"
        target.write_text(json.dumps(output, separators=(",", ":")))
        print(f"[{slug}] wrote {target} ({target.stat().st_size} bytes)", flush=True)
        if review:
            paths = [
                f"{path['path']}:{path.get('line', 0)}"
                for risk in review.get("risks", [])
                for path in risk.get("evidence_paths", [])
            ]
            print(f"[{slug}] evidence: {', '.join(paths)}", flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
