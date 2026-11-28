package analyzer

import (
	"context"
	"errors"

	"backend/internal/ainamer"
)

func nameCommunities(ctx context.Context, graph *Graph) {
	if len(graph.Communities) == 0 {
		return
	}

	paths := make(map[int][]string, len(graph.Communities))
	symbols := make(map[int][]string, len(graph.Communities))
	for _, node := range graph.Nodes {
		paths[node.Community] = append(paths[node.Community], node.Path)
		symbols[node.Community] = append(symbols[node.Community], node.Symbols...)
	}

	clusters := make([]ainamer.Cluster, 0, len(graph.Communities))
	for _, community := range graph.Communities {
		clusters = append(clusters, ainamer.Cluster{
			ID:      community.ID,
			Label:   community.Label,
			Paths:   paths[community.ID],
			Symbols: symbols[community.ID],
		})
	}

	names, err := ainamer.Name(ctx, clusters)
	for i := range graph.Communities {
		graph.Communities[i].NamingSource = "heuristic"
	}
	graph.NamingSource = "heuristic"
	if err != nil && len(names) == 0 {
		if !errors.Is(err, ainamer.ErrNotConfigured) {
			graph.NamingError = err.Error()
		}
		return
	}

	named := 0
	for i := range graph.Communities {
		community := &graph.Communities[i]
		if label, ok := names[community.ID]; ok && label != "" {
			community.Label = label
			community.NamingSource = "ai"
			named++
		}
	}
	if named > 0 {
		graph.NamingSource = "ai"
	}
}
