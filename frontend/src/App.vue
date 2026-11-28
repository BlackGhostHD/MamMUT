<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  analysisEventsURL,
  startAnalysis,
  fetchTrendingMemes,
  type AIReview,
  type AnalyzeJob,
  type AnalyzeResult,
  type MemeGif,
} from './api/client'
import StatsView from './components/StatsView.vue'
import { pastelAt } from './colors'

const storedContrast =
  typeof localStorage !== 'undefined' ? localStorage.getItem('mammut:contrast') : null
const prefersHighContrast =
  typeof matchMedia !== 'undefined' && matchMedia('(prefers-contrast: more)').matches
const highContrast = ref(storedContrast ? storedContrast === 'high' : prefersHighContrast)
document.documentElement.dataset.theme = 'blueprint'
document.documentElement.dataset.contrast = highContrast.value ? 'high' : 'normal'

function setHighContrast(next: boolean) {
  highContrast.value = next
  document.documentElement.dataset.contrast = next ? 'high' : 'normal'
  try {
    localStorage.setItem('mammut:contrast', next ? 'high' : 'normal')
  } catch {
    // Preference remains session-only.
  }
  window.dispatchEvent(new Event('mammut-appearance'))
}

const repoUrl = ref('')
const loading = ref(false)
const errorMessage = ref('')
const result = ref<AnalyzeResult | null>(null)
const job = ref<AnalyzeJob | null>(null)
const view = ref<'start' | 'report'>('start')
const demoMode = ref(false)
const demoReview = ref<AIReview | null>(null)
const demoLabel = ref('')
const demoRepos = [
  { slug: 'artemis', label: 'Artemis', detail: 'Java · 1.8M lines' },
  { slug: 'django', label: 'Django', detail: 'Python · 496k lines' },
  { slug: 'spring-framework', label: 'Spring Framework', detail: 'Java · 1.43M lines' },
] as const

function demoDataURL(slug: string): string {
  return `${import.meta.env.BASE_URL}demo/${slug}.json`
}

const railLanguages = computed(() => {
  void highContrast.value
  const analysis = result.value
  if (!analysis) return []
  const languages = analysis.languages.filter((language) => language.lines > 0).slice(0, 6)
  const total = languages.reduce((sum, language) => sum + language.lines, 0)
  return languages.map((language, index) => ({
    name: language.name,
    lines: language.lines,
    share: total > 0 ? language.lines / total : 0,
    color: pastelAt(index),
  }))
})

type HistoryEntry = {
  id: string
  timestamp: number
  result: AnalyzeResult
}

const HISTORY_KEY = 'mammut:history:v2'
const MAX_HISTORY = 5
const history = ref<HistoryEntry[]>(loadHistory())
const numberFormat = new Intl.NumberFormat()
const progressMemes = [
  'Reading code so you don’t have to. You still should.',
  'This is fine. *parses entire codebase*',
  'Git blame is just archaeology with more caffeine.',
  'The architecture is a graph. The graph is a vibe.',
  'Semgrep has entered the chat.',
  'We sent the AI only facts. It still asked for more context.',
  'Coupling: it’s complicated.',
  'Hotspots: where commits go to gossip.',
  'If the graph looks like spaghetti, at least it’s colored spaghetti.',
  'TODO: understand this codebase. FIXME: everything.',
  'Measure twice. Refactor once. Ship anyway.',
  'No code was harmed. Emotionally, maybe.',
  'Architecture: the part of the code nobody wants to own.',
  'I came for the files. I stayed for the coupling.',
  'This graph has lore.',
  'Louvain called. It wants its clusters back.',
  'Every import cycle is a group project.',
  'The hotspot is where the problem keeps returning.',
  'The model saw the facts, not the source. It still judged us.',
  'Semgrep found feelings.',
  'One does not simply read 41,000 AST nodes.',
  'The dependency arrows are not decorative.',
  'We measured twice and refactored anyway.',
  'No tests? Bold architecture.',
  'The architecture is fine. The imports are the issue.',
  'Graph go brrr.',
  'Community detection: group therapy for files.',
  'This is not spaghetti; it is a modularity optimization result.',
  'The bug lives in the file that changes every day.',
  'Coupling: the only relationship that survives refactors.',
  'If it compiles, ship it. If not, blame the template.',
  'Parsing errors are just code expressing itself.',
  'This codebase has a favorite file. It is the hotspot.',
  'Churn, baby, churn.',
  'The graph is undirected. The blame is not.',
  "The legend is the map's gossip.",
  'We put the fun in functional decomposition.',
  'AI review is on demand. So is regret.',
  'I have seen enough. Ship the architecture.',
  'Abstraction is a promise with a longer compile time.',
  'This module has a side quest.',
  'The imports are the plot.',
  'A monorepo is a group chat with folders.',
  'We do not have technical debt. We have technical lore.',
  'Refactoring is archaeology with tests.',
  'The architecture diagram is load-bearing.',
  'The cache is warm. The team is not.',
  'Ship it before the graph grows another edge.',
  'Every TODO is a tiny time capsule.',
  'The cyclomatic complexity is a lifestyle.',
  'Somewhere in here is a file that knows everything.',
  'The best architecture is the one you can still explain.',
  'We parsed the repo. The repo parsed us back.',
]
const memeIndex = ref(Math.floor(Math.random() * progressMemes.length))
const gifIndex = ref(0)
const trendingGifs = ref<MemeGif[]>([])

