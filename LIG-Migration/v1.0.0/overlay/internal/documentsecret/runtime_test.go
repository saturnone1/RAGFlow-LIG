package documentsecret

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"
)

func TestRuntimePreservesCancellationBeforeAccessingKeyStorage(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if ring, err := fromRuntime(ctx); ring != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled operation attempted secret bootstrap")
	}
}

func TestRuntimeDerivesSameKeyFromPersistentServerSecret(t *testing.T) {
	getenv := func(string) string { return "" }
	shared := func() (string, error) { return "persistent-api-admin-worker-secret", nil }
	api, err := resolveKeyring(getenv, shared)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := api.Seal("document", "  한글 PDF 비밀번호  ")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		worker, err := resolveKeyring(getenv, shared)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := worker.Open("document", sealed)
		if err != nil || plain != "  한글 PDF 비밀번호  " {
			t.Fatal("instance or restart cannot read shared secret")
		}
	}
}

func TestRuntimePreservesExplicitAndPreviousEncryptionKeys(t *testing.T) {
	key := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	previous := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
	values := map[string]string{"LIG_DOCUMENT_PASSWORD_KEY": key, "LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS": "previous:" + previous}
	ring, err := resolveKeyring(func(name string) string { return values[name] }, func() (string, error) {
		t.Fatal("explicit encryption keys contacted shared storage")
		return "", nil
	})
	if err != nil || !bytes.Equal(ring.keys["primary"], bytes.Repeat([]byte{1}, 32)) || !bytes.Equal(ring.keys["previous"], bytes.Repeat([]byte{2}, 32)) {
		t.Fatal("configured keys changed")
	}
	values["LIG_DOCUMENT_PASSWORD_KEY"] = "invalid"
	if _, err := resolveKeyring(func(name string) string { return values[name] }, func() (string, error) {
		t.Fatal("invalid configured key silently fell back")
		return "", nil
	}); !errors.Is(err, ErrInvalidKey) {
		t.Fatal("invalid configured key accepted")
	}
}

func TestRuntimeDoesNotGenerateAnEphemeralKeyWhenSharedStorageFails(t *testing.T) {
	for _, shared := range []func() (string, error){
		func() (string, error) { return "", errors.New("private-backend-detail") },
		func() (string, error) { return "", nil },
	} {
		if ring, err := resolveKeyring(func(string) string { return "" }, shared); ring != nil || !errors.Is(err, errSharedSecretUnavailable) {
			t.Fatal("missing persistent secret accepted")
		}
	}
}
