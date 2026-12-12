package application

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

const (
	maxWorkflowNodes = 500
	maxWorkflowEdges = 2000
)

// ValidateWorkflowShape checks the minimum structure a draft must have
// to be storable at all: non-empty unique keys, known types, and edges
// referencing real nodes without self-loops or duplicates. Full DAG
// rules run at validate/publish time.
func ValidateWorkflowShape(def domain.WorkflowDefinition) []WorkflowValidationError {
	var errs []WorkflowValidationError
	if len(def.Nodes) > maxWorkflowNodes {
		errs = append(errs, WorkflowValidationError{Message: "jumlah node melebihi batas 500"})
	}
	if len(def.Edges) > maxWorkflowEdges {
		errs = append(errs, WorkflowValidationError{Message: "jumlah edge melebihi batas 2000"})
	}
	keys := make(map[string]bool, len(def.Nodes))
	for _, n := range def.Nodes {
		if n.Key == "" {
			errs = append(errs, WorkflowValidationError{Message: "node tanpa key"})
			continue
		}
		if keys[n.Key] {
			errs = append(errs, WorkflowValidationError{NodeKey: n.Key, Message: "key node duplikat"})
			continue
		}
		keys[n.Key] = true
		if !domain.WorkflowNodeType(n.Type).IsValid() {
			errs = append(errs, WorkflowValidationError{NodeKey: n.Key, Message: "tipe node tidak dikenal: " + n.Type})
		}
	}
	seenEdge := make(map[string]bool, len(def.Edges))
	for _, e := range def.Edges {
		if !keys[e.Source] {
			errs = append(errs, WorkflowValidationError{NodeKey: e.Source, Message: "edge sumber tidak ada"})
			continue
		}
		if !keys[e.Target] {
			errs = append(errs, WorkflowValidationError{NodeKey: e.Target, Message: "edge tujuan tidak ada"})
			continue
		}
		if e.Source == e.Target {
			errs = append(errs, WorkflowValidationError{NodeKey: e.Source, Message: "edge tidak boleh menunjuk ke node yang sama"})
			continue
		}
		k := e.Source + "->" + e.Target
		if seenEdge[k] {
			errs = append(errs, WorkflowValidationError{NodeKey: e.Source, Message: "edge duplikat"})
		}
		seenEdge[k] = true
	}
	return errs
}

// WorkflowValidationError is one DAG rule violation. NodeKey is empty
// for graph-level problems.
type WorkflowValidationError struct {
	NodeKey string `json:"node_key,omitempty"`
	Message string `json:"message"`
}

