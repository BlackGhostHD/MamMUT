<script setup lang="ts">
import { computed } from 'vue'
import type { AnalyzeResult, GraphEdge } from '../api/client'

type LayerKey = 'presentation' | 'application' | 'domain' | 'infrastructure' | 'crosscutting'
type RiskTone = 'error' | 'clay' | 'butter'

interface LayerDefinition {
  key: LayerKey
  label: string
  short: string
  hint: string
  color: string
}

interface LayerWords {
  key: LayerKey
  words: string[]
}

interface LayerRow extends LayerDefinition {
  files: number
  share: number
  inbound: number
  outbound: number
  examples: string[]
}

interface FlowRow {
  from: string
  to: string
  fromColor: string
  refs: number
  share: number
}

interface LayerSummary {
  rows: LayerRow[]
  flows: FlowRow[]
  flowCount: number
  counts: Record<LayerKey, number>
  pairRefs: Partial<Record<string, number>>
  totalImportRefs: number
  totalCrossRefs: number
  sameLayerRefs: number
  untrackedRefs: number
  crossLayerEdges: number
  totalEdges: number
  classifiedFiles: number
  unclassifiedFiles: number
}

interface PatternDefinition {
  key: string
  label: string
  hint: string
  segments: string[]
  tokens: string[]
}

interface PatternRow extends PatternDefinition {
  count: number
  examples: string[]
}

interface ArchitectureShape {
  id: string
  title: string
  summary: string
  evidence: string[]
  weight: number
}

interface RiskRow {
  id: string
  kind: string
  title: string
  detail: string
  tone: RiskTone
  evidence: string[]
  examples: string[]
}

const props = defineProps<{
  result: AnalyzeResult
}>()

const emit = defineEmits<{
  selectPath: [path: string]
}>()

function selectEvidence(text: string): void {
  const path = text.split(' → ')[0].split(' · ')[0].trim()
  if (path) emit('selectPath', path)
}

const LAYER_DEFS: Record<LayerKey, LayerDefinition> = {
  presentation: {
    key: 'presentation',
    label: 'Presentation / UI',
    short: 'UI',
    hint: 'controllers, routes, views, components',
    color: 'var(--accent)',
  },
  application: {
    key: 'application',
    label: 'Application / service',
    short: 'App',
    hint: 'services, use cases, workflows',
    color: 'var(--sage)',
  },
  domain: {
    key: 'domain',
    label: 'Domain / model',
    short: 'Domain',
    hint: 'entities, models, aggregates',
    color: 'var(--butter)',
  },
  infrastructure: {
    key: 'infrastructure',
    label: 'Infrastructure / persistence',
    short: 'Infra',
    hint: 'repositories, adapters, databases',
    color: 'var(--clay)',
  },
  crosscutting: {
    key: 'crosscutting',
    label: 'Cross-cutting',
    short: 'Cross',
    hint: 'config, middleware, utilities, types',
    color: 'var(--muted)',
  },
}

const LAYERS: LayerDefinition[] = [
  LAYER_DEFS.presentation,
  LAYER_DEFS.application,
  LAYER_DEFS.domain,
  LAYER_DEFS.infrastructure,
  LAYER_DEFS.crosscutting,
]

// Explicit infrastructure and domain paths win before generic repository/adapter names.
const LAYER_PATH_RULES: LayerWords[] = [
  {
    key: 'infrastructure',
    words: [
      'infra',
      'infrastructure',
      'persistence',
      'db',
      'database',
      'databases',
      'orm',
      'storage',
      'migration',
      'migrations',
    ],
  },
  {
    key: 'domain',
    words: [
      'domain',
      'domains',
      'model',
      'models',
      'entity',
      'entities',
      'aggregate',
      'aggregates',
      'valueobject',
      'valueobjects',
    ],
  },
  {
    key: 'presentation',
    words: [
      'presentation',
      'presentations',
      'web',
      'controller',
      'controllers',
      'endpoint',
      'endpoints',
      'route',
      'routes',
      'router',
      'routers',
      'handler',
      'handlers',
      'view',
      'views',
      'page',
      'pages',
      'component',
      'components',
      'ui',
      'screen',
      'screens',
      'layout',
      'layouts',
      'viewmodel',
      'viewmodels',
      'presenter',
      'presenters',
      'template',
      'templates',
    ],
  },
  {
    key: 'infrastructure',
    words: [
      'repository',
      'repositories',
      'repo',
      'repos',
      'dao',
      'daos',
      'adapter',
      'adapters',
      'gateway',
      'gateways',
      'driver',
      'drivers',
      'client',
      'clients',
    ],
  },
  {
    key: 'application',
    words: [
      'application',
      'service',
      'services',
      'usecase',
      'usecases',
      'use-case',
      'use-cases',
      'interactor',
      'interactors',
      'command',
      'commands',
      'query',
      'queries',
      'workflow',
      'workflows',
      'manager',
      'managers',
      'port',
      'ports',
    ],
  },
  {
    key: 'crosscutting',
    words: [
      'config',
      'configs',
      'configuration',
      'middleware',
      'middlewares',
      'util',
      'utils',
      'common',
      'shared',
      'constant',
      'constants',
      'type',
      'types',
      'typings',
      'error',
      'errors',
    ],
  },
]

const LAYER_NAME_RULES: LayerWords[] = [
  {
    key: 'infrastructure',
    words: [
      'infra',
      'infrastructure',
      'persistence',
      'database',
      'databases',
      'orm',
      'storage',
      'migration',
      'migrations',
    ],
  },
  {
    key: 'presentation',
    words: [
      'presentation',
      'presentations',
      'web',
      'controller',
      'controllers',
      'endpoint',
      'endpoints',
      'route',
      'routes',
      'router',
      'routers',
      'handler',
      'handlers',
      'view',
      'views',
      'page',
      'pages',
      'component',
      'components',
      'screen',
      'screens',
      'layout',
      'layouts',
      'viewmodel',
      'viewmodels',
      'presenter',
      'presenters',
      'template',
      'templates',
    ],
  },
  {
    key: 'domain',
    words: ['domain', 'domains', 'model', 'models', 'entity', 'entities', 'aggregate', 'aggregates', 'valueobject'],
  },
  {
    key: 'infrastructure',
    words: [
      'repository',
      'repositories',
      'repo',
      'repos',
      'dao',
      'daos',
      'adapter',
      'adapters',
      'gateway',
      'gateways',
      'driver',
      'drivers',
      'client',
      'clients',
    ],
  },
  {
    key: 'application',
    words: [
      'service',
      'services',
      'usecase',
      'usecases',
      'interactor',
      'interactors',
      'command',
      'commands',
      'query',
      'queries',
      'workflow',
      'workflows',
      'manager',
      'managers',
      'port',
      'ports',
    ],
  },
  {
    key: 'crosscutting',
    words: [
      'config',
      'configs',
      'configuration',
      'middleware',
      'middlewares',
      'util',
      'utils',
      'common',
      'shared',
      'constant',
      'constants',
      'type',
      'types',
      'typings',
      'error',
      'errors',
    ],
  },
]

