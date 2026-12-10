// © 2026 NetApp Inc., and its contributors

package cmd

import (
	"path/filepath"
	"testing"

	"github.com/netapp/eseries-mcp/assert"
	"github.com/netapp/eseries-mcp/catalog"
)

const testSwagger = `{
  "swagger": "2.0",
  "info": {"version": "12.20.00.0110"},
  "paths": {
    "/storage-systems": {"get": {"summary": "Get the storage systems"}},
    "/storage-systems/{system-id}": {"get": {"summary": "Get a storage system", "responses": {"200": {"schema": {"$ref": "#/definitions/StorageSystem"}}}}},
    "/storage-systems/{system-id}/volumes": {
      "get": {
        "summary": "Get the list of volumes",
        "tags": ["Volumes"],
        "produces": ["application/json"],
        "parameters": [{"name": "system-id", "in": "path", "type": "string"}],
        "responses": {"200": {"schema": {"type": "array", "items": {"$ref": "#/definitions/VolumeEx"}}}}
      },
      "post": {"summary": "Create a volume"}
    },
    "/storage-systems/{system-id}/volumes/{volume-id}": {
      "get": {
        "summary": "Gets a given volume",
        "parameters": [
          {"name": "system-id", "in": "path", "type": "string"},
          {"name": "volume-id", "in": "path", "description": "The volume id.", "type": "string"}
        ],
        "responses": {"200": {"schema": {"$ref": "#/definitions/VolumeEx"}}}
      }
    },
    "/storage-systems/{system-id}/drives/drive-log-data": {"get": {"summary": "Drive logs", "produces": ["application/octet-stream"]}},
    "/storage-systems/{system-id}/old-thing": {"get": {"summary": "Old", "deprecated": true}},
    "/storage-systems/{system-id}/support-data": {"get": {"summary": "Support data"}},
    "/storage-systems/{system-id}/mel-events": {
      "get": {
        "description": "Gets the MEL events.\nMore detail.",
        "parameters": [{"name": "count", "in": "query", "type": "integer", "description": "Number of <b>events</b>"}, {"name": "critical", "in": "query", "type": "string"}],
        "responses": {"200": {"schema": {"type": "array", "items": {"properties": {"sequenceNumber": {"description": "Event number"}}}}}}
      }
    }
  },
  "definitions": {
    "VolumeEx": {"properties": {"label": {"description": "The volume label"}, "capacity": {"type": "string"}}},
    "StorageSystem": {"properties": {"name": {}}}
  }
}`

func TestGenerateAPICatalog(t *testing.T) {
	out := filepath.Join(t.TempDir(), "catalog.json")
	assert.Nil(t, generateAPICatalog([]byte(testSwagger), out))

	cat, ver, err := catalog.Load(out)
	assert.Nil(t, err)
	assert.Equal(t, ver, "12.20.00.0110")

	paths := make([]string, 0, len(cat))
	for _, r := range cat.ListAll() {
		paths = append(paths, r.Path)
	}
	assert.Equal(t, paths, []string{"/", "/mel-events", "/volumes", "/volumes/{volume-id}"})

	vols := cat["/volumes"]
	assert.Equal(t, vols.Summary, "Get the list of volumes")
	assert.Equal(t, vols.Tags, []string{"Volumes"})
	assert.Equal(t, vols.Fields, map[string]catalog.FieldInfo{"label": {Desc: "The volume label"}, "capacity": {}})
	assert.Nil(t, vols.PathParams)

	assert.Equal(t, cat["/volumes/{volume-id}"].PathParams, map[string]catalog.PathParamInfo{"volume-id": {Desc: "The volume id."}})

	mel := cat["/mel-events"]
	assert.Equal(t, mel.Summary, "Gets the MEL events")
	assert.Equal(t, mel.Filters, map[string]catalog.FilterInfo{"count": {Type: "integer", Desc: "Number of events"}, "critical": {}})
	assert.Equal(t, mel.Fields, map[string]catalog.FieldInfo{"sequenceNumber": {Desc: "Event number"}})
}
