<script setup lang="ts">
import { computed } from 'vue'
import type { AnalyzeResult } from '../api/client'
import { sourceUrl } from '../source'
import { isRankableFinding, isSuppressedPath } from '../quality'

const props = defineProps<{
  result: AnalyzeResult
}>()

const emit = defineEmits<{
  selectPath: [path: string]
}>()

type Severity = 'error' | 'warning' | 'info'
type Category = 'lint' | 'hotspot' | 'community' | 'cycle' | 'parse' | 'architecture'
type Hotspot = AnalyzeResult['history']['hotspots'][number]
type Community = AnalyzeResult['graph']['communities'][number]
type GraphNode = AnalyzeResult['graph']['nodes'][number]

interface QualityItem {
  id: string
  category: Category
  severity: Severity
  score: number
  title: string
  evidence: string
  path?: string
  location?: string
  sourceLine?: number
  sourceEndLine?: number
  reserve?: boolean
}

const MAX_FIX_FIRST = 8
const LOW_COHESION = 0.4
const HIGH_EXTERNAL_EDGES = 8
const HOTSPOT_MIN_COMMITS = 5
const HOTSPOT_MIN_CHURN = 200
const PARSE_ERROR_MIN_NODES = 5
const PARSE_ERROR_MATERIAL_RATIO = 0.002

const CATEGORY_LABELS: Record<Category, string> = {
  lint: 'Lint',
  hotspot: 'Hotspot',
  community: 'Community',
  cycle: 'Cycle',
  parse: 'Parse',
  architecture: 'Architecture',
}

/*
 * Severity bands keep errors above warnings above informational signals.
 * Category limits make the first pass a useful mix; unused slots are filled
 * from the remaining ranked candidates so a one-category repository still
 * gets a full top-eight list.
 */
const CATEGORY_LIMITS: Record<Category, number> = {
  lint: 2,
  hotspot: 2,
  community: 2,
  cycle: 2,
  parse: 1,
  architecture: 3,
}

const CATEGORY_ORDER: Record<Category, number> = {
  architecture: -1,
  parse: 0,
  lint: 1,
  community: 2,
  cycle: 1,
  hotspot: 3,
}

const SEVERITY_ORDER: Record<Severity, number> = {
  error: 0,
  warning: 1,
  info: 2,
}

const SEVERITY_BASE: Record<Severity, number> = {
  error: 8000,
  warning: 5000,
  info: 2000,
}

const MAX_SUBSCORE = 1999

const numberFormat = new Intl.NumberFormat()

function sourceHref(item?: QualityItem): string | null {
  if (!item?.path) return null
  const locationLine = item.location?.match(/:(\d+)(?:-(\d+))?$/)?.[1]
  return sourceUrl(
    props.result.repo_url,
    props.result.commit,
    item.path,
    item.sourceLine ?? (locationLine ? Number(locationLine) : undefined),
    item.sourceEndLine,
  )
}

function formatNumber(value: number): string {
  return numberFormat.format(value)
}

function formatPercent(value: number, digits = 1): string {
  return `${(value * 100).toFixed(digits)}%`
}

function shortCommit(commit: string): string {
  return commit.slice(0, 12)
}

function compareText(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0
}

function severityOf(value: string): Severity {
  const normalized = value.toLowerCase()
  if (normalized === 'error') return 'error'
  if (normalized === 'warning') return 'warning'
  return 'info'
}

function scoreWith(severity: Severity, subscore: number): number {
  return SEVERITY_BASE[severity] + Math.min(MAX_SUBSCORE, Math.max(0, Math.round(subscore)))
}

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

function hotspotTrend(hotspot: Hotspot): 'emerging' | 'cooling' | 'steady' {
  const beforeRate = hotspot.before / periodMonths.value.before
  const afterRate = hotspot.after / periodMonths.value.after
  if (afterRate > beforeRate * 1.15) return 'emerging'
  if (beforeRate > afterRate * 1.15) return 'cooling'
  return 'steady'
}

function isMaterialHotspot(hotspot: Hotspot): boolean {
  return (
    hotspot.commits >= HOTSPOT_MIN_COMMITS ||
    hotspot.churn >= HOTSPOT_MIN_CHURN ||
    (hotspot.after > hotspot.before && hotspot.after >= 2)
  )
}

