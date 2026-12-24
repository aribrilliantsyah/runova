package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"runova/internal/store"
)

type mcpApp struct {
	ID         int64           `json:"id"`
	Name       string          `json:"name"`
	Status     store.AppStatus `json:"status"`
	MemoryMB   int             `json:"memory_mb"`
	DatabaseID *int64          `json:"database_id,omitempty"`
}
type mcpDatabase struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type mcpInventory struct {
	Apps      []mcpApp      `json:"apps"`
	Databases []mcpDatabase `json:"databases"`
}

func (s *server) mcpHandler() http.Handler {
	srv := mcp.NewServer(&mcp.Implementation{Name: "runova", Version: "1"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "get_workspace", Description: "Read apps, their configured PostgreSQL database IDs, and database names belonging to this key's owner.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, s.mcpWorkspace)
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	verify := func(ctx context.Context, key string, _ *http.Request) (*mcpauth.TokenInfo, error) {
		id, expires, err := s.store.MCPKeyOwner(ctx, key, s.now())
		if errors.Is(err, store.ErrNotFound) {
			return nil, mcpauth.ErrInvalidToken
		}
		if err != nil {
			return nil, errors.New("MCP authorization unavailable")
		}
		return &mcpauth.TokenInfo{UserID: strconv.FormatInt(id, 10), Expiration: time.Unix(expires, 0), Scopes: []string{"workspace:read"}}, nil
	}
	protected := mcpauth.RequireBearerToken(verify, &mcpauth.RequireBearerTokenOptions{Scopes: []string{"workspace:read"}})(transport)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		protected.ServeHTTP(w, r)
	})
}

func (s *server) mcpWorkspace(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, mcpInventory, error) {
	var out mcpInventory
	user, err := strconv.ParseInt(req.Extra.TokenInfo.UserID, 10, 64)
	if err != nil {
		return nil, out, errors.New("invalid owner")
	}
	apps, err := s.store.AppsByUser(ctx, user)
	if err != nil {
		return nil, out, errors.New("cannot load applications")
	}
	out.Apps = make([]mcpApp, 0, len(apps))
	for _, a := range apps {
		out.Apps = append(out.Apps, mcpApp{a.ID, a.Name, a.Status, a.MemoryMB, a.DatabaseID})
	}
	databases, err := s.store.DatabasesByUser(ctx, user)
	if err != nil {
		return nil, mcpInventory{}, errors.New("cannot load databases")
	}
	out.Databases = make([]mcpDatabase, 0, len(databases))
	for _, db := range databases {
		out.Databases = append(out.Databases, mcpDatabase{ID: db.ID, Name: db.Name})
	}
	return nil, out, nil
}