const PATTERN_DEFS: PatternDefinition[] = [
  {
    key: 'controllers',
    label: 'Controllers',
    hint: 'request entry points',
    segments: ['controller', 'controllers', 'endpoint', 'endpoints'],
    tokens: ['controller', 'controllers', 'endpoint', 'endpoints'],
  },
  {
    key: 'services',
    label: 'Services',
    hint: 'application logic',
    segments: ['service', 'services'],
    tokens: ['service', 'services'],
  },
  {
    key: 'repositories',
    label: 'Repositories / DAOs',
    hint: 'persistence seams',
    segments: ['repository', 'repositories', 'repo', 'repos', 'dao', 'daos'],
    tokens: ['repository', 'repositories', 'repo', 'repos', 'dao', 'daos'],
  },
  {
    key: 'factories',
    label: 'Factories',
    hint: 'object creation',
    segments: ['factory', 'factories'],
    tokens: ['factory', 'factories'],
  },
  {
    key: 'adapters',
    label: 'Adapters / ports',
    hint: 'boundary translation',
    segments: ['adapter', 'adapters', 'port', 'ports', 'gateway', 'gateways', 'driver', 'drivers'],
    tokens: ['adapter', 'adapters', 'port', 'ports', 'gateway', 'gateways', 'driver', 'drivers'],
  },
  {
    key: 'strategies',
    label: 'Strategies',
    hint: 'interchangeable behavior',
    segments: ['strategy', 'strategies'],
    tokens: ['strategy', 'strategies'],
  },
  {
    key: 'observers',
    label: 'Observers',
    hint: 'event notifications',
    segments: ['observer', 'observers', 'listener', 'listeners', 'subscriber', 'subscribers'],
    tokens: ['observer', 'observers', 'listener', 'listeners', 'subscriber', 'subscribers'],
  },
  {
    key: 'dtos',
    label: 'DTOs',
    hint: 'transport shapes',
    segments: ['dto', 'dtos', 'payload', 'payloads', 'viewmodel', 'viewmodels'],
    tokens: ['dto', 'dtos', 'payload', 'payloads', 'viewmodel', 'viewmodels'],
  },
]

const numberFormat = new Intl.NumberFormat()
const TEST_DIRECTORY_RE = /(^|\/)(__tests__|__mocks__|__snapshots__|tests?|specs?|e2e|cypress|fixtures?|testing)(\/|$)/i

function formatNumber(value: number): string {
  return numberFormat.format(value)
}

function formatPercent(value: number, digits = 0): string {
  return Number.isFinite(value) ? `${(value * 100).toFixed(digits)}%` : '—'
}

function formatDecimal(value: number, digits = 2): string {
  return Number.isFinite(value) ? value.toFixed(digits) : '—'
}

function plural(count: number, singular: string, pluralForm = `${singular}s`): string {
  return `${formatNumber(count)} ${count === 1 ? singular : pluralForm}`
}

function pathSegments(path: string): string[] {
  return path.toLowerCase().split('/').filter(Boolean)
}

function hasAnySegment(path: string, words: string[]): boolean {
  return pathSegments(path).some((segment) => words.includes(segment))
}

function stemTokens(path: string): string[] {
  const name = path.split('/').pop() ?? ''
  return name
    .replace(/\.[^.]+$/, '')
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2')
    .split(/[^A-Za-z0-9]+/)
    .filter(Boolean)
    .map((token) => token.toLowerCase())
}

function isTestPath(path: string): boolean {
  if (TEST_DIRECTORY_RE.test(path)) return true
  const name = path.split('/').pop() ?? ''
  return (
    /[._-](?:test|spec)\./i.test(name) ||
    /(?:Test|Tests|Spec)\.[A-Za-z0-9]+$/.test(name) ||
    /^test_.*\.(?:py|js|ts|tsx|jsx|rb|php|java|kt|cs|go|rs)$/i.test(name)
  )
}

function classifyLayer(path: string): LayerKey | null {
  if (isTestPath(path)) return null

  for (const rule of LAYER_PATH_RULES) {
    if (hasAnySegment(path, rule.words)) return rule.key
  }

  if (/\.(vue|svelte)$/i.test(path)) return 'presentation'

  const tokens = stemTokens(path)
  for (const rule of LAYER_NAME_RULES) {
    if (tokens.some((token) => rule.words.includes(token))) return rule.key
  }

  return null
}

function matchesPattern(path: string, definition: PatternDefinition): boolean {
  if (hasAnySegment(path, definition.segments)) return true
  const tokens = stemTokens(path)
  return tokens.some((token) => definition.tokens.includes(token))
}

function weightOf(edge: GraphEdge): number {
  return Number.isFinite(edge.weight) && edge.weight > 0 ? edge.weight : 1
}

function isPersistencePath(path: string): boolean {
  const words = [
    'persistence',
    'repository',
    'repositories',
    'repo',
    'repos',
    'dao',
    'daos',
    'db',
    'database',
    'databases',
    'orm',
    'storage',
    'migration',
    'migrations',
  ]
  if (hasAnySegment(path, words)) return true
  return stemTokens(path).some((token) => words.includes(token))
}

function groupByProject(paths: string[], roots: string[], maxRootIndex = 0): Map<string, number> {
  const groups = new Map<string, number>()
  for (const path of paths) {
    const segments = pathSegments(path)
    const rootIndex = segments.findIndex(
      (segment, index) => index <= maxRootIndex && roots.includes(segment),
    )
    if (rootIndex === -1 || rootIndex + 1 >= segments.length) continue
    const project = `${segments[rootIndex]}/${segments[rootIndex + 1]}`
    groups.set(project, (groups.get(project) ?? 0) + 1)
  }
  return groups
}