const dateFormat = new Intl.DateTimeFormat(undefined, {
  dateStyle: 'medium',
  timeStyle: 'short',
})
let eventSource: EventSource | null = null
let memeTimer: ReturnType<typeof setInterval> | null = null

function loadHistory(): HistoryEntry[] {
  try {
    const raw = localStorage.getItem(HISTORY_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw) as unknown
    if (!Array.isArray(parsed)) return []
    return parsed.filter(isHistoryEntry).slice(0, MAX_HISTORY)
  } catch {
    return []
  }
}

function isHistoryEntry(value: unknown): value is HistoryEntry {
  if (!value || typeof value !== 'object') return false
  const entry = value as Partial<HistoryEntry>
  const analysis = entry.result
  return (
    typeof entry.id === 'string' &&
    typeof entry.timestamp === 'number' &&
    !!analysis &&
    typeof analysis.repo_url === 'string' &&
    Array.isArray(analysis.languages) &&
    Array.isArray(analysis.files) &&
    Array.isArray(analysis.graph?.nodes) &&
    Array.isArray(analysis.graph?.edges) &&
    Array.isArray(analysis.graph?.cycles) &&
    Array.isArray(analysis.history?.activity) &&
    Array.isArray(analysis.lint?.findings)
  )
}

function persistHistory() {
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      localStorage.setItem(HISTORY_KEY, JSON.stringify(history.value))
      return
    } catch {
      history.value = history.value.slice(0, Math.max(0, history.value.length - 1))
      if (history.value.length === 0) break
    }
  }
  try {
    localStorage.removeItem(HISTORY_KEY)
  } catch {
    // Storage is unavailable; history remains in-memory.
  }
}

function rememberAnalysis(analysis: AnalyzeResult) {
  const key = `${analysis.repo_url}@${analysis.commit}`
  const entry: HistoryEntry = {
    id: `${Date.now()}-${analysis.commit.slice(0, 8)}`,
    timestamp: Date.now(),
    result: analysis,
  }
  history.value = [
    entry,
    ...history.value.filter((item) => `${item.result.repo_url}@${item.result.commit}` !== key),
  ].slice(0, MAX_HISTORY)
  persistHistory()
}

function clearHistory() {
  history.value = []
  try {
    localStorage.removeItem(HISTORY_KEY)
  } catch {
    // ignore
  }
}

function openHistory(entry: HistoryEntry) {
  stopStream()
  demoMode.value = false
  demoReview.value = null
  demoLabel.value = ''
  loading.value = false
  errorMessage.value = ''
  job.value = null
  result.value = entry.result
  view.value = 'report'
  if (window.history.state?.view !== 'report') {
    window.history.pushState({ view: 'report' }, '', '#report')
  }
  repoUrl.value = entry.result.repo_url
}

