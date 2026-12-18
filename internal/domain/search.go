package domain

import (
	"time"

	"github.com/google/uuid"
)

// Conversation search (M8-A). Result types mirror the indexed sources:
// room messages (user text), task runs (agent reply text in
// result_summary), tasks (title/description/prompt), and non-agent
// workflow run steps.
const (
	SearchTypeMessage  = "message"
	SearchTypeRun      = "run"
	SearchTypeTask     = "task"
	SearchTypeWorkflow = "workflow"
)

func SearchTypeValid(t string) bool {
	switch t {
	case "", SearchTypeMessage, SearchTypeRun, SearchTypeTask, SearchTypeWorkflow:
		return true
	}
	return false
}

// SearchHit is one ranked conversation search result. Snippet is plain
// text (HTML-escaped server-side); the UI must render it as text.
type SearchHit struct {
	Type       string // message | run | task | workflow
	ID         uuid.UUID
	Title      string
	Snippet    string
	Score      float64 // normalized ts_rank_cd, 0..1
	CreatedAt  time.Time
	RoomID     *uuid.UUID
	RoomName   string
	TaskID     *uuid.UUID
	TaskTitle  string
	MessageID  *uuid.UUID // parent room message for run hits, when known
	AgentName  string
	WorkflowID *uuid.UUID
	// WorkflowRunID is set for workflow step hits.
	WorkflowRunID *uuid.UUID
	Status        string
}

// ExportRun is one task run inside a conversation export.
type ExportRun struct {
	Run       TaskRun
	AgentName string
}

// ExportMessage is one room message plus the runs it dispatched.
type ExportMessage struct {
	Message     Message
	SenderName  string
	Runs        []ExportRun
	Attachments []RoomFile
}

// RoomExport is the full snapshot the Markdown renderer consumes.
type RoomExport struct {
	Room     Room
	Messages []ExportMessage
	Relays   []RoomRelay
	// RelayNames maps agent ID -> display name for relay lines.
	RelayNames map[uuid.UUID]string
}

// TaskExport is one task with all of its runs.
type TaskExport struct {
	Task     Task
	RoomName string
	Runs     []ExportRun
}

// WorkflowRunExport is one workflow run with its steps.
type WorkflowRunExport struct {
	Run          WorkflowRun
	WorkflowName string
	Steps        []WorkflowRunStep
}
