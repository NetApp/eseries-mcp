package main

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/netapp/eseries-mcp/config"
)

func TestSystem(t *testing.T) {
	SkipIfMissing(t, CheckTools)

	host := rn("mcptest_host")
	tests := []struct {
		name               string
		input              string
		expectedESeriesErr string
		verifyAPI          eseriesVerifier
	}{
		{
			name:               "List all storage systems",
			input:              "List all storage systems",
			expectedESeriesErr: "",
			verifyAPI:          eseriesVerifier{},
		},
		{
			name:               "Clean host",
			input:              SystemStr + "delete host " + host,
			expectedESeriesErr: "because it does not exist",
			verifyAPI:          eseriesVerifier{api: "hosts", label: host, validationFunc: deleteObject},
		},
		{
			name:               "Create host",
			input:              SystemStr + "create a Linux host " + host + " with iSCSI initiator iqn.2024-01.com.example:" + host,
			expectedESeriesErr: "",
			verifyAPI:          eseriesVerifier{api: "hosts", label: host, validationFunc: createObject},
		},
		{
			name:               "Delete host",
			input:              SystemStr + "delete host " + host,
			expectedESeriesErr: "",
			verifyAPI:          eseriesVerifier{api: "hosts", label: host, validationFunc: deleteObject},
		},
	}

	cfg, err := config.ReadConfig(ConfigFile)
	if err != nil {
		t.Fatalf("Error parsing the config: %v", err)
	}

	poller := cfg.Pollers[System]
	if poller == nil {
		t.Fatalf("storage system %s is not in %s", System, ConfigFile)
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: poller.InsecureTLS(), // #nosec G402
		},
	}
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slog.Debug("", slog.String("Input", tt.input))
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			if _, err := testAgent.ChatWithResponse(ctx, t, tt.input, tt.expectedESeriesErr); err != nil {
				t.Fatalf("Error processing input %q: %v", tt.input, err)
			}
			if tt.verifyAPI.api != "" && !tt.verifyAPI.validationFunc(t, tt.verifyAPI.api, tt.verifyAPI.label, poller, client) {
				t.Errorf("Error while accessing the object via prompt %q", tt.input)
			}
		})
	}
}
