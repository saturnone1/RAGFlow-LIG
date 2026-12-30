package documentcrypt

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"hash"
	"unicode/utf16"
)

const (
	maxOfficeSize     = 512 << 20
	maxAgileSpinCount = 10_000_000
	agileSegmentSize  = 4096
)

// prepareOffice decrypts a protected Office document. Documents that are not
// compound files, or are compound files without encryption, pass through.
func prepareOffice(data []byte, password PasswordSource) ([]byte, error) {
	if !isCFB(data) {
		return data, nil
	}
	file, err := parseCFB(append([]byte(nil), data...))
	if err != nil {
		return nil, err
	}
	switch {
	case file.stream("EncryptionInfo") != nil && file.stream("EncryptedPackage") != nil:
		pw, err := resolvePassword(password)
		if err != nil {
			return nil, err
		}
		return decryptOOXML(file, pw)
	case file.stream("WordDocument") != nil:
		encrypted, err := wordEncrypted(file)
		if err != nil || !encrypted {
			return data, err
		}
		pw, err := resolvePassword(password)
		if err != nil {
			return nil, err
		}
		return decryptWord(file, pw)
	case file.stream("Workbook") != nil || file.stream("Book") != nil:
		workbook := file.stream("Workbook")
		if workbook == nil {
			workbook = file.stream("Book")
		}
		encrypted, err := workbookEncrypted(file, workbook)
		if err != nil || !encrypted {
			return data, err
		}
		pw, err := resolvePassword(password)
		if err != nil {
			return nil, err
		}
		return decryptWorkbook(file, workbook, pw)
	case file.stream("PowerPoint Document") != nil:
		if current := file.stream("Current User"); current != nil {
			// An encrypted presentation stores 0xF3D1C4DF instead of 0xE391C05F.
			if header := file.read(current); len(header) >= 16 && binary.LittleEndian.Uint32(header[12:]) == 0xF3D1C4DF {
				return nil, errUnsupported("password-protected legacy PowerPoint (.ppt); save it as .pptx and upload again")
			}
		}
	}
	return data, nil
}

type agileKeyData struct {
	SaltSize        int    `xml:"saltSize,attr"`
	BlockSize       int    `xml:"blockSize,attr"`
	KeyBits         int    `xml:"keyBits,attr"`
	HashSize        int    `xml:"hashSize,attr"`
	CipherAlgorithm string `xml:"cipherAlgorithm,attr"`
	CipherChaining  string `xml:"cipherChaining,attr"`
	HashAlgorithm   string `xml:"hashAlgorithm,attr"`
	SaltValue       string `xml:"saltValue,attr"`
}

type agileEncryptedKey struct {
	agileKeyData
	SpinCount                  int    `xml:"spinCount,attr"`
	EncryptedVerifierHashInput string `xml:"encryptedVerifierHashInput,attr"`
	EncryptedVerifierHashValue string `xml:"encryptedVerifierHashValue,attr"`
	EncryptedKeyValue          string `xml:"encryptedKeyValue,attr"`
}

type agileEncryption struct {
	KeyData       agileKeyData `xml:"keyData"`
	DataIntegrity struct {
		EncryptedHmacKey   string `xml:"encryptedHmacKey,attr"`
		EncryptedHmacValue string `xml:"encryptedHmacValue,attr"`
	} `xml:"dataIntegrity"`
	KeyEncryptors struct {
		KeyEncryptor []struct {
			URI          string            `xml:"uri,attr"`
			EncryptedKey agileEncryptedKey `xml:"encryptedKey"`
		} `xml:"keyEncryptor"`
	} `xml:"keyEncryptors"`
}

const passwordKeyEncryptorURI = "http://schemas.microsoft.com/office/2006/keyEncryptor/password"

func hashFor(name string) (func() hash.Hash, bool) {
	switch name {
	case "SHA1":
		return sha1.New, true
	case "SHA256":
		return sha256.New, true
	case "SHA384":
		return sha512.New384, true
	case "SHA512":
		return sha512.New, true
	}
	return nil, false
}