function edgesBetween(source: LayerKey, target: LayerKey): GraphEdge[] {
  return (props.result.graph.edges ?? []).filter(
    (edge) => classifyLayer(edge.source) === source && classifyLayer(edge.target) === target,
  )
}

function edgeExamples(edges: GraphEdge[]): string[] {
  return edges
    .slice()
    .sort(
      (a, b) =>
        weightOf(b) - weightOf(a) ||
        a.source.localeCompare(b.source) ||
        a.target.localeCompare(b.target),
    )
    .slice(0, 3)
    .map((edge) => `${edge.source} → ${edge.target} · ${plural(weightOf(edge), 'ref')}`)
}

const allPaths = computed(() =>
  props.result.file_paths?.length
    ? props.result.file_paths
    : (props.result.files ?? []).map((file) => file.path),
)
const sourcePaths = computed(() => allPaths.value.filter((path) => !isTestPath(path)))
const testPaths = computed(() => allPaths.value.filter((path) => isTestPath(path)))
const analyzedFiles = computed(() => allPaths.value.length)

const layerSummary = computed<LayerSummary>(() => {
  const paths = sourcePaths.value
  const pathsByLayer: Record<LayerKey, string[]> = {
    presentation: [],
    application: [],
    domain: [],
    infrastructure: [],
    crosscutting: [],
  }

  let classifiedFiles = 0
  for (const path of paths) {
    const layer = classifyLayer(path)
    if (!layer) continue
    pathsByLayer[layer].push(path)
    classifiedFiles++
  }

  const incoming: Record<LayerKey, number> = {
    presentation: 0,
    application: 0,
    domain: 0,
    infrastructure: 0,
    crosscutting: 0,
  }
  const outgoing: Record<LayerKey, number> = {
    presentation: 0,
    application: 0,
    domain: 0,
    infrastructure: 0,
    crosscutting: 0,
  }
  const pairRefs: Partial<Record<string, number>> = {}
  const flowMap = new Map<string, { from: LayerKey; to: LayerKey; refs: number }>()
  const edges = props.result.graph.edges ?? []

  let totalImportRefs = 0
  let totalCrossRefs = 0
  let sameLayerRefs = 0
  let untrackedRefs = 0
  let crossLayerEdges = 0

  for (const edge of edges) {
    const refs = weightOf(edge)
    totalImportRefs += refs
    const from = classifyLayer(edge.source)
    const to = classifyLayer(edge.target)

    if (!from || !to) {
      untrackedRefs += refs
      continue
    }

    if (from === to) {
      sameLayerRefs += refs
      continue
    }

    totalCrossRefs += refs
    crossLayerEdges++
    outgoing[from] += refs
    incoming[to] += refs

    const pairKey = `${from}:${to}`
    pairRefs[pairKey] = (pairRefs[pairKey] ?? 0) + refs

    const existing = flowMap.get(pairKey)
    if (existing) {
      existing.refs += refs
    } else {
      flowMap.set(pairKey, { from, to, refs })
    }
  }

  const counts: Record<LayerKey, number> = {
    presentation: pathsByLayer.presentation.length,
    application: pathsByLayer.application.length,
    domain: pathsByLayer.domain.length,
    infrastructure: pathsByLayer.infrastructure.length,
    crosscutting: pathsByLayer.crosscutting.length,
  }

  const rows: LayerRow[] = LAYERS.map((layer) => ({
    ...layer,
    files: counts[layer.key],
    share: classifiedFiles > 0 ? counts[layer.key] / classifiedFiles : 0,
    inbound: incoming[layer.key],
    outbound: outgoing[layer.key],
    examples: pathsByLayer[layer.key].slice().sort().slice(0, 2),
  }))

  const flows: FlowRow[] = [...flowMap.values()]
    .sort(
      (a, b) =>
        b.refs - a.refs ||
        a.from.localeCompare(b.from) ||
        a.to.localeCompare(b.to),
    )
    .slice(0, 6)
    .map((flow) => ({
      from: LAYER_DEFS[flow.from].short,
      to: LAYER_DEFS[flow.to].short,
      fromColor: LAYER_DEFS[flow.from].color,
      refs: flow.refs,
      share: totalCrossRefs > 0 ? flow.refs / totalCrossRefs : 0,
    }))

  return {
    rows,
    flows,
    flowCount: flowMap.size,
    counts,
    pairRefs,
    totalImportRefs,
    totalCrossRefs,
    sameLayerRefs,
    untrackedRefs,
    crossLayerEdges,
    totalEdges: edges.length,
    classifiedFiles,
    unclassifiedFiles: paths.length - classifiedFiles,
  }
})

const patternSummary = computed<PatternRow[]>(() => {
  const rows: PatternRow[] = PATTERN_DEFS.map((definition) => {
    const matches = sourcePaths.value
      .filter((path) => matchesPattern(path, definition))
      .sort()
    return {
      ...definition,
      count: matches.length,
      examples: matches.slice(0, 3),
    }
  })

  const tests = testPaths.value.slice().sort()
  rows.push({
    key: 'tests',
    label: 'Tests',
    hint: 'test / spec paths',
    segments: [],
    tokens: [],
    count: tests.length,
    examples: tests.slice(0, 3),
  })

  return rows
})

const patternsWithHits = computed(() => patternSummary.value.filter((row) => row.count > 0))
const missingPatterns = computed(() =>
  patternSummary.value.filter((row) => row.count === 0).map((row) => row.label),
)
const totalPatternHits = computed(() =>
  patternSummary.value.reduce((sum, row) => sum + row.count, 0),
)

