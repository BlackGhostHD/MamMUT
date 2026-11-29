<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { AIReview as AIReviewData, AnalyzeResult, Hotspot } from '../api/client'
import QualityReport from './QualityReport.vue'
import AIReview from './AIReview.vue'
import ArchitectureRead from './ArchitectureRead.vue'
import { communityColor, pastelAt } from '../colors'
import { sourceUrl } from '../source'

const DependencyGraph = defineAsyncComponent(() => import('./DependencyGraph.vue'))

const props = defineProps<{
  result: AnalyzeResult
  demo?: boolean
  demoLabel?: string
  demoReview?: AIReviewData | null
}>()

const numberFormat = new Intl.NumberFormat()

const languageStrip = computed(() => {
  void themeTick.value
  const languages = props.result.languages.filter((language) => language.lines > 0).slice(0, 8)
  const total = languages.reduce((sum, language) => sum + language.lines, 0)
  return languages.map((language, index) => ({
    name: language.name,
    lines: language.lines,
    width: total > 0 ? (language.lines / total) * 100 : 0,
    color: pastelAt(index),
  }))
})

const activity = computed(() => (props.result.history.activity ?? []).slice(-48))
const activityMax = computed(() => Math.max(1, ...activity.value.map((point) => point.commits)))
const hotspotMax = computed(() =>
  Math.max(1, ...(props.result.history.hotspots ?? []).slice(0, 15).map((hotspot) => hotspot.commits)),
)

function monthsBetween(start: string, end: string): number {
  const startMs = Date.parse(start)
  const endMs = Date.parse(end)
  if (!Number.isFinite(startMs) || !Number.isFinite(endMs) || endMs <= startMs) return 0.5
  return Math.max(0.5, (endMs - startMs) / (1000 * 60 * 60 * 24 * 30.44))
}

const periodMonths = computed(() => {
  const history = props.result.history
  const first = history.first_commit || '2024-01-01'
  const last = history.last_commit || new Date().toISOString().slice(0, 10)
  return {
    before: monthsBetween(first < '2024-01-01' ? '2024-01-01' : first, history.cutoff),
    after: monthsBetween(history.cutoff, last),
  }
})

function hotspotRates(hotspot: Hotspot): { before: number; after: number } {
  return {
    before: hotspot.before / periodMonths.value.before,
    after: hotspot.after / periodMonths.value.after,
  }
}

function hotspotTrend(hotspot: Hotspot): 'emerging' | 'cooling' | 'steady' {
  const rates = hotspotRates(hotspot)
  if (rates.after > rates.before * 1.15) return 'emerging'
  if (rates.before > rates.after * 1.15) return 'cooling'
  return 'steady'
}

const drift = computed(() => {
  const before = props.result.history.before
  const after = props.result.history.after
  const emerging = (props.result.history.hotspots ?? [])
    .filter((hotspot) => hotspot.after >= 2 && hotspotTrend(hotspot) === 'emerging')
    .sort(
      (a, b) =>
        (b.after / periodMonths.value.after - b.before / periodMonths.value.before) -
          (a.after / periodMonths.value.after - a.before / periodMonths.value.before) ||
        b.after - a.after ||
        a.path.localeCompare(b.path),
    )
    .slice(0, 3)
  const cooling = (props.result.history.hotspots ?? [])
    .filter((hotspot) => hotspot.before >= 2 && hotspotTrend(hotspot) === 'cooling')
    .sort(
      (a, b) =>
        (b.before / periodMonths.value.before - b.after / periodMonths.value.after) -
          (a.before / periodMonths.value.before - a.after / periodMonths.value.after) ||
        b.before - a.before ||
        a.path.localeCompare(b.path),
    )
    .slice(0, 2)
  return {
    commitDelta: after.commits - before.commits,
    fileDelta: after.files_changed - before.files_changed,
    emerging,
    cooling,
  }
})

function signed(value: number): string {
  if (value === 0) return '0'
  return `${value > 0 ? '+' : ''}${numberFormat.format(value)}`
}
const maxLintRule = computed(() =>
  Math.max(1, ...props.result.lint.rules.slice(0, 10).map((rule) => rule.count)),
)

function nodeColor(path: string): string {
  const node = props.result.graph.nodes.find((entry) => entry.id === path)
  return communityColor(node?.community ?? -1)
}

