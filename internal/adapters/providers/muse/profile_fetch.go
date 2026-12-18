package muse

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type fetchedProfile struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// FetchProfile reads the agent profile name rendered by muse.ai in a
// headless browser (the data only exists in the Noise-fed client state; no
// REST/RSC/tRPC endpoint exposes it). Best-effort: any failure returns an
// empty profile and never fails the health check. Skipped entirely for
// non-production base URLs (tests) and when MUSE_PROFILE_FETCH=off.
func (a *Adapter) FetchProfile(ctx context.Context, cookie string) fetchedProfile {
	if a.baseURL != defaultBaseURL || cookie == "" || os.Getenv("MUSE_PROFILE_FETCH") == "off" {
		return fetchedProfile{}
	}
	// M8-C: the headless browser is account traffic too. With a proxy
	// configured it launches through that proxy; if the egress cannot
	// be resolved the fetch is skipped entirely — never direct.
	resolved, err := resolvedEgress(ctx)
	if err != nil {
		slog.Debug("muse profile: egress tidak dapat dipakai, fetch dilewati", "err", err)
		return fetchedProfile{}
	}
	stdin := cookie
	if resolved.IsProxy() {
		payload := map[string]any{
			"cookie": cookie,
			"proxy": map[string]any{
				"server":   fmt.Sprintf("%s://%s", resolved.Scheme, resolved.Addr()),
				"username": resolved.Username,
				"password": resolved.Password,
			},
		}
		raw, merr := json.Marshal(payload)
		if merr != nil {
			return fetchedProfile{}
		}
		stdin = string(raw)
	}
	script := profileScriptPath()
	if script == "" {
		return fetchedProfile{}
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		slog.Debug("muse profile: node not found", "err", err)
		return fetchedProfile{}
	}
	runCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, nodePath, script)
	cmd.Dir = filepath.Dir(script)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		slog.Debug("muse profile fetch failed", "err", err, "stderr", truncateStr(stderr.String(), 400))
		return fetchedProfile{}
	}
	line := lastNonEmptyLine(stdout.String())
	if line == "" {
		return fetchedProfile{}
	}
	var prof fetchedProfile
	if err := json.Unmarshal([]byte(line), &prof); err != nil {
		slog.Debug("muse profile parse failed", "err", err)
		return fetchedProfile{}
	}
	return prof
}

func profileScriptPath() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	// file is internal/adapters/providers/muse/profile_fetch.go; repo root is
	// four directories above the package directory.
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", ".."))
	script := filepath.Join(root, "apps", "web", "profile-fetch.mjs")
	if _, err := os.Stat(script); err != nil {
		return ""
	}
	return script
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return strings.TrimSpace(lines[i])
		}
	}
	return ""
}

func truncateStr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