function isMaterialCommunity(community: Community): boolean {
  const lowCohesion = community.cohesion < LOW_COHESION
  const highExternal = community.external_edges >= HIGH_EXTERNAL_EDGES
  return (lowCohesion && community.external_edges >= 2) || highExternal
}

type ArchLayer = 'presentation' | 'application' | 'domain' | 'infrastructure' | 'crosscutting'

function architectureLayer(path: string): ArchLayer | null {
  if (isSuppressedPath(path)) return null
  const words = path.toLowerCase().split('/')
  const rules: Array<[ArchLayer, RegExp]> = [
    ['infrastructure', /^(infra|infrastructure|persistence|db|database|orm|storage|migrations?)$/],
    ['domain', /^(domain|domains|model|models|entity|entities|aggregate|aggregates|valueobjects?)$/],
    ['presentation', /^(presentation|web|controller|controllers|endpoint|endpoints|route|routes|handler|handlers|view|views|page|pages|component|components|ui|screens?)$/],
    ['infrastructure', /^(repositories?|repo|repos|dao|daos|adapters?|gateways?|drivers?|clients?)$/],
    ['application', /^(application|services?|usecases?|interactors?|commands?|queries|workflows?|managers?|ports?)$/],
    ['crosscutting', /^(config|configs|middleware|middlewares|utils?|common|shared|constants?|types?|errors?)$/],
  ]
  for (const part of [...words].reverse()) {
    for (const [layer, pattern] of rules) if (pattern.test(part)) return layer
  }
  return null
}

function isPersistencePath(path: string): boolean {
  return /(^|\/)(persistence|repositories?|repos?|dao|daos|db|database|orm|storage|migrations?)(\/|$)/i.test(path)
}

function compareQuality(a: QualityItem, b: QualityItem): number {
  if (a.score !== b.score) return b.score - a.score

  const severityDelta = SEVERITY_ORDER[a.severity] - SEVERITY_ORDER[b.severity]
  if (severityDelta !== 0) return severityDelta

  const categoryDelta = CATEGORY_ORDER[a.category] - CATEGORY_ORDER[b.category]
  if (categoryDelta !== 0) return categoryDelta

  const pathDelta = compareText(a.path ?? '', b.path ?? '')
  if (pathDelta !== 0) return pathDelta

  const locationDelta = compareText(a.location ?? '', b.location ?? '')
  if (locationDelta !== 0) return locationDelta

  return compareText(a.id, b.id)
}

function selectFixFirst(candidates: QualityItem[]): QualityItem[] {
  const ranked = [...candidates].sort(compareQuality)

  // Errors are still urgent, but category caps apply to them too. Otherwise a
  // repository with many parser/cycle errors produces eight variants of the
  // same structural issue and buries architecture findings.
  const selected: QualityItem[] = []
  const selectedIds = new Set<string>()
  const counts = new Map<Category, number>()
  for (const item of ranked) {
    if (item.severity !== 'error') continue
    const count = counts.get(item.category) ?? 0
    if (count >= CATEGORY_LIMITS[item.category]) continue
    selected.push(item)
    selectedIds.add(item.id)
    counts.set(item.category, count + 1)
    if (selected.length >= MAX_FIX_FIRST) break
  }

  // A file with substantial churn is directly actionable. Keep one such
  // hotspot ahead of aggregate community warnings, which describe a boundary
  // but do not name a file to change.
  for (const item of ranked) {
    if (selected.length >= MAX_FIX_FIRST) break
    if (!item.reserve || selectedIds.has(item.id)) continue
    const count = counts.get(item.category) ?? 0
    if (count >= CATEGORY_LIMITS[item.category]) continue
    selected.push(item)
    selectedIds.add(item.id)
    counts.set(item.category, count + 1)
    break
  }

  for (const item of ranked) {
    if (selected.length >= MAX_FIX_FIRST) break
    if (selectedIds.has(item.id)) continue
    const count = counts.get(item.category) ?? 0
    if (count >= CATEGORY_LIMITS[item.category]) continue
    selected.push(item)
    selectedIds.add(item.id)
    counts.set(item.category, count + 1)
  }

  for (const item of ranked) {
    if (selected.length >= MAX_FIX_FIRST) break
    if (selectedIds.has(item.id)) continue
    selected.push(item)
    selectedIds.add(item.id)
  }

  return selected.sort(compareQuality)
}

const lintRuleCounts = computed(() => {
  const counts = new Map<string, number>()
  for (const rule of props.result.lint.rules) {
    counts.set(rule.rule_id, rule.count)
  }
  return counts
})

