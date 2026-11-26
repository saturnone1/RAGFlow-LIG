//go:build cgo

package component

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"ragflow/internal/deepdoc/parser/pdf/pdfium"
	"ragflow/internal/documentsecret"
	"ragflow/internal/ingestion/component/schema"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func passwordFixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../deepdoc/parser/pdf/pdfium/testdata/passwords.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]string
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	binary, err := base64.StdEncoding.DecodeString(fixtures[name])
	if err != nil || len(binary) == 0 {
		t.Fatalf("invalid PDF fixture %s: %v", name, err)
	}
	return binary
}

func plainPasswordFixture(t *testing.T) []byte {
	t.Helper()
	return passwordFixtureBytes(t, "plain")
}

func TestDocumentPasswordParserIntegration(t *testing.T) {
	t.Setenv("LIG_CLIENT_OCR_ONLY", "true")
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY", "")
	t.Setenv("LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS", "")
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY_ID", "")
	t.Setenv("LIG_PDF_PASSWORD_KEY", "")
	t.Setenv("RAGFLOW_SECRET_KEY", "public-integration-test-secret")
	db, err := gorm.Open(sqlite.Open("file:"+url.QueryEscape(t.Name())+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err := documentsecret.RegisterRoutes(gin.New(), func(c *gin.Context) { c.Next() }, db); err != nil {
		t.Fatal(err)
	}
	ring, err := documentsecret.FromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, fixture, password string
		wantError               error
	}{
		{"ordinary", "plain", "", nil},
		{"permissions only", "permissions", "", nil},
		{"open password", "AES-256", "open-password", nil},
		{"wrong password", "AES-256", "incorrect", pdfium.ErrIncorrectPassword},
		{"missing password", "AES-256", "", pdfium.ErrPasswordRequired},
		{"unicode password", "unicode", "한글 암호 🔐", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			secret := ""
			if test.password != "" {
				secret, err = ring.Seal("doc", test.password)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Exec("DELETE FROM lig_document_secret WHERE document_id = ?", "doc").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Table("lig_document_secret").Create(map[string]any{"document_id": "doc", "ciphertext": secret, "updated_at": time.Now()}).Error; err != nil {
				t.Fatal(err)
			}
			component := &ParserComponent{setups: map[string]schema.ParserSetup{"pdf": {"parse_method": "plain_text"}}}
			output, err := component.Invoke(t.Context(), db, map[string]any{"binary": passwordFixtureBytes(t, test.fixture), "name": "document.pdf", "doc_id": "doc"})
			if test.wantError != nil {
				if !errors.Is(err, test.wantError) {
					t.Fatalf("expected %v, got %v", test.wantError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(output)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(encoded), "PDF password regression") {
				t.Fatal("decrypted content did not reach parser output")
			}
			if secret != "" && strings.Contains(string(encoded), secret) {
				t.Fatal("encrypted password leaked into parser output")
			}
		})
	}
}
