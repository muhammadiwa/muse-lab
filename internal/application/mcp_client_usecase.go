package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// ErrMCPClientUnavailable means no external MCP client is wired; probe,
// discovery, and test execution cannot run.
var ErrMCPClientUnavailable = errors.New("mcp_client_unavailable")

// ErrTestConfirmationRequired means a high/critical test call needs the
// explicit confirm flag from the UI.
var ErrTestConfirmationRequired = errors.New("approval_required")

// ErrMCPConfig means the stored server configuration itself is invalid
// (endpoint, userinfo, revoked secret, allowed_hosts mismatch). The
// controller maps it to a generic 422 without echoing stored values.
var ErrMCPConfig = errors.New("mcp_config_error")

const maxServerTimeoutMs = 300000

func validateTimeoutMs(ms int) error {
	if ms < 0 || ms > maxServerTimeoutMs {
		return domain.ErrInvalidInput
	}
	return nil
}

// validateEndpoint rejects endpoints that fail to parse, lack an
// http/https host, or embed userinfo credentials. An empty endpoint is
// allowed for draft servers (probe/discovery fail later as config).
func validateEndpoint(ep string) error {
	t := strings.TrimSpace(ep)
	if t == "" {
		return nil
	}
	u, err := url.Parse(t)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return domain.ErrInvalidInput
	}
	return nil
}

var reservedAuthHeaders = map[string]bool{
	"host": true, "content-length": true, "transfer-encoding": true,
	"connection": true, "mcp-session-id": true,
}

func validHeaderToken(h string) bool {
	if len(h) == 0 || len(h) > 128 {
		return false
	}
	for _, r := range h {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		default:
			if !strings.ContainsRune("!#$%&'*+-.^_`|~", r) {
				return false
			}
		}
	}
	return true
}

func validateAuthSettings(mode, header string) error {
	if strings.TrimSpace(mode) != "" && normalizeAuthMode(mode) == "" {
		return domain.ErrInvalidInput
	}
	h := strings.TrimSpace(header)
	if h != "" {
		if !validHeaderToken(h) || reservedAuthHeaders[strings.ToLower(h)] {
			return domain.ErrInvalidInput
		}
	}
	return nil
}

func validateAllowedHostEntry(entry string) (string, error) {
	e := strings.ToLower(strings.TrimSpace(entry))
	if e == "" || strings.Contains(e, "://") || strings.ContainsAny(e, "/\\@* \t\r\n") {
		return "", domain.ErrInvalidInput
	}
	host := e
	if strings.Count(e, ":") == 1 {
		h, port, _ := strings.Cut(e, ":")
		if h == "" || port == "" {
			return "", domain.ErrInvalidInput
		}
		for _, r := range port {
			if r < '0' || r > '9' {
				return "", domain.ErrInvalidInput
			}
		}
		host = h
	} else if strings.Contains(e, ":") {
		return "", domain.ErrInvalidInput
	}
	labels := strings.Split(strings.TrimPrefix(host, "."), ".")
	for _, label := range labels {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", domain.ErrInvalidInput
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return "", domain.ErrInvalidInput
			}
		}
	}
	return e, nil
}

func normalizeAllowedHosts(v any) ([]any, error) {
	var raw []string
	switch list := v.(type) {
	case nil:
		return nil, nil
	case []string:
		raw = list
	case []any:
		for _, item := range list {
			s, ok := item.(string)
			if !ok {
				return nil, domain.ErrInvalidInput
			}
			raw = append(raw, s)
		}
	default:
		return nil, domain.ErrInvalidInput
	}
	out := make([]any, 0, len(raw))
	for _, s := range raw {
		n, err := validateAllowedHostEntry(s)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

const (
	authModeBearer       = "bearer"
	authModeCustomHeader = "custom_header"
	authModeNone         = "none"
	defaultAuthHeader    = "X-Api-Key"
)

func normalizeAuthMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case authModeBearer, "bearer_token":
		return authModeBearer
	case authModeCustomHeader, "custom":
		return authModeCustomHeader
	case authModeNone:
		return authModeNone
	}
	return ""
}