const lintFindingCount = computed(() => {
  return props.result.lint.available
    ? Math.max(props.result.lint.total, props.result.lint.findings.length)
    : props.result.lint.findings.length
})

const lintErrorCount = computed(() => {
  const rules = props.result.lint.rules
  if (rules.length > 0) {
    return rules
      .filter((rule) => severityOf(rule.severity) === 'error')
      .reduce((total, rule) => total + rule.count, 0)
  }
  return props.result.lint.findings.filter(
    (finding) => severityOf(finding.severity) === 'error',
  ).length
})

const materialHotspotCount = computed(() => {
  return props.result.history.hotspots.filter(isMaterialHotspot).length
})

const fragileCommunityCount = computed(() => {
  return props.result.graph.communities.filter(isMaterialCommunity).length
})

const communityRepresentatives = computed(() => {
  const best = new Map<number, GraphNode>()
  const fallback = new Map<number, GraphNode>()
  for (const node of props.result.graph.nodes) {
    const currentFallback = fallback.get(node.community)
    if (
      !currentFallback ||
      node.degree > currentFallback.degree ||
      (node.degree === currentFallback.degree && compareText(node.path, currentFallback.path) < 0)
    ) {
      fallback.set(node.community, node)
    }
    if (isSuppressedPath(node.path)) continue
    const current = best.get(node.community)
    if (
      !current ||
      node.degree > current.degree ||
      (node.degree === current.degree && compareText(node.path, current.path) < 0)
    ) {
      best.set(node.community, node)
    }
  }
  for (const [id, node] of fallback) {
    if (!best.has(id)) best.set(id, node)
  }
  return new Map([...best].map(([id, node]) => [id, node.path]))
})

function communityPath(community: Community): string | undefined {
  if (community.example_path && !isSuppressedPath(community.example_path)) {
    return community.example_path
  }
  return communityRepresentatives.value.get(community.id)
}

function worstParseFile(language?: string): { path: string; errorNodes: number } | null {
  let worst: { path: string; errorNodes: number } | null = null
  const candidates = [
    ...(props.result.parse_error_files ?? []).map((file) => ({
      path: file.path,
      language: file.language,
      errorNodes: file.error_nodes,
    })),
    ...props.result.files
      .filter((file) => file.error_nodes > 0)
      .map((file) => ({ path: file.path, language: file.language, errorNodes: file.error_nodes })),
  ]
  for (const file of candidates) {
    if (language && file.language !== language) continue
    if (
      !worst ||
      file.errorNodes > worst.errorNodes ||
      (file.errorNodes === worst.errorNodes && compareText(file.path, worst.path) < 0)
    ) {
      worst = { path: file.path, errorNodes: file.errorNodes }
    }
  }
  return worst
}