const architectureShapes = computed<ArchitectureShape[]>(() => {
  const summary = layerSummary.value
  const patternRows = patternSummary.value
  const counts = summary.counts
  const paths = sourcePaths.value
  const communities = props.result.graph.communities ?? []
  const shapes: ArchitectureShape[] = []

  const patternCount = (key: string) =>
    patternRows.find((row) => row.key === key)?.count ?? 0

  const presentation = counts.presentation
  const application = counts.application
  const domain = counts.domain
  const infrastructure = counts.infrastructure
  const controllerCandidates = patternCount('controllers')
  const serviceCandidates = patternCount('services')
  const repositoryCandidates = patternCount('repositories')
  const adapterCandidates = patternCount('adapters')

  if (presentation > 0 && application > 0 && (infrastructure > 0 || domain > 0)) {
    const evidence = [
      `${plural(presentation, 'presentation file')}${controllerCandidates > 0 ? ` · ${plural(controllerCandidates, 'controller/endpoint candidate')}` : ''}`,
      `${plural(application, 'application/service file')}${serviceCandidates > 0 ? ` · ${plural(serviceCandidates, 'service candidate')}` : ''}`,
      `${plural(infrastructure, 'infrastructure/persistence file')}${repositoryCandidates > 0 ? ` · ${plural(repositoryCandidates, 'repository/DAO candidate')}` : ''}`,
    ]
    if (domain > 0) evidence.push(`${plural(domain, 'domain/model file')}`)
    evidence.push(
      summary.crossLayerEdges > 0
        ? `${plural(summary.crossLayerEdges, 'cross-layer edge')} carrying ${plural(summary.totalCrossRefs, 'import ref')}`
        : 'No cross-layer import edges resolved; boundaries are path-only',
    )
    shapes.push({
      id: 'layered',
      title: 'Layered service',
      summary: 'UI, application logic and data plumbing occupy separate path layers.',
      evidence,
      weight:
        2 +
        (presentation > 0 ? 1 : 0) +
        (application > 0 ? 1 : 0) +
        (infrastructure > 0 ? 1 : 0) +
        (domain > 0 ? 1 : 0) +
        (controllerCandidates > 0 ? 1 : 0) +
        (repositoryCandidates > 0 ? 1 : 0),
    })
  }

  const modelPaths = paths.filter(
    (path) =>
      hasAnySegment(path, ['model', 'models', 'entity', 'entities']) ||
      stemTokens(path).some((token) =>
        ['model', 'models', 'entity', 'entities', 'aggregate', 'aggregates'].includes(token),
      ),
  )
  const viewPaths = paths.filter(
    (path) =>
      hasAnySegment(path, ['view', 'views', 'template', 'templates']) ||
      stemTokens(path).some((token) =>
        ['view', 'views', 'template', 'templates'].includes(token),
      ),
  )

  if (controllerCandidates > 0 && modelPaths.length > 0 && viewPaths.length > 0) {
    shapes.push({
      id: 'mvc',
      title: 'MVC',
      summary: 'Controllers, models and view/template files are all present in named paths.',
      evidence: [
        `${plural(controllerCandidates, 'controller/endpoint candidate')}`,
        `${plural(modelPaths.length, 'model/entity file')}`,
        `${plural(viewPaths.length, 'view/template file')}`,
        summary.crossLayerEdges > 0
          ? `${plural(summary.crossLayerEdges, 'cross-layer edge')} resolved in the import graph`
          : 'Import graph adds no cross-layer edges',
      ],
      weight: 5 + Math.min(3, controllerCandidates),
    })
  }

  if (
    (adapterCandidates >= 2 && (domain > 0 || infrastructure > 0)) ||
    (adapterCandidates > 0 && domain > 0 && infrastructure > 0)
  ) {
    const coreInfraRefs =
      (summary.pairRefs['application:infrastructure'] ?? 0) +
      (summary.pairRefs['infrastructure:application'] ?? 0) +
      (summary.pairRefs['domain:infrastructure'] ?? 0) +
      (summary.pairRefs['infrastructure:domain'] ?? 0)
    const evidence = [
      `${plural(adapterCandidates, 'adapter/port candidate')}`,
      `${plural(domain, 'domain/model file')}`,
      `${plural(infrastructure, 'infrastructure/persistence file')}`,
    ]
    evidence.push(
      coreInfraRefs > 0
        ? `${plural(coreInfraRefs, 'core↔infrastructure import ref')}`
        : 'No core↔infrastructure imports resolved; ports are path-only',
    )
    shapes.push({
      id: 'hexagonal',
      title: 'Hexagonal / ports & adapters',
      summary: 'Adapters and ports sit at the edge of a domain core.',
      evidence,
      weight:
        4 +
        (adapterCandidates >= 2 ? 1 : 0) +
        (domain > 0 ? 1 : 0) +
        (infrastructure > 0 ? 1 : 0),
    })
  }

  const moduleGroups = groupByProject(paths, ['modules', 'features', 'bounded-contexts'], 1)
  const moduleProjects = [...moduleGroups.entries()].filter(([, count]) => count >= 2)
  if (moduleProjects.length >= 2) {
    const moduleNames = moduleProjects.map(([name]) => name).sort()
    const moduleFileCount = moduleProjects.reduce((sum, [, count]) => sum + count, 0)
    const cohesiveCommunities = communities.filter(
      (community) => community.size >= 3 && community.cohesion >= 0.5,
    ).length
    const evidence = [
      `${plural(moduleProjects.length, 'module directory')} with at least 2 source files`,
      `Roots: ${moduleNames.slice(0, 4).join(', ')}${moduleNames.length > 4 ? ` +${moduleNames.length - 4} more` : ''}`,
      `${plural(moduleFileCount, 'source file')} live under those module roots`,
    ]
    if (communities.length > 0) {
      evidence.push(
        `${plural(communities.length, 'import community', 'import communities')} · modularity Q ${formatDecimal(props.result.graph.modularity)}`,
      )
    }
    if (cohesiveCommunities > 0) {
      evidence.push(`${plural(cohesiveCommunities, 'community', 'communities')} with cohesion ≥ 0.50`)
    }
    shapes.push({
      id: 'modular-monolith',
      title: 'Modular monolith',
      summary: 'Feature/module directories are the primary unit of change; graph clusters are secondary evidence.',
      evidence,
      weight:
        4 +
        moduleProjects.length +
        Math.min(2, Math.floor(cohesiveCommunities / 2)),
    })
  }

  const workspaceGroups = groupByProject(paths, ['apps', 'packages', 'libs', 'services'], 0)
  const workspaceProjects = [...workspaceGroups.entries()].filter(([, count]) => count >= 2)
  if (workspaceProjects.length >= 2) {
    const workspaceNames = workspaceProjects.map(([name]) => name).sort()
    const workspaceFileCount = workspaceProjects.reduce((sum, [, count]) => sum + count, 0)
    shapes.push({
      id: 'monorepo',
      title: 'Monorepo / workspace',
      summary: 'Multiple independently rooted projects share one repository.',
      evidence: [
        `${plural(workspaceProjects.length, 'workspace project')} with at least 2 source files`,
        `Roots: ${workspaceNames.slice(0, 4).join(', ')}${workspaceNames.length > 4 ? ` +${workspaceNames.length - 4} more` : ''}`,
        `${plural(workspaceFileCount, 'source file')} of ${plural(paths.length, 'source file')} live under workspace roots`,
        'Workspace manifests are not inspected; layout comes from paths only',
      ],
      weight: 4 + workspaceProjects.length,
    })
  }

  return shapes.sort((a, b) => b.weight - a.weight || a.title.localeCompare(b.title))
})