function shortCommit(commit: string): string {
  return commit.slice(0, 8)
}

function historyMeta(entry: HistoryEntry): string {
  return `${dateFormat.format(entry.timestamp)} · ${shortCommit(entry.result.commit)} · ${numberFormat.format(entry.result.files_parsed)} files · ${numberFormat.format(entry.result.lint.total)} smells`
}

const analysisSteps = [
  { id: 'cloning', label: 'Clone repository', hint: 'Partial clone since 2024' },
  { id: 'scanning', label: 'Scan files', hint: 'Find supported source files' },
  { id: 'parsing', label: 'Parse with tree-sitter', hint: 'Build ASTs and extract imports' },
  { id: 'history', label: 'Analyze commit history', hint: 'Churn, co-change, before/after 2025-03-01' },
  { id: 'linting', label: 'Run Semgrep rules', hint: 'Bundled code-smell checks' },
  { id: 'graphing', label: 'Build dependency graph', hint: 'Louvain communities and coupling' },
  { id: 'naming', label: 'Name communities with AI', hint: 'One model call over paths and symbols' },
  { id: 'finalizing', label: 'Finalize report', hint: 'Rank findings and assemble evidence' },
] as const

const progressPercent = computed(() => {
  const current = job.value
  if (!current) return null
  if (current.state === 'complete') return 100
  if (current.state === 'queued' || current.state === 'cloning' || current.state === 'scanning') {
    return null
  }
  const index = analysisSteps.findIndex((step) => step.id === current.state)
  if (index < 0) return null
  if ((current.state === 'parsing' || current.state === 'linting') && current.files_total > 0) {
    if (current.state === 'linting' && current.files_done === 0) return null
    const fraction = Math.min(1, current.files_done / current.files_total)
    return Math.round(((index + fraction) / analysisSteps.length) * 100)
  }
  return Math.round((index / analysisSteps.length) * 100)
})

const progressLabel = computed(() => {
  switch (job.value?.state) {
    case 'queued':
      return 'Queued…'
    case 'cloning':
      return 'Cloning repository…'
    case 'scanning':
      return 'Scanning files…'
    case 'parsing':
      if (!job.value.files_total) return 'Parsing files…'
      return `Parsing ${numberFormat.format(job.value.files_done)} / ${numberFormat.format(job.value.files_total)} files`
    case 'linting':
      return job.value.current_file
        ? `Semgrep: ${job.value.current_file}`
        : 'Running Semgrep code-smell rules…'
    case 'history':
      return 'Analyzing commit history…'
    case 'graphing':
      return 'Building dependency graph…'
    case 'naming':
      return 'Naming communities with AI…'
    case 'finalizing':
      return 'Finalizing report…'
    case 'complete':
      return 'Complete'
    default:
      return 'Starting analysis…'
  }
})

function stepStatus(id: string): 'done' | 'active' | 'pending' {
  const state = job.value?.state
  if (state === 'complete') return 'done'
  if (!state || state === 'queued' || state === 'error') return 'pending'
  const current = analysisSteps.findIndex((step) => step.id === state)
  const step = analysisSteps.findIndex((entry) => entry.id === id)
  if (current < 0 || step < 0) return 'pending'
  if (current > step) return 'done'
  if (current === step) return 'active'
  return 'pending'
}

function stepDetail(id: string): string {
  const current = job.value
  if (!current) return ''
  if (id === 'parsing') {
    const count = current.files_total
      ? `${numberFormat.format(current.files_done)} / ${numberFormat.format(current.files_total)} files`
      : 'Parsing files'
    return current.current_file ? `${count} · ${current.current_file}` : count
  }
  if (id === 'linting') return current.current_file || 'Preparing Semgrep…'
  return analysisSteps.find((step) => step.id === id)?.hint ?? ''
}

function mulberry32(seed: number): () => number {
  let state = seed >>> 0
  return () => {
    state = (state + 0x6d2b79f5) >>> 0
    let value = state
    value = Math.imul(value ^ (value >>> 15), value | 1)
    value ^= value + Math.imul(value ^ (value >>> 7), value | 61)
    return ((value ^ (value >>> 14)) >>> 0) / 4294967296
  }
}