const allCandidates = computed<QualityItem[]>(() => {
  const items: QualityItem[] = []
  const lint = props.result.lint

  // Lint: ERROR first, then WARNING; INFO remains available as a fallback
  // signal when nothing more serious exists.
  for (const [index, finding] of lint.findings.entries()) {
    const severity = severityOf(finding.severity)
    const ruleId = finding.rule_id.toLowerCase()
    if (severity === 'info' || /(todo|console|print|loose-equality)/.test(ruleId)) continue
    if (!isRankableFinding(finding)) continue
    const ruleCount = lintRuleCounts.value.get(finding.rule_id) ?? 1
    const line = finding.start_line > 0 ? finding.start_line : 1
    items.push({
      id: `lint:${finding.rule_id}:${finding.path}:${line}:${index}`,
      category: 'lint',
      severity,
      score: scoreWith(severity, Math.min(ruleCount * 30, 900)),
      title: finding.rule_id,
      evidence: finding.category
        ? `${finding.message} (${finding.category})`
        : finding.message,
      path: finding.path,
      location:
        finding.end_line > line
          ? `${finding.path}:${line}-${finding.end_line}`
          : `${finding.path}:${line}`,
      sourceLine: line,
      sourceEndLine: finding.end_line > line ? finding.end_line : undefined,
    })
  }

  // Hotspots: commit volume, churn, and an emerging after > before trend.
  if (props.result.history.available) {
    for (const hotspot of props.result.history.hotspots) {
      if (!isMaterialHotspot(hotspot) || isSuppressedPath(hotspot.path)) continue
      const trend = hotspotTrend(hotspot)
      const severity: Severity = trend === 'emerging' || hotspot.commits >= 10 ? 'warning' : 'info'
      const trendBoost =
        trend === 'emerging' ? 600 + Math.min((hotspot.after - hotspot.before) * 12, 300) : 0
      const subscore =
        Math.min(hotspot.commits, 100) * 10 +
        Math.min(Math.round(hotspot.churn / 20), 500) +
        trendBoost
      items.push({
        id: `hotspot:${hotspot.path}`,
        category: 'hotspot',
        severity,
        score: scoreWith(severity, subscore),
        title: hotspot.path,
        evidence: `${formatNumber(hotspot.commits)} commits · ${formatNumber(hotspot.before)}→${formatNumber(hotspot.after)} before/after (${trend})`,
        path: hotspot.path,
        reserve: hotspot.commits >= 20,
      })
    }
  }

  // Communities: low cohesion with boundary crossings, or very high external
  // edge counts even when cohesion is not below the threshold.
  for (const community of props.result.graph.communities) {
    if (!isMaterialCommunity(community)) continue
    const severity: Severity =
      (community.cohesion < LOW_COHESION && community.external_edges >= 4) ||
      community.external_edges >= HIGH_EXTERNAL_EDGES
        ? 'warning'
        : 'info'
    const subscore =
      Math.round((1 - community.cohesion) * 600) +
      Math.min(community.external_edges * 15, 450) +
      Math.min(community.size * 10, 200)
    items.push({
      id: `community:${community.id}`,
      category: 'community',
      severity,
      score: scoreWith(severity, subscore),
      title: community.label || `Community ${community.id}`,
      evidence: `${formatNumber(community.size)} files · ${formatNumber(community.internal_edges)} internal / ${formatNumber(community.external_edges)} external edges · cohesion ${community.cohesion.toFixed(2)}`,
      path: communityPath(community),
      location: communityPath(community),
    })
  }

  // Import cycles: strongly connected groups are architecture violations.
  for (const [index, cycle] of (props.result.graph.cycles ?? []).entries()) {
    const rankableFiles = cycle.files.filter((file) => !isSuppressedPath(file))
    const first = rankableFiles[0]
    if (!first) continue
    items.push({
      id: `cycle:${index}:${first}`,
      category: 'cycle',
      severity: 'error',
      score: scoreWith('error', Math.min(cycle.size * 120, 900)),
      title: `Import cycle (${cycle.size} files)`,
      evidence: cycle.files.join(' ↔ '),
      path: first,
      location: first,
    })
  }

  // Architecture: dependency-direction violations get headline priority over
  // broad lint noise. The graph supplies the exact file paths.
  const layerEdges = (props.result.graph.edges ?? []).flatMap((edge) => {
    if (isSuppressedPath(edge.source) || isSuppressedPath(edge.target)) return []
    const from = architectureLayer(edge.source)
    const to = architectureLayer(edge.target)
    return from && to ? [{ ...edge, from, to }] : []
  })
  const domainInfra = layerEdges.filter((edge) => edge.from === 'domain' && edge.to === 'infrastructure')
  if (domainInfra.length > 0) {
    const first = [...domainInfra].sort((a, b) => b.weight - a.weight || compareText(a.source, b.source))[0]
    items.push({
      id: 'architecture:domain-infrastructure',
      category: 'architecture',
      severity: 'error',
      score: scoreWith('error', 1900 + Math.min(domainInfra.length * 20, 99)),
      title: 'Domain depends on infrastructure',
      evidence: `${formatNumber(domainInfra.length)} import ${domainInfra.length === 1 ? 'edge' : 'edges'} point from domain/model code to persistence details. Example: ${first.source} → ${first.target}`,
      path: first.source,
      location: first.source,
    })
  }
  const presentationPersistence = layerEdges.filter(
    (edge) => edge.from === 'presentation' && edge.to === 'infrastructure' && isPersistencePath(edge.target),
  )
  if (presentationPersistence.length > 0) {
    const first = [...presentationPersistence].sort((a, b) => b.weight - a.weight || compareText(a.source, b.source))[0]
    items.push({
      id: 'architecture:presentation-persistence',
      category: 'architecture',
      severity: 'error',
      score: scoreWith('error', 1850 + Math.min(presentationPersistence.length * 20, 99)),
      title: 'Presentation bypasses application layer',
      evidence: `${formatNumber(presentationPersistence.length)} direct presentation→persistence ${presentationPersistence.length === 1 ? 'edge' : 'edges'}. Example: ${first.source} → ${first.target}`,
      path: first.source,
      location: first.source,
    })
  }
  const weakCommunities = props.result.graph.communities.filter(
    (community) => community.size >= 3 && community.external_edges > community.internal_edges,
  )
  if (weakCommunities.length > 0) {
    const top = [...weakCommunities].sort((a, b) => b.external_edges - a.external_edges)[0]
    const representative = communityPath(top)
    items.push({
      id: 'architecture:weak-seams',
      category: 'architecture',
      severity: 'warning',
      score: scoreWith('warning', 1500 + Math.min(top.external_edges * 10, 499)),
      title: 'Community boundaries are leaky',
      evidence: `${formatNumber(weakCommunities.length)} communities have more external than internal edges. Highest: ${top.label} · ${formatNumber(top.external_edges)} external.`,
      path: representative,
      location: representative,
    })
  }

  // Parse errors: one repository-wide item plus per-language evidence when
  // either is material enough to affect confidence in the analysis.
  const totalErrors = props.result.error_nodes
  const totalNodes = Math.max(props.result.total_nodes, 1)
  const totalErrorRatio = totalErrors / totalNodes
  if (
    totalErrors >= PARSE_ERROR_MIN_NODES ||
    (totalErrors > 0 && totalErrorRatio >= PARSE_ERROR_MATERIAL_RATIO)
  ) {
    const severity: Severity =
      totalErrorRatio >= 0.005 ? 'error' : totalErrorRatio >= 0.001 ? 'warning' : 'info'
    const worst = worstParseFile()
    if (worst) items.push({
      id: 'parse:total',
      category: 'parse',
      severity,
      score: scoreWith(
        severity,
        Math.min(totalErrors * 10, 900) + Math.min(Math.round(totalErrorRatio * 10000), 500),
      ),
      title: 'Parse errors',
      evidence: `${formatNumber(totalErrors)} ERROR/MISSING nodes across ${formatNumber(props.result.files_parsed)} parsed files (${formatPercent(totalErrorRatio, 2)} of all nodes)${worst ? ` · worst file ${worst.path} (${formatNumber(worst.errorNodes)})` : ''}`,
      path: worst?.path,
      location: worst?.path,
    })
  }

  for (const language of props.result.languages) {
    if (language.error_nodes <= 0) continue
    const languageRatio = language.error_nodes / Math.max(language.nodes, 1)
    if (language.error_nodes < 3 && languageRatio < PARSE_ERROR_MATERIAL_RATIO) continue
    const severity: Severity =
      languageRatio >= 0.005 ? 'error' : languageRatio >= 0.001 ? 'warning' : 'info'
    const worst = worstParseFile(language.name)
    if (worst) items.push({
      id: `parse:language:${language.id}`,
      category: 'parse',
      severity,
      score: scoreWith(
        severity,
        Math.min(language.error_nodes * 12, 800) +
          Math.min(Math.round(languageRatio * 10000), 400) +
          (worst ? 100 : 0),
      ),
      title: `${language.name} parse errors`,
      evidence: `${formatNumber(language.error_nodes)} ERROR/MISSING nodes across ${formatNumber(language.files)} parsed ${language.name} files (${formatPercent(languageRatio, 2)} of language nodes)${worst ? ` · worst file ${worst.path} (${formatNumber(worst.errorNodes)})` : ''}`,
      path: worst?.path,
      location: worst?.path,
    })
  }

  return items
})