const riskSummary = computed<RiskRow[]>(() => {
  const summary = layerSummary.value
  const risks: RiskRow[] = []

  const domainInfraEdges = edgesBetween('domain', 'infrastructure')
  const domainInfraRefs = domainInfraEdges.reduce((sum, edge) => sum + weightOf(edge), 0)
  if (domainInfraRefs > 0) {
    risks.push({
      id: 'domain-infrastructure',
      kind: 'Dependency inversion',
      title: 'Domain imports infrastructure',
      detail:
        'Core/domain files depend on delivery or storage details, so the core cannot be reused or tested without infrastructure.',
      tone: 'error',
      evidence: [
        `${plural(domainInfraRefs, 'weighted import ref')} across ${plural(domainInfraEdges.length, 'resolved edge')}`,
        `Domain layer ${plural(summary.counts.domain, 'file')} · infrastructure layer ${plural(summary.counts.infrastructure, 'file')}`,
      ],
      examples: edgeExamples(domainInfraEdges),
    })
  }

  const presentationPersistenceEdges = edgesBetween('presentation', 'infrastructure').filter(
    (edge) => isPersistencePath(edge.target),
  )
  const presentationPersistenceRefs = presentationPersistenceEdges.reduce(
    (sum, edge) => sum + weightOf(edge),
    0,
  )
  if (presentationPersistenceRefs > 0) {
    risks.push({
      id: 'presentation-persistence',
      kind: 'Layer bypass',
      title: 'Presentation imports persistence directly',
      detail:
        'UI/presentation code reaches persistence without an application boundary, coupling screens to storage details.',
      tone: 'clay',
      evidence: [
        `${plural(presentationPersistenceRefs, 'weighted import ref')} across ${plural(presentationPersistenceEdges.length, 'resolved edge')}`,
        `Presentation layer ${plural(summary.counts.presentation, 'file')} · persistence paths are a subset of the ${plural(summary.counts.infrastructure, 'infrastructure file')}`,
      ],
      examples: edgeExamples(presentationPersistenceEdges),
    })
  }

  const communities = props.result.graph.communities ?? []
  const weakSeams = communities
    .filter(
      (community) =>
        community.size >= 3 &&
        community.external_edges > 0 &&
        community.external_edges > community.internal_edges,
    )
    .sort(
      (a, b) =>
        b.external_edges - a.external_edges ||
        a.label.localeCompare(b.label),
    )
  if (weakSeams.length > 0) {
    const topSeam = weakSeams[0]
    const externalTotal = communities.reduce(
      (sum, community) => sum + community.external_edges,
      0,
    )
    risks.push({
      id: 'external-coupling',
      kind: 'Coupling',
      title: 'Cross-community external coupling',
      detail:
        'These import communities send more edges across their boundary than they keep inside; use them as seams to review, not as a refactor order.',
      tone: 'clay',
      evidence: [
        `${plural(weakSeams.length, 'sizable community', 'sizable communities')} have more external than internal edges`,
        `${plural(externalTotal, 'external edge')} across ${plural(communities.length, 'community', 'communities')}`,
        `Highest: ${topSeam?.label ?? '—'} · ${plural(topSeam?.external_edges ?? 0, 'external edge')} · cohesion ${formatDecimal(topSeam?.cohesion ?? 0)}`,
      ],
      examples: weakSeams
        .slice(0, 3)
        .map(
          (community) =>
            `${community.label} · ${plural(community.size, 'file')} · cohesion ${formatDecimal(community.cohesion)} · ${plural(community.external_edges, 'external edge')}`,
        ),
    })
  }

  const coreLayers: LayerKey[] = ['application', 'domain', 'infrastructure']
  const missingLayers = coreLayers.filter((key) => summary.counts[key] === 0)
  if (
    sourcePaths.value.length >= 12 &&
    summary.classifiedFiles > 0 &&
    missingLayers.length > 0
  ) {
    const presentLayers = coreLayers.filter((key) => summary.counts[key] > 0)
    risks.push({
      id: 'missing-layers',
      kind: 'Signal gap',
      title: 'Missing layer signals',
      detail:
        'Path and filename heuristics found no files for these layers. This can be a naming gap rather than an absent responsibility.',
      tone: 'butter',
      evidence: [
        `No path signal for: ${missingLayers.map((key) => LAYER_DEFS[key].label).join(', ')}`,
        `${plural(summary.classifiedFiles, 'source file')} matched a layer out of ${plural(sourcePaths.value.length, 'analyzed source file')}`,
        `Detected: ${presentLayers.map((key) => `${LAYER_DEFS[key].short} ${formatNumber(summary.counts[key])}`).join(' · ')}`,
      ],
      examples: [],
    })
  }

  const analyzed = analyzedFiles.value
  const tests = testPaths.value.length
  const testShare = analyzed > 0 ? tests / analyzed : 0
  if (analyzed >= 10 && testShare < 0.1) {
    risks.push({
      id: 'test-share',
      kind: 'Coverage signal',
      title: 'Low test-file share',
      detail:
        'Counts test/spec files by path convention, not test cases, assertions or line coverage.',
      tone: 'butter',
      evidence: [
        `${plural(tests, 'test file')} / ${plural(analyzed, 'analyzed file')} (${formatPercent(testShare, 1)})`,
        tests === 0
          ? 'No test/spec path convention matched'
          : 'Below the 10% path-convention threshold used here',
      ],
      examples: testPaths.value.slice().sort().slice(0, 3),
    })
  }

  return risks
})

