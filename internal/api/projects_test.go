package api_test

import (
	"fmt"
	"testing"

	"runova/internal/store"
)

func TestProjectsAreScopedToOwner(t *testing.T) {
	e := newEnv(t)
	e.addUser("other", "other-password", store.RoleUser)
	owner := e.login("admin", adminPassword)
	other := e.login("other", "other-password")
	created := owner.do("POST", "/api/projects", map[string]string{"name": " Billing "})
	if created.status != 201 {
		t.Fatalf("create project status: %d", created.status)
	}
	var project store.Project
	created.into(t, &project)
	path := fmt.Sprintf("/api/projects/%d", project.ID)
	if project.Name != "Billing" || owner.do("GET", path, nil).status != 200 {
		t.Fatal("owner could not retrieve created project")
	}
	if other.do("GET", path, nil).status != 404 || e.client().do("GET", path, nil).status != 401 {
		t.Fatal("project accessible outside owner account")
	}
	if other.do("POST", "/api/projects", map[string]string{"name": "Billing"}).status != 201 {
		t.Fatal("project name should be scoped to owner")
	}
	if owner.do("POST", "/api/projects", map[string]string{"name": "billing"}).status != 409 {
		t.Fatal("duplicate project name accepted")
	}
}
