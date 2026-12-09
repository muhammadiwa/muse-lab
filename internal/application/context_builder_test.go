package application

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func TestBuildContextACLAndBudget(t *testing.T) {
	agentID := uuid.New()
	otherID := uuid.New()
	version := &domain.AgentVersion{
		ID:                uuid.New(),
		PersonaName:       "Ctx Persona",
		SystemInstruction: "sys-instruction",
		ProviderKey:       "mock",
		ContextPolicy:     map[string]any{"max_messages": float64(2), "max_files": float64(1)},
	}
	version.ConfigHash = version.ComputeConfigHash()

	input := map[string]any{
		"prompt": "ringkas sekarang",
		"messages": []any{
			map[string]any{"role": "user", "content": "pesan rahasia", "allowed_agent_ids": []any{otherID.String()}},
			map[string]any{"role": "user", "content": "satu"},
			map[string]any{"role": "assistant", "content": "dua"},
			map[string]any{"role": "user", "content": "tiga"},
		},
		"files": []any{"file-a", "file-b", "file-c"},
	}
	built := buildContext(version, agentID, input, []string{"skill-x"})

	if built.SystemPrompt != "sys-instruction" {
		t.Fatalf("system = %q, want sys-instruction", built.SystemPrompt)
	}
	if strings.Contains(built.UserPrompt, "pesan rahasia") {
		t.Fatalf("prompt leaked ACL-restricted message: %q", built.UserPrompt)
	}
	if strings.Contains(built.UserPrompt, "user: satu") {
		t.Fatalf("prompt kept over-budget oldest message: %q", built.UserPrompt)
	}
	for _, want := range []string{"assistant: dua", "user: tiga", "ringkas sekarang", "- file-a"} {
		if !strings.Contains(built.UserPrompt, want) {
			t.Fatalf("prompt missing %q: %q", want, built.UserPrompt)
		}
	}
	if strings.Contains(built.UserPrompt, "file-b") {
		t.Fatalf("prompt exceeded max_files: %q", built.UserPrompt)
	}
	snap := built.Snapshot
	if snap["config_hash"] != version.ConfigHash {
		t.Fatalf("snapshot config_hash = %v, want version hash", snap["config_hash"])
	}
	if snap["messages_included"] != 2 || snap["messages_excluded_acl"] != 1 || snap["messages_dropped_budget"] != 1 {
		t.Fatalf("snapshot messages = %+v, want included=2 excluded=1 dropped=1", snap)
	}
	if snap["files_included"] != 1 || snap["files_dropped"] != 2 {
		t.Fatalf("snapshot files = %+v, want included=1 dropped=2", snap)
	}
	if refs, ok := snap["skills"].([]string); !ok || len(refs) != 1 || refs[0] != "skill-x" {
		t.Fatalf("snapshot skills = %v, want [skill-x]", snap["skills"])
	}
}

func TestBuildContextDefaults(t *testing.T) {
	version := &domain.AgentVersion{
		ID:                uuid.New(),
		SystemInstruction: "sys",
	}
	built := buildContext(version, uuid.New(), map[string]any{"prompt": "halo"}, nil)
	if built.UserPrompt != "halo" {
		t.Fatalf("prompt = %q, want halo", built.UserPrompt)
	}
	if built.Snapshot["max_messages"] != 30 || built.Snapshot["max_files"] != 10 {
		t.Fatalf("defaults = %+v, want max_messages=30 max_files=10", built.Snapshot)
	}
}

func TestBuildContextAllowedAgentSeesOwnMessage(t *testing.T) {
	agentID := uuid.New()
	version := &domain.AgentVersion{ID: uuid.New(), SystemInstruction: "sys"}
	input := map[string]any{
		"messages": []any{
			map[string]any{"role": "user", "content": "untukmu", "allowed_agent_ids": []any{agentID.String()}},
		},
	}
	built := buildContext(version, agentID, input, nil)
	if !strings.Contains(built.UserPrompt, "untukmu") {
		t.Fatalf("prompt = %q, want allowed message included", built.UserPrompt)
	}
	if built.Snapshot["messages_excluded_acl"] != 0 {
		t.Fatalf("excluded = %v, want 0", built.Snapshot["messages_excluded_acl"])
	}
}
