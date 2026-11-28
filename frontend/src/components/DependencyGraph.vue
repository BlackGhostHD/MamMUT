<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import cytoscape, { type Core } from 'cytoscape'
import {
  forceCenter,
  forceCollide,
  forceLink,
  forceManyBody,
  forceSimulation,
  forceX,
  forceY,
  type Simulation,
  type SimulationLinkDatum,
  type SimulationNodeDatum,
} from 'd3-force'
import type { CodeGraph, Community, GraphEdge, GraphNode } from '../api/client'

type SimulationGraphNode = SimulationNodeDatum & {
  id: string
  size: number
}

type SimulationGraphLink = SimulationLinkDatum<SimulationGraphNode> & {
  weight: number
}

const props = defineProps<{
  graph: CodeGraph
}>()

const container = ref<HTMLDivElement | null>(null)
const selected = ref<GraphNode | null>(null)
const selectedLanguages = ref<string[]>([])
const numberFormat = new Intl.NumberFormat()
let cy: Core | null = null
let resizeObserver: ResizeObserver | null = null
let simulation: Simulation<SimulationGraphNode, SimulationGraphLink> | null = null
const simulationNodes = new Map<string, SimulationGraphNode>()

const languages = computed(() => {
  const counts = new Map<string, number>()
  for (const node of props.graph.nodes) {
    counts.set(node.language, (counts.get(node.language) ?? 0) + 1)
  }
  return [...counts.entries()]
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name))
})

function toggleLanguage(name: string) {
  const next = new Set(selectedLanguages.value)
  if (next.has(name)) {
    next.delete(name)
  } else {
    next.add(name)
  }
  selectedLanguages.value = [...next]
}

function selectAllLanguages() {
  selectedLanguages.value = languages.value.map((language) => language.name)
}

function resetLanguageFilter() {
  selectedLanguages.value = [...new Set(props.graph.nodes.map((node) => node.language))]
}

resetLanguageFilter()

const displayGraph = computed<CodeGraph>(() => {
  const selectedSet = new Set(selectedLanguages.value)
  if (selectedSet.size === languages.value.length) return props.graph

  const nodes = props.graph.nodes.filter((node) => selectedSet.has(node.language))
  const visible = new Set(nodes.map((node) => node.id))
  const edges = props.graph.edges.filter(
    (edge) => visible.has(edge.source) && visible.has(edge.target),
  )

  const inDegree = new Map<string, number>()
  const outDegree = new Map<string, number>()
  for (const edge of edges) {
    outDegree.set(edge.source, (outDegree.get(edge.source) ?? 0) + 1)
    inDegree.set(edge.target, (inDegree.get(edge.target) ?? 0) + 1)
  }
  const viewNodes = nodes.map((node) => {
    const incoming = inDegree.get(node.id) ?? 0
    const outgoing = outDegree.get(node.id) ?? 0
    return {
      ...node,
      in_degree: incoming,
      out_degree: outgoing,
      degree: incoming + outgoing,
    }
  })

  return {
    ...props.graph,
    nodes: viewNodes,
    edges,
    communities: filterCommunities(props.graph.communities, viewNodes, edges),
    modularity: filteredModularity(viewNodes, edges),
  }
})

const maxDegree = computed(() =>
  Math.max(1, ...displayGraph.value.nodes.map((node) => node.degree)),
)
const allLanguagesSelected = computed(
  () => selectedLanguages.value.length === languages.value.length,
)
const visibleCommunities = computed(() => displayGraph.value.communities.slice(0, 10))
const extraCommunities = computed(() =>
  Math.max(0, displayGraph.value.communities.length - visibleCommunities.value.length),
)

function filterCommunities(
  full: Community[],
  nodes: GraphNode[],
  edges: GraphEdge[],
): Community[] {
  const stats = new Map<number, { size: number; internal: number; external: number }>()
  const communityOf = new Map(nodes.map((node) => [node.id, node.community]))
  for (const node of nodes) {
    const entry = stats.get(node.community) ?? { size: 0, internal: 0, external: 0 }
    entry.size++
    stats.set(node.community, entry)
  }
  for (const edge of edges) {
    const from = communityOf.get(edge.source)
    const to = communityOf.get(edge.target)
    if (from === undefined || to === undefined) continue
    if (from === to) {
      const entry = stats.get(from)
      if (entry) entry.internal++
      continue
    }
    const fromStats = stats.get(from)
    const toStats = stats.get(to)
    if (fromStats) fromStats.external++
    if (toStats) toStats.external++
  }
  return full
    .filter((community) => stats.has(community.id))
    .map((community) => {
      const entry = stats.get(community.id)
      const internal = entry?.internal ?? 0
      const external = entry?.external ?? 0
      const total = internal + external
      return {
        ...community,
        size: entry?.size ?? 0,
        internal_edges: internal,
        external_edges: external,
        cohesion: total > 0 ? internal / total : 0,
      }
    })
    .sort((a, b) => b.size - a.size || a.id - b.id)
}