// egressPolicyKeys is the allowlist of egress_policy keys the server
// reads back. Anything else a caller submits is dropped at the
// boundary so secret-shaped values can never persist verbatim in the
// policy JSONB or echo through the response DTO.
var egressPolicyKeys = map[string]bool{
	"allowed_hosts": true,
	"allow_local":   true,
	"auth_mode":     true,
	"auth_header":   true,
}

// endpointHasUserinfo reports whether an endpoint URL embeds
// credentials (scheme://user:pass@host). Such endpoints are rejected
// at the boundary so credentials never persist or echo back.
func endpointHasUserinfo(ep string) bool {
	u, err := url.Parse(strings.TrimSpace(ep))
	if err != nil || u == nil {
		return false
	}
	return u.User != nil
}

func sanitizeEgressPolicy(in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range in {
		if !egressPolicyKeys[k] {
			continue
		}
		if k == "allowed_hosts" {
			hosts, err := normalizeAllowedHosts(v)
			if err != nil {
				return nil, err
			}
			out[k] = hosts
			continue
		}
		if k == "allow_local" {
			b, ok := v.(bool)
			if !ok {
				return nil, domain.ErrInvalidInput
			}
			out[k] = b
			continue
		}
		out[k] = v
	}
	return out, nil
}

// applyAuthEgress writes auth_mode/auth_header into the egress policy map.
// Empty mode/header leave existing keys untouched.
func applyAuthEgress(egress map[string]any, mode, header string) {
	m := normalizeAuthMode(mode)
	if m == "" && strings.TrimSpace(header) == "" {
		return
	}
	if m == authModeNone {
		// Stored explicitly: deleting the key would fall back to
		// the bearer default in mcpTargetFor and silently send the
		// stored secret anyway.
		egress["auth_mode"] = authModeNone
		delete(egress, "auth_header")
		return
	}
	if m != "" {
		egress["auth_mode"] = m
	}
	if strings.TrimSpace(header) != "" {
		egress["auth_header"] = strings.TrimSpace(header)
	}
}

func (u *RuntimeUseCase) createMCPServerSecret(ctx context.Context, ws, userID, serverID uuid.UUID, secret string) (uuid.UUID, error) {
	ciphertext, wrapped, err := u.vault.Encrypt([]byte(secret))
	if err != nil {
		return uuid.Nil, err
	}
	ref := &domain.SecretRef{
		ID:                  uuid.New(),
		WorkspaceID:         ws,
		Provider:            "mcp",
		VaultKey:            "mcp-servers/" + serverID.String(),
		SecretType:          "mcp_credential",
		EncryptedCiphertext: ciphertext,
		WrappedDataKey:      wrapped,
		KekFingerprint:      u.vault.Fingerprint(),
		MaskedHint:          maskHint(secret),
		CreatedBy:           &userID,
	}
	if err := u.secrets.CreateSecretRef(ctx, ref); err != nil {
		return uuid.Nil, err
	}
	return ref.ID, nil
}

// rotateMCPServerSecret stores a new credential: updates the existing
// ref when present, otherwise creates one and links it to the server.
func (u *RuntimeUseCase) rotateMCPServerSecret(ctx context.Context, srv *domain.MCPServer, secret string) error {
	ciphertext, wrapped, err := u.vault.Encrypt([]byte(secret))
	if err != nil {
		return err
	}
	if srv.SecretRefID != nil {
		return u.secrets.UpdateSecretValue(ctx, *srv.SecretRefID, ciphertext, wrapped, u.vault.Fingerprint(), maskHint(secret))
	}
	createdBy := uuid.Nil
	if srv.CreatedBy != nil {
		createdBy = *srv.CreatedBy
	}
	refID, err := u.createMCPServerSecretWithMeta(ctx, srv.WorkspaceID, createdBy, srv.ID, secret, ciphertext, wrapped)
	if err != nil {
		return err
	}
	return u.tools.SetMCPServerSecretRef(ctx, srv.WorkspaceID, srv.ID, &refID)
}