func utf16le(password string) []byte {
	units := utf16.Encode([]rune(password))
	out := make([]byte, 2*len(units))
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[2*i:], u)
	}
	return out
}

func decryptOOXML(file *cfbFile, password string) ([]byte, error) {
	info := file.read(file.stream("EncryptionInfo"))
	if len(info) < 8 {
		return nil, errCorrupt("encryption information is truncated")
	}
	major, minor := binary.LittleEndian.Uint16(info), binary.LittleEndian.Uint16(info[2:])
	pkg := file.read(file.stream("EncryptedPackage"))
	if len(pkg) < 8 {
		return nil, errCorrupt("encrypted package is truncated")
	}
	size := binary.LittleEndian.Uint64(pkg)
	body := pkg[8:]
	if size > maxOfficeSize || size > uint64(len(body)) {
		return nil, errCorrupt("encrypted package size is invalid")
	}
	switch {
	case major == 4 && minor == 4:
		return decryptAgile(info[8:], pkg, password)
	case (major == 2 || major == 3 || major == 4) && minor == 2:
		return decryptStandard(info[4:], body, int(size), password)
	case major == 3 && minor == 3:
		return nil, errUnsupported("Microsoft IRM/rights-managed documents")
	}
	return nil, errUnsupported("unknown Office encryption version")
}

func aesCBC(key, iv, data []byte, decrypt bool) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errUnsupported("unsupported AES key size")
	}
	if len(iv) != aes.BlockSize || len(data)%aes.BlockSize != 0 {
		return nil, errCorrupt("encrypted data has an invalid size")
	}
	out := make([]byte, len(data))
	if decrypt {
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	} else {
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, data)
	}
	return out, nil
}

func fitTo(data []byte, n int, pad byte) []byte {
	if len(data) >= n {
		return data[:n]
	}
	return append(append([]byte(nil), data...), bytes.Repeat([]byte{pad}, n-len(data))...)
}