function filteredModularity(nodes: GraphNode[], edges: GraphEdge[]): number {
  if (nodes.length === 0 || edges.length === 0) return 0

  const weights = new Map<string, number>()
  for (const edge of edges) {
    const key =
      edge.source < edge.target
        ? `${edge.source}\u0000${edge.target}`
        : `${edge.target}\u0000${edge.source}`
    weights.set(key, (weights.get(key) ?? 0) + edge.weight)
  }

  const communityOf = new Map(nodes.map((node) => [node.id, node.community]))
  const degree = new Map<string, number>()
  const internal = new Map<number, number>()
  let totalWeight = 0

  for (const [key, weight] of weights) {
    const [source, target] = key.split('\u0000')
    totalWeight += weight
    degree.set(source, (degree.get(source) ?? 0) + weight)
    degree.set(target, (degree.get(target) ?? 0) + weight)
    const from = communityOf.get(source)
    if (from !== undefined && from === communityOf.get(target)) {
      internal.set(from, (internal.get(from) ?? 0) + weight)
    }
  }
  if (totalWeight === 0) return 0

  const communityDegree = new Map<number, number>()
  for (const node of nodes) {
    communityDegree.set(
      node.community,
      (communityDegree.get(node.community) ?? 0) + (degree.get(node.id) ?? 0),
    )
  }

  let modularity = 0
  for (const [community, degreeSum] of communityDegree) {
    modularity +=
      (internal.get(community) ?? 0) / totalWeight -
      Math.pow(degreeSum / (2 * totalWeight), 2)
  }
  return modularity
}

function communityColor(community: number): string {
  const hue = (community * 137.508) % 360
  return `hsl(${hue.toFixed(1)}, 62%, 62%)`
}

function communityLabel(community: number): string {
  return displayGraph.value.communities.find((entry) => entry.id === community)?.label ?? 'Unknown'
}

function instability(node: GraphNode): number {
  if (node.degree === 0) return 0
  return node.out_degree / node.degree
}

function formatPercent(value: number): string {
  return `${Math.round(value * 100)}%`
}

function nodeSize(degree: number): number {
  return 16 + 42 * Math.sqrt(degree / maxDegree.value)
}

function formatNumber(value: number): string {
  return numberFormat.format(value)
}

function fitGraph() {
  cy?.fit(undefined, 40)
}

function applySimulationPositions() {
  if (!cy) return
  const current = cy
  current.batch(() => {
    for (const node of simulationNodes.values()) {
      if (node.x == null || node.y == null) continue
      const element = current.getElementById(node.id)
      if (element.nonempty()) {
        element.position({ x: node.x, y: node.y })
      }
    }
  })
}

let zoomFrame: number | null = null
let lastEdgeZoom = -1

function scheduleEdgeWidths() {
  if (zoomFrame !== null) return
  zoomFrame = requestAnimationFrame(() => {
    zoomFrame = null
    updateEdgeWidths()
  })
}

function updateEdgeWidths(force = false) {
  if (!cy) return
  const zoom = cy.zoom()
  if (!force && Math.abs(zoom - lastEdgeZoom) < 0.06) return
  lastEdgeZoom = zoom
  const factor = Math.min(3.5, 1 / Math.max(zoom, 0.3))
  cy.batch(() => {
    cy?.edges().forEach((edge) => {
      edge.style('width', Number(edge.data('baseWidth')) * factor)
    })
  })
}

function destroyGraph() {
  selected.value = null
  simulation?.stop()
  simulation = null
  simulationNodes.clear()
  if (zoomFrame !== null) {
    cancelAnimationFrame(zoomFrame)
    zoomFrame = null
  }
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
  if (cy) {
    cy.destroy()
    cy = null
  }
}

