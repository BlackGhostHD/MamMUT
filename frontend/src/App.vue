<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import {
  analysisEventsURL,
  startAnalysis,
  type AnalyzeJob,
  type AnalyzeResult,
} from './api/client'
import StatsView from './components/StatsView.vue'

const repoUrl = ref('')
const loading = ref(false)
const errorMessage = ref('')
const result = ref<AnalyzeResult | null>(null)
const job = ref<AnalyzeJob | null>(null)

type HistoryEntry = {
  id: string
  timestamp: number
  result: AnalyzeResult
}

const HISTORY_KEY = 'mammut:history:v1'
const MAX_HISTORY = 5
const history = ref<HistoryEntry[]>(loadHistory())
const numberFormat = new Intl.NumberFormat()
const dateFormat = new Intl.DateTimeFormat(undefined, {
  dateStyle: 'medium',
  timeStyle: 'short',
})
let eventSource: EventSource | null = null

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
  loading.value = false
  errorMessage.value = ''
  job.value = null
  result.value = entry.result
  repoUrl.value = entry.result.repo_url
}

function shortCommit(commit: string): string {
  return commit.slice(0, 8)
}

function historyMeta(entry: HistoryEntry): string {
  return `${dateFormat.format(entry.timestamp)} · ${shortCommit(entry.result.commit)} · ${numberFormat.format(entry.result.files_parsed)} files · ${numberFormat.format(entry.result.lint.total)} smells`
}

const progressPercent = computed(() => {
  if (!job.value || job.value.files_total === 0) return null
  return Math.min(100, Math.round((job.value.files_done / job.value.files_total) * 100))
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
      return 'Running Semgrep code-smell rules…'
    case 'finalizing':
      return 'Building graph and communities…'
    case 'complete':
      return 'Complete'
    default:
      return 'Starting analysis…'
  }
})

function stopStream() {
  eventSource?.close()
  eventSource = null
}

function fail(message: string) {
  errorMessage.value = message
  loading.value = false
  stopStream()
}

async function analyze() {
  const url = repoUrl.value.trim()
  if (!url || loading.value) return

  stopStream()
  job.value = null
  loading.value = true
  errorMessage.value = ''
  result.value = null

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
          rememberAnalysis(update.result)
        } else {
          fail('Analysis completed without a result.')
          return
        }
        stopStream()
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

onBeforeUnmount(stopStream)
</script>

<template>
  <div class="page">
    <header class="masthead">
      <p class="eyebrow">MamMUT</p>
      <h1>Repository parse statistics</h1>
      <p class="lede">
        Point the backend at a public git repository. It clones the default branch, parses supported
        source files with tree-sitter community grammars, and reports what it found.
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
      <p class="hint">Public HTTP(S) URLs only. Clones are shallow and deleted after analysis.</p>
    </form>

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

    <div v-if="loading" class="progress-card" role="status" aria-live="polite">
      <div class="progress-heading">
        <span>{{ progressLabel }}</span>
        <span v-if="progressPercent !== null" class="progress-percent">{{ progressPercent }}%</span>
      </div>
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
      </div>
      <p v-if="job?.state === 'parsing' && job.current_file" class="progress-file">
        <code>{{ job.current_file }}</code>
      </p>
    </div>

    <p v-if="errorMessage" class="status error" role="alert">
      {{ errorMessage }}
    </p>

    <StatsView v-if="result" :result="result" />
  </div>
</template>
