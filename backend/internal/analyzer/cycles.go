package analyzer

import (
	"sort"
	"strings"
)

// ImportCycle is a strongly connected set of files that import each other.
type ImportCycle struct {
	Files []string `json:"files" nullable:"false"`
	Size  int      `json:"size"`
}

// detectCycles returns the import cycles in the graph, largest first.
// Edges are treated as directed from Source to Target. A component is a cycle
// when it has at least two files or a single file importing itself. When
// maxCycles is positive the result is capped at that many cycles.
func detectCycles(nodes []GraphNode, edges []GraphEdge, maxCycles int) []ImportCycle {
	cycles := make([]ImportCycle, 0)

	paths := make(map[string]string, len(nodes))
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if _, ok := paths[node.ID]; ok {
			continue
		}
		path := node.Path
		if path == "" {
			path = node.ID
		}
		paths[node.ID] = path
		ids = append(ids, node.ID)
	}
	if len(ids) == 0 {
		return cycles
	}

	adjacency := make(map[string][]string, len(ids))
	selfLoops := make(map[string]bool)
	for _, edge := range edges {
		if _, ok := paths[edge.Source]; !ok {
			continue
		}
		if _, ok := paths[edge.Target]; !ok {
			continue
		}
		if edge.Source == edge.Target {
			selfLoops[edge.Source] = true
		}
		adjacency[edge.Source] = append(adjacency[edge.Source], edge.Target)
	}
	for id, targets := range adjacency {
		sort.Strings(targets)
		unique := targets[:1]
		for _, target := range targets[1:] {
			if target != unique[len(unique)-1] {
				unique = append(unique, target)
			}
		}
		adjacency[id] = unique
	}

	state := &tarjanState{
		adjacency: adjacency,
		index:     make(map[string]int, len(ids)),
		low:       make(map[string]int, len(ids)),
		onStack:   make(map[string]bool, len(ids)),
	}
	for _, id := range ids {
		if _, seen := state.index[id]; !seen {
			state.strongConnect(id)
		}
	}

	seenCycles := make(map[string]bool)
	for _, component := range state.components {
		if len(component) < 2 && !selfLoops[component[0]] {
			continue
		}
		files := make([]string, 0, len(component))
		for _, id := range component {
			files = append(files, paths[id])
		}
		sort.Strings(files)

		key := strings.Join(files, "\x00")
		if seenCycles[key] {
			continue
		}
		seenCycles[key] = true
		cycles = append(cycles, ImportCycle{Files: files, Size: len(files)})
	}

	sort.Slice(cycles, func(i, j int) bool {
		if cycles[i].Size != cycles[j].Size {
			return cycles[i].Size > cycles[j].Size
		}
		return cycles[i].Files[0] < cycles[j].Files[0]
	})

	return capCycles(cycles, maxCycles)
}

// capCycles limits an already sorted cycle list. A non-positive limit keeps
// every cycle.
func capCycles(cycles []ImportCycle, maxCycles int) []ImportCycle {
	if maxCycles > 0 && len(cycles) > maxCycles {
		return cycles[:maxCycles]
	}
	return cycles
}

// tarjanState holds the mutable state of Tarjan's strongly connected
// components algorithm.
type tarjanState struct {
	adjacency  map[string][]string
	index      map[string]int
	low        map[string]int
	onStack    map[string]bool
	stack      []string
	next       int
	components [][]string
}

func (s *tarjanState) strongConnect(id string) {
	s.index[id] = s.next
	s.low[id] = s.next
	s.next++
	s.stack = append(s.stack, id)
	s.onStack[id] = true

	for _, target := range s.adjacency[id] {
		if _, seen := s.index[target]; !seen {
			s.strongConnect(target)
			if s.low[target] < s.low[id] {
				s.low[id] = s.low[target]
			}
			continue
		}
		if s.onStack[target] && s.index[target] < s.low[id] {
			s.low[id] = s.index[target]
		}
	}

	if s.low[id] != s.index[id] {
		return
	}

	component := make([]string, 0, 2)
	for {
		last := s.stack[len(s.stack)-1]
		s.stack = s.stack[:len(s.stack)-1]
		s.onStack[last] = false
		component = append(component, last)
		if last == id {
			break
		}
	}
	s.components = append(s.components, component)
}
