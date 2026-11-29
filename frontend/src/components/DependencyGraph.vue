<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import cytoscape, { type Core } from 'cytoscape'
import type { CodeGraph, Community, GraphEdge, GraphNode } from '../api/client'
import { communityColor } from '../colors'
import { sourceUrl } from '../source'

const props = defineProps<{
  graph: CodeGraph
  focusPath?: string
  repoUrl?: string
  commit?: string
}>()

const container = ref<HTMLDivElement | null>(null)
const searchInput = ref<HTMLInputElement | null>(null)
const selected = ref<GraphNode | null>(null)
const focusedCommunityId = ref<number | null>(null)
const selectedLanguages = ref<string[]>([])
const query = ref('')
const layoutSeed = ref(0)
const showEdges = ref(true)
const themeTick = ref(0)
const searchMatches = computed(() => {
  const needle = query.value.trim().toLowerCase()
  if (!needle) return []
  return displayGraph.value.nodes.filter(
    (node) =>
      node.path.toLowerCase().includes(needle) || node.label.toLowerCase().includes(needle),
  )
})
const numberFormat = new Intl.NumberFormat()
let cy: Core | null = null
let resizeObserver: ResizeObserver | null = null
let pendingFocusPath: string | null = null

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
  const allLanguages = selectedSet.size === languages.value.length
  const nodes = allLanguages
    ? props.graph.nodes
    : props.graph.nodes.filter((node) => selectedSet.has(node.language))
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

