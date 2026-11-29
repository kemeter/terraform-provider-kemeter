package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	fakeToken          = "test-token"
	fakeOrganizationID = "0190b4d6-0000-7000-8000-000000000001"
)

// fakeAPI is an in-memory Kemeter API, enough of it for the provider: the
// resources answer the way the real API does, background work included, as a
// status that moves on between two reads.
type fakeAPI struct {
	t      *testing.T
	server *httptest.Server

	mu           sync.Mutex
	nextID       int
	applications map[string]map[string]any
	addons       map[string]map[string]any
	// Reads left before a deleted resource is gone, by id.
	deleting map[string]int
	// Requests, as "METHOD path", in order.
	requests []string
}

func newFakeAPI(t *testing.T) *fakeAPI {
	api := &fakeAPI{
		t:            t,
		applications: map[string]map[string]any{},
		addons:       map[string]map[string]any{},
		deleting:     map[string]int{},
	}
	api.server = httptest.NewServer(http.HandlerFunc(api.handle))
	t.Cleanup(api.server.Close)

	return api
}

func (api *fakeAPI) URL() string {
	return api.server.URL
}

var fakeProviders = []map[string]any{
	{
		"id": "provider-postgresql", "name": "PostgreSQL", "template": "postgresql", "category": "database",
		"plans": []map[string]any{
			{"id": "plan-sandbox", "name": "Sandbox", "dedicated": false, "maxStorageBytes": nil, "maxConnections": nil, "memoryBytes": nil, "pricePerDay": nil},
			{"id": "plan-starter", "name": "Starter", "dedicated": false, "maxStorageBytes": "1073741824", "maxConnections": 20, "memoryBytes": nil, "pricePerDay": nil},
		},
	},
	{
		"id": "provider-valkey", "name": "Valkey", "template": "valkey", "category": "database",
		"plans": []map[string]any{
			{"id": "plan-valkey-256", "name": "Valkey 256 MB", "dedicated": true, "maxStorageBytes": nil, "maxConnections": nil, "memoryBytes": "268435456", "pricePerDay": 0.2},
		},
	},
}

func fakePlan(id string) (provider, plan map[string]any) {
	for _, candidate := range fakeProviders {
		for _, p := range candidate["plans"].([]map[string]any) {
			if p["id"] == id {
				return candidate, p
			}
		}
	}

	return nil, nil
}

func (api *fakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	api.mu.Lock()
	defer api.mu.Unlock()

	api.requests = append(api.requests, r.Method+" "+r.URL.Path)

	if r.Header.Get("Authorization") != "Bearer "+fakeToken {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"detail": "Invalid token"})

		return
	}
	if r.Method == http.MethodPatch && r.Header.Get("Content-Type") != "application/merge-patch+json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"detail": "PATCH takes a merge patch"})

		return
	}

	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/organizations":
		writeJSON(w, http.StatusOK, []map[string]any{{"id": fakeOrganizationID, "name": "Acme", "slug": "acme"}})
	case r.Method == http.MethodGet && r.URL.Path == "/addon_providers":
		writeJSON(w, http.StatusOK, fakeProviders)
	case r.Method == http.MethodPost && r.URL.Path == "/applications":
		api.createApplication(w, r)
	case len(parts) == 2 && parts[0] == "applications":
		api.application(w, r, parts[1])
	case r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "organizations" && parts[2] == "addons":
		api.createAddon(w, r, parts[1])
	case len(parts) == 2 && parts[0] == "addons":
		api.addon(w, r, parts[1])
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Not Found"})
	}
}

func (api *fakeAPI) id() string {
	api.nextID++

	return fmt.Sprintf("0190b4d6-0000-7000-8000-%012d", 100+api.nextID)
}

func (api *fakeAPI) createApplication(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"detail": err.Error()})

		return
	}
	if body["organization"] != "/organizations/"+fakeOrganizationID {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"violations": []map[string]any{{"propertyPath": "organization", "message": "This value should not be blank."}}})

		return
	}

	branch := "main"
	if body["runtime"] == "docker" {
		branch = "latest"
	}
	application := map[string]any{
		"id": api.id(), "status": "pending",
		"organization": map[string]any{"id": fakeOrganizationID, "name": "Acme", "slug": "acme"},
		"image":        nil, "repositoryUrl": nil, "path": nil,
		"defaultBranch": branch, "instance": "nano", "replicas": 1,
		"autoScaling": false, "minReplicas": 1, "maxReplicas": 1,
		"autoDeploy": false, "forceHttps": false, "zeroDowntime": true, "internal": false,
	}
	for key, value := range body {
		if key != "organization" {
			application[key] = value
		}
	}
	api.applications[application["id"].(string)] = application

	writeJSON(w, http.StatusCreated, application)
}

