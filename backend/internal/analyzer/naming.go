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
	clustersByID := make(map[int]ainamer.Cluster, len(graph.Communities))
	for _, community := range graph.Communities {
		cluster := ainamer.Cluster{
			ID:      community.ID,
			Label:   community.Label,
			Paths:   paths[community.ID],
			Symbols: symbols[community.ID],
		}
		clusters = append(clusters, cluster)
		clustersByID[community.ID] = cluster
	}

	names, err := ainamer.Name(ctx, clusters)
	for i := range graph.Communities {
		graph.Communities[i].NamingSource = "heuristic"
	}
	graph.NamingSource = "heuristic"
	if errors.Is(err, ainamer.ErrNotConfigured) && len(names) == 0 {
		return
	}

	// A batch can fail while other batches succeed. Retry the largest
	// communities that still have no name instead of letting them fall back to
	// a shallow directory label.
	missing := make([]ainamer.Cluster, 0, 24)
	for _, community := range graph.Communities {
		if _, ok := names[community.ID]; ok {
			continue
		}
		if len(missing) >= 24 {
			break
		}
		missing = append(missing, clustersByID[community.ID])
	}
	if len(missing) > 0 {
		retryNames, _ := ainamer.Name(ctx, missing)
		if len(names) == 0 {
			names = make(map[int]string, len(retryNames))
		}
		for id, label := range retryNames {
			names[id] = label
		}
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
	} else if err != nil && !errors.Is(err, ainamer.ErrNotConfigured) {
		graph.NamingError = err.Error()
	}
}
