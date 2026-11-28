<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import type { AnalyzeResult } from '../api/client'

const DependencyGraph = defineAsyncComponent(() => import('./DependencyGraph.vue'))

const props = defineProps<{
  result: AnalyzeResult
}>()

const numberFormat = new Intl.NumberFormat()

function formatNumber(value: number): string {
  return numberFormat.format(value)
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
</script>

<template>
  <section class="results" aria-live="polite">
    <div class="repo-summary">
      <div>
        <p class="eyebrow">Analyzed</p>
        <p class="repo-url">{{ props.result.repo_url }}</p>
        <p class="repo-meta">
          commit <code :title="props.result.commit">{{ shortCommit(props.result.commit) }}</code>
          · {{ formatNumber(props.result.files_parsed) }} parsed,
          {{ formatNumber(props.result.files_skipped) }} skipped
          · {{ formatNumber(props.result.duration_ms) }} ms
        </p>
      </div>
    </div>

    <div class="stat-grid">
      <article class="stat-card">
        <span class="stat-label">Source lines</span>
        <strong>{{ formatNumber(props.result.total_lines) }}</strong>
      </article>
      <article class="stat-card">
        <span class="stat-label">Source bytes</span>
        <strong>{{ formatBytes(props.result.total_bytes) }}</strong>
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
    </div>

    <div v-if="props.result.languages.length === 0" class="empty">
      No supported source files were found. Supported extensions include
      <code>.go</code>, <code>.js</code>, <code>.ts</code>, <code>.tsx</code>, <code>.py</code>,
      <code>.rs</code>, <code>.java</code>, <code>.c</code>, <code>.cpp</code>, <code>.cs</code>,
      <code>.rb</code>, <code>.php</code>, and <code>.sh</code>.
    </div>

    <template v-else>
      <DependencyGraph :graph="props.result.graph" />

      <div class="table-block">
        <div class="table-heading">
          <h2>Languages</h2>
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
          <h2>Largest parsed files</h2>
          <span>by AST nodes</span>
        </div>
        <div class="table-scroll">
          <table>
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
              <tr v-for="file in props.result.files" :key="file.path">
                <td class="path-cell" :title="file.path"><code>{{ file.path }}</code></td>
                <td>{{ file.language }}</td>
                <td class="numeric">{{ formatNumber(file.lines) }}</td>
                <td class="numeric">{{ formatBytes(file.bytes) }}</td>
                <td class="numeric">{{ formatNumber(file.nodes) }}</td>
                <td class="numeric" :class="{ 'has-errors': file.error_nodes > 0 }">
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