func (u *RuntimeUseCase) createMCPServerSecretWithMeta(ctx context.Context, ws, userID, serverID uuid.UUID, secret string, ciphertext, wrapped []byte) (uuid.UUID, error) {
	ref := &domain.SecretRef{
		ID:                  uuid.New(),
		WorkspaceID:         ws,
		Provider:            "mcp",
		VaultKey:            "mcp-servers/" + serverID.String(),
		SecretType:          "mcp_credential",
		EncryptedCiphertext: ciphertext,
		WrappedDataKey:      wrapped,
		KekFingerprint:      u.vault.Fingerprint(),
		MaskedHint:          maskHint(secret),
		CreatedBy:           &userID,
	}
	if err := u.secrets.CreateSecretRef(ctx, ref); err != nil {
		return uuid.Nil, err
	}
	return ref.ID, nil
}

// RotateMCPServerSecret replaces the server credential and/or auth
// settings. An empty secret with auth settings present changes only
// the auth egress (vault auth-only change).
func (u *RuntimeUseCase) RotateMCPServerSecret(ctx context.Context, ws, userID, serverID uuid.UUID, secret, authMode, authHeader string) (*domain.MCPServer, error) {
	if err := validateAuthSettings(authMode, authHeader); err != nil {
		return nil, err
	}
	secretEmpty := strings.TrimSpace(secret) == ""
	if secretEmpty && strings.TrimSpace(authMode) == "" && strings.TrimSpace(authHeader) == "" {
		return nil, domain.ErrInvalidInput
	}
	srv, err := u.tools.GetMCPServer(ctx, ws, serverID)
	if err != nil {
		return nil, err
	}
	if srv.ArchivedAt != nil {
		return nil, domain.ErrNotFound
	}
	if !secretEmpty {
		if u.vault == nil || u.secrets == nil {
			return nil, domain.ErrInvalidInput
		}
		if serr := u.rotateMCPServerSecret(ctx, srv, secret); serr != nil {
			return nil, serr
		}
	}
	egress := map[string]any{}
	for k, v := range srv.EgressPolicy {
		egress[k] = v
	}
	applyAuthEgress(egress, authMode, authHeader)
	if !secretEmpty && authMode == "" && authHeader == "" {
		if _, hasMode := egress["auth_mode"]; !hasMode {
			egress["auth_mode"] = authModeBearer
		}
	}
	clean, serr := sanitizeEgressPolicy(egress)
	if serr != nil {
		return nil, serr
	}
	if err := u.tools.UpdateMCPServer(ctx, ws, serverID, nil, nil, nil, nil, nil, clean); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &ws, ActorType: "user", ActorID: userID.String(),
		Action: "mcp_server.secret_rotated", ResourceType: "mcp_server", ResourceID: serverID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx),
	})
	return u.tools.GetMCPServer(ctx, ws, serverID)
}

