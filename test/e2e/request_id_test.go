//go:build e2e

package e2e

import (
	"net/http"
	"testing"
)

// Every response carries X-Request-ID, the id under which nginx and the app log the request.
func TestRequestID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		incoming string // sent by the client; "" sends none
		wantSame bool   // the response echoes the incoming id
	}{
		{name: "client id is kept end to end", incoming: "e2e-trace-0001", wantSame: true},
		{name: "no client id: one is assigned"},
		{name: "malformed client id is replaced", incoming: "bad id with spaces"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req, err := http.NewRequest(http.MethodGet, baseURL+"/healthz", nil)
			if err != nil {
				t.Fatal(err)
			}
			if tt.incoming != "" {
				req.Header.Set("X-Request-ID", tt.incoming)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()

			got := resp.Header.Get("X-Request-ID")
			switch {
			case got == "":
				t.Error("no X-Request-ID in the response")
			case tt.wantSame && got != tt.incoming:
				t.Errorf("X-Request-ID = %q, want %q", got, tt.incoming)
			case !tt.wantSame && got == tt.incoming:
				t.Errorf("X-Request-ID = %q, want it replaced", got)
			}
		})
	}
}
