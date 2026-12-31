package documentsecret

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func loadTestRing(t *testing.T, values map[string]string) *Keyring {
	t.Helper()
	ring, err := fromEnvironment(func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	return ring
}

func TestKeyEncodings(t *testing.T) {
	key := bytes.Repeat([]byte{0xfb}, 32)
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		t.Run(encoding.EncodeToString(key), func(t *testing.T) {
			ring := loadTestRing(t, map[string]string{"DOCUMENT_PASSWORD_KEY": encoding.EncodeToString(key)})
			if !bytes.Equal(ring.keys[ring.activeID], key) {
				t.Fatal("decoded key differs")
			}
		})
	}
}

func TestRejectInvalidConfiguration(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	for _, values := range []map[string]string{
		{},
		{"DOCUMENT_PASSWORD_KEY": "invalid", "RAGFLOW_SECRET_KEY": "must-not-fallback"},
		{"DOCUMENT_PASSWORD_KEY": base64.StdEncoding.EncodeToString([]byte("short"))},
		{"DOCUMENT_PASSWORD_KEY": key, "DOCUMENT_PASSWORD_KEY_ID": "bad/id"},
		{"DOCUMENT_PASSWORD_KEY": key, "DOCUMENT_PASSWORD_PREVIOUS_KEYS": "primary:" + key},
		{"DOCUMENT_PASSWORD_KEY": key, "DOCUMENT_PASSWORD_PREVIOUS_KEYS": "old:invalid"},
		{"DOCUMENT_PASSWORD_KEY": key[:4] + "\n" + key[4:]},
	} {
		if _, err := fromEnvironment(func(name string) string { return values[name] }); err == nil {
			t.Fatal("invalid key configuration accepted")
		}
	}
}

func TestSharedSecretAndDocumentBinding(t *testing.T) {
	values := map[string]string{"RAGFLOW_SECRET_KEY": "shared-api-worker-secret"}
	api, worker := loadTestRing(t, values), loadTestRing(t, values)
	password := "  한글 PDF 암호 🔐  "
	sealed, err := api.Seal("document-one", password)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := worker.Open("document-one", sealed)
	if err != nil || plain != password {
		t.Fatal("shared API/worker key cannot read record")
	}
	second, err := api.Seal("document-one", password)
	if err != nil || second == sealed {
		t.Fatal("nonce was reused")
	}
	if _, err := worker.Open("document-two", sealed); !errors.Is(err, ErrInvalidSecret) {
		t.Fatal("record moved between documents")
	}
	other := loadTestRing(t, map[string]string{"RAGFLOW_SECRET_KEY": "other-deployment"})
	if _, err := other.Open("document-one", sealed); !errors.Is(err, ErrInvalidSecret) {
		t.Fatal("wrong key accepted")
	}
	for _, record := range []string{"", "v1:missing:abc", sealed[:len(sealed)-6] + "AAAAAA", "v1:primary:!!!!", "v2:primary:AAAA"} {
		if _, err := worker.Open("document-one", record); !errors.Is(err, ErrInvalidSecret) {
			t.Fatal("corrupt record accepted")
		}
	}
}

func TestPasswordValidation(t *testing.T) {
	ring := loadTestRing(t, map[string]string{"RAGFLOW_SECRET_KEY": "secret"})
	for _, password := range []string{"", strings.Repeat("x", 1025), string([]byte{0xff})} {
		if _, err := ring.Seal("doc", password); !errors.Is(err, ErrInvalidPassword) {
			t.Fatal("invalid password accepted")
		}
	}
	if _, err := ring.Seal("", "valid"); !errors.Is(err, ErrInvalidSecret) {
		t.Fatal("empty document ID accepted")
	}
}

func TestRotationReadsRetainedKeys(t *testing.T) {
	oldKey, newKey := bytes.Repeat([]byte{7}, 32), bytes.Repeat([]byte{8}, 32)
	ring := loadTestRing(t, map[string]string{
		"DOCUMENT_PASSWORD_KEY":           base64.RawURLEncoding.EncodeToString(newKey),
		"DOCUMENT_PASSWORD_KEY_ID":        "next",
		"DOCUMENT_PASSWORD_PREVIOUS_KEYS": "primary:" + base64.StdEncoding.EncodeToString(oldKey),
	})
	old := loadTestRing(t, map[string]string{"DOCUMENT_PASSWORD_KEY": base64.StdEncoding.EncodeToString(oldKey)})
	current, err := old.Seal("doc", "password")
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := ring.Open("doc", current); err != nil || plain != "password" {
		t.Fatal("rotated current record unreadable")
	}
}
