package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kemeter/terraform-provider-kemeter/internal/client"
)

// pollInterval is how often a resource being created or deleted is read again.
// A variable so the tests do not wait.
var pollInterval = 5 * time.Second

// configuredClient reads the client the provider configured, or reports why
// there is none. Nil without an error means the provider is not configured
// yet, which happens while Terraform validates the configuration.
func configuredClient(providerData any, diags *diag.Diagnostics) *client.Client {
	if providerData == nil {
		return nil
	}

	apiClient, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T.", providerData))

		return nil
	}

	return apiClient
}

// waitFor reads the resource until done says it is finished, an error, or the
// timeout. done returns true when the wait is over, and an error to stop it.
func waitFor(ctx context.Context, timeout time.Duration, done func(context.Context) (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for {
		finished, err := done(ctx)
		if err != nil || finished {
			return err
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("still not done after %s", timeout)
		case <-time.After(pollInterval):
		}
	}
}

// stringOrNull is a state value for a string the API may leave out.
func stringOrNull(value *string) types.String {
	if value == nil || *value == "" {
		return types.StringNull()
	}

	return types.StringValue(*value)
}

// setIfKnown puts a configured value in a request body, and leaves out one the
// configuration does not set, so the API keeps or picks its own.
func setIfKnown(body map[string]any, key string, value interface {
	IsNull() bool
	IsUnknown() bool
}, read func() any,
) {
	if value.IsNull() || value.IsUnknown() {
		return
	}
	body[key] = read()
}