func decryptAgile(xmlBytes, pkg []byte, password string) ([]byte, error) {
	var enc agileEncryption
	decoder := xml.NewDecoder(bytes.NewReader(xmlBytes))
	if err := decoder.Decode(&enc); err != nil {
		return nil, errCorrupt("agile encryption descriptor is invalid")
	}
	var key *agileEncryptedKey
	for i := range enc.KeyEncryptors.KeyEncryptor {
		if enc.KeyEncryptors.KeyEncryptor[i].URI == passwordKeyEncryptorURI {
			key = &enc.KeyEncryptors.KeyEncryptor[i].EncryptedKey
			break
		}
	}
	if key == nil {
		return nil, errUnsupported("only password-based Office encryption is supported")
	}
	data := enc.KeyData
	if key.CipherAlgorithm != "AES" || key.CipherChaining != "ChainingModeCBC" || data.CipherAlgorithm != "AES" || data.CipherChaining != "ChainingModeCBC" {
		return nil, errUnsupported("Office encryption cipher")
	}
	newHash, ok := hashFor(key.HashAlgorithm)
	dataHash, ok2 := hashFor(data.HashAlgorithm)
	if !ok || !ok2 {
		return nil, errUnsupported("Office encryption hash")
	}
	if key.SpinCount < 0 || key.SpinCount > maxAgileSpinCount || key.BlockSize != aes.BlockSize || data.BlockSize != aes.BlockSize ||
		(key.KeyBits != 128 && key.KeyBits != 192 && key.KeyBits != 256) || (data.KeyBits != 128 && data.KeyBits != 192 && data.KeyBits != 256) {
		return nil, errCorrupt("Office encryption parameters are invalid")
	}
	decode := func(s string) ([]byte, error) {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, errCorrupt("Office encryption descriptor has invalid base64 data")
		}
		return b, nil
	}
	salt, err1 := decode(key.SaltValue)
	verifierInput, err2 := decode(key.EncryptedVerifierHashInput)
	verifierValue, err3 := decode(key.EncryptedVerifierHashValue)
	keyValue, err4 := decode(key.EncryptedKeyValue)
	dataSalt, err5 := decode(data.SaltValue)
	for _, err := range []error{err1, err2, err3, err4, err5} {
		if err != nil {
			return nil, err
		}
	}
	if len(salt) != aes.BlockSize || len(dataSalt) < 1 {
		return nil, errCorrupt("Office encryption salt is invalid")
	}

	h := newHash()
	h.Write(salt)
	h.Write(utf16le(password))
	digest := h.Sum(nil)
	for i := 0; i < key.SpinCount; i++ {
		h.Reset()
		var counter [4]byte
		binary.LittleEndian.PutUint32(counter[:], uint32(i))
		h.Write(counter[:])
		h.Write(digest)
		digest = h.Sum(nil)
	}
	derive := func(block []byte) []byte {
		h.Reset()
		h.Write(digest)
		h.Write(block)
		return fitTo(h.Sum(nil), key.KeyBits/8, 0x36)
	}
	decryptWith := func(block, data []byte) ([]byte, error) {
		return aesCBC(derive(block), fitTo(salt, aes.BlockSize, 0x36), data, true)
	}
	input, err := decryptWith([]byte{0xfe, 0xa7, 0xd2, 0x76, 0x3b, 0x4b, 0x9e, 0x79}, verifierInput)
	if err != nil {
		return nil, err
	}
	value, err := decryptWith([]byte{0xd7, 0xaa, 0x0f, 0x6d, 0x30, 0x61, 0x34, 0x4e}, verifierValue)
	if err != nil {
		return nil, err
	}
	if key.SaltSize > len(input) || key.HashSize > len(value) || key.SaltSize <= 0 || key.HashSize <= 0 {
		return nil, errCorrupt("Office encryption verifier is invalid")
	}
	verifierHash := newHash()
	verifierHash.Write(input[:key.SaltSize])
	if subtle.ConstantTimeCompare(verifierHash.Sum(nil)[:min(key.HashSize, verifierHash.Size())], value[:min(key.HashSize, verifierHash.Size())]) != 1 {
		return nil, ErrIncorrectPassword
	}
	secret, err := decryptWith([]byte{0x14, 0x6e, 0x0b, 0xe7, 0xab, 0xac, 0xd0, 0xd6}, keyValue)
	if err != nil {
		return nil, err
	}
	if len(secret) < data.KeyBits/8 {
		return nil, errCorrupt("Office encryption key is truncated")
	}
	secret = secret[:data.KeyBits/8]

	if hmacKeyB64, hmacValueB64 := enc.DataIntegrity.EncryptedHmacKey, enc.DataIntegrity.EncryptedHmacValue; hmacKeyB64 != "" && hmacValueB64 != "" {
		encryptedKey, e1 := decode(hmacKeyB64)
		encryptedValue, e2 := decode(hmacValueB64)
		if e1 != nil || e2 != nil {
			return nil, errCorrupt("Office integrity data is invalid")
		}
		ivFor := func(block []byte) []byte {
			d := dataHash()
			d.Write(dataSalt)
			d.Write(block)
			return fitTo(d.Sum(nil), aes.BlockSize, 0x36)
		}
		hmacKey, e1 := aesCBC(secret, ivFor([]byte{0x5f, 0xb2, 0xad, 0x01, 0x0c, 0xb9, 0xe1, 0xf6}), encryptedKey, true)
		expected, e2 := aesCBC(secret, ivFor([]byte{0xa0, 0x67, 0x7f, 0x02, 0xb2, 0x2c, 0x84, 0x33}), encryptedValue, true)
		if e1 != nil || e2 != nil || data.HashSize <= 0 || data.HashSize > len(hmacKey) || data.HashSize > len(expected) {
			return nil, errCorrupt("Office integrity data is invalid")
		}
		mac := hmac.New(dataHash, hmacKey[:data.HashSize])
		mac.Write(pkg)
		if !hmac.Equal(mac.Sum(nil), expected[:data.HashSize]) {
			return nil, errCorrupt("Office integrity check failed")
		}
	}

	size := int(binary.LittleEndian.Uint64(pkg))
	body := pkg[8:]
	out := make([]byte, 0, len(body))
	for index, offset := 0, 0; offset < len(body); index, offset = index+1, offset+agileSegmentSize {
		end := min(offset+agileSegmentSize, len(body))
		segment := body[offset:end]
		if len(segment)%aes.BlockSize != 0 {
			return nil, errCorrupt("encrypted package is truncated")
		}
		d := dataHash()
		d.Write(dataSalt)
		var counter [4]byte
		binary.LittleEndian.PutUint32(counter[:], uint32(index))
		d.Write(counter[:])
		plain, err := aesCBC(secret, fitTo(d.Sum(nil), aes.BlockSize, 0x36), segment, true)
		if err != nil {
			return nil, err
		}
		out = append(out, plain...)
	}
	return out[:size], nil
}

