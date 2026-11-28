package analyzer

import (
	"reflect"
	"testing"
)

func cycleNodes(ids ...string) []GraphNode {
	nodes := make([]GraphNode, 0, len(ids))
	for _, id := range ids {
		nodes = append(nodes, GraphNode{ID: id, Path: id})
	}
	return nodes
}

func cycleEdges(pairs ...string) []GraphEdge {
	edges := make([]GraphEdge, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		edges = append(edges, GraphEdge{Source: pairs[i], Target: pairs[i+1]})
	}
	return edges
}

func TestDetectCycles(t *testing.T) {
	tests := []struct {
		name      string
		nodes     []GraphNode
		edges     []GraphEdge
		maxCycles int
		want      []ImportCycle
	}{
		{
			name:  "empty graph",
			nodes: nil,
			edges: nil,
			want:  []ImportCycle{},
		},
		{
			name:  "no cycle",
			nodes: cycleNodes("a.go", "b.go", "c.go"),
			edges: cycleEdges("a.go", "b.go", "b.go", "c.go"),
			want:  []ImportCycle{},
		},
		{
			name:  "self import only is a cycle",
			nodes: cycleNodes("a.go", "b.go"),
			edges: cycleEdges("a.go", "a.go", "a.go", "b.go"),
			want:  []ImportCycle{{Files: []string{"a.go"}, Size: 1}},
		},
		{
			name:  "two node cycle",
			nodes: cycleNodes("a.go", "b.go", "c.go"),
			edges: cycleEdges("a.go", "b.go", "b.go", "a.go", "b.go", "c.go"),
			want:  []ImportCycle{{Files: []string{"a.go", "b.go"}, Size: 2}},
		},
		{
			name:  "three node strongly connected component",
			nodes: cycleNodes("c.go", "a.go", "b.go"),
			edges: cycleEdges("a.go", "b.go", "b.go", "c.go", "c.go", "a.go"),
			want:  []ImportCycle{{Files: []string{"a.go", "b.go", "c.go"}, Size: 3}},
		},
		{
			name:  "duplicate edges are collapsed",
			nodes: cycleNodes("a.go", "b.go"),
			edges: cycleEdges("a.go", "b.go", "a.go", "b.go", "b.go", "a.go", "b.go", "a.go"),
			want:  []ImportCycle{{Files: []string{"a.go", "b.go"}, Size: 2}},
		},
		{
			name:  "edges to unknown nodes are ignored",
			nodes: cycleNodes("a.go", "b.go"),
			edges: cycleEdges("a.go", "missing.go", "missing.go", "a.go", "a.go", "b.go"),
			want:  []ImportCycle{},
		},
		{
			name:  "disjoint components sorted by size then first path",
			nodes: cycleNodes("m.go", "n.go", "b.go", "c.go", "d.go", "a.go", "z.go", "y.go"),
			edges: cycleEdges(
				"m.go", "n.go", "n.go", "m.go",
				"b.go", "c.go", "c.go", "d.go", "d.go", "b.go",
				"z.go", "y.go", "y.go", "z.go",
				"a.go", "z.go",
			),
			want: []ImportCycle{
				{Files: []string{"b.go", "c.go", "d.go"}, Size: 3},
				{Files: []string{"m.go", "n.go"}, Size: 2},
				{Files: []string{"y.go", "z.go"}, Size: 2},
			},
		},
		{
			name:  "equal sizes sorted by first path ascending",
			nodes: cycleNodes("f.go", "e.go", "d.go", "c.go", "b.go", "a.go"),
			edges: cycleEdges(
				"e.go", "f.go", "f.go", "e.go",
				"b.go", "c.go", "c.go", "b.go",
				"a.go", "d.go", "d.go", "a.go",
			),
			want: []ImportCycle{
				{Files: []string{"a.go", "d.go"}, Size: 2},
				{Files: []string{"b.go", "c.go"}, Size: 2},
				{Files: []string{"e.go", "f.go"}, Size: 2},
			},
		},
		{
			name:  "capped at max cycles after sorting",
			nodes: cycleNodes("f.go", "e.go", "d.go", "c.go", "b.go", "a.go"),
			edges: cycleEdges(
				"e.go", "f.go", "f.go", "e.go",
				"b.go", "c.go", "c.go", "b.go",
				"a.go", "d.go", "d.go", "a.go",
			),
			maxCycles: 2,
			want: []ImportCycle{
				{Files: []string{"a.go", "d.go"}, Size: 2},
				{Files: []string{"b.go", "c.go"}, Size: 2},
			},
		},
		{
			name:      "negative max cycles is unlimited",
			nodes:     cycleNodes("a.go", "b.go", "c.go", "d.go"),
			edges:     cycleEdges("a.go", "b.go", "b.go", "a.go", "c.go", "d.go", "d.go", "c.go"),
			maxCycles: -1,
			want: []ImportCycle{
				{Files: []string{"a.go", "b.go"}, Size: 2},
				{Files: []string{"c.go", "d.go"}, Size: 2},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectCycles(tt.nodes, tt.edges, tt.maxCycles)
			if got == nil {
				t.Fatal("detectCycles returned nil, want non-nil slice")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("detectCycles() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestDetectCyclesIsDeterministic(t *testing.T) {
	forward := detectCycles(
		cycleNodes("a.go", "b.go", "c.go", "d.go", "e.go", "f.go"),
		cycleEdges(
			"a.go", "b.go", "b.go", "c.go", "c.go", "a.go",
			"d.go", "e.go", "e.go", "d.go",
			"e.go", "f.go",
		),
		0,
	)
	reversed := detectCycles(
		cycleNodes("f.go", "e.go", "d.go", "c.go", "b.go", "a.go"),
		cycleEdges(
			"e.go", "d.go", "d.go", "e.go",
			"c.go", "a.go", "b.go", "c.go", "a.go", "b.go",
		),
		0,
	)
	want := []ImportCycle{
		{Files: []string{"a.go", "b.go", "c.go"}, Size: 3},
		{Files: []string{"d.go", "e.go"}, Size: 2},
	}
	if !reflect.DeepEqual(forward, want) {
		t.Fatalf("forward order = %#v, want %#v", forward, want)
	}
	if !reflect.DeepEqual(reversed, want) {
		t.Fatalf("reversed order = %#v, want %#v", reversed, want)
	}
}
