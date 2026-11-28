<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import cytoscape, { type Core } from 'cytoscape'
import type { CodeGraph, GraphNode } from '../api/client'

const props = defineProps<{
  graph: CodeGraph
}>()

const container = ref<HTMLDivElement | null>(null)
const selected = ref<GraphNode | null>(null)
const numberFormat = new Intl.NumberFormat()
let cy: Core | null = null
let resizeObserver: ResizeObserver | null = null

const maxDegree = computed(() => Math.max(1, ...props.graph.nodes.map((node) => node.degree)))
const visibleCommunities = computed(() => props.graph.communities.slice(0, 10))
const extraCommunities = computed(() => Math.max(0, props.graph.communities.length - visibleCommunities.value.length))

function communityColor(community: number): string {
  const hue = (community * 137.508) % 360
  return `hsl(${hue.toFixed(1)}, 62%, 62%)`
}

function communityLabel(community: number): string {
  return props.graph.communities.find((entry) => entry.id === community)?.label ?? 'Unknown'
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

let zoomFrame: number | null = null

function scheduleEdgeWidths() {
  if (zoomFrame !== null) return
  zoomFrame = requestAnimationFrame(() => {
    zoomFrame = null
    updateEdgeWidths()
  })
}

function updateEdgeWidths() {
  if (!cy) return
  const zoom = cy.zoom()
  const factor = Math.min(3.5, 1 / Math.max(zoom, 0.3))
  cy.batch(() => {
    cy?.edges().forEach((edge) => {
      const weight = Number(edge.data('weight')) || 1
      const base = 1.5 + Math.min(2.5, Math.log2(weight + 1))
      edge.style('width', base * factor)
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
  if (!container.value || props.graph.nodes.length === 0) return
  await nextTick()
  if (!container.value) return

  const elements = [
    ...props.graph.nodes.map((node) => ({
      data: {
        id: node.id,
        label: node.label,
        degree: node.degree,
        size: nodeSize(node.degree),
        color: communityColor(node.community),
      },
    })),
    ...props.graph.edges.map((edge, index) => ({
      data: {
        id: `edge-${index}`,
        source: edge.source,
        target: edge.target,
        weight: edge.weight,
      },
    })),
  ]

  cy = cytoscape({
    container: container.value,
    elements,
    wheelSensitivity: 0.2,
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
      name: 'cose',
      animate: false,
      randomize: true,
      fit: true,
      padding: 40,
      nodeRepulsion: 8000,
      idealEdgeLength: 90,
      edgeElasticity: 100,
      gravity: 0.3,
      nestingFactor: 1.2,
      componentSpacing: 70,
      numIter: props.graph.nodes.length > 150 ? 500 : 1000,
    },
  })

  cy.on('tap', 'node', (event) => {
    const node = props.graph.nodes.find((entry) => entry.id === event.target.id())
    selected.value = node ?? null
  })
  cy.on('tap', (event) => {
    if (event.target === cy) {
      selected.value = null
    }
  })
  cy.on('zoom', scheduleEdgeWidths)
  cy.one('layoutstop', updateEdgeWidths)
  updateEdgeWidths()

  resizeObserver = new ResizeObserver(() => cy?.resize())
  resizeObserver.observe(container.value)
}

onMounted(renderGraph)
watch(() => props.graph, renderGraph)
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
          directory. Zoom in for file names; select a node for coupling details.
        </p>
      </div>
      <button type="button" class="ghost-button" :disabled="graph.nodes.length === 0" @click="fitGraph">
        Fit graph
      </button>
    </div>

    <div v-if="graph.nodes.length === 0" class="graph-empty">
      {{ graph.total_nodes === 0
        ? 'No parsed files to graph.'
        : 'No import relationships were resolved for the parsed files.' }}
    </div>
    <template v-else>
      <div class="graph-shell">
        <div
          ref="container"
          class="graph-canvas"
          role="img"
          :aria-label="`Dependency graph with ${graph.nodes.length} files and ${graph.edges.length} import edges`"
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
          Modularity Q {{ graph.modularity.toFixed(3) }} · {{ graph.communities.length }} communities ·
          {{ graph.edges.length }} edges
        </p>
        <p v-if="graph.edges.length === 0" class="graph-note">
          No import relationships were resolved for this repository's supported files.
        </p>
        <p v-if="graph.isolated_nodes > 0" class="graph-note">
          {{ graph.isolated_nodes }} parsed files with no resolved imports are omitted.
        </p>
      </div>
    </template>
  </section>
</template>