let shuffleRandom: () => number = Math.random
let memeBag: number[] = []
let gifBag: number[] = []

function shuffled<T>(items: T[]): T[] {
  const copy = [...items]
  for (let index = copy.length - 1; index > 0; index--) {
    const swap = Math.floor(shuffleRandom() * (index + 1))
    ;[copy[index], copy[swap]] = [copy[swap], copy[index]]
  }
  return copy
}

function resetShuffleBags() {
  shuffleRandom = mulberry32((Math.random() * 0xffffffff) >>> 0)
  memeBag = shuffled(progressMemes.map((_, index) => index))
  gifBag = shuffled(trendingGifs.value.map((_, index) => index))
}

function nextMeme() {
  if (memeBag.length === 0) {
    memeBag = shuffled(progressMemes.map((_, index) => index))
  }
  memeIndex.value = memeBag.pop() ?? 0
  if (trendingGifs.value.length > 0) {
    if (gifBag.length === 0) {
      gifBag = shuffled(trendingGifs.value.map((_, index) => index))
    }
    gifIndex.value = gifBag.pop() ?? 0
  }
}

async function loadTrendingMemes() {
  try {
    const { data, error } = await fetchTrendingMemes()
    if (!error && data?.available) {
      trendingGifs.value = data.gifs.slice(0, 100)
      gifBag = shuffled(trendingGifs.value.map((_, index) => index))
      if (loading.value && gifBag.length > 0) {
        gifIndex.value = gifBag.pop() ?? 0
      }
    }
  } catch {
    // Text memes remain available.
  }
}

function currentGif(): MemeGif | null {
  if (trendingGifs.value.length === 0) return null
  return trendingGifs.value[gifIndex.value % trendingGifs.value.length]
}

function startMemes() {
  if (memeTimer !== null) return
  memeTimer = setInterval(nextMeme, 4200)
}

function stopMemes() {
  if (memeTimer !== null) {
    clearInterval(memeTimer)
    memeTimer = null
  }
}

function stopStream() {
  eventSource?.close()
  eventSource = null
}