async function renderGraph() {
  destroyGraph()
  if (!container.value || displayGraph.value.nodes.length === 0) return
  await nextTick()
  if (!container.value) return
  const graph = displayGraph.value
  const width = container.value.clientWidth || 960
  const height = container.value.clientHeight || 560
  const nodeCount = Math.max(1, graph.nodes.length)
  const initialNodes: SimulationGraphNode[] = graph.nodes.map((node, index) => {
    const angle = (index / nodeCount) * Math.PI * 2
    const radius = Math.min(width, height) * 0.3
    return {
      id: node.id,
      size: nodeSize(node.degree),
      x: width / 2 + Math.cos(angle) * radius,
      y: height / 2 + Math.sin(angle) * radius,
    }
  })
  for (const node of initialNodes) simulationNodes.set(node.id, node)
  const links: SimulationGraphLink[] = graph.edges.map((edge) => ({
    source: edge.source,
    target: edge.target,
    weight: edge.weight,
  }))

  const elements = [
    ...graph.nodes.map((node) => {
      const simulationNode = simulationNodes.get(node.id)
      return {
        data: {
          id: node.id,
          label: node.label,
          degree: node.degree,
          size: nodeSize(node.degree),
          color: communityColor(node.community),
        },
        position: { x: simulationNode?.x ?? 0, y: simulationNode?.y ?? 0 },
      }
    }),
    ...graph.edges.map((edge, index) => ({
      data: {
        id: `edge-${index}`,
        source: edge.source,
        target: edge.target,
        weight: edge.weight,
        baseWidth: 1.5 + Math.min(2.5, Math.log2(edge.weight + 1)),
      },
    })),
  ]

  cy = cytoscape({
    container: container.value,
    elements,
    wheelSensitivity: 0.2,
    pixelRatio: 1,
    style: [
      {
        selector: 'node',
        style: {
          'background-color': 'data(color)',
          'border-width': 1,
          'border-color': '#0b0e14',
          width: 'data(size)',
          height: 'data(size)',
          label: 'data(label)',
          color: '#c9d2e3',
          'font-size': 8,
          'text-valign': 'bottom',
          'text-halign': 'center',
          'text-margin-y': 4,
          'text-max-width': '96px',
          'text-wrap': 'ellipsis',
          'min-zoomed-font-size': 11,
          'text-background-color': '#0b0e14',
          'text-background-opacity': 0.72,
          'text-background-padding': '2px',
          'text-background-shape': 'roundrectangle',
        },
      },
      {
        selector: 'node:selected',
        style: {
          'border-width': 3,
          'border-color': '#e8ecf4',
        },
      },
      {
        selector: 'edge',
        style: {
          width: 2.2,
          'line-color': '#8299bf',
          'target-arrow-color': '#8299bf',
          'target-arrow-shape': 'triangle',
          'arrow-scale': 0.9,
          'curve-style': 'bezier',
          'line-cap': 'round',
          opacity: 0.86,
        },
      },
    ],
    layout: {
      name: 'preset',
      fit: false,
    },
  })

  simulation = forceSimulation<SimulationGraphNode>(initialNodes)
    .force(
      'link',
      forceLink<SimulationGraphNode, SimulationGraphLink>(links)
        .id((node) => node.id)
        .distance((link) => 70 + 30 / Math.max(1, link.weight))
        .strength(0.35),
    )
    .force(
      'charge',
      forceManyBody<SimulationGraphNode>()
        .strength((node) => -120 - node.size * 10)
        .distanceMax(700),
    )
    .force(
      'collide',
      forceCollide<SimulationGraphNode>()
        .radius((node) => node.size / 2 + 8)
        .iterations(1),
    )
    .force('center', forceCenter(width / 2, height / 2))
    .force('x', forceX<SimulationGraphNode>(width / 2).strength(0.03))
    .force('y', forceY<SimulationGraphNode>(height / 2).strength(0.03))
    .alphaDecay(0.035)
    .velocityDecay(0.36)
    .stop()
  for (let tick = 0; tick < 180; tick++) {
    simulation.tick()
  }
  simulation.on('tick', applySimulationPositions)
  applySimulationPositions()
  cy.fit(undefined, 50)
  updateEdgeWidths(true)

  cy.on('tap', 'node', (event) => {
    const node = displayGraph.value.nodes.find((entry) => entry.id === event.target.id())
    selected.value = node ?? null
  })
  cy.on('tap', (event) => {
    if (event.target === cy) {
      selected.value = null
    }
  })
  cy.on('grab', 'node', (event) => {
    const node = simulationNodes.get(event.target.id())
    if (!node) return
    const position = event.target.position()
    node.x = position.x
    node.y = position.y
    node.fx = position.x
    node.fy = position.y
    simulation?.alpha(0.45).alphaTarget(0.25).restart()
  })
  cy.on('drag', 'node', (event) => {
    const node = simulationNodes.get(event.target.id())
    if (!node) return
    const position = event.target.position()
    node.fx = position.x
    node.fy = position.y
  })
  cy.on('free', 'node', (event) => {
    const node = simulationNodes.get(event.target.id())
    if (!node) return
    node.fx = null
    node.fy = null
    simulation?.alphaTarget(0)
  })
  cy.on('zoom', scheduleEdgeWidths)
  lastEdgeZoom = -1
  updateEdgeWidths(true)

  resizeObserver = new ResizeObserver(() => cy?.resize())
  resizeObserver.observe(container.value)
}

onMounted(renderGraph)
watch(() => props.graph, resetLanguageFilter)
watch(displayGraph, renderGraph, { flush: 'post' })
onBeforeUnmount(destroyGraph)
</script>