const layerCoverage = computed(() =>
  sourcePaths.value.length > 0
    ? layerSummary.value.classifiedFiles / sourcePaths.value.length
    : 0,
)
const testShare = computed(() =>
  analyzedFiles.value > 0 ? testPaths.value.length / analyzedFiles.value : 0,
)
const hasArchitectureShape = computed(() => architectureShapes.value.length > 0)
const hasLayerEvidence = computed(() => layerSummary.value.classifiedFiles > 0)
const hasPatternEvidence = computed(() => totalPatternHits.value > 0)
const hasImportEvidence = computed(() => layerSummary.value.totalImportRefs > 0)
const hasAnyEvidence = computed(
  () =>
    hasLayerEvidence.value ||
    hasPatternEvidence.value ||
    hasImportEvidence.value,
)
const isEmptyRepo = computed(() => analyzedFiles.value === 0)
const fallbackTitle = 'No strong architecture signal detected'
const fallbackDetail = computed(() => {
  if (isEmptyRepo.value) {
    return 'Run an analysis on a repository with supported source files to read layers, patterns and import traffic.'
  }
  if (sourcePaths.value.length === 0) {
    return 'Only test paths were found; there is not enough production path evidence to infer a shape.'
  }
  if (!hasAnyEvidence.value) {
    return 'Paths and imports expose no recognizable layer or pattern conventions. No structural risks were evaluated.'
  }
  return 'Paths and imports do not match a named architecture shape. The raw signals below are evidence, not a verdict.'
})
</script>

<template>
  <section class="table-block architecture-block">
    <div class="table-heading">
      <h2><span class="section-index">03</span>Architecture read</h2>
      <span>{{ hasArchitectureShape ? 'path + import heuristics' : 'heuristic read' }}</span>
    </div>

    <div class="arch-body">
      <p class="arch-note">
        Deterministic read of directory/file names and resolved import edges.
        <strong>No model calls and no synthetic score.</strong>
        Tests are excluded from layer counts and shape scoring; they remain visible as a
        test-share signal.
      </p>

      <template v-if="isEmptyRepo">
        <div class="arch-fallback">
          <strong>{{ fallbackTitle }}</strong>
          <p>{{ fallbackDetail }}</p>
        </div>
      </template>

      <template v-else>
        <div class="arch-overview">
          <div class="arch-stat">
            <span class="arch-stat-label">Source files</span>
            <strong>{{ formatNumber(sourcePaths.length) }}</strong>
            <span class="arch-stat-sub">{{ formatNumber(analyzedFiles) }} analyzed · {{ formatNumber(testPaths.length) }} tests</span>
          </div>
          <div class="arch-stat">
            <span class="arch-stat-label">Layer coverage</span>
            <strong>{{ formatPercent(layerCoverage) }}</strong>
            <span class="arch-stat-sub">{{ formatNumber(layerSummary.classifiedFiles) }} paths mapped</span>
          </div>
          <div class="arch-stat">
            <span class="arch-stat-label">Cross-layer refs</span>
            <strong>{{ formatNumber(layerSummary.totalCrossRefs) }}</strong>
            <span class="arch-stat-sub">{{ formatNumber(layerSummary.crossLayerEdges) }} of {{ formatNumber(layerSummary.totalEdges) }} edges</span>
          </div>
          <div class="arch-stat">
            <span class="arch-stat-label">Test files</span>
            <strong>{{ formatNumber(testPaths.length) }}</strong>
            <span class="arch-stat-sub">{{ formatPercent(testShare, 1) }} of analyzed files</span>
          </div>
        </div>

        <div v-if="!hasArchitectureShape" class="arch-fallback">
          <strong>{{ fallbackTitle }}</strong>
          <p>{{ fallbackDetail }}</p>
        </div>

        <section v-if="hasArchitectureShape" class="arch-section">
          <div class="arch-section-head">
            <h3>Detected shape</h3>
            <span>{{ architectureShapes.length }} ranked by evidence</span>
          </div>
          <div class="shape-list">
            <article
              v-for="(shape, index) in architectureShapes"
              :key="shape.id"
              class="shape-card"
            >
              <div class="shape-top">
                <span class="shape-rank">{{ index + 1 }}</span>
                <h4>{{ shape.title }}</h4>
                <span class="shape-tag">heuristic</span>
              </div>
              <p class="shape-summary">{{ shape.summary }}</p>
              <ul class="evidence-list">
                <li v-for="(item, itemIndex) in shape.evidence" :key="itemIndex">{{ item }}</li>
              </ul>
              <span class="shape-signal-count">{{ shape.evidence.length }} evidence signals</span>
            </article>
          </div>
        </section>

        <section v-if="hasLayerEvidence" class="arch-section">
          <div class="arch-section-head">
            <h3>Layer traffic</h3>
            <span>{{ layerSummary.classifiedFiles }} / {{ sourcePaths.length }} source files mapped</span>
          </div>

          <div class="layer-list">
            <div v-for="row in layerSummary.rows" :key="row.key" class="layer-row">
              <div class="layer-top">
                <span class="layer-dot" :style="{ background: row.color }"></span>
                <span class="layer-name">{{ row.label }}</span>
                <span class="layer-count">{{ formatNumber(row.files) }} files</span>
              </div>
              <div class="layer-track" role="img" :aria-label="`${row.label}: ${row.files} files`">
                <span
                  class="layer-fill"
                  :style="{ width: `${row.share * 100}%`, background: row.color }"
                ></span>
              </div>
              <div class="layer-meta">
                <span>{{ formatPercent(row.share) }} of mapped</span>
                <span>in {{ formatNumber(row.inbound) }} · out {{ formatNumber(row.outbound) }} cross-layer refs</span>
              </div>
              <p v-if="row.examples.length" class="layer-example">
                e.g. <code>{{ row.examples[0] }}</code>
              </p>
            </div>
          </div>

          <div class="traffic-panel">
            <div class="traffic-head">
              <h4>Cross-layer imports</h4>
              <span>{{ layerSummary.flows.length }} of {{ layerSummary.flowCount }} flows · {{ formatNumber(layerSummary.totalCrossRefs) }} refs</span>
            </div>
            <p v-if="layerSummary.flows.length === 0" class="arch-inline-empty">
              No cross-layer import edges were resolved between mapped layers.
            </p>
            <div v-else class="flow-list">
              <div
                v-for="flow in layerSummary.flows"
                :key="`${flow.from}-${flow.to}`"
                class="flow-row"
              >
                <div class="flow-top">
                  <span class="flow-dot" :style="{ background: flow.fromColor }"></span>
                  <span class="flow-route"><strong>{{ flow.from }}</strong> → <strong>{{ flow.to }}</strong></span>
                  <span class="flow-count">{{ formatNumber(flow.refs) }}</span>
                </div>
                <div class="flow-track">
                  <span
                    :style="{ width: `${flow.share * 100}%`, background: flow.fromColor }"
                  ></span>
                </div>
              </div>
            </div>
            <p class="traffic-foot">
              {{ formatNumber(layerSummary.untrackedRefs) }} refs sit outside mapped layers
              · {{ formatNumber(layerSummary.sameLayerRefs) }} same-layer refs
              · edge weight counts collapsed import references
            </p>
          </div>
        </section>

        <section v-if="hasPatternEvidence" class="arch-section">
          <div class="arch-section-head">
            <h3>Pattern signals</h3>
            <span>{{ patternsWithHits.length }} families by filename / path</span>
          </div>
          <div class="pattern-grid">
            <article v-for="pattern in patternsWithHits" :key="pattern.key" class="pattern-card">
              <div class="pattern-top">
                <span class="pattern-count">{{ formatNumber(pattern.count) }}</span>
                <h4>{{ pattern.label }}</h4>
              </div>
              <p class="pattern-hint">{{ pattern.hint }}</p>
              <ul v-if="pattern.examples.length" class="pattern-examples">
                <li v-for="(example, exampleIndex) in pattern.examples" :key="exampleIndex">
                  <button type="button" @click="emit('selectPath', example)">
                    <code>{{ example }}</code>
                  </button>
                </li>
              </ul>
            </article>
          </div>
          <p v-if="missingPatterns.length" class="arch-inline-empty">
            No path signal for: {{ missingPatterns.join(', ') }}.
          </p>
        </section>

        <section v-if="hasAnyEvidence" class="arch-section">
          <div class="arch-section-head">
            <h3>Structural risks</h3>
            <span>{{ riskSummary.length ? riskSummary.length + ' flagged' : 'rules clean' }}</span>
          </div>
          <p v-if="riskSummary.length === 0" class="arch-clear">
            No structural risks matched these rules. That is not a quality guarantee.
          </p>
          <div v-else class="risk-list">
            <article
              v-for="risk in riskSummary"
              :key="risk.id"
              class="risk-card"
              :class="`tone-${risk.tone}`"
            >
              <div class="risk-top">
                <span class="risk-kind">{{ risk.kind }}</span>
                <h4>{{ risk.title }}</h4>
              </div>
              <p class="risk-detail">{{ risk.detail }}</p>
              <ul class="evidence-list">
                <li v-for="(item, itemIndex) in risk.evidence" :key="itemIndex">{{ item }}</li>
              </ul>
              <ul v-if="risk.examples.length" class="risk-examples">
                <li v-for="(example, exampleIndex) in risk.examples" :key="exampleIndex">
                  <button type="button" @click="selectEvidence(example)">
                    <code>{{ example }}</code>
                  </button>
                </li>
              </ul>
            </article>
          </div>
        </section>
      </template>
    </div>

    <div class="arch-foot">
      <span>Method: path segments → filename tokens → graph edges. No semantic code analysis.</span>
      <span v-if="layerSummary.unclassifiedFiles > 0">{{ layerSummary.unclassifiedFiles }} source files remain unclassified.</span>
    </div>
  </section>
