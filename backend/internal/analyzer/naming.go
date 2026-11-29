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
	members := graph.communityMembers
	if len(members) == 0 {
		members = make(map[int][]GraphNode, len(graph.Communities))
		for _, node := range graph.Nodes {
			members[node.Community] = append(members[node.Community], node)
		}
	}
	for community, nodes := range members {
		for _, node := range nodes {
			paths[community] = append(paths[community], node.Path)
			symbols[community] = append(symbols[community], node.Symbols...)
		}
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
