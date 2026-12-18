package domain

// Pagination is the shared list contract between backend and frontend:
// clients send ?page= (1-based) and ?per_page=, and every list response
// carries a PageMeta block describing the returned slice.
const (
	DefaultPerPage = 20
	MaxPerPage     = 100
)

// PageRequest is a normalized page/per_page pair.
type PageRequest struct {
	Page    int
	PerPage int
}

// Normalized clamps zero or negative values to the defaults and caps
// PerPage at MaxPerPage.
func (p PageRequest) Normalized() PageRequest {
	out := p
	if out.Page < 1 {
		out.Page = 1
	}
	if out.PerPage <= 0 {
		out.PerPage = DefaultPerPage
	}
	if out.PerPage > MaxPerPage {
		out.PerPage = MaxPerPage
	}
	return out
}

// Offset is the number of rows to skip for this page.
func (p PageRequest) Offset() int {
	n := p.Normalized()
	return (n.Page - 1) * n.PerPage
}

// PageMeta describes one returned slice inside a full result set.
type PageMeta struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalItems int `json:"total_items"`
	TotalPages int `json:"total_pages"`
}

// NewPageMeta builds meta for req over a result set of total items.
func NewPageMeta(req PageRequest, total int) PageMeta {
	n := req.Normalized()
	pages := 0
	if total > 0 {
		pages = (total + n.PerPage - 1) / n.PerPage
	}
	return PageMeta{Page: n.Page, PerPage: n.PerPage, TotalItems: total, TotalPages: pages}
}

// AgentListFilter narrows the agent list. Status uses the UI filter keys:
// "online" (ready/idle/busy/degraded/error), "paused" (disabled), "draft"; empty means all.
// Query matches display name or slug case-insensitively.
type AgentListFilter struct {
	Status string
	Query  string
}

// AccountListFilter narrows the account list. ConnectionStatus "" matches
// all. Query matches label, email, or display identity case-insensitively.
// MinPercentUsed < 0 disables the quota threshold filter.
type AccountListFilter struct {
	ConnectionStatus string
	Query            string
	MinPercentUsed   int
}

// AccountListSummary holds workspace-wide account aggregates for KPI cards,
// computed over the full set regardless of page or filter.
type AccountListSummary struct {
	Total           int  `json:"total"`
	Connected       int  `json:"connected"`
	NearLimit       int  `json:"near_limit"`
	BoundAgents     int  `json:"bound_agents"`
	AvgQuotaPercent *int `json:"avg_quota_percent"`
}

// PageResult is one page of items plus its meta.
type PageResult[T any] struct {
	Items []T
	Meta  PageMeta
}

// NewPageResult wraps items with meta computed from req and total.
func NewPageResult[T any](items []T, req PageRequest, total int) PageResult[T] {
	if items == nil {
		items = []T{}
	}
	return PageResult[T]{Items: items, Meta: NewPageMeta(req, total)}
}