<template>
  <section class="graph-block">
    <div class="graph-heading">
      <div>
        <h2>Architecture graph</h2>
        <p>
          Arrows point from importer to imported file. Node size grows with connections. Color
          marks a Louvain community detected from the import topology; labels use its common
          directory. Drag a node to pull its neighbors. Zoom in for file names; select a node for
          coupling details.
        </p>
      </div>
      <button type="button" class="ghost-button" :disabled="displayGraph.nodes.length === 0" @click="fitGraph">
        Fit graph
      </button>
    </div>

    <div v-if="languages.length > 0" class="graph-filter" role="group" aria-label="Filter graph by language">
      <span class="filter-label">Languages</span>
      <button
        type="button"
        class="filter-chip"
        :class="{ active: allLanguagesSelected }"
        :aria-pressed="allLanguagesSelected"
        @click="selectAllLanguages"
      >
        All
      </button>
      <button
        v-for="language in languages"
        :key="language.name"
        type="button"
        class="filter-chip"
        :class="{ active: selectedLanguages.includes(language.name) }"
        :aria-pressed="selectedLanguages.includes(language.name)"
        @click="toggleLanguage(language.name)"
      >
        {{ language.name }} <span>{{ language.count }}</span>
      </button>
    </div>

    <div v-if="displayGraph.nodes.length === 0" class="graph-empty">
      <template v-if="languages.length === 0">
        {{ graph.total_nodes === 0
          ? 'No parsed files to graph.'
          : 'No import relationships were resolved for the parsed files.' }}
      </template>
      <template v-else-if="selectedLanguages.length === 0">
        Select at least one language to show the graph.
      </template>
      <template v-else>
        No import relationships were resolved between the selected languages.
      </template>
    </div>
    <template v-else>
      <div class="graph-shell">
        <div
          ref="container"
          class="graph-canvas"
          role="img"
          :aria-label="`Dependency graph with ${displayGraph.nodes.length} files and ${displayGraph.edges.length} import edges`"
        ></div>
        <aside v-if="selected" class="node-card">
          <div class="node-card-heading">
            <strong>{{ selected.label }}</strong>
            <button type="button" class="icon-button" aria-label="Close node details" @click="selected = null">
              ×
            </button>
          </div>
          <p class="node-path"><code>{{ selected.path }}</code></p>
          <dl>
            <div>
              <dt>Language</dt>
              <dd>{{ selected.language }}</dd>
            </div>
            <div>
              <dt>Lines</dt>
              <dd>{{ formatNumber(selected.lines) }}</dd>
            </div>
            <div>
              <dt>Connections</dt>
              <dd>{{ selected.degree }} <span>({{ selected.in_degree }} in / {{ selected.out_degree }} out)</span></dd>
            </div>
            <div>
              <dt>Community</dt>
              <dd>{{ communityLabel(selected.community) }}</dd>
            </div>
            <div>
              <dt>Instability</dt>
              <dd>
                {{ formatPercent(instability(selected)) }}
                <span>(out / total)</span>
              </dd>
            </div>
          </dl>
        </aside>
      </div>

      <div class="graph-footer">
        <ul class="graph-legend">
          <li
            v-for="community in visibleCommunities"
            :key="community.id"
            :title="`${community.internal_edges} internal / ${community.external_edges} external edges`"
          >
            <span class="swatch" :style="{ backgroundColor: communityColor(community.id) }"></span>
            <span>{{ community.label }}</span>
            <em>{{ community.size }}</em>
            <span class="cohesion">{{ formatPercent(community.cohesion) }}</span>
          </li>
          <li v-if="extraCommunities > 0">
            <span class="swatch swatch-other"></span>
            <span>{{ extraCommunities }} more communities</span>
          </li>
        </ul>
        <p class="graph-metrics">
          Modularity Q {{ displayGraph.modularity.toFixed(3) }} · {{ displayGraph.communities.length }} communities ·
          {{ displayGraph.edges.length }} edges
        </p>
        <p v-if="displayGraph.edges.length === 0" class="graph-note">
          No import relationships were resolved for the selected languages.
        </p>
        <p v-if="displayGraph.isolated_nodes > 0" class="graph-note">
          {{ displayGraph.isolated_nodes }} parsed files with no resolved imports are omitted.
        </p>
        <p v-if="allLanguagesSelected && displayGraph.truncated" class="graph-note">
          Showing {{ displayGraph.nodes.length }} of
          {{ displayGraph.total_nodes - displayGraph.isolated_nodes }} connected files and
          {{ displayGraph.edges.length }} of {{ displayGraph.total_edges }} edges. The graph is
          capped for responsiveness; the stats tables are complete.
        </p>
      </div>
    </template>
  </section>
</template>
