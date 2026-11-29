package analyzer

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gonum.org/v1/gonum/graph/community"
	"gonum.org/v1/gonum/graph/simple"
)

const (
	louvainResolution = 1.0
	maxGraphNodes     = 300
	maxGraphEdges     = 2000
)

type parsedFile struct {
	path         string
	languageID   string
	languageName string
	lines        int64
	bytes        int64
	nodes        int64
	errorNodes   int64
	imports      []importRef
	javaPackage  string
	csNamespaces []string
	symbols      []string
}

// Graph is a file-level dependency graph. Edges point from importer to imported file.
type Graph struct {
	Nodes         []GraphNode   `json:"nodes" nullable:"false" doc:"Rendered graph nodes, largest degree first"`
	Edges         []GraphEdge   `json:"edges" nullable:"false" doc:"Rendered import edges"`
	Cycles        []ImportCycle `json:"cycles" nullable:"false" doc:"Largest strongly connected import cycles from the full graph"`
	Communities   []Community   `json:"communities" nullable:"false" doc:"Louvain communities over the full import graph, largest first"`
	Modularity    float64       `json:"modularity" doc:"Modularity Q over the full import graph"`
	Truncated     bool          `json:"truncated" doc:"Whether the rendered graph was capped"`
	TotalNodes    int           `json:"total_nodes" doc:"Parsed files"`
	IsolatedNodes int           `json:"isolated_nodes" doc:"Parsed files with no resolved import edges, omitted from the graph"`
	TotalEdges    int           `json:"total_edges" doc:"Resolved edges before rendering cap"`
	TotalCycles   int           `json:"total_cycles" doc:"Strongly connected groups before the cycle-list cap"`
	NamingSource  string        `json:"naming_source" doc:"ai or heuristic"`
	NamingError   string        `json:"naming_error,omitempty" doc:"AI naming failure, if configured but unsuccessful"`

	communityMembers map[int][]GraphNode
}

// GraphNode is one parsed file in the dependency graph.
type GraphNode struct {
	ID        string   `json:"id" doc:"Stable identifier, the repository-relative path"`
	Path      string   `json:"path"`
	Label     string   `json:"label" doc:"File name for display"`
	Language  string   `json:"language"`
	Lines     int64    `json:"lines"`
	Bytes     int64    `json:"bytes"`
	Nodes     int64    `json:"nodes"`
	InDegree  int      `json:"in_degree"`
	OutDegree int      `json:"out_degree"`
	Degree    int      `json:"degree" doc:"Total import connections in the displayed graph"`
	Community int      `json:"community" doc:"Detected community id"`
	Symbols   []string `json:"symbols" nullable:"false" doc:"Declaration names used for cluster naming"`
}

// GraphEdge is a resolved import relationship.
type GraphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind" doc:"import, require, include, use, source, ..."`
	Weight int    `json:"weight" doc:"Number of import references collapsed into this edge"`
}

// Community is a Louvain cluster with its internal/external coupling.
type Community struct {
	ID            int     `json:"id"`
	Label         string  `json:"label" doc:"Directory-derived label for readability"`
	Size          int     `json:"size"`
	InternalEdges int     `json:"internal_edges" doc:"Edges with both endpoints in this community"`
	ExternalEdges int     `json:"external_edges" doc:"Edges crossing this community boundary"`
	Cohesion      float64 `json:"cohesion" doc:"Internal edges / (internal + external), 0..1"`
	ExamplePath   string  `json:"example_path,omitempty" doc:"Representative file path in the community"`
	NamingSource  string  `json:"naming_source" doc:"ai or heuristic"`
}

type fileIndex struct {
	all           []*parsedFile
	byPath        map[string]*parsedFile
	bySuffix      map[string]*parsedFile
	byBase        map[string][]*parsedFile
	byDir         map[string][]*parsedFile
	byJavaPackage map[string][]*parsedFile
	byCSNamespace map[string][]*parsedFile
	byPyModule    map[string]*parsedFile
	goModule      string
}

