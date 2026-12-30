package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestUploadResponsePreservesPDFInspectionWithoutSecrets(t *testing.T) {
	for _, state := range []string{"readable", "password_required", "invalid_pdf", "inspection_unavailable"} {
		mapped := mapDocKeysWithRunStatus(map[string]interface{}{"id": "document", "pdf_status": state, "password": "not-for-response"})
		if mapped["pdf_status"] != state {
			t.Fatal("PDF inspection status dropped from upload response")
		}
		if _, exists := mapped["password"]; exists {
			t.Fatal("password exposed in upload response")
		}
	}
}

func TestPartialUploadKeepsSuccessfulDocumentIDsAndPasswordStatus(t *testing.T) {
	for _, raw := range []bool{false, true} {
		response := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(response)
		respondLocalUpload(ctx, []map[string]interface{}{{"id": "successful-pdf", "pdf_status": "password_required"}}, []string{"failed-file: upload failed"}, raw)
		var body struct {
			Code    int
			Data    []map[string]interface{}
			Message string
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != 200 || body.Code != 500 || body.Message == "" || len(body.Data) != 1 || body.Data[0]["id"] != "successful-pdf" || body.Data[0]["pdf_status"] != "password_required" {
			t.Fatalf("partial success discarded uploaded documents: %s", response.Body.String())
		}
	}
}

func TestCompleteUploadFailureDoesNotReportSuccessfulDocuments(t *testing.T) {
	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	respondLocalUpload(ctx, nil, []string{"upload failed"}, false)
	var body struct {
		Code int
		Data []map[string]interface{}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code == 0 || len(body.Data) != 0 {
		t.Fatal("empty upload reported success")
	}
}
