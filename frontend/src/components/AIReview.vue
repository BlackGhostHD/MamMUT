<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  requestAIReview,
  type AIReview,
  type AnalyzeResult,
  type ReviewFacts,
} from '../api/client'
import { sourceUrl } from '../source'
import { isRankableFinding, isSuppressedPath } from '../quality'

const props = defineProps<{
  result: AnalyzeResult
  demo?: boolean
  demoReview?: AIReview | null
}>()

const emit = defineEmits<{
  selectPath: [path: string]
}>()

const review = ref<AIReview | null>(null)
const loading = ref(false)
const errorMessage = ref('')
const retryMessage = ref('')
const MAX_REVIEW_ATTEMPTS = 3
let demoTimer: ReturnType<typeof setTimeout> | null = null

function simulateCachedReview() {
  if (!props.demoReview) return
  if (demoTimer !== null) clearTimeout(demoTimer)
  review.value = null
  errorMessage.value = ''
  loading.value = true
  demoTimer = setTimeout(() => {
    review.value = props.demoReview ?? null
    loading.value = false
    demoTimer = null
  }, 2600)
}

function productionCommunityPath(communityId: number): string | undefined {
  const node = props.result.graph.nodes
    .filter((entry) => entry.community === communityId && !isSuppressedPath(entry.path))
    .sort((a, b) => b.degree - a.degree || a.path.localeCompare(b.path))[0]
  return node?.path
}

function buildFacts(): ReviewFacts {
  const result = props.result
  const severityOrder: Record<string, number> = { error: 0, warning: 1, info: 2 }
  const actionable = result.lint.findings
    .filter(isRankableFinding)
    .filter((finding) => finding.severity.toLowerCase() !== 'info')
    .sort(
      (a, b) =>
        (severityOrder[a.severity.toLowerCase()] ?? 9) -
          (severityOrder[b.severity.toLowerCase()] ?? 9) ||
        a.path.localeCompare(b.path) ||
        a.start_line - b.start_line ||
        a.rule_id.localeCompare(b.rule_id),
    )
  const actionableRules = new Set(actionable.map((finding) => finding.rule_id))
  const lintErrors = result.lint.rules.length > 0
    ? result.lint.rules
        .filter((rule) => rule.severity.toLowerCase() === 'error')
        .reduce((total, rule) => total + rule.count, 0)
    : result.lint.findings.filter((finding) => finding.severity.toLowerCase() === 'error').length
  const hotspots = result.history.hotspots
    .filter((hotspot) => !isSuppressedPath(hotspot.path))
    .slice(0, 3)
  const communities = [...result.graph.communities]
    .sort(
      (a, b) =>
        b.external_edges - a.external_edges ||
        a.cohesion - b.cohesion ||
        a.id - b.id,
    )
    .slice(0, 4)
  const cycles = (result.graph.cycles ?? [])
    .map((cycle) => cycle.files.filter((file) => !isSuppressedPath(file)))
    .filter((files) => files.length > 0)
    .slice(0, 3)

  return {
    repo_url: result.repo_url,
    commit: result.commit,
    files_parsed: result.files_parsed,
    total_lines: result.total_lines,
    error_nodes: result.error_nodes,
    languages: result.languages.slice(0, 5).map((language) => language.name),
    before_commits: result.history.before.commits,
    before_files: result.history.before.files_changed,
    after_commits: result.history.after.commits,
    after_files: result.history.after.files_changed,
    lint_total: result.lint.total,
    lint_errors: lintErrors,
    lint_rules: result.lint.rules
      .filter((rule) => actionableRules.has(rule.rule_id))
      .slice(0, 5)
      .map((rule) => ({
        rule_id: rule.rule_id,
        count: rule.count,
        severity: rule.severity,
      })),
    findings: actionable.slice(0, 12).map((finding) => ({
      rule_id: finding.rule_id,
      message: finding.message,
      severity: finding.severity,
      category: finding.category,
      path: finding.path,
      line: finding.start_line > 0 ? finding.start_line : 1,
      end_line: finding.end_line > finding.start_line ? finding.end_line : undefined,
    })),
    hotspots: hotspots.map((hotspot) => ({
      path: hotspot.path,
      commits: hotspot.commits,
      before: hotspot.before,
      after: hotspot.after,
    })),
    communities: communities.map((community) => ({
      label: community.label,
      size: community.size,
      cohesion: community.cohesion,
      external_edges: community.external_edges,
      example_path:
        community.example_path && !isSuppressedPath(community.example_path)
          ? community.example_path
          : productionCommunityPath(community.id),
    })),
    cycles,
  }
}

