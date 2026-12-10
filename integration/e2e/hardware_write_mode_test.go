// © 2026 NetApp Inc., and its contributors

package e2e

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestHardwareWritePollerSettings(t *testing.T) {
	const id = "create-host-group"
	for _, tt := range []struct {
		name string
		opts hardwareWrite
		ok   bool
	}{
		{"same-poller", hardwareWrite{Case: id, ExpectedWWN: "synthetic-wwn", UseReadPoller: true}, true},
		{"separate-poller", hardwareWrite{Case: id, ExpectedWWN: "synthetic-wwn", ArrayConfig: "synthetic.yaml", SystemName: "writer"}, true},
		{"implicit-reuse", hardwareWrite{Case: id, ExpectedWWN: "synthetic-wwn"}, false},
		{"duplicate-poller", hardwareWrite{Case: id, ExpectedWWN: "synthetic-wwn", ArrayConfig: "synthetic.yaml", SystemName: "reader"}, false},
		{"conflicting-modes", hardwareWrite{Case: id, ExpectedWWN: "synthetic-wwn", UseReadPoller: true, SystemName: "writer"}, false},
		{"missing-case", hardwareWrite{ExpectedWWN: "synthetic-wwn", UseReadPoller: true}, false},
		{"missing-pin", hardwareWrite{Case: id, UseReadPoller: true}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := hardwareSettings{Backend: "hardware", ArrayConfig: "synthetic.yaml", SystemName: "reader", Write: &tt.opts,
				Model: modelSettings{Endpoint: "http://127.0.0.1/v1/chat/completions", Name: "synthetic", NoAuth: true}}
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "synthetic.json")
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			got, _, err := loadHardwareSettings(path, func(string) string { return "" })
			if (err == nil) != tt.ok {
				t.Fatalf("unexpected settings acceptance: %v", err)
			}
			if tt.ok && tt.opts.UseReadPoller {
				p, name, err := got.writePoller()
				if err != nil || p != got.ArrayConfig || name != got.SystemName {
					t.Fatal("explicit reuse did not resolve exactly to the read poller")
				}
			}
		})
	}
}

func TestHardwareSamePollerWriteOptIn(t *testing.T) {
	const id = "create-host-group"
	array, cfg := newHardwareTestArray(t)
	enableSyntheticSamePoller(array, &cfg)
	cfg.Write.Case = id
	read, err := openHardware(t, cfg.ArrayConfig, cfg.SystemName)
	if err != nil {
		t.Fatal(err)
	}
	if _, read.identity, err = read.identify(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := array.copyState()
	cases := publishedCases()
	for _, tt := range []struct {
		name, selected string
		change         func(*hardwareSettings, *hardwareController)
	}{
		{name: "unselected"},
		{name: "different-selection", selected: "delete-host"},
		{name: "no-write-block", selected: id, change: func(c *hardwareSettings, _ *hardwareController) { c.Write = nil }},
		{name: "wrong-pin", selected: id, change: func(c *hardwareSettings, _ *hardwareController) { c.Write.ExpectedWWN = "different-wwn" }},
		{name: "changed-identity", selected: id, change: func(_ *hardwareSettings, r *hardwareController) { r.identity.ID = "different-id" }},
		{name: "changed-tls", selected: id, change: func(_ *hardwareSettings, r *hardwareController) { r.insecureTLS = !r.insecureTLS }},
		{name: "changed-origin", selected: id, change: func(_ *hardwareSettings, r *hardwareController) { r.origin = "https://127.0.0.1:1" }},
		{name: "changed-credential", selected: id, change: func(_ *hardwareSettings, r *hardwareController) { r.password = "other-synthetic-password" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			opts, badRead := *cfg.Write, *read
			badCfg := cfg
			badCfg.Write = &opts
			if tt.change != nil {
				tt.change(&badCfg, &badRead)
			}
			if w, err := openHardwareWriter(t.Context(), t, badCfg, &badRead, id, tt.selected, cases[id]); w != nil || err == nil {
				t.Fatal("granted a write transport without the exact opt-in and matched identity")
			}
		})
	}
	write, err := openHardwareWriter(t.Context(), t, cfg, read, id, id, cases[id])
	if err != nil || write == read || !write.writeEnabled || read.writeEnabled {
		t.Fatal("explicit opt-in must enable only the independently pinned writer")
	}
	cfg.Write.Case = "controllers"
	if w, err := openHardwareWriter(t.Context(), t, cfg, read, "controllers", "controllers", cases["controllers"]); w != nil || err == nil {
		t.Fatal("a read case was granted a write transport")
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		path := hwHost
		if method == http.MethodDelete {
			path += "/private-existing-host"
		}
		if _, status, err := read.request(t.Context(), method, path, "", []byte(`{"name":"synthetic-extra"}`)); err == nil || status != 0 {
			t.Error("read transport reached upstream with a non-GET request using a writable credential")
		}
	}
	if array.writes != 0 || !jsonEqual(before, array.copyState()) {
		t.Fatal("write-transport selection or a rejected read request changed the synthetic array")
	}
}
