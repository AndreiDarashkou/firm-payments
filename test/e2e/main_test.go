//go:build e2e

// Package e2e tests the running cluster (nginx → app replicas → Postgres) over HTTP only,
// as a client sees it (ADR 0006). Start the cluster with `make up`, run with `make e2e`.
package e2e

import (
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// baseURL is the cluster entry point: nginx from `make up` unless BASE_URL says otherwise.
var baseURL = "http://localhost:8080"

// client is shared by all tests; enough idle connections for the parallel scenarios.
var client = &http.Client{
	Timeout:   30 * time.Second,
	Transport: &http.Transport{MaxIdleConns: 200, MaxIdleConnsPerHost: 200},
}

func TestMain(m *testing.M) {
	if v := os.Getenv("BASE_URL"); v != "" {
		baseURL = v
	}
	if err := waitForCluster(15 * time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: %v\nstart the cluster first: make up\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// waitForCluster polls /healthz until it answers 200 or the timeout passes: right after
// `make up` the replicas may still be starting.
func waitForCluster(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			err = fmt.Errorf("status %d", resp.StatusCode)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s/healthz not ready after %s: %w", baseURL, timeout, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}
