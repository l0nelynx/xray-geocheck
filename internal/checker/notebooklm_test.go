package checker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestNotebookLMFollowUp(t *testing.T) {
	const report = `{"sequence":9007199254740993,"stash_checks":[{"id":"other","state":"available"},{"id":"notebooklm_access","state":"error","detail":"unexpected destination notebook.google.com","rtt_ms":15,"extra":42}]}`
	const socksAddr = "127.0.0.1:23456"
	for _, tc := range []struct {
		name, location, state string
		status                int
	}{
		{"Google sign-in", "https://accounts.google.com/ServiceLogin?continue=notebook", "available", 302},
		{"regional refusal", "https://notebook.google/?location=unsupported", "blocked", 302},
		{"refusal before sign-in", "https://accounts.google.com/ServiceLogin?location=unsupported", "blocked", 302},
		{"public page", "", "error", 200},
		{"unrelated redirect", "https://example.org/ServiceLogin", "error", 302},
		{"unexpected Google page", "https://accounts.google.com/help", "error", 302},
		{"HTTP failure", "https://accounts.google.com/ServiceLogin", "error", 503},
		{"network failure", "", "error", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := refineNotebookLM(context.Background(), []byte(report), socksAddr, func(_ context.Context, proxy, target string) (*http.Response, error) {
				if proxy != socksAddr || target != notebookLogin {
					t.Fatalf("unexpected request via %s to %s", proxy, target)
				}
				if tc.status == 0 {
					return nil, errors.New("connection failed")
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {tc.location}}, Body: http.NoBody}, nil
			})
			var parsed struct {
				Sequence int64
				Checks   []struct {
					ID, State, Detail string
					Extra             int
					RTT               float64 `json:"rtt_ms"`
				} `json:"stash_checks"`
			}
			if err := json.Unmarshal(got, &parsed); err != nil {
				t.Fatal(err)
			}
			if parsed.Sequence != 9007199254740993 || len(parsed.Checks) != 2 || parsed.Checks[0].ID != "other" || parsed.Checks[0].State != "available" {
				t.Fatalf("unrelated report data changed: %s", got)
			}
			row := parsed.Checks[1]
			if row.State != tc.state || row.Detail == "" || strings.HasPrefix(row.Detail, "unexpected destination") || row.Extra != 42 || row.RTT < 15 {
				t.Fatalf("unexpected NotebookLM result: %s", got)
			}
		})
	}
}

func TestNotebookLMSkipsOtherResults(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"stash_checks":[{"id":"notebooklm_access","state":"blocked","detail":"not offered in this country"}]}`,
		`{"stash_checks":[{"id":"notebooklm_access","state":"available","detail":"sign-in required"}]}`,
		`{"stash_checks":[{"id":"notebooklm_access","state":"error","detail":"request failed"}]}`,
		`{"stash_checks":[{"id":"another_service","state":"error","detail":"unexpected destination notebook.google.com"}]}`,
	} {
		got := refineNotebookLM(context.Background(), []byte(raw), "", func(context.Context, string, string) (*http.Response, error) {
			t.Fatal("unexpected follow-up request")
			return nil, nil
		})
		if string(got) != raw {
			t.Fatalf("unexpected report change: %s", got)
		}
	}
}