func decryptStandard(info, body []byte, size int, password string) ([]byte, error) {
	if len(info) < 8 {
		return nil, errCorrupt("encryption header is truncated")
	}
	headerSize := int(binary.LittleEndian.Uint32(info[4:]))
	if headerSize < 32 || headerSize > len(info)-8 {
		return nil, errCorrupt("encryption header size is invalid")
	}
	header := info[8 : 8+headerSize]
	algorithm, hashAlgorithm := binary.LittleEndian.Uint32(header[8:]), binary.LittleEndian.Uint32(header[12:])
	keyBits := int(binary.LittleEndian.Uint32(header[16:]))
	if hashAlgorithm != 0x8004 || (algorithm != 0x660E && algorithm != 0x660F && algorithm != 0x6610) || keyBits != map[uint32]int{0x660E: 128, 0x660F: 192, 0x6610: 256}[algorithm] {
		return nil, errUnsupported("Office encryption algorithm")
	}
	verifier := info[8+headerSize:]
	if len(verifier) < 4+16+16+4+32 || binary.LittleEndian.Uint32(verifier) != 16 {
		return nil, errCorrupt("encryption verifier is invalid")
	}
	salt := verifier[4:20]
	encryptedVerifier := verifier[20:36]
	encryptedHash := verifier[40:72]

	h := sha1.Sum(append(append([]byte(nil), salt...), utf16le(password)...))
	digest := h[:]
	for i := 0; i < 50000; i++ {
		var counter [4]byte
		binary.LittleEndian.PutUint32(counter[:], uint32(i))
		next := sha1.Sum(append(counter[:], digest...))
		digest = next[:]
	}
	final := sha1.Sum(append(append([]byte(nil), digest...), 0, 0, 0, 0))
	block := bytes.Repeat([]byte{0x36}, 64)
	for i := range final {
		block[i] ^= final[i]
	}
	derived := sha1.Sum(block)
	key := derived[:keyBits/8]
	if keyBits > 160 {
		block2 := bytes.Repeat([]byte{0x5c}, 64)
		for i := range final {
			block2[i] ^= final[i]
		}
		derived2 := sha1.Sum(block2)
		key = append(append([]byte(nil), derived[:]...), derived2[:]...)[:keyBits/8]
	}

	cipherBlock, err := aes.NewCipher(key)
	if err != nil {
		return nil, errUnsupported("Office encryption key size")
	}
	ecb := func(data []byte) []byte {
		out := make([]byte, len(data))
		for i := 0; i+aes.BlockSize <= len(data); i += aes.BlockSize {
			cipherBlock.Decrypt(out[i:], data[i:])
		}
		return out
	}
	expected := sha1.Sum(ecb(encryptedVerifier))
	if subtle.ConstantTimeCompare(expected[:], ecb(encryptedHash)[:sha1.Size]) != 1 {
		return nil, ErrIncorrectPassword
	}
	if len(body)%aes.BlockSize != 0 {
		return nil, errCorrupt("encrypted package is truncated")
	}
	return ecb(body)[:size], nil
}
