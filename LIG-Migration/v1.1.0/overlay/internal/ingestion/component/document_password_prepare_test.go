package component

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"ragflow/internal/documentcrypt"
	"ragflow/internal/documentsecret"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPrepareProtectedDocumentUsesSavedPassword(t *testing.T) {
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
	save := func(password string) {
		t.Helper()
		sealed := ""
		if password != "" {
			if sealed, err = ring.Seal("doc", password); err != nil {
				t.Fatal(err)
			}
		}
		db.Exec("DELETE FROM lig_document_secret WHERE document_id = ?", "doc")
		if err := db.Table("lig_document_secret").Create(map[string]any{"document_id": "doc", "ciphertext": sealed, "updated_at": time.Now()}).Error; err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile("../../documentcrypt/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	digest := func(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

	for _, c := range []struct {
		file, want string
	}{
		{"example_password.docx", "8c8212db6e624bfc69286e94d09b7e68c753ee86b6826e51427a33c841f133d1"},
		{"rc4cryptoapi_password.xls", "ccaf6545a3abe5b42ca48b6513239d3fcda5ee900d8623eb20e5d604f4702f43"},
	} {
		input := read(c.file)
		save("Password1234_")
		out, err := prepareProtectedDocument(t.Context(), db, "doc", c.file, input)
		if err != nil || digest(out) != c.want {
			t.Fatalf("%s: err=%v digest=%s", c.file, err, digest(out))
		}
		save("")
		if _, err := prepareProtectedDocument(t.Context(), db, "doc", c.file, input); !errors.Is(err, documentcrypt.ErrPasswordRequired) {
			t.Fatalf("%s without a saved password: %v", c.file, err)
		}
		save("not-the-password")
		if _, err := prepareProtectedDocument(t.Context(), db, "doc", c.file, input); !errors.Is(err, documentcrypt.ErrIncorrectPassword) {
			t.Fatalf("%s with a wrong password: %v", c.file, err)
		}
	}

	// Documents that are not protected never touch the password store.
	save("")
	plain := []byte("plain text")
	if out, err := prepareProtectedDocument(t.Context(), db, "doc", "note.docx", plain); err != nil || !bytes.Equal(out, plain) {
		t.Fatalf("plain document changed: %v", err)
	}

	var pkg bytes.Buffer
	w := zip.NewWriter(&pkg)
	f, _ := w.Create("Contents/section0.xml")
	f.Write([]byte(`<s xmlns:hp="x"><hp:p><hp:run><hp:t>한글 본문</hp:t></hp:run></hp:p></s>`))
	w.Close()
	out, err := prepareProtectedDocument(t.Context(), db, "doc", "문서.hwpx", pkg.Bytes())
	if err != nil || strings.TrimSpace(string(out)) != "한글 본문" {
		t.Fatalf("HWPX conversion: %q err=%v", out, err)
	}
}