func (api *fakeAPI) application(w http.ResponseWriter, r *http.Request, id string) {
	application, ok := api.applications[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Not Found"})

		return
	}

	switch r.Method {
	case http.MethodGet:
		if api.gone(id) {
			delete(api.applications, id)
			writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Not Found"})

			return
		}
		writeJSON(w, http.StatusOK, application)
	case http.MethodPatch:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		for key, value := range body {
			application[key] = value
		}
		writeJSON(w, http.StatusOK, application)
	case http.MethodDelete:
		application["status"] = "deleting"
		api.deleting[id] = 1
		w.WriteHeader(http.StatusNoContent)
	}
}

func (api *fakeAPI) createAddon(w http.ResponseWriter, r *http.Request, organizationID string) {
	var body struct {
		Name     string            `json:"name"`
		Provider string            `json:"provider"`
		Plan     string            `json:"plan"`
		Options  map[string]string `json:"options"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"detail": err.Error()})

		return
	}

	provider, plan := fakePlan(strings.TrimPrefix(body.Plan, "/addon_plans/"))
	if plan == nil || "/addon_providers/"+provider["id"].(string) != body.Provider {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"violations": []map[string]any{{"propertyPath": "plan", "message": "This plan belongs to another provider."}}})

		return
	}

	var options any = []any{}
	if len(body.Options) > 0 {
		options = body.Options
	}
	addon := map[string]any{
		"id": api.id(), "name": body.Name, "status": "provisioning", "errorMessage": nil,
		"organization": "/organizations/" + organizationID,
		"provider":     withoutPlans(provider), "plan": plan, "options": options,
	}
	api.addons[addon["id"].(string)] = addon

	writeJSON(w, http.StatusCreated, addon)
}

func (api *fakeAPI) addon(w http.ResponseWriter, r *http.Request, id string) {
	addon, ok := api.addons[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Not Found"})

		return
	}

	switch r.Method {
	case http.MethodGet:
		if api.gone(id) {
			addon["status"] = "deleted"
		} else if addon["status"] == "provisioning" {
			// Provisioned between two reads, in the background.
			addon["status"] = "running"
		}
		writeJSON(w, http.StatusOK, addon)
	case http.MethodPatch:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if name, ok := body["name"].(string); ok {
			addon["name"] = name
		}
		if iri, ok := body["plan"].(string); ok {
			provider, plan := fakePlan(strings.TrimPrefix(iri, "/addon_plans/"))
			if plan == nil || provider["id"] != addon["provider"].(map[string]any)["id"] {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": "plan: This plan belongs to another addon provider."})

				return
			}
			addon["plan"] = plan
		}
		writeJSON(w, http.StatusOK, addon)
	case http.MethodDelete:
		addon["status"] = "deprovisioning"
		api.deleting[id] = 1
		w.WriteHeader(http.StatusNoContent)
	}
}

// gone counts down the reads a deleted resource stays visible for.
func (api *fakeAPI) gone(id string) bool {
	left, deleting := api.deleting[id]
	if !deleting {
		return false
	}
	if left > 0 {
		api.deleting[id] = left - 1

		return false
	}

	return true
}

func (api *fakeAPI) has(collection, id string) bool {
	api.mu.Lock()
	defer api.mu.Unlock()

	if collection == "applications" {
		_, ok := api.applications[id]

		return ok
	}
	addon, ok := api.addons[id]

	return ok && addon["status"] != "deleted"
}

func (api *fakeAPI) count(request string) int {
	api.mu.Lock()
	defer api.mu.Unlock()

	n := 0
	for _, made := range api.requests {
		if made == request {
			n++
		}
	}

	return n
}

func withoutPlans(provider map[string]any) map[string]any {
	copied := map[string]any{}
	for key, value := range provider {
		if key != "plans" {
			copied[key] = value
		}
	}

	return copied
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
