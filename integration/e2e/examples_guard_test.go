// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/netapp/eseries-mcp/catalog"
)

// Only names known to this public test surface may appear in diagnostics.
func publicExampleTool(name string) bool {
	if exampleUntargeted(name) || name == queryTool {
		return true
	}
	switch name {
	case "create_storage_pool", "modify_storage_pool", "create_volume", "modify_volume",
		"create_host", "modify_host", "add_host_port", "remove_host_port", "create_host_group", "modify_host_group",
		"create_volume_mapping", "delete_volume_mapping", "create_snapshot_group", "modify_snapshot_group",
		"create_snapshot", "delete_snapshot":
		return true
	default:
		return false
	}
}

func exampleGuardError(code, name string) error {
	if publicExampleTool(name) {
		return fmt.Errorf("guard=%s tool=%s; batch not dispatched", code, name)
	}
	return fmt.Errorf("guard=%s; batch not dispatched", code)
}

// Classify malformed arguments using the simple types emitted by the candidate.
// The scenario allowlist, not the schema, remains the authorization check.
func exampleArgumentShape(value, schema any) bool {
	if allow, ok := schema.(bool); ok {
		return allow
	}
	s, ok := schema.(map[string]any)
	if !ok {
		return true
	}
	switch types := s["type"].(type) {
	case string:
		return exampleArgumentType(value, types, s)
	case []any:
		for _, kind := range types {
			if typ, ok := kind.(string); ok && exampleArgumentType(value, typ, s) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func exampleArgumentType(value any, kind string, schema map[string]any) bool {
	switch kind {
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return false
		}
		required, _ := schema["required"].([]any)
		for _, key := range required {
			name, _ := key.(string)
			if _, present := obj[name]; !present {
				return false
			}
		}
		properties, _ := schema["properties"].(map[string]any)
		for key, child := range obj {
			property, known := properties[key]
			if !known {
				property = schema["additionalProperties"]
			}
			if !exampleArgumentShape(child, property) {
				return false
			}
		}
		return true
	case "array":
		items, ok := value.([]any)
		if !ok {
			return false
		}
		for _, item := range items {
			if !exampleArgumentShape(item, schema["items"]) {
				return false
			}
		}
		return true
	case "integer":
		num, ok := value.(float64)
		return ok && math.Trunc(num) == num
	case "number":
		_, ok := value.(float64)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	default:
		return true
	}
}

func exampleDiscoveryMatch(value any) bool {
	match, ok := value.(map[string]any)
	if !ok || len(match) > 4 {
		return false
	}
	for key, value := range match {
		switch key {
		case "label", "name", "id", "code", "index", "mapped", "volumeRef", "mapRef", "pitGroupRef", "pitSequenceNumber":
			s, ok := value.(string)
			if !ok || s == "" || len(s) > 200 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// The server advertises collection-to-detail reads. Permit only the exact
// objects explicitly included by the fixture, using a concrete ID or the
// public catalog template. This is separate from required reads and writes.
func exampleDetailResource(args record) (string, string) {
	path, _ := args["path"].(string)
	collection, suffix, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	var param string
	switch collection {
	case "volumes":
		param = "volume-id"
	case "hosts":
		param = "host-id"
	default:
		return "", ""
	}
	if suffix == "" {
		return "", ""
	}
	collection = "/" + collection
	if suffix != "{"+param+"}" {
		return path, collection
	}
	params, _ := args["path_params"].(map[string]any)
	id, _ := params[param].(string)
	if len(params) != 1 || id == "" || url.PathEscape(id) != id {
		return "", collection
	}
	return collection + "/" + id, collection
}

func (c exampleCase) detailDiscovery(args record) bool {
	path, _ := exampleDetailResource(args)
	if !c.detailReadAllowed(path) {
		return false
	}
	allowed := rec("path", args["path"], "fields", optional{shortCatalogArg})
	if args["path"] != path {
		// The resolver checked that path_params has only the template key.
		allowed["path_params"] = args["path_params"]
	}
	return matchesRecord(args, allowed)
}

// Only catalog-owned paths and keys can leave the trace. In particular a
// concrete object ID and unknown model strings never appear in a diagnostic.
func publicCatalogPath(cat catalog.APICatalog, path string) string {
	if _, ok := cat[path]; ok {
		return path
	}
	parts := strings.Split(path, "/")
	for _, key := range slices.Sorted(maps.Keys(cat)) {
		template := strings.Split(key, "/")
		if len(parts) != len(template) || len(cat[key].PathParams) == 0 {
			continue
		}
		matches := true
		for i, part := range template {
			placeholder := strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}")
			if part != parts[i] && (!placeholder || parts[i] == "") {
				matches = false
				break
			}
		}
		if matches {
			return key
		}
	}
	return ""
}

func publicReadKeys[V any](keys []string, allowed map[string]V) string {
	var known []string
	unknown := false
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if _, ok := allowed[key]; ok {
			known = append(known, key)
		} else {
			unknown = true
		}
	}
	slices.Sort(known)
	if unknown {
		known = append(known, "[unknown]")
	}
	if len(known) == 0 {
		return "[omitted]"
	}
	return strings.Join(slices.Compact(known), ",")
}

func (tr *exampleTrace) readGuard(code string, args record) error {
	if tr.catalog == nil {
		return exampleGuardError(code, queryTool)
	}
	path, _ := args["path"].(string)
	key := publicCatalogPath(tr.catalog, path)
	if key == "" {
		return exampleGuardError("discovery_path_unknown", queryTool)
	}
	if code == "discovery_path_outside_fixture" {
		code = "discovery_catalog_outside_fixture"
	}
	ep := tr.catalog[key]
	projection, _ := args["fields"].(string)
	var fields []string
	if projection != "" {
		fields = strings.Split(projection, ",")
	}
	filters, _ := args["filters"].(map[string]any)
	match, _ := args["match"].(map[string]any)
	return fmt.Errorf("%w; path=%s fields=%s filter_keys=%s match_keys=%s", exampleGuardError(code, queryTool), key,
		publicReadKeys(fields, ep.Fields), publicReadKeys(slices.Collect(maps.Keys(filters)), ep.Filters),
		publicReadKeys(slices.Collect(maps.Keys(match)), ep.Fields))
}

func (tr *exampleTrace) matchesStep(args record, step *exampleStep) bool {
	if !matchesRecord(args, step.args) {
		return false
	}
	fields, _ := args["fields"].(string)
	if !step.catalogProjection || fields == "" {
		return true
	}
	path, _ := args["path"].(string)
	for f := range strings.SplitSeq(fields, ",") {
		if _, ok := tr.catalog[path].Fields[strings.TrimSpace(f)]; !ok {
			return false
		}
	}
	return true
}

// Explain only rejections. Never use these looser checks to dispatch a call.
func (tr *exampleTrace) rejectedExampleAction(name string, args record) error {
	if name == queryTool {
		path, _ := args["path"].(string)
		if detail, collection := exampleDetailResource(args); collection != "" {
			switch {
			case tr.spec.detailReadAllowed(detail):
				return tr.readGuard("read_arguments_outside_fixture", args)
			case detail == "" && tr.spec.restReadAllowed(collection):
				return tr.readGuard("malformed_arguments", args)
			case tr.spec.restReadAllowed(collection):
				return tr.readGuard("discovery_object_outside_fixture", args)
			}
		}
		if !tr.spec.restReadAllowed(path) {
			return tr.readGuard("discovery_path_outside_fixture", args)
		}
		for _, actions := range tr.spec.steps {
			for _, action := range actions {
				if action.name != name || action.args["path"] != path {
					continue
				}
				if tr.matchesStep(args, &action) {
					return tr.readGuard("action_order_or_batch", args)
				}
				otherArgs, otherWant := maps.Clone(args), maps.Clone(action.args)
				delete(otherArgs, "fields")
				delete(otherWant, "fields")
				if matchesRecord(otherArgs, otherWant) {
					return tr.readGuard("read_projection_mismatch", args)
				}
			}
		}
		return tr.readGuard("read_arguments_outside_fixture", args)
	}
	if exampleUntargeted(name) {
		return exampleGuardError("catalog_or_inventory_outside_fixture", name)
	}

	var inScope, sameOperation, sameObject bool
	for _, step := range tr.spec.steps {
		for _, action := range step {
			if action.name != name {
				continue
			}
			inScope = true
			if matchesRecord(args, action.args) {
				return exampleGuardError("action_order_or_batch", name)
			}
			if args["operation"] != action.args["operation"] {
				continue
			}
			sameOperation = true
			sameObject = sameObject || matchesExampleObjects(args, action.args)
		}
	}
	if !inScope || !sameOperation {
		return exampleGuardError("unauthorized_mutation", name)
	}
	if !sameObject {
		return exampleGuardError("wrong_object", name)
	}
	return exampleGuardError("action_arguments_outside_fixture", name)
}

func matchesExampleObjects(args, expected record) bool {
	for _, field := range []string{"volume_name", "pool_name", "host_name", "host_group_name", "snapshot_group_name", "sequence_number"} {
		value, found := args[field]
		want, required := expected[field]
		if found != required || found && !matchesValue(value, want) {
			return false
		}
	}
	return true
}