const fixFirst = computed(() => selectFixFirst(allCandidates.value))

function selectItem(item: QualityItem) {
  if (item.path) emit('selectPath', item.path)
}

function markdownCell(value: string): string {
  return value.replace(/\|/g, '\\|').replace(/\r?\n/g, ' ')
}

function buildMarkdown(): string {
  const result = props.result
  const lines: string[] = []

  lines.push('# Quality report')
  lines.push('')
  lines.push(`- Repository: ${result.repo_url}`)
  lines.push(`- Commit: ${result.commit}`)
  lines.push(`- Parsed files: ${formatNumber(result.files_parsed)}`)
  lines.push(
    `- Lint findings: ${formatNumber(lintFindingCount.value)}${
      lintErrorCount.value > 0 ? ` (${formatNumber(lintErrorCount.value)} errors)` : ''
    }`,
  )
  lines.push(`- Parse error nodes: ${formatNumber(result.error_nodes)}`)
  lines.push('')

  lines.push('## Fix first')
  lines.push('')
  if (fixFirst.value.length === 0) {
    lines.push('No major quality issues detected.')
  } else {
    lines.push('| # | Severity | Category | Finding | Evidence | Location |')
    lines.push('| --- | --- | --- | --- | --- | --- |')
    for (const [index, item] of fixFirst.value.entries()) {
      lines.push(
        `| ${index + 1} | ${item.severity} | ${CATEGORY_LABELS[item.category]} | ${markdownCell(item.title)} | ${markdownCell(item.evidence)} | ${markdownCell(item.location ?? '—')} |`,
      )
    }
  }
  lines.push('')

  lines.push('## Hotspots')
  lines.push('')
  if (!result.history.available) {
    lines.push('Commit history was unavailable.')
  } else {
    const hotspots = [...result.history.hotspots]
      .sort(
        (a, b) =>
          b.commits - a.commits || b.churn - a.churn || compareText(a.path, b.path),
      )
      .slice(0, 10)
    if (hotspots.length === 0) {
      lines.push('No hotspot files reported.')
    } else {
      lines.push('| File | Commits | Churn | Before | After | Trend |')
      lines.push('| --- | ---: | ---: | ---: | ---: | --- |')
      for (const hotspot of hotspots) {
        lines.push(
          `| ${markdownCell(hotspot.path)} | ${hotspot.commits} | ${hotspot.churn} | ${hotspot.before} | ${hotspot.after} | ${hotspotTrend(hotspot)} |`,
        )
      }
    }
  }
  lines.push('')

  lines.push('## Communities')
  lines.push('')
  const communities = [...result.graph.communities]
    .filter(isMaterialCommunity)
    .sort(
      (a, b) =>
        b.external_edges - a.external_edges ||
        a.cohesion - b.cohesion ||
        a.id - b.id,
    )
    .slice(0, 10)
  lines.push(`Modularity: ${result.graph.modularity.toFixed(3)}`)
  lines.push('')
  if (communities.length === 0) {
    lines.push('No low-cohesion or high-coupling communities flagged.')
  } else {
    lines.push('| Community | Files | Internal edges | External edges | Cohesion |')
    lines.push('| --- | ---: | ---: | ---: | ---: |')
    for (const community of communities) {
      lines.push(
        `| ${markdownCell(community.label || `Community ${community.id}`)} | ${community.size} | ${community.internal_edges} | ${community.external_edges} | ${community.cohesion.toFixed(2)} |`,
      )
    }
  }
  lines.push('')

  const parseLanguages = result.languages.filter((language) => language.error_nodes > 0)
  if (parseLanguages.length > 0) {
    lines.push('## Parse errors by language')
    lines.push('')
    lines.push('| Language | Files | Error nodes | Nodes | Share |')
    lines.push('| --- | ---: | ---: | ---: | ---: |')
    for (const language of parseLanguages) {
      const share = language.error_nodes / Math.max(language.nodes, 1)
      lines.push(
        `| ${markdownCell(language.name)} | ${language.files} | ${language.error_nodes} | ${language.nodes} | ${formatPercent(share, 2)} |`,
      )
    }
    lines.push('')
  }

  lines.push('_Ranked deterministically from static analysis facts._')
  lines.push('')

  return lines.join('\n')
}

