package application

import (
	"strings"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func node(key, typ string, cfg map[string]any) domain.WorkflowNodeDef {
	if cfg == nil {
		cfg = map[string]any{}
	}
	return domain.WorkflowNodeDef{Key: key, Type: typ, Config: cfg}
}

func TestValidateWorkflowDefinition(t *testing.T) {
	linear := domain.WorkflowDefinition{
		Nodes: []domain.WorkflowNodeDef{
			node("start", "start", nil),
			node("step1", "agent_task", map[string]any{"agent_id": "3f6d8a1e-5b2c-4d7e-9a10-1b2c3d4e5f60", "prompt": "kerjakan"}),
			node("end", "end", nil),
		},
		Edges: []domain.WorkflowEdgeDef{
			{Source: "start", Target: "step1"},
			{Source: "step1", Target: "end"},
		},
	}
	if errs := ValidateWorkflowDefinition(linear); len(errs) != 0 {
		t.Fatalf("valid linear rejected: %v", errs)
	}

	diamond := domain.WorkflowDefinition{
		Nodes: []domain.WorkflowNodeDef{
			node("start", "start", nil),
			node("a", "notify", nil),
			node("b", "notify", nil),
			node("end", "end", nil),
		},
		Edges: []domain.WorkflowEdgeDef{
			{Source: "start", Target: "a"},
			{Source: "start", Target: "b"},
			{Source: "a", Target: "end"},
			{Source: "b", Target: "end"},
		},
	}
	if errs := ValidateWorkflowDefinition(diamond); len(errs) != 0 {
		t.Fatalf("valid diamond rejected: %v", errs)
	}

	cases := []struct {
		name string
		def  domain.WorkflowDefinition
		want string
	}{
		{
			"empty",
			domain.WorkflowDefinition{},
			"kosong",
		},
		{
			"two starts",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("s1", "start", nil), node("s2", "start", nil), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "s1", Target: "end"}, {Source: "s2", Target: "end"}},
			},
			"tepat satu node start",
		},
		{
			"no end",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("a", "notify", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "a"}},
			},
			"minimal satu node end",
		},
		{
			"duplicate key",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("start", "notify", nil), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "end"}},
			},
			"duplikat",
		},
		{
			"unknown type",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("x", "teleport", nil), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "x"}, {Source: "x", Target: "end"}},
			},
			"tidak dikenal",
		},
		{
			"dangling edge",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "ghost"}},
			},
			"tidak ada",
		},
		{
			"self loop",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("a", "notify", nil), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "a"}, {Source: "a", Target: "a"}, {Source: "a", Target: "end"}},
			},
			"node yang sama",
		},
		{
			"cycle",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("a", "notify", nil), node("b", "notify", nil), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "a"}, {Source: "a", Target: "b"}, {Source: "b", Target: "a"}, {Source: "b", Target: "end"}},
			},
			"siklus",
		},
		{
			"unreachable",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("orphan", "notify", nil), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "end"}, {Source: "orphan", Target: "end"}},
			},
			"tidak terjangkau",
		},
		{
			"agent_task without agent",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("step1", "agent_task", nil), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "step1"}, {Source: "step1", Target: "end"}},
			},
			"agent_id",
		},
		{
			"delay out of range",
			domain.WorkflowDefinition{
				Nodes: []domain.WorkflowNodeDef{node("start", "start", nil), node("d", "delay", map[string]any{"seconds": float64(-5)}), node("end", "end", nil)},
				Edges: []domain.WorkflowEdgeDef{{Source: "start", Target: "d"}, {Source: "d", Target: "end"}},
			},
			"seconds",
		},
	}
	for _, tc := range cases {
		errs := ValidateWorkflowDefinition(tc.def)
		found := false
		for _, e := range errs {
			if strings.Contains(e.Message, tc.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: errs=%v, want message containing %q", tc.name, errs, tc.want)
		}
	}
}
