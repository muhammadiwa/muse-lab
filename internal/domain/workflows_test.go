package domain

import "testing"

func TestTopoSortSteps(t *testing.T) {
	steps := []WorkflowStep{
		{StepKey: "c", Position: 1, DependsOn: []string{"b"}},
		{StepKey: "a", Position: 2},
		{StepKey: "b", Position: 3, DependsOn: []string{"a"}},
	}
	ordered, err := TopoSortSteps(steps)
	if err != nil {
		t.Fatalf("topo: %v", err)
	}
	got := ordered[0].StepKey + ordered[1].StepKey + ordered[2].StepKey
	if got != "abc" {
		t.Fatalf("order = %s, want abc", got)
	}

	for name, bad := range map[string][]WorkflowStep{
		"cycle": {
			{StepKey: "a", Position: 1, DependsOn: []string{"b"}},
			{StepKey: "b", Position: 2, DependsOn: []string{"a"}},
		},
		"unknown dep": {{StepKey: "a", Position: 1, DependsOn: []string{"zzz"}}},
		"self dep":    {{StepKey: "a", Position: 1, DependsOn: []string{"a"}}},
		"dup key": {
			{StepKey: "a", Position: 1},
			{StepKey: "a", Position: 2},
		},
		"dup dep": {
			{StepKey: "a", Position: 1},
			{StepKey: "b", Position: 2, DependsOn: []string{"a", "a"}},
		},
	} {
		if _, err := TopoSortSteps(bad); err == nil {
			t.Fatalf("%s: want error", name)
		}
	}
}
