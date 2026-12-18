package postgres

import (
	"reflect"
	"testing"
)

// UI tab keys must map to the stored agent statuses so tab counts are
// real: online = published/active (incl. degraded/error), paused =
// disabled, draft = draft.
func TestAgentStatusFilterMapping(t *testing.T) {
	cases := map[string][]string{
		"":       nil,
		"online": {"ready", "idle", "busy", "degraded", "error"},
		"paused": {"disabled"},
		"draft":  {"draft"},
		"ready":  {"ready"},
	}
	for in, want := range cases {
		if got := agentStatusFilter(in); !reflect.DeepEqual(got, want) {
			t.Errorf("agentStatusFilter(%q) = %v, want %v", in, got, want)
		}
	}
}
