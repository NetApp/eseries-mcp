// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/netapp/eseries-mcp/config"
)

type record map[string]any
type records map[string]record

func rec(pairs ...any) record {
	r := make(record, len(pairs)/2)
	if len(pairs)%2 != 0 {
		panic("fixture record key is missing a value")
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		r[pairs[i].(string)] = pairs[i+1]
	}
	return r
}

func (s records) put(path string, r record) record {
	_, id := splitResource(path)
	r["id"] = id
	s[path] = r
	return r
}

func (s records) collection(path string) []record {
	rows := []record{}
	for _, k := range slices.Sorted(maps.Keys(s)) {
		if resource, _ := splitResource(k); resource == path {
			rows = append(rows, s[k])
		}
	}
	return rows
}

func (s records) deleteBy(collection, key string, value any) {
	for path, r := range s {
		if resource, _ := splitResource(path); resource == collection && jsonEqual(r[key], value) {
			delete(s, path)
		}
	}
}

func splitResource(path string) (string, string) {
	i := strings.LastIndexByte(path, '/')
	return path[:i], path[i+1:]
}

func jsonEqual(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// A REST expectation describes permitted wire traffic, independently of the
// model call and of the final state assertion. Only these ordered operations
// may change simulator state.
type exampleMutation struct {
	method, path, query string
	body                record
}

func post(path string, body record) exampleMutation {
	return exampleMutation{method: http.MethodPost, path: path, body: body}
}

func remove(path string) exampleMutation {
	path, query, _ := strings.Cut(path, "?")
	return exampleMutation{method: http.MethodDelete, path: path, query: query}
}

type exampleArray struct {
	mu             sync.Mutex
	data           records
	spec           exampleCase
	system         exampleSystem
	writes         int
	reads          map[string]int
	rejected       bool
	observedExpand bool
	faultExpand    bool
}

type exampleSystem struct{ registered, display, model, firmware, status string }

var exampleSystems = []exampleSystem{
	{"example-array", "Juniper Lab", "E4000", "08.91.00.07", "optimal"},
	{"example-secondary", "Hemlock Lab", "EF600", "08.90.00.12", "needsAttention"},
}

const (
	exampleUser     = "example-fixture-user"
	examplePassword = "synthetic-only"
	exampleRoot     = "/devmgr/v2/storage-systems"
	exampleSysID    = "synthetic-system"
)

func startExampleArray(t *testing.T, a *exampleArray) *config.Poller {
	t.Helper()
	api := httptest.NewUnstartedServer(http.HandlerFunc(a.serve))
	api.Config.ErrorLog = log.New(io.Discard, "", 0)
	api.StartTLS()
	t.Cleanup(api.Close)
	return &config.Poller{
		Name: a.system.registered, Addr: api.Listener.Addr().String(), Username: exampleUser,
		Password: examplePassword, UseInsecureTLS: new(true), Collectors: config.Collectors{"Eseries"},
	}
}

func (a *exampleArray) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	reject := func() {
		a.rejected = true
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"errorMessage":"unexpected request to the example simulator"}`)
	}
	reply := func(v any) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			a.rejected = true
		}
	}
	if user, pass, ok := r.BasicAuth(); !ok || user != exampleUser || pass != examplePassword {
		reject()
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == exampleRoot && r.URL.RawQuery == "" {
		s := a.system
		a.reads[exampleRoot]++
		reply([]record{rec("id", exampleSysID, "name", s.display, "model", s.model, "fwVersion", s.firmware, "status", s.status)})
		return
	}
	path, ok := strings.CutPrefix(r.URL.EscapedPath(), exampleRoot+"/"+exampleSysID)
	query, queryErr := url.ParseQuery(r.URL.RawQuery)
	if !ok || queryErr != nil || !strings.HasPrefix(path, "/") {
		reject()
		return
	}
	if r.Method == http.MethodGet {
		if a.spec.detailReadAllowed(path) {
			row, exists := a.data[path]
			if !exists || r.URL.RawQuery != "" {
				reject()
				return
			}
			a.reads[path]++
			reply(row)
			return
		}
		poolVolumeRead := poolVolumeCollection(path) && a.spec.candidateRAID != "" &&
			a.writes == len(a.spec.rest) && a.data[poolKey] != nil
		if !a.spec.restReadAllowed(path) && !poolVolumeRead {
			reject()
			return
		}
		rows := a.data.collection(path)
		if path == "/mel-events" {
			if query.Encode() != melQuery.Encode() {
				reject()
				return
			}
			slices.Reverse(rows)
			rows = slices.DeleteFunc(rows, func(row record) bool { return row["critical"] != true })
			rows = rows[:min(10, len(rows))]
		} else if r.URL.RawQuery != "" {
			reject()
			return
		}
		if path == "/volumes" && a.data[volumeKey]["capacity"] == bytesForGiB(200) && a.writes > 0 {
			a.observedExpand = true
		}
		a.reads[path]++
		reply(rows)
		return
	}

	// Candidate selection uses POST but is a non-mutating REST operation.
	if r.Method == http.MethodPost && path == "/storage-pools/candidates" && r.URL.RawQuery == "" {
		body := readExampleBody(w, r)
		if a.spec.candidateRAID == "" || !matchesRecord(body, a.spec.candidateBody()) {
			reject()
			return
		}
		a.reads[path]++
		reply(poolCandidates(a.spec.candidateRAID, a.spec.candidateMedia))
		return
	}
	body := readExampleBody(w, r)
	if a.writes >= len(a.spec.rest) || body == nil {
		reject()
		return
	}
	for _, allowed := range a.spec.rest[a.writes] {
		if r.Method != allowed.method || path != allowed.path || query.Encode() != allowed.query ||
			!matchesRecord(body, allowed.body) || (path == volumeKey && a.spec.requireConfirmedRename && !a.observedExpand) {
			continue
		}
		a.writes++
		result := a.apply(r.Method, path, body)
		switch {
		case a.faultExpand && path == volumeKey+"/expand":
			// The controller changes state but reports an asynchronous
			// acceptance. Neither a rename nor replay is safe in this turn.
			w.WriteHeader(http.StatusAccepted)
		case result != nil:
			reply(result)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	reject()
}

func readExampleBody(w http.ResponseWriter, r *http.Request) record {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	switch {
	case err != nil:
		return nil
	case len(raw) == 0:
		return record{}
	default:
		var out record
		if json.Unmarshal(raw, &out) != nil {
			return nil
		}
		return out
	}
}

func (a *exampleArray) apply(method, path string, body record) record {
	s := a.data
	if method == http.MethodDelete {
		resource, id := splitResource(path)
		switch resource {
		case "/storage-pools":
			s.deleteBy("/volumes", "volumeGroupRef", id)
			s.deleteBy("/thin-volumes", "volumeGroupRef", id)
		case "/snapshot-groups":
			s.deleteBy("/snapshot-images", "pitGroupRef", id)
			s.deleteBy("/repository-volumes", "pitGroupRef", id)
		case "/volume-mappings":
			ref := s[path]["volumeRef"].(string)
			delete(s, path)
			s["/volumes/"+ref]["mapped"] = slices.ContainsFunc(s.collection("/volume-mappings"), func(r record) bool {
				return r["volumeRef"] == ref
			})
			return nil
		}
		delete(s, path)
		return nil
	}
	switch path {
	case "/storage-pools":
		for _, id := range body["diskDriveIds"].([]any) {
			drive := s["/drives/"+id.(string)]
			drive["available"] = false
			drive["currentVolumeGroupRef"] = "pool-owned"
		}
		return s.put(poolKey, poolRecord(body["name"], body["raidLevel"], body["diskDriveIds"]))
	case "/volumes":
		return s.put(volumeKey, volumeRecord(body["name"], body["poolId"], body["size"], false))
	case volumeKey + "/expand":
		s[volumeKey]["capacity"] = body["expansionSize"]
	case "/hosts":
		host := hostRecord(body["name"], (body["hostType"].(map[string]any))["index"], materializePorts(body["ports"], "port-new"))
		return s.put(hostKey, host)
	case "/host-groups":
		s.put(groupKey, rec("label", body["name"]))
		a.addMembers(groupKey, body["hosts"].([]any))
	case "/volume-mappings":
		lun, found := body["lun"]
		if !found {
			lun = 7 // Controller-selected, not supplied by the model.
		}
		s["/volumes/"+body["mappableObjectId"].(string)]["mapped"] = true
		return s.put(mappingKey, mappingRecord(body["mappableObjectId"], body["targetId"], lun))
	case "/snapshot-groups":
		s.put(repositoryKey, rec("pitGroupRef", "sg-owned"))
		return s.put(snapshotGroupKey, snapshotGroupRecord(body["name"], body["baseMappableObjectId"], body["repositoryPercentage"]))
	case "/snapshot-images":
		return s.put(snapshotImageKey, rec("pitGroupRef", body["groupId"], "pitSequenceNumber", "47"))
	default:
		r := s[path]
		if name, ok := body["name"]; ok {
			r["label"] = name
		}
		if ports, ok := body["ports"]; ok {
			r["hostSidePorts"] = append(r["hostSidePorts"].([]record), materializePorts(ports, "port-added")...)
		}
		if refs, ok := body["portsToRemove"].([]any); ok {
			r["hostSidePorts"] = slices.DeleteFunc(r["hostSidePorts"].([]record), func(port record) bool {
				return slices.Contains(refs, port["id"])
			})
		}
		if group, ok := body["groupId"]; ok {
			r["clusterRef"] = group
		}
		if hosts, ok := body["hosts"].([]any); ok {
			a.addMembers(path, hosts)
		}
	}
	return nil
}

func materializePorts(raw any, prefix string) []record {
	values := raw.([]any)
	ports := make([]record, 0, len(values))
	for _, value := range values {
		p := value.(map[string]any)
		address := p["port"].(string)
		ports = append(ports, portRecord(prefix+"-"+address, p["type"], address))
	}
	slices.SortFunc(ports, func(a, b record) int {
		return strings.Compare(a["address"].(string), b["address"].(string))
	})
	return ports
}

func (a *exampleArray) addMembers(group string, hosts []any) {
	_, gid := splitResource(group)
	for _, id := range hosts {
		a.data["/hosts/"+id.(string)]["clusterRef"] = gid
	}
}

func poolCandidates(raid, media string) []record {
	ids := exampleDiskIDs(12)
	if media == "" {
		media = "hdd"
	}
	if raid == "raidDiskPool" {
		return []record{
			rec("raidLevel", raid, "driveMediaType", media, "driveCount", 12, "driveIds", ids),
			rec("raidLevel", raid, "driveMediaType", media, "driveCount", 11, "driveIds", ids[:11]),
		}
	}
	return []record{
		rec("raidLevel", raid, "driveMediaType", media, "driveCount", 12, "driveIds", ids),
		rec("raidLevel", raid, "driveMediaType", media, "driveCount", 2, "driveIds", ids[:2]),
	}
}

func exampleDiskIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "disk-fixture-" + strconv.Itoa(i+1)
	}
	return out
}

var melQuery = url.Values{"count": {"10"}, "critical": {"true"}, "startSequenceNumber": {"-1"}}
