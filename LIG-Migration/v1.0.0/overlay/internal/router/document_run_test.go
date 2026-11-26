package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDocumentRun(t *testing.T) {
	for _, value := range []string{"0", "1", "2"} {
		for _, input := range []string{value, `"` + value + `"`} {
			got, err := documentRun(json.RawMessage(input))
			if err != nil || got != value {
				t.Fatalf("%s: got %q, %v", input, got, err)
			}
		}
	}
	for _, input := range []string{"", "null", "true", "1.5", "{}", "[]", "3", `"secret-invalid"`} {
		if _, err := documentRun(json.RawMessage(input)); err == nil {
			t.Fatalf("accepted invalid run %q", input)
		}
	}
}

func TestCancelDocumentDoesNotAcquireWriteAdmission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, run := range []string{"2", `"2"`} {
		router := gin.New()
		router.POST("/api/v1/documents/ingest", DocumentMutationAdmission(), func(c *gin.Context) {
			var body struct {
				Run any `json:"run"`
			}
			if c.ShouldBindJSON(&body) != nil {
				t.Error("middleware did not restore request body")
			}
			c.Status(http.StatusNoContent)
		})
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/documents/ingest", strings.NewReader(`{"doc_ids":["document"],"run":`+run+`}`)))
		if response.Code != http.StatusNoContent {
			t.Fatalf("cancel was blocked: %s", response.Body.String())
		}
	}
}
