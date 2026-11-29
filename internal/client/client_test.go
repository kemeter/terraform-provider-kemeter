package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestARefIsReadFromAnIRIOrAnObject(t *testing.T) {
	var fromIRI, fromObject, fromNull Ref

	for raw, ref := range map[string]*Ref{`"/organizations/abc"`: &fromIRI, `{"id":"abc","name":"Acme"}`: &fromObject, `null`: &fromNull} {
		if err := json.Unmarshal([]byte(raw), ref); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}

	if fromIRI.ID != "abc" || fromObject.ID != "abc" || fromNull.ID != "" {
		t.Fatalf("got %q, %q, %q", fromIRI.ID, fromObject.ID, fromNull.ID)
	}
}

func TestAnEmptyListIsAnEmptyStringMap(t *testing.T) {
	var empty, filled StringMap
	if err := json.Unmarshal([]byte(`[]`), &empty); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"version":"17","replicas":2}`), &filled); err != nil {
		t.Fatal(err)
	}

	if len(empty) != 0 || filled["version"] != "17" || filled["replicas"] != "2" {
		t.Fatalf("got %v and %v", empty, filled)
	}
	if err := json.Unmarshal([]byte(`["a"]`), &empty); err == nil {
		t.Fatal("a non-empty list must be refused")
	}
}

func TestAnInt64IsReadFromANumberOrAString(t *testing.T) {
	var plan AddonPlan
	if err := json.Unmarshal([]byte(`{"maxStorageBytes":"1073741824","memoryBytes":268435456,"maxConnections":null}`), &plan); err != nil {
		t.Fatal(err)
	}

	if plan.MaxStorageBytes == nil || *plan.MaxStorageBytes != 1073741824 || plan.MemoryBytes == nil || *plan.MemoryBytes != 268435456 || plan.MaxConnections != nil {
		t.Fatalf("got %+v", plan)
	}
}

func TestAnErrorSaysWhyTheAPIRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want string
	}{
		"violations":    {`{"violations":[{"propertyPath":"name","message":"This value is already used."},{"propertyPath":"","message":"Bad."}]}`, "name: This value is already used.; Bad."},
		"problem":       {`{"title":"An error occurred","detail":"The plan of an addon cannot be changed while it is provisioning."}`, "The plan of an addon cannot be changed while it is provisioning."},
		"hydra":         {`{"hydra:description":"Not allowed"}`, "Not allowed"},
		"not json":      {`<html>Bad gateway</html>`, "502 Bad Gateway"},
		"nothing in it": {`{}`, "502 Bad Gateway"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := errorMessage([]byte(tc.body), "502 Bad Gateway"); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRequestsCarryTheTokenAndAskForPlainJSON(t *testing.T) {
	var seen *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"Not Found"}`))
	}))
	defer server.Close()

	err := New(server.URL+"/", "secret", "1.2.3").Patch(context.Background(), "/addons/x", map[string]any{"name": "db"}, nil)

	if !IsNotFound(err) {
		t.Fatalf("expected a not found error, got %v", err)
	}
	if seen.URL.Path != "/addons/x" ||
		seen.Header.Get("Authorization") != "Bearer secret" ||
		seen.Header.Get("Accept") != "application/json" ||
		seen.Header.Get("Content-Type") != "application/merge-patch+json" ||
		seen.Header.Get("User-Agent") != "terraform-provider-kemeter/1.2.3" {
		t.Fatalf("unexpected request: %s %v", seen.URL.Path, seen.Header)
	}
}