// mcpTargetFor builds the client target for one server, decrypting its
// credential into auth headers when configured.
func (u *RuntimeUseCase) mcpTargetFor(ctx context.Context, srv *domain.MCPServer) (ports.MCPTarget, error) {
	if srv.Endpoint == nil || strings.TrimSpace(*srv.Endpoint) == "" {
		return ports.MCPTarget{}, fmt.Errorf("%w: endpoint kosong", ErrMCPConfig)
	}
	if endpointHasUserinfo(*srv.Endpoint) {
		return ports.MCPTarget{}, fmt.Errorf("%w: endpoint mengandung kredensial userinfo", ErrMCPConfig)
	}
	target := ports.MCPTarget{
		Endpoint:  *srv.Endpoint,
		Transport: string(srv.Transport),
		TimeoutMs: srv.TimeoutMs,
	}
	if v, ok := srv.EgressPolicy["allow_local"].(bool); ok && v {
		target.AllowPrivate = true
	}
	if srv.SecretRefID == nil {
		return target, nil
	}
	if u.vault == nil || u.secrets == nil {
		return ports.MCPTarget{}, fmt.Errorf("%w: secret vault tidak tersedia", ErrMCPConfig)
	}
	ref, err := u.secrets.GetSecretRef(ctx, *srv.SecretRefID)
	if err != nil {
		return ports.MCPTarget{}, err
	}
	if ref.RevokedAt != nil {
		return ports.MCPTarget{}, fmt.Errorf("%w: secret server telah dicabut", ErrMCPConfig)
	}
	plain, err := u.vault.Decrypt(ref.EncryptedCiphertext, ref.WrappedDataKey)
	if err != nil {
		return ports.MCPTarget{}, fmt.Errorf("%w: secret tidak dapat dibuka", ErrMCPConfig)
	}
	mode := authModeBearer
	if v, ok := srv.EgressPolicy["auth_mode"].(string); ok && v != "" {
		mode = v
	}
	target.Headers = map[string]string{}
	switch normalizeAuthMode(mode) {
	case authModeNone:
		// No auth header even though a secret is stored.
	case authModeCustomHeader:
		header := defaultAuthHeader
		if v, ok := srv.EgressPolicy["auth_header"].(string); ok && strings.TrimSpace(v) != "" {
			header = strings.TrimSpace(v)
		}
		target.Headers[header] = string(plain)
	case authModeBearer:
		target.Headers["Authorization"] = "Bearer " + string(plain)
	default:
		return ports.MCPTarget{}, fmt.Errorf("%w: auth_mode tidak dikenal", ErrMCPConfig)
	}
	return target, nil
}