function fail(message: string) {
  errorMessage.value = message
  loading.value = false
  view.value = 'start'
  stopStream()
  stopMemes()
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

function demoJob(state: string, total: number, done = total, currentFile = ''): AnalyzeJob {
  return {
    id: 'demo-artemis',
    state,
    files_total: total,
    files_done: done,
    files_parsed: done,
    files_skipped: 0,
    current_file: currentFile,
  } as AnalyzeJob
}

function startHistoryEntry(): void {
  if (window.history.state?.view === 'loading') return
  window.history.pushState({ view: 'loading' }, '', '#analyzing')
}

function showReportView(): void {
  view.value = 'report'
  const state = window.history.state as { view?: string } | null
  if (state?.view === 'loading' || state?.view === 'report') {
    window.history.replaceState({ view: 'report' }, '', '#report')
  } else {
    window.history.pushState({ view: 'report' }, '', '#report')
  }
}

function showStartView(): void {
  stopStream()
  stopMemes()
  loading.value = false
  job.value = null
  view.value = 'start'
}

function handlePopState(event: PopStateEvent): void {
  const state = event.state as { view?: string } | null
  if (state?.view === 'report' && result.value) {
    view.value = 'report'
    return
  }
  showStartView()
}

async function startDemo(slug: string) {
  if (loading.value) return
  const selected = demoRepos.find((demo) => demo.slug === slug) ?? demoRepos[0]
  stopStream()
  stopMemes()
  demoMode.value = true
  demoReview.value = null
  demoLabel.value = selected.label
  job.value = null
  result.value = null
  errorMessage.value = ''
  loading.value = true
  view.value = 'start'
  startHistoryEntry()
  repoUrl.value = `https://github.com/${slug === 'artemis' ? 'ls1intum/Artemis' : slug === 'django' ? 'django/django' : 'spring-projects/spring-framework'}`
  resetShuffleBags()
  nextMeme()
  startMemes()
  await nextTick()
  document.querySelector('.progress-card')?.scrollIntoView({ behavior: 'smooth', block: 'start' })

  try {
    const response = await fetch(demoDataURL(slug), { cache: 'no-cache' })
    if (!response.ok) throw new Error(`Cached ${selected.label} demo was not found.`)
    const data = JSON.parse(await response.text()) as {
      analysis?: AnalyzeResult
      review?: AIReview | null
    }
    if (!data.analysis) throw new Error(`Cached ${selected.label} demo is incomplete.`)

    const total = Math.max(1, data.analysis.files_parsed)
    const phases: Array<{ state: string; ms: number; current: string }> = [
      { state: 'cloning', ms: 1600, current: 'cached demo · repository snapshot' },
      { state: 'scanning', ms: 1200, current: 'cached demo · source tree indexed' },
      { state: 'parsing', ms: 4200, current: 'cached demo · tree-sitter parse record' },
      { state: 'history', ms: 2000, current: 'cached demo · commit history and hotspots' },
      { state: 'linting', ms: 2600, current: 'cached demo · Semgrep findings' },
      { state: 'graphing', ms: 1700, current: 'cached demo · communities and imports' },
      { state: 'naming', ms: 2200, current: 'cached demo · AI community names' },
      { state: 'finalizing', ms: 800, current: 'cached demo · report assembled' },
    ]

    for (const phase of phases) {
      if (phase.state === 'parsing') {
        for (let step = 1; step <= 8; step++) {
          job.value = demoJob(
            'parsing',
            total,
            Math.round((total * step) / 8),
            `${Math.round((total * step) / 8).toLocaleString()} cached files`,
          )
          await sleep(phase.ms / 8)
        }
      } else {
        job.value = demoJob(phase.state, total, phase.state === 'linting' ? 0 : total, phase.current)
        await sleep(phase.ms)
      }
    }

    result.value = data.analysis
    repoUrl.value = data.analysis.repo_url
    demoReview.value = data.review ?? null
    loading.value = false
    job.value = null
    showReportView()
    stopMemes()
  } catch (cause) {
    demoMode.value = false
    fail(cause instanceof Error ? cause.message : 'Could not load the cached demo.')
  }
}

async function analyze() {
  const url = repoUrl.value.trim()
  if (!url || loading.value) return

  stopStream()
  demoMode.value = false
  demoReview.value = null
  demoLabel.value = ''
  job.value = null
  loading.value = true
  view.value = 'start'
  startHistoryEntry()
  errorMessage.value = ''
  result.value = null
  resetShuffleBags()
  nextMeme()
  startMemes()
  await nextTick()
  document.querySelector('.progress-card')?.scrollIntoView({ behavior: 'smooth', block: 'start' })

  try {
    const { data, error, response } = await startAnalysis(url)
    if (error || !data) {
      fail(error?.detail ?? error?.title ?? `Could not start analysis (${response.status}).`)
      return
    }

    job.value = {
      id: data.id,
      state: 'queued',
      files_total: 0,
      files_done: 0,
      files_parsed: 0,
      files_skipped: 0,
    }

    const source = new EventSource(analysisEventsURL(data.id))
    eventSource = source
    source.addEventListener('status', (event) => {
      if (source !== eventSource) return
      const update = JSON.parse((event as MessageEvent).data) as AnalyzeJob
      job.value = update
      errorMessage.value = ''

      if (update.state === 'complete') {
        if (update.result) {
          result.value = update.result
          loading.value = false
          showReportView()
          rememberAnalysis(update.result)
        } else {
          fail('Analysis completed without a result.')
          return
        }
        stopStream()
        stopMemes()
        return
      }
      if (update.state === 'error') {
        fail(update.error ?? 'Analysis failed.')
      }
    })
    source.onerror = () => {
      if (source !== eventSource) return
      if (source.readyState === EventSource.CLOSED) {
        fail('Progress stream closed.')
      } else if (loading.value) {
        errorMessage.value = 'Progress stream interrupted; reconnecting…'
      }
    }
  } catch (cause) {
    fail(cause instanceof Error ? cause.message : 'Could not reach the analysis API.')
  }
}


onMounted(() => {
  const current = window.history.state as { view?: string } | null
  if (current?.view === 'report' && result.value) {
    view.value = 'report'
  } else {
    view.value = 'start'
    if (location.hash === '#report' || location.hash === '#analyzing') {
      window.history.replaceState({ view: 'start' }, '', location.pathname + location.search)
    } else if (!current) {
      window.history.replaceState({ view: 'start' }, '', location.pathname + location.search)
    }
  }
  window.addEventListener('popstate', handlePopState)
  void loadTrendingMemes()
})

onBeforeUnmount(() => {
  window.removeEventListener('popstate', handlePopState)
  stopStream()
  stopMemes()
})
</script>

<template>
  <div class="page">
    <div class="design-bar">
      <span class="design-label">MamMUT / blueprint</span>
      <button
        type="button"
        class="contrast-switch"
        role="switch"
        :aria-checked="highContrast"
        @click="setHighContrast(!highContrast)"
      >
        <span class="contrast-track" aria-hidden="true"><span class="contrast-thumb"></span></span>
        High contrast
      </button>
    </div>
    <header class="masthead">
      <p class="eyebrow">MamMUT</p>
      <h1>Read the architecture.</h1>
      <p class="lede">
        Point it at a repository. Get the map, the history, the smells, and a verdict with receipts.
      </p>
    </header>

    <form class="repo-form" @submit.prevent="analyze">
      <label for="repo-url">Git repository URL</label>
      <div class="input-row">
        <input
          id="repo-url"
          v-model="repoUrl"
          type="url"
          name="repo_url"
          placeholder="https://github.com/tree-sitter/tree-sitter-go"
          autocomplete="off"
          spellcheck="false"
          required
          :disabled="loading"
        />
        <button type="submit" :disabled="loading || !repoUrl.trim()">
          {{ loading ? 'Analyzing…' : 'Analyze repository' }}
        </button>
      </div>
      <p class="hint">Public HTTP(S) URLs only. Partial clone with commit history; deleted after analysis.</p>
    </form>

    <div v-if="loading" class="progress-card" role="status" aria-live="polite">
      <div class="progress-heading">
        <span>Analysis steps</span>
        <span v-if="progressPercent !== null" class="progress-percent">{{ progressPercent }}%</span>
      </div>
      <ol class="step-list">
        <li
          v-for="step in analysisSteps"
          :key="step.id"
          :class="`step-${stepStatus(step.id)}`"
        >
          <span class="step-icon">
            <span v-if="stepStatus(step.id) === 'done'" class="step-check">✓</span>
            <span v-else-if="stepStatus(step.id) === 'active'" class="step-spinner"></span>
            <span v-else class="step-dot"></span>
          </span>
          <span class="step-body">
            <span class="step-label">{{ step.label }}</span>
            <span v-if="stepStatus(step.id) === 'active'" class="step-detail">
              {{ stepDetail(step.id) }}
            </span>
          </span>
        </li>
      </ol>
      <div v-if="currentGif()" class="progress-gif">
        <img :src="currentGif()?.preview" alt="Animated progress meme" />
      </div>
      <p class="progress-meme" aria-live="polite">
        {{ progressMemes[memeIndex] }}
      </p>
      <div class="progress-track" :class="{ indeterminate: progressPercent === null }">
        <div
          class="progress-fill"
          :style="progressPercent !== null ? { width: `${progressPercent}%` } : undefined"
        ></div>
      </div>
      <div class="progress-meta">
        <span v-if="job">{{ numberFormat.format(job.files_parsed) }} parsed</span>
        <span v-if="job && job.files_skipped">{{ numberFormat.format(job.files_skipped) }} skipped</span>
        <span v-if="job && job.files_total">
          of {{ numberFormat.format(job.files_total) }} source files
        </span>
        <span v-if="progressLabel">{{ progressLabel }}</span>
      </div>
    </div>

    <aside v-if="result && view === 'report'" id="blueprint-rail" class="blueprint-rail" aria-label="Report summary">
      <section class="rail-card">
        <p class="rail-kicker">Report snapshot</p>
        <p class="rail-repo">{{ result.repo_url }}</p>
        <dl class="rail-facts">
          <div><dt>Commit</dt><dd><code>{{ shortCommit(result.commit) }}</code></dd></div>
          <div><dt>Parsed</dt><dd>{{ numberFormat.format(result.files_parsed) }} files</dd></div>
          <div><dt>Commits</dt><dd>{{ numberFormat.format(result.history.total_commits) }}</dd></div>
          <div><dt>Smells</dt><dd>{{ numberFormat.format(result.lint.total) }}</dd></div>
        </dl>
      </section>

      <section v-if="railLanguages.length > 0" class="rail-card">
        <p class="rail-kicker">Language mix</p>
        <div class="rail-language-stack" aria-hidden="true">
          <span
            v-for="language in railLanguages"
            :key="language.name"
            :style="{ width: `${language.share * 100}%`, backgroundColor: language.color }"
          ></span>
        </div>
        <ul class="rail-languages">
          <li v-for="language in railLanguages" :key="language.name">
            <i :style="{ backgroundColor: language.color }"></i>
            <span>{{ language.name }}</span>
            <em>{{ Math.round(language.share * 100) }}%</em>
          </li>
        </ul>
      </section>
    </aside>

    <section v-if="history.length > 0" class="history">
      <div class="history-heading">
        <h2>Recent analyses</h2>
        <button type="button" class="ghost-button" @click="clearHistory">Clear</button>
      </div>
      <ul class="history-list">
        <li v-for="entry in history" :key="entry.id">
          <button type="button" class="history-item" @click="openHistory(entry)">
            <span class="history-repo">{{ entry.result.repo_url }}</span>
            <span class="history-meta">{{ historyMeta(entry) }}</span>
          </button>
        </li>
      </ul>
    </section>

    <section v-if="view === 'start' && !loading" class="welcome-panel" aria-label="What MamMUT reports">
      <div class="welcome-heading welcome-heading-logo">
        <div class="welcome-emblem-frame">
          <img
            class="welcome-emblem"
            src="/mammut-logo.svg"
            alt="MamMUT otter and mammoth emblem"
            width="360"
            height="330"
          />
        </div>
        <div class="welcome-emblem-copy">
          <p class="welcome-wordmark">MamMUT</p>
          <p class="welcome-tagline">Selbst Deepseek war es zu kalt im MI</p>
          <p class="welcome-description">
            Paste a public git URL and MamMUT builds the map instead of guessing from filenames.
            The report stays deterministic; the model is only asked to judge supplied facts.
          </p>
        </div>
      </div>

      <div class="feature-grid">
        <article class="feature-card">
          <span class="feature-index">01</span>
          <h3>Dependency map</h3>
          <p>Import edges, Louvain communities, coupling, and strongly connected cycles.</p>
        </article>
        <article class="feature-card">
          <span class="feature-index">02</span>
          <h3>History pressure</h3>
          <p>Commit activity, churn hotspots, and files that consistently change together.</p>
        </article>
        <article class="feature-card">
          <span class="feature-index">03</span>
          <h3>Code smells</h3>
          <p>Semgrep findings ranked beside hotspots and parse health, with file evidence.</p>
        </article>
        <article class="feature-card">
          <span class="feature-index">04</span>
          <h3>Evidence-only review</h3>
          <p>A short architecture verdict from the deterministic facts, never the source text.</p>
        </article>
      </div>

      <div class="sample-block">
        <div class="demo-launches">
          <button
            v-for="demo in demoRepos"
            :key="demo.slug"
            type="button"
            class="demo-launch"
            :disabled="loading"
            @click="startDemo(demo.slug)"
          >
            <span>{{ demo.label }} demo</span>
            <em>{{ demo.detail }} · cached report + AI assessment</em>
          </button>
        </div>
      </div>
    </section>


    <p v-if="errorMessage" class="status error" role="alert">
      {{ errorMessage }}
    </p>

    <StatsView
      v-if="result && view === 'report'"
      :result="result"
      :demo="demoMode"
      :demo-label="demoLabel"
      :demo-review="demoReview"
    />
  </div>
</template>