func buildGraph(root string, files []*parsedFile) Graph {
	graph := Graph{
		Nodes:       []GraphNode{},
		Edges:       []GraphEdge{},
		Cycles:      []ImportCycle{},
		Communities: []Community{},
		TotalNodes:  len(files),
	}
	if len(files) == 0 {
		return graph
	}

	index := newFileIndex(root, files)
	edgeMap := make(map[string]*GraphEdge)
	for _, from := range files {
		for _, ref := range from.imports {
			targets := resolveImport(from, ref, index)
			for _, to := range targets {
				if to == nil || to.path == from.path {
					continue
				}
				key := from.path + "\x00" + to.path
				if edge, ok := edgeMap[key]; ok {
					edge.Weight++
					continue
				}
				edgeMap[key] = &GraphEdge{
					Source: from.path,
					Target: to.path,
					Kind:   ref.Kind,
					Weight: 1,
				}
			}
		}
	}

	allEdges := make([]GraphEdge, 0, len(edgeMap))
	for _, edge := range edgeMap {
		allEdges = append(allEdges, *edge)
	}
	graph.TotalEdges = len(allEdges)

	degree := make(map[string]int)
	for _, edge := range allEdges {
		degree[edge.Source]++
		degree[edge.Target]++
	}

	type candidate struct {
		file   *parsedFile
		degree int
	}
	connected := make([]candidate, 0, len(files))
	for _, file := range files {
		if degree[file.path] > 0 {
			connected = append(connected, candidate{file: file, degree: degree[file.path]})
		}
	}
	graph.IsolatedNodes = len(files) - len(connected)
	if len(connected) == 0 {
		return graph
	}
	sort.Slice(connected, func(i, j int) bool {
		if connected[i].degree == connected[j].degree {
			return connected[i].file.path < connected[j].file.path
		}
		return connected[i].degree > connected[j].degree
	})

	// Communities and cycles describe the repository, not the rendering
	// sample. Build their input from every connected file and every resolved
	// edge, then cap only the node/edge sets sent to the browser.
	analysisNodes := make([]GraphNode, 0, len(connected))
	for _, candidate := range connected {
		file := candidate.file
		analysisNodes = append(analysisNodes, GraphNode{
			ID:       file.path,
			Path:     file.path,
			Label:    path.Base(file.path),
			Language: file.languageName,
			Lines:    file.lines,
			Bytes:    file.bytes,
			Nodes:    file.nodes,
			Degree:   candidate.degree,
			Symbols:  file.symbols,
		})
	}

	displayOrdered := connected
	truncated := len(displayOrdered) > maxGraphNodes
	if truncated {
		displayOrdered = displayOrdered[:maxGraphNodes]
	}
	selected := make(map[string]bool, len(displayOrdered))
	for _, candidate := range displayOrdered {
		selected[candidate.file.path] = true
	}

	displayEdges := make([]GraphEdge, 0, len(allEdges))
	for _, edge := range allEdges {
		if selected[edge.Source] && selected[edge.Target] {
			displayEdges = append(displayEdges, edge)
		}
	}
	if len(displayEdges) > maxGraphEdges {
		sort.Slice(displayEdges, func(i, j int) bool {
			if displayEdges[i].Weight == displayEdges[j].Weight {
				if displayEdges[i].Source == displayEdges[j].Source {
					return displayEdges[i].Target < displayEdges[j].Target
				}
				return displayEdges[i].Source < displayEdges[j].Source
			}
			return displayEdges[i].Weight > displayEdges[j].Weight
		})
		displayEdges = displayEdges[:maxGraphEdges]
		truncated = true
	}

	inDegree := make(map[string]int)
	outDegree := make(map[string]int)
	for _, edge := range displayEdges {
		outDegree[edge.Source]++
		inDegree[edge.Target]++
	}

	nodes := make([]GraphNode, 0, len(displayOrdered))
	for _, candidate := range displayOrdered {
		file := candidate.file
		nodes = append(nodes, GraphNode{
			ID:        file.path,
			Path:      file.path,
			Label:     path.Base(file.path),
			Language:  file.languageName,
			Lines:     file.lines,
			Bytes:     file.bytes,
			Nodes:     file.nodes,
			InDegree:  inDegree[file.path],
			OutDegree: outDegree[file.path],
			Degree:    inDegree[file.path] + outDegree[file.path],
			Symbols:   file.symbols,
		})
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Degree == nodes[j].Degree {
			return nodes[i].ID < nodes[j].ID
		}
		return nodes[i].Degree > nodes[j].Degree
	})

	communities, assignment, modularity, membership := assignCommunities(analysisNodes, allEdges)
	graph.communityMembers = membership
	for i := range nodes {
		if community, ok := assignment[nodes[i].ID]; ok {
			nodes[i].Community = community
		}
	}

	sort.Slice(displayEdges, func(i, j int) bool {
		if displayEdges[i].Source == displayEdges[j].Source {
			return displayEdges[i].Target < displayEdges[j].Target
		}
		return displayEdges[i].Source < displayEdges[j].Source
	})

	allCycles := detectCycles(analysisNodes, allEdges, 0)
	graph.Nodes = nodes
	graph.Edges = displayEdges
	graph.Cycles = capCycles(allCycles, 50)
	graph.TotalCycles = len(allCycles)
	graph.Communities = communities
	graph.Modularity = modularity
	graph.Truncated = truncated
	return graph
}