func truncateProbeError(err error) string {
	msg := strings.TrimSpace(err.Error())
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

// ProbeResult reports one probe attempt against a server.
type ProbeResult struct {
	OK              bool
	LatencyMs       int64
	ServerName      string
	ProtocolVersion string
	Error           string
}

// ProbeMCPServer runs an initialize handshake and records the outcome on
// the server row: connected on success, error on failure.
func (u *RuntimeUseCase) ProbeMCPServer(ctx context.Context, ws, userID, serverID uuid.UUID) (*domain.MCPServer, ProbeResult, error) {
	srv, err := u.tools.GetMCPServer(ctx, ws, serverID)
	if err != nil {
		return nil, ProbeResult{}, err
	}
	if srv.ArchivedAt != nil {
		return nil, ProbeResult{}, domain.ErrNotFound
	}
	if srv.Status == domain.MCPServerDisabled {
		// Disabled is an explicit operator decision that owns the
		// status column; probe must not dial or resurrect the server.
		return nil, ProbeResult{}, domain.ErrConflict
	}
	now := time.Now()
	record := func(status string, errMsg *string) (*domain.MCPServer, ProbeResult, error) {
		_ = u.tools.RecordMCPServerProbe(ctx, ws, serverID, status, now, errMsg)
		updated, gerr := u.tools.GetMCPServer(ctx, ws, serverID)
		if gerr != nil {
			return srv, ProbeResult{}, gerr
		}
		return updated, ProbeResult{}, nil
	}
	if u.mcpClient == nil {
		msg := "klien MCP belum terpasang di server"
		updated, _, rerr := record(string(domain.MCPServerError), &msg)
		return updated, ProbeResult{OK: false, Error: msg}, rerr
	}
	target, terr := u.mcpTargetFor(ctx, srv)
	if terr != nil {
		msg := truncateProbeError(terr)
		updated, _, rerr := record(string(domain.MCPServerError), &msg)
		return updated, ProbeResult{OK: false, Error: msg}, rerr
	}
	res, perr := u.mcpClient.Probe(ctx, target)
	if perr != nil {
		msg := truncateProbeError(perr)
		updated, _, rerr := record(string(domain.MCPServerError), &msg)
		if rerr != nil {
			return updated, ProbeResult{OK: false, Error: msg}, rerr
		}
		return updated, ProbeResult{OK: false, Error: msg}, nil
	}
	updated, _, rerr := record(string(domain.MCPServerConnected), nil)
	if rerr != nil {
		return updated, ProbeResult{}, rerr
	}
	return updated, ProbeResult{
		OK: true, LatencyMs: res.LatencyMs,
		ServerName: res.ServerName, ProtocolVersion: res.ProtocolVersion,
	}, nil
}

// DiscoveredChange describes one catalog tool whose discovered metadata
// differs from the stored row.
type DiscoveredChange struct {
	ToolName string   `json:"tool_name"`
	Fields   []string `json:"fields"`
}

// DiscoveryPreview diffs a fresh tools/list against the stored catalog.
type DiscoveryPreview struct {
	New          []ports.DiscoveredTool
	Changed      []DiscoveredChange
	Removed      []string
	DiscoveredAt time.Time
}

// suggestRisk heuristically proposes a risk level for a discovered tool.
// Dangerous-sounding names get high; everything else defaults to medium.
func suggestRisk(name, description string) string {
	text := strings.ToLower(name + " " + description)
	for _, kw := range []string{"delete", "remove", "drop", "purge", "publish", "send", "post", "execute"} {
		if strings.Contains(text, kw) {
			return "high"
		}
	}
	return "medium"
}

func schemaEqual(a, b map[string]any) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

// DiscoverMCPServer lists tools on the external server and diffs them
// against the stored catalog. It writes nothing.
func (u *RuntimeUseCase) DiscoverMCPServer(ctx context.Context, ws, userID, serverID uuid.UUID) (DiscoveryPreview, error) {
	srv, err := u.tools.GetMCPServer(ctx, ws, serverID)
	if err != nil {
		return DiscoveryPreview{}, err
	}
	if srv.ArchivedAt != nil {
		return DiscoveryPreview{}, domain.ErrNotFound
	}
	if srv.Status == domain.MCPServerDisabled {
		return DiscoveryPreview{}, domain.ErrConflict
	}
	if u.mcpClient == nil {
		return DiscoveryPreview{}, ErrMCPClientUnavailable
	}
	target, terr := u.mcpTargetFor(ctx, srv)
	if terr != nil {
		return DiscoveryPreview{}, terr
	}
	discovered, err := u.mcpClient.ListTools(ctx, target)
	if err != nil {
		return DiscoveryPreview{}, err
	}
	existing, err := u.tools.ListMCPTools(ctx, ws, serverID)
	if err != nil {
		return DiscoveryPreview{}, err
	}
	byName := map[string]domain.MCPTool{}
	for _, t := range existing {
		byName[t.ToolName] = t
	}
	seen := map[string]bool{}
	preview := DiscoveryPreview{DiscoveredAt: time.Now()}
	for _, d := range discovered {
		seen[d.Name] = true
		cur, ok := byName[d.Name]
		if !ok {
			preview.New = append(preview.New, d)
			continue
		}
		var fields []string
		curDesc := ""
		if cur.Description != nil {
			curDesc = *cur.Description
		}
		if curDesc != d.Description {
			fields = append(fields, "description")
		}
		if !schemaEqual(cur.InputSchema, d.InputSchema) {
			fields = append(fields, "input_schema")
		}
		if !schemaEqual(cur.OutputSchema, d.OutputSchema) {
			fields = append(fields, "output_schema")
		}
		if len(fields) > 0 {
			preview.Changed = append(preview.Changed, DiscoveredChange{ToolName: d.Name, Fields: fields})
		}
	}
	for name := range byName {
		if !seen[name] {
			preview.Removed = append(preview.Removed, name)
		}
	}
	return preview, nil
}

// ApplyDiscoveryResult imports selected discovered tools: new names are
// created disabled; existing names get refreshed description/schemas
// while enabled/risk stay untouched. Catalog tools the server no
// longer lists are disabled (never deleted) so a retired tool cannot
// keep executing through a stale binding.
func (u *RuntimeUseCase) ApplyDiscoveryResult(ctx context.Context, ws, userID, serverID uuid.UUID, selections []DiscoverApplySelection) (created, updated, disabled int, err error) {
	srv, gerr := u.tools.GetMCPServer(ctx, ws, serverID)
	if gerr != nil {
		return 0, 0, 0, gerr
	}
	if srv.ArchivedAt != nil {
		return 0, 0, 0, domain.ErrNotFound
	}
	if srv.Status == domain.MCPServerDisabled {
		return 0, 0, 0, domain.ErrConflict
	}
	if u.mcpClient == nil {
		return 0, 0, 0, ErrMCPClientUnavailable
	}
	target, terr := u.mcpTargetFor(ctx, srv)
	if terr != nil {
		return 0, 0, 0, terr
	}
	discovered, err := u.mcpClient.ListTools(ctx, target)
	if err != nil {
		return 0, 0, 0, err
	}
	byName := map[string]ports.DiscoveredTool{}
	for _, d := range discovered {
		byName[d.Name] = d
	}
	existing, err := u.tools.ListMCPTools(ctx, ws, serverID)
	if err != nil {
		return 0, 0, 0, err
	}
	catalog := map[string]domain.MCPTool{}
	for _, t := range existing {
		catalog[t.ToolName] = t
	}
	if len(selections) == 0 {
		return 0, 0, 0, domain.ErrInvalidInput
	}
	seenSel := map[string]bool{}
	for _, sel := range selections {
		if strings.TrimSpace(sel.ToolName) == "" || seenSel[sel.ToolName] {
			return 0, 0, 0, domain.ErrInvalidInput
		}
		seenSel[sel.ToolName] = true
		_, inDiscovered := byName[sel.ToolName]
		_, inCatalog := catalog[sel.ToolName]
		if !inDiscovered && !inCatalog {
			return 0, 0, 0, domain.ErrInvalidInput
		}
		if inDiscovered && !inCatalog && sel.RiskLevel != "" && !riskLevels[sel.RiskLevel] {
			return 0, 0, 0, domain.ErrInvalidInput
		}
	}
	for _, sel := range selections {
		d, ok := byName[sel.ToolName]
		if !ok {
			continue
		}
		if cur, exists := catalog[sel.ToolName]; exists {
			desc := d.Description
			if uerr := u.tools.UpdateMCPToolSchemas(ctx, ws, cur.ID, &desc, d.InputSchema, d.OutputSchema); uerr != nil {
				return created, updated, disabled, uerr
			}
			updated++
			continue
		}
		risk := sel.RiskLevel
		if risk == "" {
			risk = suggestRisk(d.Name, d.Description)
		}
		if _, ok := riskLevels[risk]; !ok {
			risk = "medium"
		}
		tool := &domain.MCPTool{
			ID:           uuid.New(),
			WorkspaceID:  ws,
			ServerID:     serverID,
			ToolName:     d.Name,
			Description:  nilIfEmpty(d.Description),
			InputSchema:  d.InputSchema,
			OutputSchema: d.OutputSchema,
			Enabled:      false,
			RiskLevel:    domain.RiskLevel(risk),
		}
		if cerr := u.tools.CreateMCPTool(ctx, tool); cerr != nil {
			return created, updated, disabled, cerr
		}
		created++
	}
	for name, cur := range catalog {
		if _, stillThere := byName[name]; stillThere {
			continue
		}
		if !cur.Enabled {
			continue
		}
		off := false
		if uerr := u.tools.UpdateMCPTool(ctx, ws, cur.ID, &off, nil, nil); uerr != nil {
			return created, updated, disabled, uerr
		}
		disabled++
	}
	if created > 0 || updated > 0 || disabled > 0 {
		u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &ws, ActorType: "user", ActorID: userID.String(),
			Action: "mcp_server.discovered", ResourceType: "mcp_server", ResourceID: serverID.String(),
			Result: "success", TraceID: TraceIDFrom(ctx),
			Metadata: map[string]any{"created": created, "updated": updated, "disabled": disabled},
		})
	}
	return created, updated, disabled, nil
}