const coChangePairs = computed(() => {
  void themeTick.value
  const commitsByPath = new Map(
    (props.result.history.hotspots ?? []).map((hotspot) => [hotspot.path, hotspot.commits]),
  )
  const all = (props.result.history.co_changes ?? [])
    .map((pair) => ({
      ...pair,
      sourceLabel: pair.source.split('/').pop() ?? pair.source,
      targetLabel: pair.target.split('/').pop() ?? pair.target,
      sourceColor: nodeColor(pair.source),
      targetColor: nodeColor(pair.target),
    }))
    .filter((pair) => pair.count > 0)
  const repeated = all.filter((pair) => pair.count > 1)
  const shown = (repeated.length > 0 ? repeated : all).slice(0, 8)
  const maxCount = Math.max(1, ...shown.map((pair) => pair.count))
  const excluded = props.result.history.co_change_excluded ?? 0
  return {
    oneOff: repeated.length === 0 && all.length > 0,
    excluded,
    pairs: shown.map((pair, index) => {
      const sourceCommits = commitsByPath.get(pair.source) ?? 0
      const targetCommits = commitsByPath.get(pair.target) ?? 0
      const smallerHistory = Math.min(sourceCommits, targetCommits)
      return {
        ...pair,
        index,
        width: (pair.count / maxCount) * 100,
        share: smallerHistory > 0 ? pair.count / smallerHistory : null,
      }
    }),
  }
})

const focusedPath = ref('')
const missingFocusPath = ref('')
const fileQuery = ref('')
const lintQuery = ref('')
const themeTick = ref(0)
const graphAnchor = ref<HTMLElement | null>(null)

function focusPath(path: string) {
  missingFocusPath.value = props.result.graph.nodes.some((node) => node.id === path) ? '' : path
  focusedPath.value = ''
  void nextTick(() => {
    focusedPath.value = path
    graphAnchor.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  })
}

function handleThemeChange() {
  themeTick.value++
}

watch(
  () => props.result,
  () => {
    fileQuery.value = ''
    lintQuery.value = ''
  },
)

onMounted(() => window.addEventListener('mammut-appearance', handleThemeChange))
onBeforeUnmount(() => window.removeEventListener('mammut-appearance', handleThemeChange))

const filteredFindings = computed(() => {
  const needle = lintQuery.value.trim().toLowerCase()
  if (!needle) return props.result.lint.findings
  return props.result.lint.findings.filter((finding) =>
    [finding.rule_id, finding.path, finding.message, finding.severity].some((value) =>
      value.toLowerCase().includes(needle),
    ),
  )
})

const filteredFiles = computed(() => {
  const needle = fileQuery.value.trim().toLowerCase()
  if (!needle) return props.result.files
  return props.result.files.filter(
    (file) =>
      file.path.toLowerCase().includes(needle) ||
      file.language.toLowerCase().includes(needle),
  )
})

function formatNumber(value: number): string {
  return numberFormat.format(value)
}

function sourceHref(path?: string, line?: number, endLine?: number): string | null {
  return path ? sourceUrl(props.result.repo_url, props.result.commit, path, line, endLine) : null
}

function findingLocation(finding: AnalyzeResult['lint']['findings'][number]): string {
  const start = finding.start_line > 0 ? finding.start_line : 1
  return finding.end_line > start ? `${finding.path}:${start}-${finding.end_line}` : `${finding.path}:${start}`
}

function formatBytes(value: number): string {
  if (value < 1024) return `${value} B`
  const units = ['KiB', 'MiB', 'GiB']
  let size = value / 1024
  let unit = units[0]
  for (let i = 1; i < units.length && size >= 1024; i++) {
    size /= 1024
    unit = units[i]
  }
  return `${size.toFixed(size >= 100 ? 0 : 1)} ${unit}`
}

function shortCommit(commit: string): string {
  return commit.slice(0, 12)
}

function severityClass(severity: string): string {
  return severity.toLowerCase()
}

</script>