function exportMarkdown() {
  const blob = new Blob([buildMarkdown()], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `quality-report-${shortCommit(props.result.commit)}.md`
  link.rel = 'noopener'
  document.body.append(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 0)
}
</script>

<template>
  <section class="quality-report" aria-labelledby="quality-report-heading">
    <header class="quality-heading">
      <div class="quality-heading-copy">
        <p class="quality-eyebrow">Quality report</p>
        <h2 id="quality-report-heading"><span class="section-index">01</span>Fix first</h2>
        <p class="quality-meta">
          {{ props.result.repo_url }}
          <span aria-hidden="true">·</span>
          <code :title="props.result.commit">{{ shortCommit(props.result.commit) }}</code>
          <span aria-hidden="true">·</span>
          top {{ fixFirst.length }} of {{ formatNumber(allCandidates.length) }} ranked signals
        </p>
      </div>
      <button class="export-button" type="button" @click="exportMarkdown">
        Export Markdown
      </button>
    </header>

    <div class="quality-summary" aria-label="Quality summary">
      <span class="summary-pill" :class="{ alert: lintErrorCount > 0 }">
        <strong>{{ formatNumber(lintFindingCount) }}</strong> lint findings
        <em v-if="lintErrorCount > 0">· {{ formatNumber(lintErrorCount) }} errors</em>
      </span>
      <span class="summary-pill" :class="{ alert: materialHotspotCount > 0 }">
        <strong>{{ formatNumber(materialHotspotCount) }}</strong> active hotspots
      </span>
      <span class="summary-pill" :class="{ alert: fragileCommunityCount > 0 }">
        <strong>{{ formatNumber(fragileCommunityCount) }}</strong> fragile communities
      </span>
      <span class="summary-pill" :class="{ alert: props.result.error_nodes > 0 }">
        <strong>{{ formatNumber(props.result.error_nodes) }}</strong> parse error nodes
      </span>
      <span v-if="!props.result.lint.available" class="summary-pill muted">
        Semgrep unavailable
      </span>
    </div>

    <div v-if="fixFirst.length === 0" class="quality-empty">
      <span class="empty-check" aria-hidden="true">✓</span>
      <div>
        <strong>No major quality issues found.</strong>
        <p>
          No material lint findings, parse errors, emerging hotspots, or low-cohesion
          communities were detected in this result.
        </p>
        <p v-if="!props.result.lint.available" class="empty-note">
          Lint checks were skipped because Semgrep was unavailable.
        </p>
        <p v-if="!props.result.history.available" class="empty-note">
          Commit history was unavailable, so hotspot analysis was skipped.
        </p>
      </div>
    </div>

    <div v-else class="quality-table-scroll">
      <table class="quality-table">
        <thead>
          <tr>
            <th scope="col" class="rank-column">#</th>
            <th scope="col">Severity</th>
            <th scope="col">Category</th>
            <th scope="col">Evidence</th>
            <th scope="col" class="action-column">
              <span class="visually-hidden">Action</span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="(item, index) in fixFirst"
            :key="item.id"
            :class="{ 'is-clickable': item.path }"
            @click="selectItem(item)"
          >
            <td class="rank-column">{{ index + 1 }}</td>
            <td>
              <span class="quality-severity" :class="item.severity">{{ item.severity }}</span>
            </td>
            <td>
              <span class="quality-category" :class="`category-${item.category}`">
                {{ CATEGORY_LABELS[item.category] }}
              </span>
            </td>
            <td class="evidence-cell">
              <div class="finding-heading">
                <code v-if="item.category === 'lint'" class="finding-title">{{ item.title }}</code>
                <span v-else class="finding-title">{{ item.title }}</span>
                <code v-if="item.location" class="finding-location">{{ item.location }}</code>
              </div>
              <p class="finding-evidence">{{ item.evidence }}</p>
            </td>
            <td class="action-column">
              <button
                v-if="item.path"
                class="row-action"
                type="button"
                :title="`Select ${item.path}`"
                @click.stop="selectItem(item)"
              >
                Open file
              </button>
              <a
                v-if="item.path && sourceHref(item)"
                class="row-source"
                :href="sourceHref(item) ?? undefined"
                target="_blank"
                rel="noreferrer"
                :title="`Open ${item.path} on the source host`"
                @click.stop
              >
                Source ↗
              </a>
              <span v-if="!item.path" class="no-action" aria-hidden="true">—</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <p v-if="allCandidates.length > fixFirst.length" class="quality-footnote">
      Showing the top {{ fixFirst.length }} ranked signals from
      {{ formatNumber(allCandidates.length) }}. Export Markdown includes the broader
      hotspot and community evidence.
    </p>
    <p class="quality-footnote">
      Generated, vendored, example, test, and build-tooling paths are excluded from
      this ranking; intentional eval calls in wrappers, shells, and script engines are
      suppressed. They remain visible in Code smells.
    </p>
  </section>
</template>

<style scoped>
.quality-report {
  margin-top: 28px;
  overflow: hidden;
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--surface);
}