function wait(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

type RiskEvidence = {
  path: string
  line?: number
  end_line?: number
}

function lineForPath(path: string): number | undefined {
  const finding = props.result.lint.findings.find((entry) => entry.path === path)
  return finding && finding.start_line > 0 ? finding.start_line : undefined
}

function evidenceFor(risk: AIReview['risks'][number]): RiskEvidence[] {
  if (risk.evidence_paths && risk.evidence_paths.length > 0) {
    return risk.evidence_paths.map((evidence) => ({
      path: evidence.path,
      line: evidence.line && evidence.line > 0 ? evidence.line : undefined,
      end_line: evidence.end_line && evidence.end_line > 0 ? evidence.end_line : undefined,
    }))
  }
  return risk.paths.map((path) => ({ path, line: lineForPath(path) }))
}

function evidenceLabel(evidence: RiskEvidence): string {
  return evidence.line ? `${evidence.path}:${evidence.line}` : evidence.path
}

function evidenceHref(evidence: RiskEvidence): string | null {
  return sourceUrl(
    props.result.repo_url,
    props.result.commit,
    evidence.path,
    evidence.line,
    evidence.end_line,
  )
}

async function runReview() {
  if (loading.value) return
  if (props.demo) {
    simulateCachedReview()
    return
  }
  loading.value = true
  errorMessage.value = ''
  retryMessage.value = ''
  review.value = null
  let lastError = 'AI review failed.'
  try {
    for (let attempt = 1; attempt <= MAX_REVIEW_ATTEMPTS; attempt++) {
      try {
        const { data, error, response } = await requestAIReview(buildFacts())
        if (!error && data?.summary) {
          review.value = data
          errorMessage.value = data.error ?? ''
          return
        }
        lastError =
          data?.error ??
          error?.detail ??
          error?.title ??
          `AI review failed (${response.status}).`
      } catch (cause) {
        lastError = cause instanceof Error ? cause.message : 'AI review failed.'
      }
      if (attempt < MAX_REVIEW_ATTEMPTS) {
        retryMessage.value = `Retrying assessment (${attempt + 1}/${MAX_REVIEW_ATTEMPTS})…`
        await wait(700 * attempt)
      }
    }
    errorMessage.value = lastError
  } finally {
    loading.value = false
    retryMessage.value = ''
  }
}

onMounted(() => {
  if (props.demo && props.demoReview) simulateCachedReview()
})

watch(
  () => props.result,
  () => {
    review.value = null
    errorMessage.value = ''
    if (props.demo && props.demoReview) simulateCachedReview()
  },
)

watch(
  () => props.demoReview,
  (next) => {
    if (props.demo && next) simulateCachedReview()
  },
)

onBeforeUnmount(() => {
  if (demoTimer !== null) clearTimeout(demoTimer)
})
</script>

<template>
  <section class="ai-review" aria-labelledby="ai-review-heading">
    <header class="ai-heading">
      <div>
        <p class="ai-eyebrow">LLM judge</p>
        <h2 id="ai-review-heading"><span class="section-index">02</span>Architecture assessment</h2>
        <p class="ai-subtitle">
          <template v-if="props.demo">
            Cached demo assessment. Built only from the deterministic facts; no live model call is
            made in demo mode.
          </template>
          <template v-else>
            On demand. Built only from the deterministic facts: cycles, coupling, hotspots, and lint
            counts. No source text is sent.
          </template>
        </p>
      </div>
      <button type="button" class="ai-button" :disabled="loading" @click="runReview">
        {{
          loading
            ? 'Assessing…'
            : props.demo
              ? 'Replay assessment'
              : review
                ? 'Re-run assessment'
                : 'Ask the model'
        }}
      </button>
    </header>

    <div v-if="loading" class="ai-loading" role="status">
      <span class="ai-spinner"></span>
      {{ retryMessage || (props.demo ? 'Replaying the cached architecture assessment…' : 'Reviewing the evidence with deepseek-v4-flash-0731…') }}
      <span v-if="props.demo" class="ai-demo-track" aria-hidden="true"><span></span></span>
    </div>

    <p v-else-if="errorMessage" class="ai-error" role="alert">{{ errorMessage }}</p>

    <template v-else-if="review">
      <p class="ai-summary">{{ review.summary }}</p>
      <div v-if="review.risks.length > 0" class="ai-risks">
        <article v-for="(risk, index) in review.risks" :key="`${risk.title}-${index}`" class="ai-risk">
          <span class="risk-bar"></span>
          <div class="risk-body">
            <h3><span class="risk-index">{{ index + 1 }}</span>{{ risk.title }}</h3>
            <p>{{ risk.evidence }}</p>
            <div v-if="evidenceFor(risk).length > 0" class="risk-paths">
              <template v-for="evidence in evidenceFor(risk)" :key="`${evidence.path}:${evidence.line ?? ''}`">
                <button
                  type="button"
                  class="path-chip"
                  :title="evidence.path"
                  @click="emit('selectPath', evidence.path)"
                >
                  {{ evidenceLabel(evidence) }}
                </button>
                <a
                  v-if="evidenceHref(evidence)"
                  class="path-source"
                  :href="evidenceHref(evidence) ?? undefined"
                  target="_blank"
                  rel="noreferrer"
                  :title="`Open ${evidence.path} on the source host`"
                >
                  Source ↗
                </a>
              </template>
            </div>
          </div>
        </article>
      </div>
      <p class="ai-note">Model-generated interpretation. Verify against the cited evidence.</p>
    </template>

    <div v-else class="ai-idle">
      <span class="ai-idle-mark">AI</span>
      <p>Ask for a short evidence-backed judgment of the architecture.</p>
    </div>
  </section>
</template>

<style scoped>
.ai-review {
  margin-top: 28px;
  overflow: hidden;
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--surface);
}

