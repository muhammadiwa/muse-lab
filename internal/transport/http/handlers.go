package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Server wires HTTP handlers to application services and dependencies.
type Server struct {
	auth      *application.AuthService
	workspace *application.WorkspaceService
	accounts  *application.AccountsService
	agents    *application.AgentsService
	dashboard *application.DashboardService
	tokens    ports.TokenManager
	ready     func(ctx context.Context) error
	log       *slog.Logger
}

// NewServer constructs the HTTP router. `ready` reports dependency health for
// /readyz (postgres ping).
func NewServer(
	auth *application.AuthService,
	workspace *application.WorkspaceService,
	accounts *application.AccountsService,
	agents *application.AgentsService,
	dashboard *application.DashboardService,
	tokens ports.TokenManager,
	log *slog.Logger,
	ready func(ctx context.Context) error,
) *Server {
	return &Server{
		auth: auth, workspace: workspace, accounts: accounts,
		agents: agents, dashboard: dashboard, tokens: tokens, log: log, ready: ready,
	}
}

// Handler returns the fully wired router with middleware.
func (s *Server) Handler(corsOrigins []string) http.Handler {
	r := chi.NewRouter()
	am := &authMiddleware{tokens: s.tokens}

	r.Use(requestIDMiddleware)
	r.Use(loggerMiddleware(s.log))
	r.Use(recovererMiddleware(s.log))
	r.Use(corsMiddleware(corsOrigins))

	r.Get("/healthz", s.handleLiveness)
	r.Get("/readyz", s.handleReadiness)

	r.Route("/api/v1", func(api chi.Router) {
		api.Post("/auth/register", s.handleRegister)
		api.Post("/auth/login", s.handleLogin)

		api.Group(func(protected chi.Router) {
			protected.Use(am.handler)
			protected.Get("/me", s.handleMe)
			protected.Get("/workspaces", s.handleListWorkspaces)
			protected.Post("/workspaces", s.handleCreateWorkspace)
			protected.Get("/workspaces/{workspaceId}", s.handleGetWorkspace)

			protected.Get("/accounts", s.handleListAccounts)
			protected.Post("/accounts/connect", s.handleConnectAccount)
			protected.Get("/accounts/{accountId}", s.handleGetAccount)
			protected.Post("/accounts/{accountId}/health-check", s.handleAccountHealthCheck)
			protected.Post("/accounts/{accountId}/disable", s.handleAccountDisable)

			protected.Get("/agents", s.handleListAgents)
			protected.Post("/agents", s.handleCreateAgent)
			protected.Get("/agents/{agentId}", s.handleGetAgent)
			protected.Post("/agents/{agentId}/versions", s.handleCreateAgentVersion)
			protected.Get("/agents/{agentId}/versions", s.handleListAgentVersions)
			protected.Post("/agents/{agentId}/publish", s.handlePublishAgent)
			protected.Put("/agents/{agentId}/accounts", s.handleSetBindings)

			protected.Get("/dashboard/summary", s.handleDashboardSummary)
		})
	})

	return r
}

// --- Health ---

func (s *Server) handleLiveness(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadiness(w http.ResponseWriter, r *http.Request) {
	if err := s.ready(r.Context()); err != nil {
		writeError(w, r, errReadiness())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// --- Auth ---

type registerRequest struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authResponse struct {
	UserID       string       `json:"user_id"`
	AccessToken  string       `json:"access_token"`
	AccessExpiry int64        `json:"access_expires_at"`
	RefreshToken string       `json:"refresh_token"`
	User         userResponse `json:"user"`
}

type userResponse struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	res, err := s.auth.Register(r.Context(), application.RegisterInput{
		Email: req.Email, DisplayName: req.DisplayName, Password: req.Password,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"user_id": res.UserID.String()})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	sess, err := s.auth.Login(r.Context(), application.LoginInput{Email: req.Email, Password: req.Password})
	if err != nil {
		writeError(w, r, err)
		return
	}
	u, err := s.auth.UserByID(r.Context(), sess.UserID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, authResponse{
		UserID:       sess.UserID.String(),
		AccessToken:  sess.AccessToken,
		AccessExpiry: sess.AccessExpiry.Unix(),
		RefreshToken: sess.RefreshToken,
		User:         userResponse{ID: u.ID.String(), Email: u.Email, DisplayName: u.DisplayName},
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	u, err := s.auth.UserByID(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, userResponse{ID: u.ID.String(), Email: u.Email, DisplayName: u.DisplayName})
}

// --- Workspace ---

type createWorkspaceRequest struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Timezone string `json:"timezone"`
	Locale   string `json:"locale"`
}

type workspaceResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	Role string `json:"role,omitempty"`
}

func (s *Server) handleCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	var req createWorkspaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	ws, err := s.workspace.CreateWorkspace(r.Context(), application.CreateWorkspaceInput{
		UserID: uid, Name: req.Name, Slug: req.Slug, Timezone: req.Timezone, Locale: req.Locale,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, workspaceResponse{ID: ws.ID.String(), Name: ws.Name, Slug: ws.Slug, Role: string(domain.RoleOwner)})
}

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	list, err := s.workspace.ListWorkspaces(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]workspaceResponse, 0, len(list))
	for _, ws := range list {
		out = append(out, workspaceResponse{ID: ws.ID.String(), Name: ws.Name, Slug: ws.Slug})
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": out})
}

func (s *Server) handleGetWorkspace(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	idParam := chi.URLParam(r, "workspaceId")
	id, err := uuid.Parse(strings.TrimSpace(idParam))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	ws, err := s.workspace.GetWorkspace(r.Context(), uid, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, workspaceResponse{ID: ws.ID.String(), Name: ws.Name, Slug: ws.Slug})
}
