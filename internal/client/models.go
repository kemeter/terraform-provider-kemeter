package client

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Ref is a related resource, which the API sends either embedded, as an object
// with its id, or as an IRI such as /organizations/{id}.
type Ref struct {
	ID string
}

// UnmarshalJSON reads either form.
func (r *Ref) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}

	var iri string
	if err := json.Unmarshal(data, &iri); err == nil {
		r.ID = iri[strings.LastIndex(iri, "/")+1:]

		return nil
	}

	var object struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &object); err != nil {
		return fmt.Errorf("expected an IRI or an object with an id: %w", err)
	}
	r.ID = object.ID

	return nil
}

// StringMap is a JSON object of strings. The API may send an empty one as [],
// so both are read.
type StringMap map[string]string

// UnmarshalJSON reads an object, or an empty list.
func (m *StringMap) UnmarshalJSON(data []byte) error {
	var list []any
	if err := json.Unmarshal(data, &list); err == nil {
		if len(list) > 0 {
			return fmt.Errorf("expected an object, got a non-empty list")
		}
		*m = StringMap{}

		return nil
	}

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	values := make(StringMap, len(raw))
	for key, value := range raw {
		if text, ok := value.(string); ok {
			values[key] = text
		} else {
			values[key] = fmt.Sprint(value)
		}
	}
	*m = values

	return nil
}

// Organization is an organization the token can reach.
type Organization struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// Application is a Kemeter application, as the API reads it back.
type Application struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Status        string  `json:"status"`
	Organization  Ref     `json:"organization"`
	Runtime       string  `json:"runtime"`
	Image         *string `json:"image"`
	RepositoryURL *string `json:"repositoryUrl"`
	Path          *string `json:"path"`
	DefaultBranch string  `json:"defaultBranch"`
	Instance      string  `json:"instance"`
	Replicas      int64   `json:"replicas"`
	AutoScaling   bool    `json:"autoScaling"`
	MinReplicas   int64   `json:"minReplicas"`
	MaxReplicas   int64   `json:"maxReplicas"`
	AutoDeploy    bool    `json:"autoDeploy"`
	ForceHTTPS    bool    `json:"forceHttps"`
	ZeroDowntime  bool    `json:"zeroDowntime"`
	Internal      bool    `json:"internal"`
}

// AddonPlan is one of the plans an addon provider offers.
type AddonPlan struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Dedicated       bool     `json:"dedicated"`
	MaxStorageBytes *Int64   `json:"maxStorageBytes"`
	MaxConnections  *int64   `json:"maxConnections"`
	MemoryBytes     *Int64   `json:"memoryBytes"`
	PricePerDay     *float64 `json:"pricePerDay"`
}

// AddonProvider is a kind of addon: PostgreSQL, MySQL, Valkey, a volume.
type AddonProvider struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Template string      `json:"template"`
	Category string      `json:"category"`
	Plans    []AddonPlan `json:"plans"`
}

// Addon is a Kemeter addon, as the API reads it back.
type Addon struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Status       string        `json:"status"`
	ErrorMessage *string       `json:"errorMessage"`
	Organization Ref           `json:"organization"`
	Provider     AddonProvider `json:"provider"`
	Plan         AddonPlan     `json:"plan"`
	Options      StringMap     `json:"options"`
}

// Int64 is an integer the API may send as a string: a byte count can be too
// large for some JSON readers, so it goes out as text.
type Int64 int64

// UnmarshalJSON reads a number or a string holding one.
func (i *Int64) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)

	var value int64
	if _, err := fmt.Sscan(text, &value); err != nil {
		return fmt.Errorf("expected an integer, got %s", data)
	}
	*i = Int64(value)

	return nil
}
