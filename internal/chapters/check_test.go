package chapters

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAdvisorCheck(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
		failed     bool
	}{
		{200, `{"data":[{"id":"test"}]}`, "listed", false},
		{200, `{"data":[{"id":"other"}]}`, "not listed", true},
		{401, "secret response", "HTTP 401", true},
		{404, "", "unverified", false},
		{200, "not JSON", "unverified", false},
	} {
		a := Advisor{URL: "https://example.test/v1/chat/completions", Model: "test", client: &http.Client{Transport: modelReply(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || req.URL.Path != "/v1/models" || req.Body != nil {
				t.Fatal(req.Method, req.URL.Path)
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}}
		message, err := a.Check(t.Context())
		if err != nil {
			message = err.Error()
		}
		if (err != nil) != tc.failed || !strings.Contains(message, tc.want) || strings.Contains(message, "secret response") {
			t.Fatal(message, err)
		}
	}
}