func newFileIndex(root string, files []*parsedFile) *fileIndex {
	index := &fileIndex{
		all:           files,
		byPath:        make(map[string]*parsedFile, len(files)),
		bySuffix:      make(map[string]*parsedFile, len(files)),
		byBase:        make(map[string][]*parsedFile),
		byDir:         make(map[string][]*parsedFile),
		byJavaPackage: make(map[string][]*parsedFile),
		byCSNamespace: make(map[string][]*parsedFile),
		byPyModule:    make(map[string]*parsedFile),
		goModule:      readGoModule(root),
	}
	for _, file := range files {
		index.byPath[file.path] = file
		stem := strings.TrimSuffix(file.path, path.Ext(file.path))
		parts := strings.Split(stem, "/")
		for i := range parts {
			suffix := strings.Join(parts[i:], "/")
			if suffix == "" {
				continue
			}
			if existing := index.bySuffix[suffix]; existing == nil || len(file.path) < len(existing.path) {
				index.bySuffix[suffix] = file
			}
		}
		index.byBase[path.Base(file.path)] = append(index.byBase[path.Base(file.path)], file)
		dir := path.Dir(file.path)
		index.byDir[dir] = append(index.byDir[dir], file)

		if file.javaPackage != "" {
			index.byJavaPackage[file.javaPackage] = append(index.byJavaPackage[file.javaPackage], file)
		}
		for _, namespace := range file.csNamespaces {
			index.byCSNamespace[namespace] = append(index.byCSNamespace[namespace], file)
		}
		if file.languageID == "python" {
			module := strings.TrimSuffix(file.path, ".py")
			if path.Base(module) == "__init__" {
				module = path.Dir(module)
			}
			module = strings.ReplaceAll(module, "/", ".")
			if module == "" || module == "." {
				continue
			}
			if _, exists := index.byPyModule[module]; !exists {
				index.byPyModule[module] = file
			}
			if strings.HasPrefix(module, "src.") {
				short := strings.TrimPrefix(module, "src.")
				if _, exists := index.byPyModule[short]; !exists {
					index.byPyModule[short] = file
				}
			}
		}
	}
	return index
}

