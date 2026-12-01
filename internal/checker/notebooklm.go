package checker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// The sign-in link on Notebook's public landing page. Read the redirect before
// following it so a generic Google Accounts page cannot obscure the outcome.
const notebookLogin = "https://notebook.google.com/login?continue=https%3A%2F%2Fnotebook.google.com%2F%3Ffrom%3Dtrynow"

func refineNotebookLM(ctx context.Context, raw json.RawMessage, socksAddr string, get func(context.Context, string, string) (*http.Response, error)) json.RawMessage {
	var report map[string]json.RawMessage
	var checks []json.RawMessage
	if json.Unmarshal(raw, &report) != nil || json.Unmarshal(report["stash_checks"], &checks) != nil {
		return raw
	}
	for i, check := range checks {
		var row struct{ ID, State, Detail string }
		if json.Unmarshal(check, &row) != nil || row.ID != "notebooklm_access" ||
			row.State != "error" || row.Detail != "unexpected destination notebook.google.com" {
			continue
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(check, &fields) != nil {
			return raw
		}
		start := time.Now()
		resp, err := get(ctx, socksAddr, notebookLogin)
		state, detail := "error", "Notebook host reached, but the sign-in request failed"
		if err == nil {
			resp.Body.Close()
			state, detail = notebookLoginResult(resp)
		}
		fields["state"], _ = json.Marshal(state)
		fields["detail"], _ = json.Marshal(detail)
		// Include the follow-up in the service's reported elapsed time.
		var rtt float64
		if json.Unmarshal(fields["rtt_ms"], &rtt) == nil {
			fields["rtt_ms"], _ = json.Marshal(rtt + float64(time.Since(start).Microseconds())/1000)
		}
		checks[i], _ = json.Marshal(fields)
		report["stash_checks"], _ = json.Marshal(checks)
		updated, err := json.Marshal(report)
		if err != nil {
			return raw
		}
		return updated
	}
	return raw
}

func notebookLoginResult(resp *http.Response) (state, detail string) {
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		dest, err := resp.Location()
		if err == nil && dest.Scheme == "https" && dest.User == nil {
			switch dest.Host {
			case "notebook.google", "notebook.google.com", "notebooklm.google.com", "accounts.google.com":
				if dest.Query().Get("location") == "unsupported" {
					return "blocked", "not offered in this country"
				}
			}
			if dest.Host == "accounts.google.com" && (dest.Path == "/ServiceLogin" || strings.HasPrefix(dest.Path, "/v3/signin/")) {
				return "available", "sign-in required"
			}
		}
		return "error", "Notebook host reached, but the sign-in redirect was unrecognised"
	default:
		return "error", fmt.Sprintf("Notebook host reached, but sign-in was not confirmed (HTTP %d)", resp.StatusCode)
	}
}