.ai-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 18px;
  padding: 18px 20px;
  border-bottom: 1px solid var(--border);
}

.ai-eyebrow {
  margin: 0 0 4px;
  color: var(--accent);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}

.ai-heading h2 {
  margin: 0;
  font-family: 'Iowan Old Style', 'Palatino Linotype', Palatino, Georgia, serif;
  font-size: 22px;
  font-weight: 500;
}

.section-index {
  margin-right: 8px;
  color: var(--accent);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 10px;
  letter-spacing: 0.08em;
  vertical-align: 2px;
}

.ai-subtitle {
  max-width: 70ch;
  margin: 5px 0 0;
  color: var(--muted);
  font-size: 13px;
}

.ai-button {
  flex: none;
  padding: 9px 14px;
  border: 1px solid var(--accent);
  border-radius: 9px;
  background: var(--accent-soft);
  color: var(--fg);
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.ai-button:hover:not(:disabled) {
  background: var(--accent);
  color: #fbf8f2;
}

.ai-button:disabled {
  cursor: wait;
  opacity: 0.6;
}

.ai-loading,
.ai-idle,
.ai-error {
  padding: 18px 20px;
  color: var(--muted);
  font-size: 13px;
}

.ai-loading {
  display: flex;
  align-items: center;
  gap: 10px;
}

.ai-error {
  color: var(--error);
}

.ai-spinner {
  width: 15px;
  height: 15px;
  border: 2px solid var(--border);
  border-top-color: var(--accent);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.ai-summary {
  max-width: 90ch;
  margin: 0;
  padding: 16px 20px;
  font-size: 14px;
  line-height: 1.6;
}

.ai-risks {
  display: grid;
  gap: 10px;
  padding: 0 20px 4px;
}

.ai-risk {
  display: flex;
  gap: 12px;
  padding: 12px 14px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--surface-raised);
}

.risk-bar {
  flex: none;
  width: 3px;
  border-radius: 999px;
  background: var(--warning);
}

.risk-body {
  min-width: 0;
}

.risk-body h3 {
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 0;
  font-size: 13px;
}

.risk-index {
  display: grid;
  place-items: center;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  background: var(--warning);
  color: #3b3324;
  font-size: 10px;
}

.risk-body p {
  margin: 5px 0 0;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.5;
}

.risk-paths {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}

.path-chip {
  max-width: 360px;
  overflow: hidden;
  padding: 3px 8px;
  border: 1px solid var(--border);
  border-radius: 999px;
  background: transparent;
  color: var(--accent);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
}

.path-chip:hover {
  border-color: var(--accent);
}

.path-source {
  padding: 3px 6px;
  color: var(--muted);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 10px;
  text-decoration: none;
}

.path-source:hover {
  color: var(--accent);
}

.ai-note {
  margin: 12px 20px 18px;
  color: var(--muted);
  font-size: 11px;
}

.ai-idle {
  display: flex;
  align-items: center;
  gap: 12px;
}

.ai-idle p {
  margin: 0;
}

.ai-idle-mark {
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  border: 1px solid var(--accent);
  border-radius: 50%;
  color: var(--accent);
  font-size: 10px;
  font-weight: 700;
}
</style>
