// Package client talks to the Kemeter API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultHost is the Kemeter API used when no host is configured.
const DefaultHost = "https://api.kemeter.cloud"

// Client is an authenticated Kemeter API client.
type Client struct {
	host      string
	token     string
	userAgent string
	http      *http.Client
}

// New returns a client for the API at host, authenticated with an access token.
func New(host, token, version string) *Client {
	return &Client{
		host:      strings.TrimRight(host, "/"),
		token:     token,
		userAgent: "terraform-provider-kemeter/" + version,
		http:      &http.Client{Timeout: 60 * time.Second},
	}
}

// APIError is a response the API refused, with the reason it gave.
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Kemeter API answered %d: %s", e.StatusCode, e.Message)
}

// IsNotFound reports whether err is the API saying the resource does not exist.
func IsNotFound(err error) bool {
	var apiErr *APIError

	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

// Get reads path into out.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// Post creates what body describes at path, and reads the answer into out.
func (c *Client) Post(ctx context.Context, path string, body, out any) error {
	return c.do(ctx, http.MethodPost, path, body, out)
}

// Patch applies body to the resource at path as a JSON merge patch, and reads
// the answer into out.
func (c *Client) Patch(ctx context.Context, path string, body, out any) error {
	return c.do(ctx, http.MethodPatch, path, body, out)
}

// Delete removes the resource at path.
func (c *Client) Delete(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encoding the request body: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}

	request, err := http.NewRequestWithContext(ctx, method, c.host+path, reader)
	if err != nil {
		return err
	}

	request.Header.Set("Authorization", "Bearer "+c.token)
	// Without it the API answers in JSON-LD, whose fields carry an @ prefix.
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		contentType := "application/json"
		if method == http.MethodPatch {
			contentType = "application/merge-patch+json"
		}
		request.Header.Set("Content-Type", contentType)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("calling the Kemeter API: %w", err)
	}
	defer response.Body.Close()

	payload, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("reading the Kemeter API response: %w", err)
	}

	if response.StatusCode >= 300 {
		return &APIError{StatusCode: response.StatusCode, Message: errorMessage(payload, response.Status)}
	}

	if out == nil || len(payload) == 0 {
		return nil
	}

	if err := json.Unmarshal(payload, out); err != nil {
		return fmt.Errorf("decoding the Kemeter API response: %w", err)
	}

	return nil
}

// errorMessage extracts why the API refused a request. It answers with a list
// of violations, or a problem document; either says more than the status line.
func errorMessage(payload []byte, status string) string {
	var problem struct {
		Detail      string `json:"detail"`
		Description string `json:"hydra:description"`
		Title       string `json:"title"`
		Violations  []struct {
			PropertyPath string `json:"propertyPath"`
			Message      string `json:"message"`
		} `json:"violations"`
	}

	if err := json.Unmarshal(payload, &problem); err != nil {
		return status
	}

	if len(problem.Violations) > 0 {
		messages := make([]string, 0, len(problem.Violations))
		for _, violation := range problem.Violations {
			if violation.PropertyPath == "" {
				messages = append(messages, violation.Message)
			} else {
				messages = append(messages, violation.PropertyPath+": "+violation.Message)
			}
		}

		return strings.Join(messages, "; ")
	}

	for _, message := range []string{problem.Detail, problem.Description, problem.Title} {
		if message != "" {
			return message
		}
	}

	return status
}
