// Package documentsecret protects stored document passwords independently of parsers.
package documentsecret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ErrMissingKey      = errors.New("document password encryption key is not configured")
	ErrInvalidKey      = errors.New("invalid document password encryption key configuration")
	ErrInvalidSecret   = errors.New("document password cannot be decrypted for this document")
	ErrInvalidPassword = errors.New("document password must contain 1 to 1024 UTF-8 bytes")
	keyIDPattern       = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// Keyring holds the active key and retained keys for stored password records.
type Keyring struct {
	activeID  string
	keys      map[string][]byte
	oldPDFKey []byte
}

// FromEnvironment loads explicit keys or derives a key from the shared server secret.
// An invalid explicit key never falls back to a different key.
func FromEnvironment() (*Keyring, error) {
	return fromEnvironment(os.Getenv)
}

func fromEnvironment(getenv func(string) string) (*Keyring, error) {
	id := strings.TrimSpace(getenv("LIG_DOCUMENT_PASSWORD_KEY_ID"))
	if id == "" {
		id = "primary"
	}
	if !keyIDPattern.MatchString(id) {
		return nil, ErrInvalidKey
	}
	key, err := decodeKey(strings.TrimSpace(getenv("LIG_DOCUMENT_PASSWORD_KEY")))
	if errors.Is(err, ErrMissingKey) {
		secret := getenv("RAGFLOW_SECRET_KEY")
		if strings.TrimSpace(secret) == "" {
			return nil, ErrMissingKey
		}
		digest := sha256.Sum256([]byte("lig-ragflow/document-password/key/v1\x00" + secret))
		key, err = digest[:], nil
	}
	if err != nil {
		return nil, err
	}
	ring := &Keyring{activeID: id, keys: map[string][]byte{id: key}}
	for _, entry := range strings.Split(getenv("LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS"), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		previousID, encoded, ok := strings.Cut(entry, ":")
		previousID = strings.TrimSpace(previousID)
		if !ok || !keyIDPattern.MatchString(previousID) || ring.keys[previousID] != nil || len(ring.keys) >= 16 {
			return nil, ErrInvalidKey
		}
		previous, err := decodeKey(strings.TrimSpace(encoded))
		if err != nil {
			return nil, ErrInvalidKey
		}
		ring.keys[previousID] = previous
	}
	if encoded := strings.TrimSpace(getenv("LIG_PDF_PASSWORD_KEY")); encoded != "" {
		ring.oldPDFKey, err = decodeKey(encoded)
		if err != nil {
			return nil, ErrInvalidKey
		}
	}
	return ring, nil
}

func decodeKey(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, ErrMissingKey
	}
	if strings.ContainsAny(encoded, "\r\n\t ") {
		return nil, ErrInvalidKey
	}
	for _, encoding := range []*base64.Encoding{base64.StdEncoding.Strict(), base64.RawStdEncoding.Strict(), base64.URLEncoding.Strict(), base64.RawURLEncoding.Strict()} {
		key, err := encoding.DecodeString(encoded)
		if err == nil && len(key) == 32 {
			return key, nil
		}
	}
	return nil, ErrInvalidKey
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrInvalidKey
	}
	return cipher.NewGCM(block)
}

// Seal binds a password to its document ID so ciphertext cannot be moved between documents.
func (r *Keyring) Seal(documentID, password string) (string, error) {
	if documentID == "" {
		return "", ErrInvalidSecret
	}
	if password == "" || len(password) > 1024 || !utf8.ValidString(password) {
		return "", ErrInvalidPassword
	}
	aead, err := gcm(r.keys[r.activeID])
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", errors.New("cannot generate document password nonce")
	}
	aad := []byte("lig-ragflow/document-password/v4/" + r.activeID + "/" + documentID)
	sealed := aead.Seal(nonce, nonce, []byte(password), aad)
	return "v4:" + r.activeID + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open reads current and previously persisted password record formats.
func (r *Keyring) Open(documentID, record string) (string, error) {
	if documentID == "" {
		return "", ErrInvalidSecret
	}
	parts := strings.Split(record, ":")
	var candidates [][]byte
	var encoded, aad string
	if len(parts) == 3 && (parts[0] == "v4" || parts[0] == "v3") {
		key := r.keys[parts[1]]
		if key == nil {
			return "", ErrInvalidSecret
		}
		candidates, encoded = [][]byte{key}, parts[2]
		aad = "lig-ragflow/document-password/" + parts[0] + "/" + parts[1]
		if parts[0] == "v4" {
			aad += "/" + documentID
		}
	} else if len(parts) == 2 && (parts[0] == "v1" || parts[0] == "v2") {
		encoded = parts[1]
		aad = "lig-ragflow/document-password/v2"
		if parts[0] == "v1" {
			aad = "lig-ragflow/pdf-password/v1"
			if r.oldPDFKey != nil {
				candidates = append(candidates, r.oldPDFKey)
			}
		}
		for _, key := range r.keys {
			candidates = append(candidates, key)
		}
	} else {
		return "", ErrInvalidSecret
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return "", ErrInvalidSecret
	}
	for _, key := range candidates {
		aead, err := gcm(key)
		if err != nil || len(data) < aead.NonceSize()+aead.Overhead() {
			continue
		}
		plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte(aad))
		if err == nil && len(plain) > 0 && len(plain) <= 1024 && utf8.Valid(plain) {
			return string(plain), nil
		}
	}
	return "", ErrInvalidSecret
}
