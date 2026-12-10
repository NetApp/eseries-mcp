// © 2026 NetApp Inc., and its contributors

package rest

import (
	"context"
	"fmt"
	"strings"

	"github.com/netapp/eseries-mcp/eseries"
)

func validateReference(kind, ref string) error {
	if ref == "" || ref == "." || ref == ".." || ref == eseries.NullRef ||
		strings.TrimSpace(ref) != ref || strings.ContainsAny(ref, "/\\%") {
		return fmt.Errorf("storage system returned an invalid %s identifier; request not sent", kind)
	}
	return nil
}

// The embedded Web Services API cannot filter collections by name, so objects are looked up
// by fetching the collection and matching the user label.

// findByLabel returns the single item whose label equals name.
func findByLabel[T any](items []T, label func(T) string, kind, name string) (T, error) {
	var (
		match T
		count int
	)
	for _, item := range items {
		if label(item) == name {
			match = item
			count++
		}
	}
	if count == 0 {
		return match, fmt.Errorf("failed to get %s=%s because it does not exist", kind, name)
	}
	if count != 1 {
		return match, fmt.Errorf("failed to get %s=%s because there are %d matching records", kind, name, count)
	}
	return match, nil
}

func lookup[T any](ctx context.Context, c *Client, resource string, label func(T) string, kind, name string) (T, error) {
	var items []T
	if err := c.getJSON(ctx, resource, &items); err != nil {
		var zero T
		return zero, err
	}
	return findByLabel(items, label, kind, name)
}