.quality-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 18px 20px;
  border-bottom: 1px solid var(--border);
}

.quality-heading-copy {
  min-width: 0;
}

.quality-eyebrow {
  margin: 0 0 6px;
  color: var(--accent);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}

.section-index {
  margin-right: 8px;
  color: var(--accent);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 10px;
  letter-spacing: 0.08em;
  vertical-align: 2px;
}

.quality-heading h2 {
  margin: 0;
  font-size: 18px;
  letter-spacing: -0.015em;
}

.quality-meta {
  margin: 6px 0 0;
  overflow-wrap: anywhere;
  color: var(--muted);
  font-size: 12px;
}

.quality-meta code {
  color: var(--fg);
}

.export-button {
  flex: none;
  padding: 7px 12px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: transparent;
  color: var(--fg);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
}

.export-button:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.export-button:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}

.quality-summary {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 12px 20px;
  border-bottom: 1px solid var(--border);
}

.summary-pill {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  padding: 3px 9px;
  border: 1px solid var(--border);
  border-radius: 999px;
  color: var(--muted);
  font-size: 11px;
}

.summary-pill strong {
  color: var(--fg);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.summary-pill em {
  color: var(--warning);
  font-style: normal;
}

.summary-pill.alert {
  border-color: color-mix(in srgb, var(--warning) 45%, var(--border));
}

.summary-pill.alert strong {
  color: var(--warning);
}

.summary-pill.muted {
  opacity: 0.7;
}

.quality-table-scroll {
  overflow-x: auto;
}

.quality-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}

