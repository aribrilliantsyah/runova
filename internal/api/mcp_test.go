package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"runova/internal/store"
)

type mcpBearer string

func (key mcpBearer) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+string(key))
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCPScopedConnection(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	user := e.addUser("mcpuser", "password-one", store.RoleUser)
	other := e.addUser("another", "password-two", store.RoleUser)
	for _, u := range []store.User{user, other} {
		if _, err := e.store.CreateDatabase(ctx, store.Database{UserID: u.ID, Name: u.Username + "_db"}); err != nil {
			t.Fatal(err)
		}
	}
	key, err := e.store.CreateMCPKey(ctx, user.ID, "desktop", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if dup, err := e.store.CreateMCPKey(ctx, user.ID, "desktop", time.Now()); dup != "" || !errors.Is(err, store.ErrConflict) {
		t.Fatal("duplicate connection accepted")
	}
	url := e.srv.URL + "/mcp"
	if res := e.login("admin", adminPassword).do("POST", "/mcp", map[string]string{}); res.status != 401 {
		t.Fatalf("cookie authorized: %d", res.status)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: mcpBearer(key)}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	list, err := cs.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != "get_workspace" {
		t.Fatalf("tools: %v %v", list, err)
	}
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_workspace", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("call: %v %v", result, err)
	}
	b, _ := json.Marshal(result.StructuredContent)
	if !strings.Contains(string(b), "mcpuser_db") || strings.Contains(string(b), "another_db") {
		t.Fatalf("unexpected inventory %s", b)
	}
	if err := e.store.RevokeMCPKey(ctx, user.ID, "desktop"); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.ListTools(ctx, nil); err == nil {
		t.Fatal("revoked client retained access")
	}
	if _, _, err := e.store.MCPKeyOwner(context.Background(), key, time.Now()); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}
