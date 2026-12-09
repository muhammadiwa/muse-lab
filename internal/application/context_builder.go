package application

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// contextMessage is one message of a task input transcript. A non-empty
// AllowedAgentIDs restricts visibility to those agents (ACL, S304).
type contextMessage struct {
	Role            string   `json:"role"`
	Content         string   `json:"content"`
	AllowedAgentIDs []string `json:"allowed_agent_ids,omitempty"`
}

type builtContext struct {
	SystemPrompt string
	UserPrompt   string
	Snapshot     map[string]any
}

// policyInt reads an integer policy value tolerating JSON number shapes.
func policyInt(policy map[string]any, key string, def int) int {
	if policy == nil {
		return def
	}
	switch v := policy[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		n, err := v.Int64()
		if err == nil {
			return int(n)
		}
	}
	return def
}

func parseContextMessages(input map[string]any) []contextMessage {
	raw, ok := input["messages"]
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var msgs []contextMessage
	if err := json.Unmarshal(b, &msgs); err != nil {
		return nil
	}
	return msgs
}

func parseFileRefs(input map[string]any) []string {
	raw, ok := input["files"]
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(b, &items); err != nil {
		return nil
	}
	refs := make([]string, 0, len(items))
	for _, item := range items {
		var s string
		if err := json.Unmarshal(item, &s); err == nil && s != "" {
			refs = append(refs, s)
			continue
		}
		var obj struct {
			Ref string `json:"ref"`
		}
		if err := json.Unmarshal(item, &obj); err == nil && obj.Ref != "" {
			refs = append(refs, obj.Ref)
		}
	}
	return refs
}

func messageVisible(m contextMessage, agentID uuid.UUID) bool {
	if len(m.AllowedAgentIDs) == 0 {
		return true
	}
	needle := agentID.String()
	for _, id := range m.AllowedAgentIDs {
		if id == needle {
			return true
		}
	}
	return false
}

// buildContext assembles the provider prompt from task input under the
// version's context policy (S304): ACL-filtered messages, truncation to
// the last max_messages, file reference cap, and an audit snapshot whose
// config_hash is the frozen version hash.
func buildContext(version *domain.AgentVersion, agentID uuid.UUID, input map[string]any, skillRefs []string) builtContext {
	maxMessages := policyInt(version.ContextPolicy, "max_messages", 30)
	maxFiles := policyInt(version.ContextPolicy, "max_files", 10)
	if maxMessages < 0 {
		maxMessages = 0
	}
	if maxFiles < 0 {
		maxFiles = 0
	}

	visible := make([]contextMessage, 0)
	excludedACL := 0
	for _, m := range parseContextMessages(input) {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		if !messageVisible(m, agentID) {
			excludedACL++
			continue
		}
		visible = append(visible, m)
	}
	droppedBudget := 0
	if len(visible) > maxMessages {
		droppedBudget = len(visible) - maxMessages
		visible = visible[len(visible)-maxMessages:]
	}

	files := parseFileRefs(input)
	droppedFiles := 0
	if len(files) > maxFiles {
		droppedFiles = len(files) - maxFiles
		files = files[:maxFiles]
	}

	prompt := ""
	if s, ok := input["prompt"].(string); ok {
		prompt = strings.TrimSpace(s)
	}
	var sections []string
	if len(visible) > 0 {
		lines := make([]string, 0, len(visible))
		for _, m := range visible {
			role := strings.TrimSpace(m.Role)
			if role == "" {
				role = "user"
			}
			lines = append(lines, role+": "+strings.TrimSpace(m.Content))
		}
		sections = append(sections, strings.Join(lines, "\n"))
	}
	if prompt != "" {
		sections = append(sections, prompt)
	}
	if len(files) > 0 {
		lines := make([]string, 0, len(files))
		for _, f := range files {
			lines = append(lines, "- "+f)
		}
		sections = append(sections, "Files:\n"+strings.Join(lines, "\n"))
	}

	snapshot := map[string]any{
		"config_hash":             version.ConfigHash,
		"agent_version_id":        version.ID.String(),
		"max_messages":            maxMessages,
		"max_files":               maxFiles,
		"messages_included":       len(visible),
		"messages_excluded_acl":   excludedACL,
		"messages_dropped_budget": droppedBudget,
		"files_included":          len(files),
		"files_dropped":           droppedFiles,
		"skills":                  skillRefs,
	}
	return builtContext{
		SystemPrompt: version.SystemInstruction,
		UserPrompt:   strings.Join(sections, "\n\n"),
		Snapshot:     snapshot,
	}
}