func readGoModule(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`)
		}
	}
	return ""
}

func resolveImport(from *parsedFile, ref importRef, index *fileIndex) []*parsedFile {
	if ref.Spec == "" {
		return nil
	}
	switch from.languageID {
	case "go":
		return resolveGo(from, ref, index)
	case "javascript", "typescript", "tsx":
		return resolveJS(from, ref, index)
	case "python":
		return resolvePython(from, ref, index)
	case "rust":
		return resolveRust(from, ref, index)
	case "java":
		return resolveJava(ref, index)
	case "csharp":
		return resolveCSharp(ref, index)
	case "c", "cpp":
		return resolvePath(from, ref.Spec, index, nil, []string{"include", "src"})
	case "ruby":
		prefixes := []string(nil)
		if ref.Kind == "require" {
			prefixes = []string{"lib"}
		}
		return resolvePath(from, ref.Spec, index, []string{".rb"}, prefixes)
	case "php", "bash":
		return resolvePath(from, ref.Spec, index, nil, nil)
	}
	return nil
}

func resolveGo(from *parsedFile, ref importRef, index *fileIndex) []*parsedFile {
	spec := ref.Spec
	if index.goModule != "" {
		switch {
		case spec == index.goModule:
			spec = "."
		case strings.HasPrefix(spec, index.goModule+"/"):
			spec = strings.TrimPrefix(spec, index.goModule+"/")
		}
	}
	if !strings.Contains(spec, ".") && !strings.Contains(spec, "/") {
		if _, ok := index.byDir[spec]; !ok {
			return nil
		}
	}

	targets := make([]*parsedFile, 0)
	for _, file := range index.byDir[path.Clean(spec)] {
		if file.languageID == "go" && file.path != from.path {
			targets = append(targets, file)
		}
	}
	return representative(targets)
}

func resolveJS(from *parsedFile, ref importRef, index *fileIndex) []*parsedFile {
	spec := ref.Spec
	relative := strings.HasPrefix(spec, ".")
	aliased := strings.HasPrefix(spec, "@/") || strings.HasPrefix(spec, "~/")

	var base string
	switch {
	case strings.HasPrefix(spec, "@/"):
		base = path.Join("src", spec[2:])
	case strings.HasPrefix(spec, "~/"):
		base = path.Join("src", spec[2:])
	case strings.HasPrefix(spec, "/"):
		base = strings.TrimPrefix(spec, "/")
	case relative:
		base = path.Join(path.Dir(from.path), spec)
	default:
		base = spec
	}

	bases := []string{base}
	if !relative && !aliased {
		bases = append(bases, path.Join("src", base))
	}
	for _, candidate := range bases {
		if file := findJSFile(index, candidate); file != nil {
			return []*parsedFile{file}
		}
	}
	if !relative && !aliased {
		// Path aliases such as Artemis's `app/...` do not include a leading
		// ./ or @/ but still point at a repository-relative suffix.
		if file := index.bySuffix[base]; file != nil {
			return []*parsedFile{file}
		}
	}
	return nil
}

func findJSFile(index *fileIndex, base string) *parsedFile {
	base = path.Clean(base)
	extensions := []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}
	if file := index.byPath[base]; file != nil {
		return file
	}
	if extension := path.Ext(base); extension != "" {
		stem := strings.TrimSuffix(base, extension)
		for _, candidateExtension := range extensions {
			if file := index.byPath[stem+candidateExtension]; file != nil {
				return file
			}
		}
	}
	for _, extension := range extensions {
		if file := index.byPath[base+extension]; file != nil {
			return file
		}
	}
	for _, extension := range extensions {
		if file := index.byPath[path.Join(base, "index"+extension)]; file != nil {
			return file
		}
	}
	return nil
}

func resolvePython(from *parsedFile, ref importRef, index *fileIndex) []*parsedFile {
	spec := ref.Spec
	dots := 0
	for dots < len(spec) && spec[dots] == '.' {
		dots++
	}

	if dots > 0 {
		rest := spec[dots:]
		base := path.Dir(from.path)
		for i := 1; i < dots; i++ {
			base = path.Dir(base)
		}
		if rest == "" {
			if file := index.byPath[path.Join(base, "__init__.py")]; file != nil {
				return []*parsedFile{file}
			}
			return nil
		}
		target := path.Join(base, strings.ReplaceAll(rest, ".", "/"))
		if file := findPythonFile(index, target); file != nil {
			return []*parsedFile{file}
		}
		return nil
	}

	if file := index.byPyModule[spec]; file != nil {
		return []*parsedFile{file}
	}
	target := strings.ReplaceAll(spec, ".", "/")
	for _, prefix := range []string{"", "src/"} {
		if file := findPythonFile(index, path.Join(prefix, target)); file != nil {
			return []*parsedFile{file}
		}
	}
	return nil
}

func findPythonFile(index *fileIndex, base string) *parsedFile {
	if file := index.byPath[base+".py"]; file != nil {
		return file
	}
	if file := index.byPath[path.Join(base, "__init__.py")]; file != nil {
		return file
	}
	return nil
}

func resolveRust(from *parsedFile, ref importRef, index *fileIndex) []*parsedFile {
	fileDir := path.Dir(from.path)
	baseName := strings.TrimSuffix(path.Base(from.path), ".rs")
	moduleDir := fileDir
	if baseName != "lib" && baseName != "main" && baseName != "mod" {
		moduleDir = path.Join(fileDir, baseName)
	}

	if ref.Kind == "mod" {
		for _, base := range []string{moduleDir, fileDir} {
			if file := index.byPath[path.Join(base, ref.Spec+".rs")]; file != nil {
				return []*parsedFile{file}
			}
			if file := index.byPath[path.Join(base, ref.Spec, "mod.rs")]; file != nil {
				return []*parsedFile{file}
			}
		}
		return nil
	}

	spec := ref.Spec
	if strings.HasPrefix(spec, "::") {
		return nil
	}
	var roots []string
	switch {
	case strings.HasPrefix(spec, "crate::"):
		roots = []string{"src"}
		spec = strings.TrimPrefix(spec, "crate::")
	case strings.HasPrefix(spec, "self::"):
		roots = []string{moduleDir}
		spec = strings.TrimPrefix(spec, "self::")
	case strings.HasPrefix(spec, "super::"):
		parent := path.Dir(moduleDir)
		if parent == "." {
			parent = fileDir
		}
		roots = []string{parent}
		spec = strings.TrimPrefix(spec, "super::")
	default:
		roots = []string{"src", fileDir, moduleDir}
	}

	segments := make([]string, 0)
	for _, segment := range strings.Split(spec, "::") {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	for length := len(segments); length >= 1; length-- {
		suffix := path.Join(segments[:length]...)
		for _, root := range roots {
			base := path.Join(root, suffix)
			if file := index.byPath[base+".rs"]; file != nil {
				return []*parsedFile{file}
			}
			if file := index.byPath[path.Join(base, "mod.rs")]; file != nil {
				return []*parsedFile{file}
			}
		}
	}
	return nil
}

func resolveJava(ref importRef, index *fileIndex) []*parsedFile {
	spec := ref.Spec
	if strings.HasSuffix(spec, ".*") {
		namespace := strings.TrimSuffix(spec, ".*")
		return representative(index.byJavaPackage[namespace])
	}
	parts := strings.Split(spec, ".")
	for i := len(parts) - 1; i >= 1; i-- {
		namespace := strings.Join(parts[:i], ".")
		className := parts[i]
		var matches []*parsedFile
		for _, file := range index.byJavaPackage[namespace] {
			if strings.TrimSuffix(path.Base(file.path), ".java") == className {
				matches = append(matches, file)
			}
		}
		if len(matches) > 0 {
			return representative(matches)
		}
	}
	suffix := strings.Join(parts, "/") + ".java"
	return representative(findBySuffix(index, suffix))
}

func resolveCSharp(ref importRef, index *fileIndex) []*parsedFile {
	spec := ref.Spec
	for spec != "" {
		if matches := index.byCSNamespace[spec]; len(matches) > 0 {
			return representative(matches)
		}
		dot := strings.LastIndex(spec, ".")
		if dot < 0 {
			break
		}
		spec = spec[:dot]
	}
	return nil
}

func resolvePath(from *parsedFile, spec string, index *fileIndex, extensions, prefixes []string) []*parsedFile {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil
	}

	candidates := make([]string, 0, 6)
	add := func(value string) {
		value = path.Clean(value)
		if value == "." || value == "" {
			return
		}
		candidates = append(candidates, value)
	}
	add(path.Join(path.Dir(from.path), spec))
	if strings.HasPrefix(spec, "/") {
		add(strings.TrimPrefix(spec, "/"))
	} else {
		add(spec)
	}
	for _, prefix := range prefixes {
		add(path.Join(prefix, strings.TrimPrefix(spec, "/")))
	}

	for _, candidate := range candidates {
		if file := index.byPath[candidate]; file != nil {
			return []*parsedFile{file}
		}
		for _, extension := range extensions {
			if file := index.byPath[candidate+extension]; file != nil {
				return []*parsedFile{file}
			}
			if file := index.byPath[path.Join(candidate, "index"+extension)]; file != nil {
				return []*parsedFile{file}
			}
		}
	}

	base := path.Base(spec)
	for _, file := range index.byBase[base] {
		if file.path == spec || strings.HasSuffix(file.path, "/"+spec) {
			return []*parsedFile{file}
		}
	}
	return nil
}

func findBySuffix(index *fileIndex, suffix string) []*parsedFile {
	matches := make([]*parsedFile, 0)
	for _, file := range index.all {
		if file.path == suffix || strings.HasSuffix(file.path, "/"+suffix) {
			matches = append(matches, file)
		}
	}
	return matches
}

func representative(files []*parsedFile) []*parsedFile {
	if len(files) == 0 {
		return nil
	}
	var best *parsedFile
	bestScore := -1 << 30
	for _, file := range files {
		base := path.Base(file.path)
		score := -strings.Count(file.path, "/")
		if !looksLikeTestFile(base) {
			score += 3
		}
		if extension := path.Ext(base); extension != "" {
			stem := strings.TrimSuffix(base, extension)
			if stem == path.Base(path.Dir(file.path)) {
				score += 2
			}
			switch stem {
			case "index", "mod", "lib", "main":
				score++
			}
		}
		if score > bestScore || (score == bestScore && (best == nil || file.path < best.path)) {
			best = file
			bestScore = score
		}
	}
	return []*parsedFile{best}
}

func looksLikeTestFile(base string) bool {
	return strings.Contains(base, "_test.") ||
		strings.Contains(base, "Test.") ||
		strings.Contains(base, "Tests.") ||
		strings.HasPrefix(base, "test_")
}

func assignCommunities(nodes []GraphNode, edges []GraphEdge) ([]Community, map[string]int, float64, map[int][]GraphNode) {
	if len(nodes) == 0 || len(edges) == 0 {
		return []Community{}, map[string]int{}, 0, map[int][]GraphNode{}
	}

	nodeIndex := make(map[string]int, len(nodes))
	weighted := make(map[[2]int]float64)
	g := simple.NewWeightedUndirectedGraph(0, 0)
	for i, node := range nodes {
		nodeIndex[node.ID] = i
		g.AddNode(simple.Node(int64(i)))
	}
	for _, edge := range edges {
		from, fromOK := nodeIndex[edge.Source]
		to, toOK := nodeIndex[edge.Target]
		if !fromOK || !toOK || from == to {
			continue
		}
		if from > to {
			from, to = to, from
		}
		weighted[[2]int{from, to}] += float64(edge.Weight)
	}
	for pair, weight := range weighted {
		g.SetWeightedEdge(simple.WeightedEdge{
			F: simple.Node(int64(pair[0])),
			T: simple.Node(int64(pair[1])),
			W: weight,
		})
	}

	reduced := community.Modularize(g, louvainResolution, rand.NewPCG(1, 2))
	raw := reduced.Communities()
	modularity := community.Q(g, raw, louvainResolution)

	type group struct {
		label   string
		members []GraphNode
	}
	ordered := make([]group, 0, len(raw))
	for _, rawMembers := range raw {
		members := make([]GraphNode, 0, len(rawMembers))
		for _, member := range rawMembers {
			index := int(member.ID())
			if index >= 0 && index < len(nodes) {
				members = append(members, nodes[index])
			}
		}
		if len(members) == 0 {
			continue
		}
		sort.Slice(members, func(i, j int) bool {
			return members[i].ID < members[j].ID
		})
		ordered = append(ordered, group{label: communityLabel(members), members: members})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if len(ordered[i].members) == len(ordered[j].members) {
			if ordered[i].label == ordered[j].label {
				return ordered[i].members[0].ID < ordered[j].members[0].ID
			}
			return ordered[i].label < ordered[j].label
		}
		return len(ordered[i].members) > len(ordered[j].members)
	})

	assignment := make(map[string]int, len(nodes))
	communities := make([]Community, 0, len(ordered))
	membership := make(map[int][]GraphNode, len(ordered))
	labelCount := make(map[string]int, len(ordered))
	for id, group := range ordered {
		label := group.label
		labelCount[label]++
		if labelCount[label] > 1 {
			label = fmt.Sprintf("%s #%d", label, labelCount[label])
		}
		example := group.members[0].Path
		exampleDegree := -1
		for _, node := range group.members {
			if node.Degree > exampleDegree {
				example = node.Path
				exampleDegree = node.Degree
			}
		}
		communities = append(communities, Community{
			ID:          id,
			Label:       label,
			Size:        len(group.members),
			ExamplePath: example,
		})
		membership[id] = group.members
		for _, node := range group.members {
			assignment[node.ID] = id
		}
	}

	internal := make([]int, len(communities))
	external := make([]int, len(communities))
	for _, edge := range edges {
		from, fromOK := assignment[edge.Source]
		to, toOK := assignment[edge.Target]
		if !fromOK || !toOK {
			continue
		}
		if from == to {
			internal[from]++
			continue
		}
		external[from]++
		external[to]++
	}
	for i := range communities {
		communities[i].InternalEdges = internal[i]
		communities[i].ExternalEdges = external[i]
		total := internal[i] + external[i]
		if total > 0 {
			communities[i].Cohesion = float64(internal[i]) / float64(total)
		}
	}

	return communities, assignment, modularity, membership
}

func communityLabel(members []GraphNode) string {
	var common []string
	for i, member := range members {
		dir := path.Dir(member.Path)
		var segments []string
		if dir != "." {
			segments = strings.Split(dir, "/")
		}
		if i == 0 {
			common = segments
			continue
		}
		limit := len(common)
		if len(segments) < limit {
			limit = len(segments)
		}
		j := 0
		for j < limit && common[j] == segments[j] {
			j++
		}
		common = common[:j]
	}
	if len(common) > 0 && !genericCommunityPath(common) {
		return strings.Join(common, "/")
	}

	counts := make(map[string]int)
	for _, member := range members {
		feature := communityFeature(member.Path)
		if feature != "" {
			counts[feature]++
		}
	}
	type featureCount struct {
		name  string
		count int
	}
	ranked := make([]featureCount, 0, len(counts))
	for name, count := range counts {
		ranked = append(ranked, featureCount{name: name, count: count})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].count == ranked[j].count {
			return ranked[i].name < ranked[j].name
		}
		return ranked[i].count > ranked[j].count
	})
	if len(ranked) == 0 {
		if len(common) > 0 {
			return strings.Join(common, "/")
		}
		return "root"
	}
	if len(ranked) == 1 || ranked[0].count*5 >= len(members)*3 {
		return ranked[0].name
	}
	return ranked[0].name + " + " + ranked[1].name
}

var genericCommunitySegments = map[string]bool{
	"src": true, "main": true, "test": true, "tests": true, "java": true,
	"kotlin": true, "scala": true, "webapp": true, "app": true,
	"resources": true, "lib": true, "libs": true, "packages": true,
	"de": true, "com": true, "org": true, "net": true, "io": true,
	"tum": true, "cit": true, "aet": true, "artemis": true,
}

func genericCommunityPath(segments []string) bool {
	for _, segment := range segments {
		if !genericCommunitySegments[strings.ToLower(segment)] {
			return false
		}
	}
	return true
}

// communityFeature returns the first meaningful path segment after common
// source, language, and package roots. It keeps a large mixed community from
// falling back to a label as unhelpful as "src".
func communityFeature(filePath string) string {
	parts := strings.Split(filePath, "/")
	for _, part := range parts[:max(0, len(parts)-1)] {
		lower := strings.ToLower(part)
		if !genericCommunitySegments[lower] {
			return lower
		}
	}
	return ""
}
