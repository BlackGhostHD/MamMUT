<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import {
  getAnalysisJob,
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

const numberFormat = new Intl.NumberFormat()
let pollTimer: ReturnType<typeof setTimeout> | null = null
let jobID = ''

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
    case 'finalizing':
      return 'Building graph and communities…'
    case 'complete':
      return 'Complete'
    default:
      return 'Starting analysis…'
  }
})

function stopPolling() {
  if (pollTimer !== null) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
}

function fail(message: string) {
  errorMessage.value = message
  loading.value = false
  jobID = ''
  stopPolling()
}

async function pollJob() {
  const id = jobID
  if (!id) return

  try {
    const { data, error, response } = await getAnalysisJob(id)
    if (id !== jobID) return
    if (error || !data) {
      fail(error?.detail ?? error?.title ?? `Progress request failed (${response.status}).`)
      return
    }

    job.value = data
    if (data.state === 'complete') {
      if (data.result) {
        result.value = data.result
        loading.value = false
      } else {
        fail('Analysis completed without a result.')
        return
      }
      jobID = ''
      stopPolling()
      return
    }
    if (data.state === 'error') {
      fail(data.error ?? 'Analysis failed.')
      return
    }

    pollTimer = setTimeout(pollJob, 400)
  } catch (cause) {
    fail(cause instanceof Error ? cause.message : 'Could not reach the analysis API.')
  }
}

async function analyze() {
  const url = repoUrl.value.trim()
  if (!url || loading.value) return

  stopPolling()
  jobID = ''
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
    jobID = data.id
    job.value = {
      id: data.id,
      state: 'queued',
      files_total: 0,
      files_done: 0,
      files_parsed: 0,
      files_skipped: 0,
    }
    pollTimer = setTimeout(pollJob, 200)
  } catch (cause) {
    fail(cause instanceof Error ? cause.message : 'Could not reach the analysis API.')
  }
}

onBeforeUnmount(stopPolling)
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