<template>
  <section class="results" aria-live="polite">
    <div v-if="props.demo" class="demo-banner">
      <strong>Cached {{ props.demoLabel || 'demo' }}</strong>
      <span>No clone, no live model call · simulation only</span>
    </div>

    <section class="dossier-cover">
      <div class="dossier-topline">
        <span class="dossier-label">Architecture field report</span>
        <span class="dossier-commit">
          commit <code :title="props.result.commit">{{ shortCommit(props.result.commit) }}</code>
          · {{ formatNumber(props.result.duration_ms) }} ms
        </span>
      </div>
      <h1 class="dossier-repo">{{ props.result.repo_url }}</h1>
      <p class="dossier-note">
        {{ formatNumber(props.result.files_parsed) }} files parsed ·
        {{ formatNumber(props.result.files_skipped) }} skipped ·
        {{ formatNumber(props.result.files_visited) }} visited
      </p>

      <div class="language-strip" role="img" aria-label="Language composition by lines">
        <span
          v-for="segment in languageStrip"
          :key="segment.name"
          :style="{ width: `${segment.width}%`, backgroundColor: segment.color }"
          :title="`${segment.name}: ${formatNumber(segment.lines)} lines`"
        ></span>
      </div>
      <div class="language-strip-labels">
        <span v-for="segment in languageStrip" :key="segment.name">
          <i :style="{ backgroundColor: segment.color }"></i>{{ segment.name }}
        </span>
      </div>

      <div class="stat-grid">
      <article class="stat-card">
        <span class="stat-label">Source lines</span>
        <strong>{{ formatNumber(props.result.total_lines) }}</strong>
      </article>
      <article class="stat-card">
        <span
          class="stat-label"
          title="Only supported source files that were parsed. Excludes skipped files, binaries, dependencies, and build output."
        >Parsed source size</span>
        <strong :title="`${formatNumber(props.result.total_bytes)} bytes across ${formatNumber(props.result.files_parsed)} parsed files`">
          {{ formatBytes(props.result.total_bytes) }}
        </strong>
      </article>
      <article class="stat-card">
        <span class="stat-label">AST nodes</span>
        <strong>{{ formatNumber(props.result.total_nodes) }}</strong>
      </article>
      <article class="stat-card" :class="{ alert: props.result.error_nodes > 0 }">
        <span class="stat-label">Parse error nodes</span>
        <strong>{{ formatNumber(props.result.error_nodes) }}</strong>
      </article>
      <article class="stat-card">
        <span class="stat-label">Files visited</span>
        <strong>{{ formatNumber(props.result.files_visited) }}</strong>
      </article>
      <article class="stat-card">
        <span class="stat-label">Commits</span>
        <strong>{{ formatNumber(props.result.history.total_commits) }}</strong>
      </article>
      <article class="stat-card">
        <span class="stat-label">Changed files</span>
        <strong>{{ formatNumber(props.result.history.changed_files) }}</strong>
      </article>
      <article class="stat-card" :class="{ alert: props.result.lint.total > 0 }">
        <span class="stat-label">Code smells</span>
        <strong>{{ formatNumber(props.result.lint.total) }}</strong>
      </article>
      </div>
    </section>

    <QualityReport :result="props.result" @select-path="focusPath" />
    <AIReview
      :result="props.result"
      :demo="props.demo"
      :demo-review="props.demoReview"
      @select-path="focusPath"
    />
    <ArchitectureRead :result="props.result" @select-path="focusPath" />

    <div v-if="props.result.languages.length === 0" class="empty">
      No supported source files were found. Supported extensions include
      <code>.go</code>, <code>.js</code>, <code>.ts</code>, <code>.tsx</code>, <code>.py</code>,
      <code>.rs</code>, <code>.java</code>, <code>.c</code>, <code>.cpp</code>, <code>.cs</code>,
      <code>.rb</code>, <code>.php</code>, and <code>.sh</code>.
    </div>

    <template v-else>
      <div ref="graphAnchor">
        <DependencyGraph
          :graph="props.result.graph"
          :focus-path="focusedPath"
          :repo-url="props.result.repo_url"
          :commit="props.result.commit"
        />
        <p v-if="missingFocusPath" class="graph-note graph-missing">
          <code>{{ missingFocusPath }}</code> is outside the rendered top-300 graph.
          <a
            v-if="sourceHref(missingFocusPath)"
            :href="sourceHref(missingFocusPath) ?? undefined"
            target="_blank"
            rel="noreferrer"
          >Open source ↗</a>
        </p>
      </div>

      <div class="table-block">
        <div class="table-heading">
          <h2><span class="section-index">05</span>History &amp; hotspots</h2>
          <span v-if="props.result.history.available">
            {{ props.result.history.total_commits }} commits · {{ props.result.history.changed_files }} changed files
          </span>
          <span v-else>Unavailable</span>
        </div>

        <div v-if="!props.result.history.available" class="lint-message">
          Could not read commit history.
          <span v-if="props.result.history.error">{{ props.result.history.error }}</span>
        </div>
        <template v-else>
          <div class="period-grid">
            <article
              v-for="period in [props.result.history.before, props.result.history.after]"
              :key="period.label"
              class="period-card"
            >
              <h3>{{ period.label }}</h3>
              <div class="period-stats">
                <div>
                  <strong>{{ formatNumber(period.commits) }}</strong>
                  <span>commits</span>
                </div>
                <div>
                  <strong>{{ formatNumber(period.files_changed) }}</strong>
                  <span>files touched</span>
                </div>
              </div>
            </article>
          </div>

          <div class="drift-block">
            <div class="drift-heading">
              <h3>Snapshot shift since {{ props.result.history.cutoff }}</h3>
              <span>activity drift · {{ periodMonths.before.toFixed(1) }} mo before / {{ periodMonths.after.toFixed(1) }} mo after</span>
            </div>
            <div class="drift-stats">
              <span><strong>{{ signed(drift.commitDelta) }}</strong> commits</span>
              <span><strong>{{ signed(drift.fileDelta) }}</strong> files touched</span>
              <span v-if="drift.emerging.length > 0" class="drift-signal emerging">
                {{ drift.emerging.length }} emerging
              </span>
              <span v-if="drift.cooling.length > 0" class="drift-signal cooling">
                {{ drift.cooling.length }} cooling
              </span>
            </div>
            <div v-if="drift.emerging.length > 0" class="drift-list">
              <button
                v-for="hotspot in drift.emerging"
                :key="hotspot.path"
                type="button"
                class="drift-row"
                :title="hotspot.path"
                @click="focusPath(hotspot.path)"
              >
                <span class="trend emerging">emerging</span>
                <code>{{ hotspot.path }}</code>
                <span>{{ hotspot.before }} → {{ hotspot.after }}</span>
              </button>
            </div>
            <p class="drift-note">
              More activity is not automatically worse. Use it with coupling, cycles, and the
              focused quality findings.
            </p>
          </div>

          <div class="activity-block">
            <div class="coupling-heading">
              <h3>Commit activity</h3>
              <span>{{ activity.length }} months</span>
            </div>
            <div class="activity-bars" role="img" aria-label="Commits per month">
              <span
                v-for="point in activity"
                :key="point.month"
                class="activity-bar"
                :class="{ recent: point.month >= '2025-03' }"
                :style="{ height: `${Math.max(2, Math.round((point.commits / activityMax) * 100))}%` }"
                :title="`${point.month}: ${point.commits} commits`"
              ></span>
            </div>
            <div class="activity-axis">
              <span>{{ activity[0]?.month }}</span>
              <span>2025-03</span>
              <span>{{ activity[activity.length - 1]?.month }}</span>
            </div>
          </div>

          <div class="history-lists">
            <div class="history-list-block">
              <h3>Recent commits</h3>
              <ul class="history-list">
                <li v-for="commit in (props.result.history.recent_commits ?? [])" :key="commit.hash">
                  <code>{{ commit.hash }}</code>
                  <span>{{ commit.subject }}</span>
                  <em>{{ commit.date }}</em>
                </li>
              </ul>
            </div>
            <div class="history-list-block cochange-block">
              <div class="cochange-heading">
                <h3>Co-change coupling</h3>
                <span>
                  {{ coChangePairs.pairs.length }} pairs
                  <template v-if="coChangePairs.excluded > 0">· excludes {{ coChangePairs.excluded }} newest</template>
                </span>
              </div>
              <p class="cochange-explainer">
                Files that appeared in the same non-merge commit. Count is the number of shared
                commits; this is coupling evidence, not a claim that one file causes the other.
                The newest commits shown above are excluded so in-flight work does not dominate.
              </p>
              <div v-if="coChangePairs.pairs.length > 0" class="cochange-pairs">
                <button
                  v-for="pair in coChangePairs.pairs"
                  :key="`${pair.source}-${pair.target}`"
                  type="button"
                  class="cochange-row"
                  :title="`${pair.source} ↔ ${pair.target} · ${pair.count} shared commits`"
                  @click="focusPath(pair.source)"
                >
                  <span class="cochange-rank">{{ pair.index + 1 }}</span>
                  <span class="cochange-swatches" aria-hidden="true">
                    <i :style="{ backgroundColor: pair.sourceColor }"></i>
                    <i :style="{ backgroundColor: pair.targetColor }"></i>
                  </span>
                  <span class="cochange-files">
                    <strong>{{ pair.sourceLabel }}</strong>
                    <span aria-hidden="true">↔</span>
                    <strong>{{ pair.targetLabel }}</strong>
                  </span>
                  <span class="cochange-count">{{ pair.count }}×</span>
                  <span class="cochange-track" aria-hidden="true">
                    <span :style="{ width: `${pair.width}%` }"></span>
                  </span>
                  <span class="cochange-pathline">
                    <code>{{ pair.source }}</code>
                    <span aria-hidden="true">↔</span>
                    <code>{{ pair.target }}</code>
                  </span>
                  <span v-if="pair.share !== null" class="cochange-share">
                    {{ Math.round(pair.share * 100) }}% of smaller history
                  </span>
                </button>
              </div>
              <p v-else class="lint-message">No repeated co-changes among current files.</p>
              <p v-if="coChangePairs.oneOff" class="cochange-note">
                No pair repeats across commits; showing the strongest single co-occurrences.
              </p>
            </div>
          </div>

          <div class="table-heading subheading">
            <h3>Churn hotspots</h3>
            <span>top 15 by commits · before/after {{ props.result.history.cutoff }}</span>
          </div>
          <div class="hotspot-bars">
            <button
              v-for="hotspot in (props.result.history.hotspots ?? []).slice(0, 15)"
              :key="hotspot.path"
              type="button"
              class="hotspot-row"
              :title="`${hotspot.path} · last change ${hotspot.last_changed}`"
              @click="focusPath(hotspot.path)"
            >
              <span class="hotspot-label">{{ hotspot.path.split('/').pop() }}</span>
              <span class="hotspot-path">{{ hotspot.path }}</span>
              <span class="hotspot-track">
                <span :style="{ width: `${(hotspot.commits / hotspotMax) * 100}%` }"></span>
              </span>
              <span class="hotspot-count">{{ formatNumber(hotspot.commits) }}</span>
              <span class="trend" :class="hotspotTrend(hotspot)">{{ hotspotTrend(hotspot) }}</span>
            </button>
          </div>
          <p v-if="props.result.history.hotspots_capped" class="hint">
            Showing the top 100 hotspot files.
          </p>
        </template>
      </div>

      <div class="table-block">
        <div class="table-heading">
          <h2><span class="section-index">06</span>Languages</h2>
          <span>{{ formatNumber(props.result.languages.length) }}</span>
        </div>
        <div class="table-scroll">
          <table>
            <thead>
              <tr>
                <th scope="col">Language</th>
                <th scope="col" class="numeric">Files</th>
                <th scope="col" class="numeric">Lines</th>
                <th scope="col" class="numeric">Bytes</th>
                <th scope="col" class="numeric">Nodes</th>
                <th scope="col" class="numeric">Errors</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="language in props.result.languages" :key="language.id">
                <td>
                  <span class="language-name">{{ language.name }}</span>
                  <code class="language-id">{{ language.id }}</code>
                </td>
                <td class="numeric">{{ formatNumber(language.files) }}</td>
                <td class="numeric">{{ formatNumber(language.lines) }}</td>
                <td class="numeric">{{ formatBytes(language.bytes) }}</td>
                <td class="numeric">{{ formatNumber(language.nodes) }}</td>
                <td class="numeric" :class="{ 'has-errors': language.error_nodes > 0 }">
                  {{ formatNumber(language.error_nodes) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="table-block">
        <div class="table-heading">
          <h2><span class="section-index">07</span>Code smells</h2>
          <label v-if="props.result.lint.available" class="table-filter">
            <span class="visually-hidden">Filter code smells</span>
            <input v-model="lintQuery" type="search" placeholder="Filter rule, path, or message…" />
          </label>
          <span v-if="props.result.lint.available">
            {{ formatNumber(filteredFindings.length) }} shown
          </span>
          <span v-else>Semgrep unavailable</span>
        </div>

        <div v-if="!props.result.lint.available" class="lint-message">
          Install <code>semgrep</code> or <code>uvx</code> to enable code-smell checks.
          <span v-if="props.result.lint.error">{{ props.result.lint.error }}</span>
        </div>
        <template v-else>
          <div v-if="props.result.lint.error" class="lint-message">
            {{ props.result.lint.error }}
          </div>
          <div v-if="props.result.lint.total === 0" class="lint-message">
            No code-smell findings.
          </div>
          <template v-else>
            <div class="rule-bars">
              <div v-for="rule in props.result.lint.rules.slice(0, 10)" :key="rule.rule_id" class="rule-bar-row">
                <code class="rule-bar-label">{{ rule.rule_id }}</code>
                <span class="rule-bar-track">
                  <span :style="{ width: `${(rule.count / maxLintRule) * 100}%` }"></span>
                </span>
                <span class="rule-bar-count">{{ formatNumber(rule.count) }}</span>
              </div>
            </div>
            <div class="table-scroll">
              <table class="smell-table">
                <thead>
                  <tr>
                    <th scope="col">Severity</th>
                    <th scope="col">Rule</th>
                    <th scope="col">Location</th>
                    <th scope="col">Message</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="(finding, index) in filteredFindings"
                    :key="`${finding.rule_id}-${finding.path}-${finding.start_line}-${index}`"
                  >
                    <td class="smell-severity">
                      <span class="severity" :class="severityClass(finding.severity)">
                        {{ finding.severity }}
                      </span>
                    </td>
                    <td class="smell-rule"><code>{{ finding.rule_id }}</code></td>
                    <td class="lint-location smell-location">
                      <a
                        v-if="sourceHref(finding.path, finding.start_line, finding.end_line)"
                        :href="sourceHref(finding.path, finding.start_line, finding.end_line) ?? undefined"
                        target="_blank"
                        rel="noreferrer"
                        class="source-inline"
                      ><code>{{ findingLocation(finding) }}</code></a>
                      <code v-else>{{ findingLocation(finding) }}</code>
                    </td>
                    <td class="lint-message-cell smell-message">{{ finding.message }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-if="props.result.lint.truncated" class="hint">
              Showing {{ formatNumber(props.result.lint.findings.length) }} of
              {{ formatNumber(props.result.lint.total) }} findings.
            </p>
          </template>
        </template>
      </div>

      <div class="table-block">
        <div class="table-heading">
          <h2><span class="section-index">08</span>Largest parsed files</h2>
          <label class="table-filter">
            <span class="visually-hidden">Filter parsed files</span>
            <input v-model="fileQuery" type="search" placeholder="Filter path or language…" />
          </label>
          <span>{{ filteredFiles.length }} shown</span>
        </div>
        <div class="table-scroll">
          <table class="file-table">
            <thead>
              <tr>
                <th scope="col">Path</th>
                <th scope="col">Language</th>
                <th scope="col" class="numeric">Lines</th>
                <th scope="col" class="numeric">Bytes</th>
                <th scope="col" class="numeric">Nodes</th>
                <th scope="col" class="numeric">Errors</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="file in filteredFiles" :key="file.path">
                <td class="path-cell" :title="file.path">
                  <a
                    v-if="sourceHref(file.path)"
                    :href="sourceHref(file.path) ?? undefined"
                    target="_blank"
                    rel="noreferrer"
                    class="source-inline"
                  ><code>{{ file.path }}</code></a>
                  <code v-else>{{ file.path }}</code>
                  <span class="mobile-file-meta">
                    {{ file.language }} · {{ formatNumber(file.lines) }} lines ·
                    {{ formatNumber(file.nodes) }} nodes
                    <em v-if="file.error_nodes > 0">{{ formatNumber(file.error_nodes) }} errors</em>
                  </span>
                </td>
                <td class="file-language">{{ file.language }}</td>
                <td class="numeric file-lines">{{ formatNumber(file.lines) }}</td>
                <td class="numeric file-bytes">{{ formatBytes(file.bytes) }}</td>
                <td class="numeric file-nodes">{{ formatNumber(file.nodes) }}</td>
                <td class="numeric file-errors" :class="{ 'has-errors': file.error_nodes > 0 }">
                  {{ formatNumber(file.error_nodes) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="props.result.file_list_truncated" class="hint">
          Showing the 200 largest files.
        </p>
      </div>
    </template>
  </section>
</template>