// ValidateWorkflowDefinition enforces the structural DAG rules that
// must hold before publish (COMPLETE_IMPLEMENTATION_PLAN M6-02,
// acceptance QA-018): exactly one start, at least one end, unique
// keys, known types, required per-type config, edges that reference
// real nodes without self-loops or duplicates, no cycles, and full
// reachability from start to an end.
func ValidateWorkflowDefinition(def domain.WorkflowDefinition) []WorkflowValidationError {
	var errs []WorkflowValidationError
	add := func(key, msg string) {
		errs = append(errs, WorkflowValidationError{NodeKey: key, Message: msg})
	}
	if len(def.Nodes) == 0 {
		return []WorkflowValidationError{{Message: "workflow kosong: butuh minimal node start dan end"}}
	}
	byKey := make(map[string]domain.WorkflowNodeDef, len(def.Nodes))
	starts, ends := 0, 0
	for _, n := range def.Nodes {
		if n.Key == "" {
			add("", "node tanpa key")
			continue
		}
		if _, dup := byKey[n.Key]; dup {
			add(n.Key, "key node duplikat")
			continue
		}
		byKey[n.Key] = n
		typ := domain.WorkflowNodeType(n.Type)
		if !typ.IsValid() {
			add(n.Key, fmt.Sprintf("tipe node tidak dikenal: %s", n.Type))
			continue
		}
		switch typ {
		case domain.WorkflowNodeStart:
			starts++
		case domain.WorkflowNodeEnd:
			ends++
		case domain.WorkflowNodeAgentTask:
			agentID, _ := n.Config["agent_id"].(string)
			if strings.TrimSpace(agentID) == "" {
				add(n.Key, "agent_task wajib memiliki agent_id")
			} else if _, perr := uuid.Parse(strings.TrimSpace(agentID)); perr != nil {
				add(n.Key, "agent_task agent_id harus UUID yang valid")
			}
			if prompt, _ := n.Config["prompt"].(string); strings.TrimSpace(prompt) == "" {
				add(n.Key, "agent_task wajib memiliki prompt")
			}
		case domain.WorkflowNodeMCPTool:
			if toolID, _ := n.Config["tool_id"].(string); strings.TrimSpace(toolID) == "" {
				add(n.Key, "mcp_tool wajib memiliki tool_id")
			}
		case domain.WorkflowNodeDelay:
			if raw, present := n.Config["seconds"]; present {
				if secs, ok := toFloat(raw); !ok || secs < 0 || secs > 86400 {
					add(n.Key, "delay.seconds harus angka antara 0 dan 86400")
				}
			}
		}
	}
	if starts != 1 {
		add("", fmt.Sprintf("workflow harus memiliki tepat satu node start (ditemukan %d)", starts))
	}
	if ends < 1 {
		add("", "workflow butuh minimal satu node end")
	}

	adj := make(map[string][]string, len(byKey))
	radj := make(map[string][]string, len(byKey))
	seenEdge := make(map[string]bool, len(def.Edges))
	for _, e := range def.Edges {
		if _, ok := byKey[e.Source]; !ok {
			add(e.Source, "edge sumber tidak ada")
			continue
		}
		if _, ok := byKey[e.Target]; !ok {
			add(e.Target, "edge tujuan tidak ada")
			continue
		}
		if e.Source == e.Target {
			add(e.Source, "edge tidak boleh menunjuk ke node yang sama")
			continue
		}
		k := e.Source + "->" + e.Target
		if seenEdge[k] {
			add(e.Source, "edge duplikat")
			continue
		}
		seenEdge[k] = true
		adj[e.Source] = append(adj[e.Source], e.Target)
		radj[e.Target] = append(radj[e.Target], e.Source)
	}
	if len(errs) > 0 {
		return errs
	}

	// Cycle check via DFS colors.
	const (
		white = 0
		grey  = 1
		black = 2
	)
	color := make(map[string]int, len(byKey))
	var visit func(key string) bool
	visit = func(key string) bool {
		color[key] = grey
		for _, next := range adj[key] {
			if color[next] == grey {
				return true
			}
			if color[next] == white && visit(next) {
				return true
			}
		}
		color[key] = black
		return false
	}
	for key := range byKey {
		if color[key] == white && visit(key) {
			add("", "graf workflow mengandung siklus")
			return errs
		}
	}

	reachable := bfs(adj, startKey(byKey))
	for key := range byKey {
		if !reachable[key] {
			add(key, "node tidak terjangkau dari start")
		}
	}
	canReachEnd := bfsReverse(radj, endKeys(byKey))
	for key := range byKey {
		if !canReachEnd[key] {
			add(key, "node tidak dapat mencapai end")
		}
	}
	return errs
}

func startKey(byKey map[string]domain.WorkflowNodeDef) string {
	for key, n := range byKey {
		if n.Type == string(domain.WorkflowNodeStart) {
			return key
		}
	}
	return ""
}

func endKeys(byKey map[string]domain.WorkflowNodeDef) []string {
	var out []string
	for key, n := range byKey {
		if n.Type == string(domain.WorkflowNodeEnd) {
			out = append(out, key)
		}
	}
	return out
}

func bfs(adj map[string][]string, from string) map[string]bool {
	seen := map[string]bool{}
	if from == "" {
		return seen
	}
	queue := []string{from}
	seen[from] = true
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, next := range adj[cur] {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return seen
}

func bfsReverse(radj map[string][]string, from []string) map[string]bool {
	seen := map[string]bool{}
	queue := append([]string{}, from...)
	for _, k := range from {
		seen[k] = true
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, prev := range radj[cur] {
			if !seen[prev] {
				seen[prev] = true
				queue = append(queue, prev)
			}
		}
	}
	return seen
}