.quality-table th,
.quality-table td {
  padding: 10px 20px;
  text-align: left;
  vertical-align: top;
  white-space: nowrap;
}

.quality-table thead th {
  color: var(--muted);
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

.quality-table tbody tr + tr td {
  border-top: 1px solid var(--border);
}

.quality-table tbody tr.is-clickable {
  cursor: pointer;
}

.quality-table tbody tr.is-clickable:hover td {
  background: var(--surface-raised);
}

.quality-table tbody tr.is-clickable:focus-within td {
  background: var(--surface-raised);
}

.rank-column {
  width: 36px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}

.action-column {
  width: 1%;
  text-align: right;
}

.quality-severity {
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.05em;
  text-transform: uppercase;
}

.quality-severity.error {
  color: var(--error);
}

.quality-severity.warning {
  color: var(--warning);
}

.quality-severity.info {
  color: var(--muted);
}

.quality-category {
  display: inline-block;
  padding: 2px 7px;
  border: 1px solid var(--border);
  border-radius: 999px;
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.02em;
}

.category-lint {
  color: var(--accent);
}

.category-hotspot {
  color: var(--warning);
}

.category-parse {
  color: var(--error);
}

.category-architecture {
  color: var(--error);
  border-color: color-mix(in srgb, var(--error) 55%, var(--border));
}

.evidence-cell {
  min-width: 280px;
  max-width: 640px;
  white-space: normal;
}

.finding-heading {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px;
}

.finding-title {
  color: var(--fg);
  font-weight: 600;
  overflow-wrap: anywhere;
}

.finding-location {
  color: var(--muted);
  font-size: 11px;
  overflow-wrap: anywhere;
}

.finding-evidence {
  margin: 4px 0 0;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.45;
  overflow-wrap: anywhere;
}

.row-action {
  padding: 4px 9px;
  border: 1px solid var(--border);
  border-radius: 7px;
  background: transparent;
  color: var(--accent);
  font: inherit;
  font-size: 11px;
  cursor: pointer;
}

.row-action:hover {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.row-action:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}

.no-action {
  color: var(--muted);
}

.quality-empty {
  display: flex;
  gap: 14px;
  align-items: flex-start;
  padding: 24px 20px;
}

.empty-check {
  display: grid;
  flex: none;
  place-items: center;
  width: 28px;
  height: 28px;
  border: 1px solid color-mix(in srgb, var(--success) 45%, var(--border));
  border-radius: 50%;
  color: var(--success);
  font-size: 15px;
  font-weight: 700;
}

.quality-empty strong {
  display: block;
  font-size: 14px;
}

.quality-empty p {
  max-width: 72ch;
  margin: 6px 0 0;
  color: var(--muted);
  font-size: 13px;
}

.quality-empty .empty-note {
  color: var(--warning);
  font-size: 12px;
}

.quality-footnote {
  margin: 0;
  padding: 12px 20px;
  border-top: 1px solid var(--border);
  color: var(--muted);
  font-size: 11px;
}

.visually-hidden {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}

@media (max-width: 640px) {
  .quality-heading {
    flex-direction: column;
  }

  .quality-table th,
  .quality-table td {
    padding: 9px 14px;
  }

  .evidence-cell {
    min-width: 220px;
  }
}
</style>