// DiscoverApplySelection is one tool chosen in the discovery modal.
type DiscoverApplySelection struct {
	ToolName  string
	RiskLevel string
}

var riskLevels = map[string]bool{
	"low": true, "medium": true, "high": true, "critical": true,
}

// ToolTestResult is the outcome of one manual test call.
type ToolTestResult struct {
	Status       string
	Output       map[string]any
	ErrorCode    string
	ErrorMessage string
	DurationMs   int64
	InvocationID uuid.UUID
	FieldErrors  []ToolFieldError
}

// TestMCPTool executes one catalog tool directly against its server for
// the detail-page sandbox. High/critical tools require confirm=true.
// Every attempt is recorded as a manual invocation (agent_id null),
// including refused confirmations, schema violations, egress blocks,
// and timeouts, so the logs stay honest. Enabled/binding state is
// deliberately not consulted: the sandbox exists to verify a tool
// before it is bound and enabled.
func (u *RuntimeUseCase) TestMCPTool(ctx context.Context, ws, userID, serverID, toolID uuid.UUID, arguments map[string]any, confirm bool) (ToolTestResult, error) {
	srv, err := u.tools.GetMCPServer(ctx, ws, serverID)
	if err != nil {
		return ToolTestResult{}, err
	}
	if srv.ArchivedAt != nil {
		return ToolTestResult{}, domain.ErrNotFound
	}
	tool, err := u.tools.GetMCPTool(ctx, ws, toolID)
	if err != nil {
		return ToolTestResult{}, err
	}
	if tool.ServerID != serverID {
		return ToolTestResult{}, domain.ErrNotFound
	}
	if arguments == nil {
		arguments = map[string]any{}
	}

	traceID, _ := uuid.Parse(TraceIDFrom(ctx))
	inv := &domain.ToolInvocation{
		ID:            uuid.New(),
		WorkspaceID:   ws,
		AgentID:       nil,
		ToolID:        &toolID,
		ToolName:      tool.ToolName,
		ToolCallID:    "test:" + uuid.NewString(),
		Status:        domain.InvocationRunning,
		InputRedacted: redactMap(arguments),
		TraceID:       traceID,
	}
	if err := u.tools.CreateToolInvocation(ctx, inv); err != nil {
		return ToolTestResult{}, err
	}
	started := time.Now()
	finish := func(status domain.ToolInvocationStatus, code string, violation bool, output map[string]any) ToolTestResult {
		dur := time.Since(started).Milliseconds()
		var codePtr *string
		if code != "" {
			codePtr = &code
		}
		var violPtr *bool
		if violation {
			v := true
			violPtr = &v
		}
		u.logInvocationUpdateError(ctx, ws, inv.ID, u.tools.UpdateInvocation(ctx, ws, inv.ID, status, output, codePtr, violPtr, nil, &dur))
		return ToolTestResult{
			Status: string(status), ErrorCode: code, DurationMs: dur,
			InvocationID: inv.ID, Output: output,
		}
	}

	if srv.Status == domain.MCPServerDisabled {
		res := finish(domain.InvocationDenied, "tool_server_disabled", true, nil)
		res.ErrorMessage = "Server dinonaktifkan."
		return res, nil
	}
	if (tool.RiskLevel == domain.RiskHigh || tool.RiskLevel == domain.RiskCritical) && !confirm {
		finish(domain.InvocationDenied, "approval_required", false, nil)
		return ToolTestResult{}, ErrTestConfirmationRequired
	}
	if fieldErrs := ValidateToolArguments(arguments, tool.InputSchema); len(fieldErrs) > 0 {
		res := finish(domain.InvocationDenied, "schema_invalid", false, nil)
		res.FieldErrors = fieldErrs
		return res, nil
	}
	allowPrivate := false
	if v, ok := srv.EgressPolicy["allow_local"].(bool); ok && v {
		allowPrivate = true
	}
	if egressBlockedForServer(srv, allowPrivate, arguments) {
		res := finish(domain.InvocationDenied, "egress_blocked", true, nil)
		res.ErrorMessage = "Target argumen diblokir egress policy server."
		return res, nil
	}
	if u.mcpClient == nil {
		finish(domain.InvocationFailed, "mcp_client_unavailable", false, nil)
		return ToolTestResult{}, ErrMCPClientUnavailable
	}
	target, terr := u.mcpTargetFor(ctx, srv)
	if terr != nil {
		finish(domain.InvocationFailed, "tool_error", false, nil)
		return ToolTestResult{}, terr
	}

	out, callErr := u.mcpClient.CallTool(ctx, target, tool.ToolName, arguments)
	if callErr != nil {
		if errors.Is(callErr, context.DeadlineExceeded) || errors.Is(callErr, ports.ErrMCPTimeout) {
			res := finish(domain.InvocationTimedOut, "tool_timeout", false, nil)
			res.ErrorMessage = truncateProbeError(callErr)
			return res, nil
		}
		code := "tool_error"
		status := domain.InvocationFailed
		violation := false
		if strings.Contains(callErr.Error(), "egress_blocked") {
			code = "egress_blocked"
			status = domain.InvocationDenied
			violation = true
		}
		res := finish(status, code, violation, nil)
		res.ErrorMessage = truncateProbeError(callErr)
		return res, nil
	}
	if len(tool.OutputSchema) > 0 {
		if ferrs := ValidateToolArguments(out, tool.OutputSchema); len(ferrs) > 0 {
			res := finish(domain.InvocationFailed, "output_invalid", false, nil)
			res.ErrorMessage = "Output tidak sesuai output_schema."
			res.FieldErrors = ferrs
			return res, nil
		}
	}
	redacted := redactMap(out)
	capped := capTestOutput(redacted)
	return finish(domain.InvocationSucceeded, "", false, capped), nil
}