</template>

<style scoped>
.architecture-block {
  --arch-pad: 20px;
}

.arch-body {
  display: grid;
  gap: 26px;
  padding: var(--arch-pad);
  min-width: 0;
}

.arch-note {
  max-width: 78ch;
  margin: 0;
  color: var(--muted);
  font-size: 12.5px;
  line-height: 1.6;
}

.arch-note strong {
  color: var(--fg);
  font-weight: 600;
}

.arch-overview {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  min-width: 0;
}

.arch-stat {
  min-width: 0;
  padding: 11px 12px;
  border: 1px solid var(--border);
  background: var(--surface-raised);
}

.arch-stat-label {
  display: block;
  color: var(--muted);
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.09em;
  text-transform: uppercase;
}

.arch-stat strong {
  display: block;
  margin-top: 4px;
  color: var(--fg);
  font-family: var(--mono);
  font-size: 22px;
  line-height: 1;
}

.arch-stat-sub {
  display: block;
  margin-top: 6px;
  color: var(--muted);
  font-size: 11px;
  line-height: 1.4;
  overflow-wrap: anywhere;
}

.arch-fallback {
  padding: 15px 17px;
  border: 1px dashed var(--border);
  border-left: 3px solid var(--butter);
  background: var(--surface-raised);
}

.arch-fallback strong {
  display: block;
  font-family: var(--mono);
  font-size: 12px;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}

.arch-fallback p {
  max-width: 70ch;
  margin: 8px 0 0;
  color: var(--muted);
  font-size: 13px;
  line-height: 1.55;
}

.arch-section {
  display: grid;
  gap: 12px;
  min-width: 0;
}

.arch-section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 6px 14px;
  padding-bottom: 8px;
  border-bottom: 1px dashed var(--border);
}

.arch-section-head h3 {
  margin: 0;
  color: var(--fg);
  font-family: var(--mono);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}

.arch-section-head span {
  color: var(--muted);
  font-family: var(--mono);
  font-size: 10.5px;
  text-align: right;
}

.shape-list,
.layer-list,
.risk-list {
  display: grid;
  gap: 12px;
  min-width: 0;
}

.shape-card,
.risk-card {
  min-width: 0;
  padding: 14px 16px;
  border: 1px solid var(--border);
  border-left: 3px solid var(--accent);
  background: linear-gradient(90deg, var(--surface-raised), var(--surface) 60%);
}

.shape-card:nth-child(2) {
  border-left-color: var(--sage);
}

.shape-card:nth-child(3) {
  border-left-color: var(--butter);
}

.shape-card:nth-child(4) {
  border-left-color: var(--clay);
}

.shape-card:nth-child(5) {
  border-left-color: var(--accent);
}

.shape-top,
.risk-top {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 8px;
}

.shape-rank {
  flex: none;
  padding: 1px 5px;
  border: 1px solid var(--border);
  color: var(--accent);
  font-family: var(--mono);
  font-size: 10px;
  line-height: 1.4;
}

