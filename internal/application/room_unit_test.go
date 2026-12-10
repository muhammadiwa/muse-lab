package application

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func TestSanitizeResultTextRedactsSecretLines(t *testing.T) {
	in := "hasil normal\napi_key=rahasia123\nbaris lain aman\npassword: hunter2"
	out := sanitizeResultText(in)
	lines := strings.Split(out, "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d (%q), want 4", len(lines), out)
	}
	if lines[0] != "hasil normal" || lines[2] != "baris lain aman" {
		t.Fatalf("safe lines altered: %q", out)
	}
	if lines[1] != "[baris diredaksi]" || lines[3] != "[baris diredaksi]" {
		t.Fatalf("secret lines not redacted: %q", out)
	}
	if strings.Contains(out, "rahasia123") || strings.Contains(out, "hunter2") {
		t.Fatalf("secret material leaked: %q", out)
	}
}

func TestSanitizeResultTextTruncates(t *testing.T) {
	out := sanitizeResultText(strings.Repeat("a", 9000))
	if len([]rune(out)) != 4000 {
		t.Fatalf("runes = %d, want 4000", len([]rune(out)))
	}
}

func TestContainsSecretPayload(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want bool
	}{
		{"clean", map[string]any{"body": "halo dunia"}, false},
		{"secret key", map[string]any{"api_key": "abc"}, true},
		{"nested secret", map[string]any{"a": map[string]any{"token": "x"}}, true},
		{"secret string value", map[string]any{"body": "password=hunter2"}, true},
		{"bearer string", map[string]any{"body": "Bearer abc123"}, true},
		{"empty secret value", map[string]any{"token": ""}, false},
		{"plain mention", map[string]any{"body": "token gesture selesai"}, false},
	}
	for _, tc := range cases {
		if got := containsSecretPayload(tc.in); got != tc.want {
			t.Errorf("%s: containsSecretPayload(%v) = %v, want %v", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestParseMentions(t *testing.T) {
	got := parseMentions("@ep06alpha halo @team dan @ep06alpha lagi, email a@b.com juga")
	want := []string{"ep06alpha", "team", "b.com"}
	if len(got) != len(want) {
		t.Fatalf("parseMentions = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("mention[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if got := parseMentions("tanpa mention sama sekali"); len(got) != 0 {
		t.Errorf("no-mention parse = %v, want empty", got)
	}
}

func TestRoomCursorCodec(t *testing.T) {
	at := time.Date(2026, 12, 9, 10, 30, 0, 123456789, time.UTC)
	id := uuid.New()
	enc := encodeRoomCursor(at, id)
	gotAt, gotID, err := decodeRoomCursor(enc)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !gotAt.Equal(at) || *gotID != id {
		t.Fatalf("round trip = (%v, %v), want (%v, %v)", gotAt, gotID, at, id)
	}
	if _, _, err := decodeRoomCursor("!!!bukan-base64!!!"); err == nil {
		t.Error("garbage cursor decoded without error")
	}
	if _, _, err := decodeRoomCursor("aGVsbG8"); err == nil {
		t.Error("cursor without separator decoded without error")
	}
}

func TestResolveDispatchMode(t *testing.T) {
	cases := []struct {
		raw    string
		target int
		want   domain.ExecutionMode
	}{
		{"", 0, domain.ExecSingle},
		{"", 1, domain.ExecSingle},
		{"", 3, domain.ExecParallel},
		{"parallel", 1, domain.ExecParallel},
		{"sequential_review", 2, domain.ExecSequentialReview},
		{"a2a_relay", 1, domain.ExecA2ARelay},
	}
	for _, tc := range cases {
		got, err := resolveDispatchMode(tc.raw, tc.target)
		if err != nil || got != tc.want {
			t.Errorf("resolveDispatchMode(%q, %d) = %v, %v; want %v", tc.raw, tc.target, got, err, tc.want)
		}
	}
	if _, err := resolveDispatchMode("bogus_mode", 2); err == nil {
		t.Error("invalid mode accepted")
	}
}

func TestParentOutcomeNoteSanitizes(t *testing.T) {
	secret := "SECRET-DoNotLeak-42"
	run := &domain.TaskRun{Status: domain.RunSucceeded}
	sum := "normal line\ntoken=" + secret
	run.ResultSummary = &sum
	note := parentOutcomeNote(run)
	if strings.Contains(note, secret) {
		t.Fatalf("parent outcome note leaked secret: %q", note)
	}
	if !strings.Contains(note, "normal line") || !strings.Contains(note, "[baris diredaksi]") {
		t.Fatalf("note = %q, want safe line kept and secret line redacted", note)
	}
}

func TestMemberRoleRankOrdering(t *testing.T) {
	if !(domain.MemberRoleRank("owner") > domain.MemberRoleRank("lead") &&
		domain.MemberRoleRank("lead") > domain.MemberRoleRank("member") &&
		domain.MemberRoleRank("member") > domain.MemberRoleRank("viewer")) {
		t.Error("role ranks not strictly ordered owner>lead>member>viewer")
	}
	for _, role := range []string{"owner", "lead", "member", "viewer"} {
		if !domain.IsValidMemberRole(role) {
			t.Errorf("%q should be valid", role)
		}
	}
	if domain.IsValidMemberRole("superadmin") {
		t.Error("superadmin should be invalid")
	}
}

func pctPtr(v float64) *float64 { return &v }

func TestPickAutoChannelCandidate(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	cases := []struct {
		name string
		cans []autoChannelCandidate
		want *uuid.UUID
	}{
		{"lowest usage wins", []autoChannelCandidate{
			{AgentID: a, Order: 0, PercentUsed: pctPtr(80)},
			{AgentID: b, Order: 1, PercentUsed: pctPtr(10)},
		}, &b},
		{"exhausted skipped", []autoChannelCandidate{
			{AgentID: a, Order: 0, PercentUsed: pctPtr(100)},
			{AgentID: b, Order: 1, PercentUsed: pctPtr(95)},
		}, &b},
		{"unknown neutral loses to known low", []autoChannelCandidate{
			{AgentID: a, Order: 0},
			{AgentID: b, Order: 1, PercentUsed: pctPtr(10)},
		}, &b},
		{"unknown beats exhausted", []autoChannelCandidate{
			{AgentID: a, Order: 0, PercentUsed: pctPtr(120)},
			{AgentID: b, Order: 1},
		}, &b},
		{"tie breaks by member order", []autoChannelCandidate{
			{AgentID: b, Order: 2, PercentUsed: pctPtr(30)},
			{AgentID: a, Order: 1, PercentUsed: pctPtr(30)},
		}, &a},
		{"all exhausted yields nil", []autoChannelCandidate{
			{AgentID: a, Order: 0, PercentUsed: pctPtr(100)},
			{AgentID: b, Order: 1, PercentUsed: pctPtr(150)},
		}, nil},
		{"empty yields nil", nil, nil},
		{"third candidate considered", []autoChannelCandidate{
			{AgentID: a, Order: 0, PercentUsed: pctPtr(60)},
			{AgentID: b, Order: 1, PercentUsed: pctPtr(70)},
			{AgentID: c, Order: 2, PercentUsed: pctPtr(5)},
		}, &c},
	}
	for _, tc := range cases {
		got := pickAutoChannelCandidate(tc.cans)
		if (got == nil) != (tc.want == nil) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
			continue
		}
		if got != nil && *got != *tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, *got, *tc.want)
		}
	}
}

func TestEnabledRoomSharedSkills(t *testing.T) {
	settings := map[string]any{
		"shared_skills": []any{
			map[string]any{"name": "Aktif", "content": "isi aktif", "enabled": true},
			map[string]any{"name": "Mati", "content": "isi mati", "enabled": false},
			map[string]any{"name": "", "content": "tanpa nama"},
			map[string]any{"name": "Tanpa Isi", "content": "  "},
			map[string]any{"name": "DefaultAktif", "content": "isi default"},
			"bukan map",
		},
	}
	out := enabledRoomSharedSkills(settings)
	if len(out) != 2 {
		t.Fatalf("enabled skills = %d (%v), want 2", len(out), out)
	}
	long := enabledRoomSharedSkills(map[string]any{
		"shared_skills": []any{map[string]any{"name": "Panjang", "content": strings.Repeat("x", maxSharedSkillRunes+10)}},
	})
	first := long[0].(map[string]any)
	if got := len([]rune(first["content"].(string))); got != maxSharedSkillRunes {
		t.Fatalf("content runes = %d, want cap %d", got, maxSharedSkillRunes)
	}
	if enabledRoomSharedSkills(map[string]any{}) != nil {
		t.Fatal("absent shared_skills should yield nil")
	}
}