func capTestOutput(out map[string]any) map[string]any {
	if out == nil {
		return map[string]any{}
	}
	encoded, err := jsonLen(out)
	if err != nil || encoded <= defaultMaxToolOutputBytes {
		return out
	}
	preview := fmt.Sprintf("%v", out)
	if len(preview) > 1000 {
		preview = preview[:1000]
	}
	return map[string]any{"_truncated": true, "preview": preview}
}

func jsonLen(v any) (int, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	return len(b), nil
}

// executeViaMCPClient runs one approved catalog tool call against its
// external MCP server. In-process handlers (tests) take precedence in
// the gateway; this is the production execution path.
func (u *RuntimeUseCase) executeViaMCPClient(ctx context.Context, ws uuid.UUID, inv *domain.ToolInvocation, tc ports.ToolCallRequest, timeoutMs int) (map[string]any, error) {
	if inv.ToolID == nil {
		return nil, fmt.Errorf("tool invocation tanpa tool_id")
	}
	tool, err := u.tools.GetMCPTool(ctx, ws, *inv.ToolID)
	if err != nil {
		return nil, err
	}
	srv, err := u.tools.GetMCPServer(ctx, ws, tool.ServerID)
	if err != nil {
		return nil, err
	}
	target, terr := u.mcpTargetFor(ctx, srv)
	if terr != nil {
		return nil, terr
	}
	if timeoutMs > 0 {
		target.TimeoutMs = timeoutMs
	}
	return u.mcpClient.CallTool(ctx, target, tool.ToolName, tc.Arguments)
}

// ListMCPToolBindings returns every agent-version binding for one tool.
func (u *RuntimeUseCase) ListMCPToolBindings(ctx context.Context, ws, toolID uuid.UUID) ([]domain.ToolBindingInfo, error) {
	if _, err := u.tools.GetMCPTool(ctx, ws, toolID); err != nil {
		return nil, err
	}
	return u.tools.ListToolBindings(ctx, ws, toolID)
}