.shape-top h4,
.risk-top h4 {
  flex: 1 1 auto;
  min-width: 0;
  margin: 0;
  font-size: 15px;
  letter-spacing: -0.01em;
}

.risk-top h4 {
  font-size: 14px;
}

.shape-tag {
  flex: none;
  padding: 2px 6px;
  border: 1px solid var(--border);
  color: var(--muted);
  font-family: var(--mono);
  font-size: 9px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

.shape-summary {
  margin: 8px 0 0;
  color: var(--fg);
  font-size: 13px;
  line-height: 1.5;
}

.evidence-list {
  display: grid;
  gap: 5px;
  margin: 10px 0 0;
  padding: 0;
  list-style: none;
}

.evidence-list li {
  position: relative;
  min-width: 0;
  padding-left: 14px;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.5;
  overflow-wrap: anywhere;
}

.evidence-list li::before {
  position: absolute;
  top: 0.55em;
  left: 0;
  width: 5px;
  height: 5px;
  background: var(--accent);
  content: '';
}

.shape-signal-count {
  display: inline-block;
  margin-top: 9px;
  color: var(--muted);
  font-family: var(--mono);
  font-size: 9px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

.layer-row {
  display: grid;
  gap: 6px;
  min-width: 0;
}

.layer-top {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.layer-dot,
.flow-dot {
  flex: none;
  width: 8px;
  height: 8px;
}

.flow-dot {
  width: 6px;
  height: 6px;
}

.layer-name {
  flex: 1 1 auto;
  min-width: 0;
  font-size: 13px;
  font-weight: 600;
}

.layer-count {
  color: var(--muted);
  font-family: var(--mono);
  font-size: 11px;
}

.layer-track {
  height: 9px;
  overflow: hidden;
  border: 1px solid var(--border);
  background: var(--surface-raised);
}

.layer-fill {
  display: block;
  height: 100%;
}

.layer-meta {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 2px 12px;
  color: var(--muted);
  font-size: 11px;
  line-height: 1.4;
}

.layer-example {
  margin: 0;
  color: var(--muted);
  font-size: 11px;
  overflow-wrap: anywhere;
}

.layer-example code {
  color: var(--fg);
  font-family: var(--mono);
  font-size: 10.5px;
}

.traffic-panel {
  display: grid;
  gap: 10px;
  min-width: 0;
  margin-top: 4px;
  padding: 13px 14px;
  border: 1px solid var(--border);
  background: var(--surface-raised);
}

.traffic-head {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 6px 12px;
}

.traffic-head h4 {
  margin: 0;
  font-family: var(--mono);
  font-size: 10px;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}

.traffic-head span {
  color: var(--muted);
  font-family: var(--mono);
  font-size: 11px;
}

.flow-list {
  display: grid;
  gap: 9px;
}

.flow-row {
  display: grid;
  gap: 4px;
  min-width: 0;
}

.flow-top {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.flow-route {
  flex: 1 1 auto;
  min-width: 0;
  font-size: 12px;
  overflow-wrap: anywhere;
}

.flow-route strong {
  font-weight: 600;
}

.flow-count {
  color: var(--fg);
  font-family: var(--mono);
  font-size: 11px;
}

.flow-track {
  height: 5px;
  overflow: hidden;
  border: 1px solid var(--border);
  background: var(--surface);
}

.flow-track span {
  display: block;
  height: 100%;
}

.traffic-foot {
  margin: 0;
  color: var(--muted);
  font-size: 10.5px;
  line-height: 1.5;
}

.arch-inline-empty {
  margin: 0;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.5;
}

.pattern-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 10px;
  min-width: 0;
}

.pattern-card {
  min-width: 0;
  padding: 12px 13px;
  border: 1px solid var(--border);
  background: var(--surface);
}

.pattern-top {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.pattern-count {
  color: var(--accent);
  font-family: var(--mono);
  font-size: 18px;
  line-height: 1;
}

.pattern-top h4 {
  margin: 0;
  font-size: 13px;
}

.pattern-hint {
  margin: 5px 0 0;
  color: var(--muted);
  font-size: 11px;
}

.pattern-examples {
  display: grid;
  gap: 3px;
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
}

.pattern-examples li {
  min-width: 0;
  overflow-wrap: anywhere;
}

.pattern-examples code {
  color: var(--muted);
  font-family: var(--mono);
  font-size: 10.5px;
  line-height: 1.45;
}

.risk-card {
  border-left-color: var(--muted);
  background: var(--surface-raised);
}

.risk-card.tone-error {
  border-left-color: var(--error);
}

.risk-card.tone-clay {
  border-left-color: var(--clay);
}

.risk-card.tone-butter {
  border-left-color: var(--butter);
}

.risk-kind {
  color: var(--muted);
  font-family: var(--mono);
  font-size: 9px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

.risk-detail {
  margin: 8px 0 0;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.55;
}

.risk-examples {
  display: grid;
  gap: 4px;
  margin: 10px 0 0;
  padding: 0;
  list-style: none;
}

.risk-examples li {
  min-width: 0;
  overflow-wrap: anywhere;
}

.risk-examples code {
  display: block;
  padding: 5px 7px;
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--fg);
  font-family: var(--mono);
  font-size: 10.5px;
  line-height: 1.45;
}

.arch-clear {
  margin: 0;
  padding: 12px 14px;
  border: 1px solid var(--border);
  border-left: 3px solid var(--sage);
  background: var(--surface-raised);
  color: var(--muted);
  font-size: 12px;
  line-height: 1.5;
}

.arch-foot {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 4px 16px;
  padding: 11px var(--arch-pad);
  border-top: 1px solid var(--border);
  background: var(--surface-raised);
  color: var(--muted);
  font-size: 10.5px;
  line-height: 1.5;
}

@media (max-width: 760px) {
  .arch-overview {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .arch-section-head {
    flex-wrap: wrap;
  }

  .arch-section-head span {
    text-align: left;
  }
}

@media (max-width: 520px) {
  .architecture-block {
    --arch-pad: 14px;
  }

  .arch-body {
    gap: 22px;
  }

  .arch-stat strong {
    font-size: 19px;
  }

  .shape-card,
  .risk-card {
    padding: 12px 13px;
  }

  .traffic-panel {
    padding: 11px 12px;
  }

  .traffic-foot {
    font-size: 10px;
  }
}
</style>
