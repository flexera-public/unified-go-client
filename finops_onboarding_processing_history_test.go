package flexera

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestProcessingHistoryIndexResponseUpdatedAt(t *testing.T) {
	for _, updatedAt := range []string{"", "2025-08-16T00:00:00Z"} {
		t.Run(fmt.Sprintf("%q", updatedAt), func(t *testing.T) {
			body := fmt.Sprintf(`{"kind":"finops:enterprise-bill-month-index","count":0,"values":[],"downloadUrl":"","updatedAt":%q}`, updatedAt)
			response, err := ParseFinopsOnboardingProcessingHistoryIndexResponse(&http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			})
			if err != nil {
				t.Fatal(err)
			}
			if response.JSON200 == nil || response.JSON200.UpdatedAt != updatedAt {
				t.Fatalf("unexpected decoded response: %+v", response.JSON200)
			}
		})
	}
}