function selectedSource(path: string): string | null {
  if (!props.repoUrl || !props.commit) return null
  return sourceUrl(props.repoUrl, props.commit, path)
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

type Point = { x: number; y: number }

const GOLDEN_ANGLE = Math.PI * (3 - Math.sqrt(5))

// Tune the graph here. Community springs are intentionally much stronger than
// import-edge springs, so each Louvain community contracts into a readable blob.
const PHYSICS = {
  iterations: 240,
  edgeSpring: 0.014,
  edgeRest: 105,
  communitySpring: 0.095,
  communitySeparation: 14000,
  separationCap: 7,
  repulsion: 26000,
  repulsionCap: 30,
  gravity: 0.0007,
  damping: 0.82,
  step: 0.34,
  maxVelocity: 26,
}

function hashUnit(text: string, seed: number): number {
  let hash = 2166136261 ^ seed
  for (let index = 0; index < text.length; index++) {
    hash ^= text.charCodeAt(index)
    hash = Math.imul(hash, 16777619)
  }
  hash ^= hash >>> 13
  hash = Math.imul(hash, 0x5bd1e995)
  hash ^= hash >>> 15
  return (hash >>> 0) / 4294967296
}

// Spring layout with deterministic initial conditions. Every node is pulled by
// import edges, its community centroid, and a weak gravity; short-range
// repulsion prevents the blobs from collapsing into a single point.
const layoutCache = new Map<string, Map<string, Point>>()

function springLayout(graph: CodeGraph, seed: number): Map<string, Point> {
  const nodes = graph.nodes
  if (nodes.length === 0) return new Map()
  const signature = `${seed}|${nodes.map((node) => `${node.id}:${node.community}`).join(',')}`
  const cached = layoutCache.get(signature)
  if (cached) return cached
  const indexOf = new Map(nodes.map((node, index) => [node.id, index]))
  const groups = new Map<number, number[]>()
  for (const [index, node] of nodes.entries()) {
    const group = groups.get(node.community)
    if (group) group.push(index)
    else groups.set(node.community, [index])
  }

  const positions = nodes.map<Point>(() => ({ x: 0, y: 0 }))
  const velocities = nodes.map<Point>(() => ({ x: 0, y: 0 }))
  const orderedGroups = [...groups.entries()].sort(([a], [b]) => a - b)

  // Seed each community on a golden spiral, with jittered node positions inside
  // its disc. The simulation refines this into an organic cluster.
  for (const [groupIndex, [, members]] of orderedGroups.entries()) {
    const angle = groupIndex * GOLDEN_ANGLE + seed * 0.37
    const orbit = 70 + 62 * Math.sqrt(groupIndex)
    const centerX = Math.cos(angle) * orbit
    const centerY = Math.sin(angle) * orbit
    const seedRadius = 38 + 26 * Math.sqrt(members.length)
    for (const nodeIndex of members) {
      const node = nodes[nodeIndex]
      const theta = hashUnit(node.id, seed + 11) * Math.PI * 2
      const radius = seedRadius * Math.sqrt(hashUnit(node.id, seed + 29))
      positions[nodeIndex] = {
        x: centerX + Math.cos(theta) * radius,
        y: centerY + Math.sin(theta) * radius,
      }
    }
  }

  const edges = graph.edges
    .map((edge) => {
      const source = indexOf.get(edge.source)
      const target = indexOf.get(edge.target)
      const crossCommunity =
        source !== undefined &&
        target !== undefined &&
        nodes[source].community !== nodes[target].community
      return {
        source,
        target,
        weight: (1 + Math.log2(edge.weight + 1) * 0.35) * (crossCommunity ? 0.18 : 1),
      }
    })
    .filter(
      (edge): edge is { source: number; target: number; weight: number } =>
        edge.source !== undefined && edge.target !== undefined && edge.source !== edge.target,
    )

  const forces = nodes.map<Point>(() => ({ x: 0, y: 0 }))

  const iterations = nodes.length > 240 ? 120 : nodes.length > 160 ? 160 : PHYSICS.iterations
  for (let iteration = 0; iteration < iterations; iteration++) {
    for (const force of forces) {
      force.x = 0
      force.y = 0
    }

    // Universal short-range repulsion.
    for (let i = 0; i < nodes.length; i++) {
      for (let j = i + 1; j < nodes.length; j++) {
        const dx = positions[j].x - positions[i].x
        const dy = positions[j].y - positions[i].y
        const distance = Math.max(1, Math.hypot(dx, dy))
        const force = Math.min(
          PHYSICS.repulsion / (distance * distance),
          PHYSICS.repulsionCap,
        )
        const fx = (dx / distance) * force
        const fy = (dy / distance) * force
        forces[i].x -= fx
        forces[i].y -= fy
        forces[j].x += fx
        forces[j].y += fy
      }
    }

    // Communities are held together by a strong inward spring.
    const centroids = new Map<number, Point>()
    for (const [community, members] of groups) {
      if (members.length === 0) continue
      let centroidX = 0
      let centroidY = 0
      for (const nodeIndex of members) {
        centroidX += positions[nodeIndex].x
        centroidY += positions[nodeIndex].y
      }
      centroidX /= members.length
      centroidY /= members.length
      centroids.set(community, { x: centroidX, y: centroidY })
      if (members.length < 2) continue
      for (const nodeIndex of members) {
        forces[nodeIndex].x += (centroidX - positions[nodeIndex].x) * PHYSICS.communitySpring
        forces[nodeIndex].y += (centroidY - positions[nodeIndex].y) * PHYSICS.communitySpring
      }
    }

    // Community centroids repel each other so connected blobs do not merge.
    const centroidEntries = [...centroids.entries()]
    for (let a = 0; a < centroidEntries.length; a++) {
      for (let b = a + 1; b < centroidEntries.length; b++) {
        const [communityA, centerA] = centroidEntries[a]
        const [communityB, centerB] = centroidEntries[b]
        const dx = centerB.x - centerA.x
        const dy = centerB.y - centerA.y
        const distance = Math.max(1, Math.hypot(dx, dy))
        const force = Math.min(
          PHYSICS.communitySeparation / (distance * distance),
          PHYSICS.separationCap,
        )
        const fx = (dx / distance) * force
        const fy = (dy / distance) * force
        for (const nodeIndex of groups.get(communityA) ?? []) {
          forces[nodeIndex].x -= fx
          forces[nodeIndex].y -= fy
        }
        for (const nodeIndex of groups.get(communityB) ?? []) {
          forces[nodeIndex].x += fx
          forces[nodeIndex].y += fy
        }
      }
    }

    // Import edges act as weaker springs, including across communities.
    for (const edge of edges) {
      const source = positions[edge.source]
      const target = positions[edge.target]
      const dx = target.x - source.x
      const dy = target.y - source.y
      const distance = Math.max(1, Math.hypot(dx, dy))
      const force = PHYSICS.edgeSpring * (distance - PHYSICS.edgeRest) * edge.weight
      const fx = (dx / distance) * force
      const fy = (dy / distance) * force
      forces[edge.source].x += fx
      forces[edge.source].y += fy
      forces[edge.target].x -= fx
      forces[edge.target].y -= fy
    }

    // Weak centering keeps disconnected blobs on screen.
    for (let i = 0; i < nodes.length; i++) {
      forces[i].x -= positions[i].x * PHYSICS.gravity
      forces[i].y -= positions[i].y * PHYSICS.gravity
      velocities[i].x = (velocities[i].x + forces[i].x * PHYSICS.step) * PHYSICS.damping
      velocities[i].y = (velocities[i].y + forces[i].y * PHYSICS.step) * PHYSICS.damping
      velocities[i].x = Math.max(
        -PHYSICS.maxVelocity,
        Math.min(PHYSICS.maxVelocity, velocities[i].x),
      )
      velocities[i].y = Math.max(
        -PHYSICS.maxVelocity,
        Math.min(PHYSICS.maxVelocity, velocities[i].y),
      )
      positions[i].x += velocities[i].x
      positions[i].y += velocities[i].y
    }
  }

  // Keep small graphs from being fitted down to tiny dots by normalizing their
  // physical extent. The relative cluster geometry is preserved.
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  for (const point of positions) {
    minX = Math.min(minX, point.x)
    minY = Math.min(minY, point.y)
    maxX = Math.max(maxX, point.x)
    maxY = Math.max(maxY, point.y)
  }
  const span = Math.max(maxX - minX, maxY - minY)
  const targetSpan = Math.max(480, Math.min(1600, 60 * Math.sqrt(nodes.length) + 240))
  if (span > 0) {
    const scale = targetSpan / span
    const centerX = (minX + maxX) / 2
    const centerY = (minY + maxY) / 2
    for (const point of positions) {
      point.x = (point.x - centerX) * scale
      point.y = (point.y - centerY) * scale
    }
  }

  // Resolve visual collisions using the same node radius rule as Cytoscape.
  const maxDegree = Math.max(1, ...nodes.map((node) => node.degree))
  const radii = nodes.map((node) => 10 + 21 * Math.sqrt(node.degree / maxDegree))
  for (let pass = 0; pass < 64; pass++) {
    let moved = false
    for (let i = 0; i < nodes.length; i++) {
      for (let j = i + 1; j < nodes.length; j++) {
        const dx = positions[j].x - positions[i].x
        const dy = positions[j].y - positions[i].y
        const distance = Math.max(0.01, Math.hypot(dx, dy))
        const minimum = radii[i] + radii[j] + 14
        if (distance >= minimum) continue
        const push = (minimum - distance) / 2
        const nx = dx / distance
        const ny = dy / distance
        positions[i].x -= nx * push
        positions[i].y -= ny * push
        positions[j].x += nx * push
        positions[j].y += ny * push
        moved = true
      }
    }
    if (!moved) break
  }

  const result = new Map(nodes.map((node, index) => [node.id, positions[index]]))
  layoutCache.set(signature, result)
  while (layoutCache.size > 8) {
    const oldest = layoutCache.keys().next().value
    if (oldest === undefined) break
    layoutCache.delete(oldest)
  }
  return result
}

function clearCommunityHighlight() {
  focusedCommunityId.value = null
  cy?.elements().removeClass('community-focus')
}

function applyCommunityFocus(id: number) {
  if (!cy) return
  const focusedIds = new Set(
    displayGraph.value.nodes
      .filter((node) => node.community === id)
      .map((node) => node.id),
  )
  const nodes = cy.nodes().filter((node) => focusedIds.has(node.id()))
  selected.value = null
  cy.elements().removeClass('community-focus faded').unselect()
  if (nodes.empty()) {
    focusedCommunityId.value = null
    return
  }
  const edges = nodes.edgesWith(nodes)
  const focused = nodes.union(edges)
  focused.addClass('community-focus')
  cy.elements().difference(focused).addClass('faded')
}

function focusCommunity(community: Community) {
  query.value = ''
  const next = focusedCommunityId.value === community.id ? null : community.id
  focusedCommunityId.value = next
  if (!cy) return
  cy.elements().removeClass('community-focus faded').unselect()
  selected.value = null
  if (next === null) return
  applyCommunityFocus(next)
  container.value?.scrollIntoView({ behavior: 'smooth', block: 'center' })
  cy.animate({ center: { eles: cy.elements('.community-focus') } }, { duration: 320 })
}

function applySearchHighlight() {
  if (!cy) return
  cy.elements().removeClass('search-hit faded').unselect()
  const needle = query.value.trim()
  if (!needle) return
  const ids = new Set(searchMatches.value.map((node) => node.id))
  const nodes = cy.nodes().filter((node) => ids.has(node.id()))
  if (nodes.empty()) return
  const hits = nodes.union(nodes.edgesWith(nodes))
  hits.addClass('search-hit')
  cy.elements().difference(hits).addClass('faded')
}

function focusSearchResult(match: GraphNode) {
  if (!cy) return
  const node = cy.getElementById(match.id)
  if (node.empty()) return
  selected.value = match
  cy.elements().unselect()
  node.select()
  cy.animate(
    { center: { eles: node }, zoom: Math.max(cy.zoom(), 0.9) },
    { duration: 250 },
  )
}

function focusSearchMatch() {
  if (searchMatches.value.length > 0) focusSearchResult(searchMatches.value[0])
}

watch(
  query,
  () => {
    if (!query.value.trim()) {
      if (focusedCommunityId.value !== null) {
        applyCommunityFocus(focusedCommunityId.value)
      } else {
        cy?.elements().removeClass('search-hit faded')
      }
      return
    }
    focusedCommunityId.value = null
    selected.value = null
    applySearchHighlight()
  },
  { flush: 'sync' },
)

function fitGraph() {
  cy?.fit(undefined, 40)
}

function toggleEdges() {
  showEdges.value = !showEdges.value
  cy?.edges().style('display', showEdges.value ? 'element' : 'none')
}

function rerunLayout() {
  layoutSeed.value++
  renderGraph()
}

function focusNode(path: string) {
  query.value = ''
  pendingFocusPath = path
  if (!cy) return
  if (!displayGraph.value.nodes.some((node) => node.id === path)) {
    if (!allLanguagesSelected.value) selectAllLanguages()
    return
  }
  const node = cy.getElementById(path)
  if (node.empty()) return
  clearCommunityHighlight()
  cy.elements().removeClass('faded')
  cy.elements().unselect()
  node.select()
  cy.elements().difference(node.closedNeighborhood()).addClass('faded')
  selected.value = displayGraph.value.nodes.find((entry) => entry.id === path) ?? null
  cy.animate(
    { center: { eles: node }, zoom: Math.max(cy.zoom(), 0.9) },
    { duration: 250 },
  )
  pendingFocusPath = null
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
  const positions = springLayout(graph, layoutSeed.value)
  const highContrast = document.documentElement.dataset.contrast === 'high'
  const nodeBorder = highContrast ? '#ffffff' : '#061626'
  const nodeLabel = highContrast ? '#ffffff' : '#d9f4ff'
  const labelBackground = highContrast ? '#000000' : '#061626'
  const selectedBorder = highContrast ? '#00ffff' : '#5ee7ff'
  const edgeOpacity = highContrast
    ? 0.6
    : graph.edges.length > 800
      ? 0.14
      : graph.edges.length > 400
        ? 0.2
        : graph.edges.length > 150
          ? 0.3
          : 0.46
  const arrowShape = graph.edges.length > 500 ? 'none' : 'triangle'
  const minLabelZoom = graph.nodes.length <= 80 ? 4 : 11
  const labelSize = graph.nodes.length <= 80 ? 10 : 8

  const nodeById = new Map(graph.nodes.map((node) => [node.id, node]))
  const centroids = new Map<number, { x: number; y: number; count: number; minY: number }>()
  for (const node of graph.nodes) {
    const point = positions.get(node.id)
    if (!point) continue
    const entry = centroids.get(node.community) ?? { x: 0, y: 0, count: 0, minY: Infinity }
    entry.x += point.x
    entry.y += point.y
    entry.count++
    entry.minY = Math.min(entry.minY, point.y)
    centroids.set(node.community, entry)
  }
  const communityLabels = graph.communities.flatMap((community) => {
    const entry = centroids.get(community.id)
    if (!entry || entry.count === 0) return []
    return [{
      position: { x: entry.x / entry.count, y: entry.minY - 28 },
      data: {
        id: `community-${community.id}`,
        label: community.label,
        color: communityColor(community.id),
      },
      classes: 'community-label',
      selectable: false,
      grabbable: false,
    }]
  })

  const elements = [
    ...graph.nodes.map((node) => ({
      position: positions.get(node.id) ?? { x: 0, y: 0 },
      data: {
        id: node.id,
        label: node.label,
        degree: node.degree,
        size: nodeSize(node.degree),
        color: communityColor(node.community),
      },
    })),
    ...communityLabels,
    ...graph.edges.map((edge, index) => {
      const source = nodeById.get(edge.source)
      return {
        data: {
          id: `edge-${index}`,
          source: edge.source,
          target: edge.target,
          weight: edge.weight,
          color: communityColor(source?.community ?? -1),
          baseWidth: 0.9 + Math.min(1.3, Math.log2(edge.weight + 1) * 0.5),
        },
      }
    }),
  ]

  cy = cytoscape({
    container: container.value,
    elements,
    wheelSensitivity: 1.2,
    pixelRatio: 1,
    style: [
      {
        selector: 'node',
        style: {
          'background-color': 'data(color)',
          'border-width': 1,
          'border-color': nodeBorder,
          width: 'data(size)',
          height: 'data(size)',
          label: 'data(label)',
          color: nodeLabel,
          'font-size': labelSize,
          'text-valign': 'bottom',
          'text-halign': 'center',
          'text-margin-y': 4,
          'text-max-width': '96px',
          'text-wrap': 'ellipsis',
          'min-zoomed-font-size': minLabelZoom,
          'text-background-color': labelBackground,
          'text-background-opacity': 0.72,
          'text-background-padding': '2px',
          'text-background-shape': 'roundrectangle',
          'underlay-color': 'data(color)',
          'underlay-opacity': highContrast ? 0.16 : 0.24,
          'underlay-padding': 7,
        },
      },
      {
        selector: 'node:selected',
        style: {
          'border-width': 3,
          'border-color': selectedBorder,
        },
      },
      {
        selector: '.faded',
        style: {
          opacity: 0.12,
        },
      },
      {
        selector: 'node.community-focus',
        style: {
          'border-width': 3,
          'border-color': selectedBorder,
        },
      },
      {
        selector: 'edge',
        style: {
          width: 1.1,
          'line-color': 'data(color)',
          'target-arrow-color': 'data(color)',
          'target-arrow-shape': arrowShape,
          'arrow-scale': 0.55,
          'curve-style': 'bezier',
          'line-cap': 'round',
          opacity: edgeOpacity,
        },
      },
      {
        selector: 'edge.community-focus',
        style: {
          'line-color': selectedBorder,
          'target-arrow-color': selectedBorder,
          opacity: 0.95,
          width: 1.6,
        },
      },
      {
        selector: 'edge.search-hit',
        style: {
          opacity: 0.9,
          width: 1.8,
        },
      },
      {
        selector: 'node.community-label',
        style: {
          'background-opacity': 0,
          'border-width': 0,
          label: 'data(label)',
          color: 'data(color)',
          'font-family': 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
          'font-size': 14,
          'font-weight': 700,
          'text-max-width': '180px',
          'text-wrap': 'wrap',
          'text-valign': 'center',
          'text-halign': 'center',
          'text-background-color': labelBackground,
          'text-background-opacity': 0.58,
          'text-background-padding': '5px',
          'text-background-shape': 'roundrectangle',
          'events': 'no',
          'z-index': 20,
          'underlay-opacity': 0,
        },
      },
    ],
    layout: {
      name: 'preset',
      fit: true,
      padding: 50,
    },
  })

  if (!showEdges.value) cy.edges().style('display', 'none')

  // Preset layout runs synchronously during construction, so restore focus
  // immediately instead of waiting for a layoutstop that already fired.
  lastEdgeZoom = -1
  updateEdgeWidths(true)
  if (pendingFocusPath) {
    const path = pendingFocusPath
    pendingFocusPath = null
    focusNode(path)
  } else if (focusedCommunityId.value !== null) {
    applyCommunityFocus(focusedCommunityId.value)
  } else if (query.value.trim()) {
    applySearchHighlight()
  }

  cy.on('tap', 'node', (event) => {
    const node = displayGraph.value.nodes.find((entry) => entry.id === event.target.id())
    query.value = ''
    clearCommunityHighlight()
    selected.value = node ?? null
    cy?.elements().removeClass('faded')
    event.target.select()
    cy?.elements().difference(event.target.closedNeighborhood()).addClass('faded')
  })
  cy.on('tap', (event) => {
    if (event.target === cy) {
      query.value = ''
      clearCommunityHighlight()
      selected.value = null
      cy?.elements().removeClass('faded')
      cy?.elements().unselect()
    }
  })
  cy.on('zoom', scheduleEdgeWidths)

  resizeObserver = new ResizeObserver(() => cy?.resize())
  resizeObserver.observe(container.value)
}

function communitySwatchColor(id: number): string {
  void themeTick.value
  return communityColor(id)
}

function focusSearchShortcut(event: KeyboardEvent) {
  if (event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey) return
  if (event.key !== '/') return
  const target = event.target as HTMLElement | null
  if (
    target &&
    (target.tagName === 'INPUT' ||
      target.tagName === 'TEXTAREA' ||
      target.tagName === 'SELECT' ||
      target.isContentEditable)
  ) {
    return
  }
  event.preventDefault()
  searchInput.value?.focus()
  searchInput.value?.select()
}

function handleThemeChange() {
  themeTick.value++
  renderGraph()
}

onMounted(() => {
  window.addEventListener('mammut-appearance', handleThemeChange)
  window.addEventListener('keydown', focusSearchShortcut)
  renderGraph()
})
watch(() => props.graph, resetLanguageFilter)
watch(() => props.focusPath, (path) => { if (path) focusNode(path) })
watch(displayGraph, renderGraph, { flush: 'post' })
onBeforeUnmount(() => {
  window.removeEventListener('mammut-appearance', handleThemeChange)
  window.removeEventListener('keydown', focusSearchShortcut)
  destroyGraph()
})
</script>

<template>
  <section class="graph-block">
    <div class="graph-heading">
      <div>
        <h2><span class="section-index">04</span>Architecture graph</h2>
        <p>
          Import edges are colored by their importer community; node size grows with
          connections. Louvain communities are spring-held into blobs and labeled in place.
          Use Edges to hide the lines, zoom in for file names, or select a node for coupling
          details.
        </p>
      </div>
      <div class="graph-actions">
        <button
          type="button"
          class="ghost-button"
          :class="{ active: showEdges }"
          :disabled="displayGraph.nodes.length === 0"
          :aria-pressed="showEdges"
          title="Toggle import edges"
          @click="toggleEdges"
        >
          Edges
        </button>
        <button
          type="button"
          class="ghost-button"
          :disabled="displayGraph.nodes.length === 0"
          title="Re-run the community spring simulation with a new seed"
          @click="rerunLayout"
        >
          Re-flow
        </button>
        <button
          type="button"
          class="ghost-button"
          :disabled="displayGraph.nodes.length === 0"
          @click="fitGraph"
        >
          Fit graph
        </button>
      </div>
    </div>

    <div v-if="displayGraph.nodes.length > 0" class="graph-search" role="search">
      <label for="graph-file-search">Find a file</label>
      <input
        id="graph-file-search"
        ref="searchInput"
        v-model="query"
        type="search"
        placeholder="Search path or filename…"
        autocomplete="off"
        spellcheck="false"
        @keydown.enter.prevent="focusSearchMatch"
        @keydown.esc.prevent="query = ''"
      />
      <span v-if="query" class="graph-search-count" aria-live="polite">
        {{ searchMatches.length }} {{ searchMatches.length === 1 ? 'match' : 'matches' }}
      </span>
      <button v-if="query" type="button" class="graph-search-clear" @click="query = ''">
        Clear
      </button>
    </div>
    <ul v-if="query && searchMatches.length > 0" class="graph-search-results">
      <li v-for="match in searchMatches.slice(0, 6)" :key="match.id">
        <button type="button" @click="focusSearchResult(match)">
          <code>{{ match.path }}</code>
          <span>{{ match.language }}</span>
        </button>
      </li>
      <li v-if="searchMatches.length > 6" class="graph-search-more">
        +{{ searchMatches.length - 6 }} more — refine the search
      </li>
    </ul>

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
          <a
            v-if="selectedSource(selected.path)"
            class="node-source"
            :href="selectedSource(selected.path) ?? undefined"
            target="_blank"
            rel="noreferrer"
          >
            Open source ↗
          </a>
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
            <div v-if="selected.symbols.length > 0">
              <dt>Symbols</dt>
              <dd>{{ selected.symbols.slice(0, 4).join(', ') }}</dd>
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
        <div class="coupling-heading">
          <h3>Communities &amp; coupling</h3>
          <span>
            {{ displayGraph.naming_source === 'ai' ? 'AI-named' : 'heuristic names' }} · click a
            community to isolate it
          </span>
        </div>
        <div class="community-scroll">
          <table class="community-table">
            <thead>
              <tr>
                <th scope="col">Community</th>
                <th scope="col" class="numeric">Files</th>
                <th scope="col" class="numeric">Internal</th>
                <th scope="col" class="numeric">External</th>
                <th scope="col">Cohesion</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="community in displayGraph.communities"
                :key="community.id"
                class="community-row"
                :class="{ 'community-focused': focusedCommunityId === community.id }"
                tabindex="0"
                :title="`Highlight ${community.label} in the graph`"
                @click="focusCommunity(community)"
                @keydown.enter.prevent="focusCommunity(community)"
                @keydown.space.prevent="focusCommunity(community)"
              >
                <td>
                  <span
                    class="swatch"
                    :style="{ backgroundColor: communitySwatchColor(community.id) }"
                  ></span>
                  <span>{{ community.label }}</span>
                  <span v-if="community.naming_source === 'ai'" class="ai-badge">AI</span>
                </td>
                <td class="numeric">{{ formatNumber(community.size) }}</td>
                <td class="numeric">{{ formatNumber(community.internal_edges) }}</td>
                <td class="numeric">{{ formatNumber(community.external_edges) }}</td>
                <td class="cohesion-cell">
                  <span class="cohesion-bar">
                    <span
                      :style="{ width: `${Math.max(0, Math.min(100, community.cohesion * 100))}%` }"
                    ></span>
                  </span>
                  <span>{{ formatPercent(community.cohesion) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="displayGraph.cycles.length > 0" class="cycle-block">
          <div class="coupling-heading">
            <h3>Import cycles</h3>
            <span>
              {{ displayGraph.cycles.length }}<template v-if="displayGraph.total_cycles > displayGraph.cycles.length"> of {{ displayGraph.total_cycles }}</template>
              strongly connected groups
            </span>
          </div>
          <ul class="cycle-list">
            <li v-for="cycle in displayGraph.cycles" :key="cycle.files.join('|')">
              <span class="cycle-size">{{ cycle.size }}</span>
              <code class="cycle-paths">{{ cycle.files.join(' ↔ ') }}</code>
            </li>
          </ul>
        </div>
        <p class="graph-metrics">
          Displayed subgraph · modularity Q {{ displayGraph.modularity.toFixed(3) }} ·
          {{ displayGraph.communities.length }} communities · {{ displayGraph.edges.length }} edges
        </p>
        <p v-if="displayGraph.naming_error" class="graph-note">
          AI naming is unavailable; showing heuristic community names.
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
          {{ displayGraph.edges.length }} of {{ displayGraph.total_edges }} edges. The rendered graph is
          capped for responsiveness; communities and cycles are computed on the full import graph.
        </p>
      </div>
    
</template>
  </section>



  <Teleport to="#blueprint-rail">
    <section v-if="displayGraph.communities.length > 0" class="rail-card rail-legend">
      <div class="rail-legend-heading">
        <p class="rail-kicker">Community legend</p>
        <span>click to isolate</span>
      </div>
      <div class="rail-legend-list">
        <button
          v-for="community in displayGraph.communities"
          :key="community.id"
          type="button"
          class="rail-legend-row"
          :class="{ active: focusedCommunityId === community.id }"
          @click="focusCommunity(community)"
        >
          <span class="swatch" :style="{ backgroundColor: communitySwatchColor(community.id) }"></span>
          <span class="rail-legend-label">{{ community.label }}</span>
          <span class="rail-legend-meta">{{ community.size }} · {{ formatPercent(community.cohesion) }}</span>
        </button>
      </div>
    </section>
  </Teleport>
</template>
