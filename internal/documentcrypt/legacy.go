package documentcrypt

import (
	"bytes"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/binary"
)

// Legacy (Office 97-2003) RC4 and RC4 CryptoAPI protection for Word and Excel.
// Streams are decrypted in place inside a private copy of the compound file, so
// the directory, storages and every other stream stay byte-identical.

type rc4Scheme struct {
	cryptoAPI bool
	keyBits   int
	salt      []byte
}

// key derives the RC4 key for one block (512 bytes in Word, 1024 in Excel).
func (s rc4Scheme) key(password string, block uint32) []byte {
	var counter [4]byte
	binary.LittleEndian.PutUint32(counter[:], block)
	if s.cryptoAPI {
		h0 := sha1.Sum(append(append([]byte(nil), s.salt...), utf16le(password)...))
		final := sha1.Sum(append(h0[:], counter[:]...))
		if s.keyBits == 40 {
			return append(append([]byte(nil), final[:5]...), make([]byte, 11)...)
		}
		return append([]byte(nil), final[:s.keyBits/8]...)
	}
	h0 := md5.Sum(utf16le(password))
	h1 := md5.Sum(bytes.Repeat(append(append([]byte(nil), h0[:5]...), s.salt...), 16))
	final := md5.Sum(append(append([]byte(nil), h1[:5]...), counter[:]...))
	return final[:16]
}

func rc4Apply(key, data []byte) []byte {
	c, err := rc4.NewCipher(key)
	if err != nil {
		return data
	}
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

func (s rc4Scheme) verify(password string, encryptedVerifier, encryptedHash []byte) bool {
	c, err := rc4.NewCipher(s.key(password, 0))
	if err != nil {
		return false
	}
	verifier := make([]byte, len(encryptedVerifier))
	c.XORKeyStream(verifier, encryptedVerifier)
	hash := make([]byte, len(encryptedHash))
	c.XORKeyStream(hash, encryptedHash)
	if s.cryptoAPI {
		sum := sha1.Sum(verifier)
		return subtle.ConstantTimeCompare(sum[:], hash[:sha1.Size]) == 1
	}
	sum := md5.Sum(verifier)
	return subtle.ConstantTimeCompare(sum[:], hash[:md5.Size]) == 1
}

// decryptBlocks decrypts data whose keystream restarts every blockSize bytes.
// skip lists absolute stream ranges that stay as-is while still consuming the
// keystream (record headers and similar plain fields).
func (s rc4Scheme) decryptBlocks(password string, data []byte, blockSize int, plain func(offset int) bool) []byte {
	out := make([]byte, len(data))
	for start, block := 0, uint32(0); start < len(data); start, block = start+blockSize, block+1 {
		end := min(start+blockSize, len(data))
		copy(out[start:end], rc4Apply(s.key(password, block), data[start:end]))
		if plain != nil {
			for i := start; i < end; i++ {
				if plain(i) {
					out[i] = data[i]
				}
			}
		}
	}
	return out
}

// parseRC4Info reads the verifier block shared by Word (encryption header at
// the start of the table stream) and Excel (FilePass record).
func parseRC4Info(info []byte) (rc4Scheme, []byte, []byte, error) {
	if len(info) < 4 {
		return rc4Scheme{}, nil, nil, errCorrupt("encryption header is truncated")
	}
	major, minor := binary.LittleEndian.Uint16(info), binary.LittleEndian.Uint16(info[2:])
	switch {
	case major == 1 && minor == 1:
		if len(info) < 4+48 {
			return rc4Scheme{}, nil, nil, errCorrupt("encryption header is truncated")
		}
		return rc4Scheme{salt: info[4:20]}, info[20:36], info[36:52], nil
	case (major == 2 || major == 3 || major == 4) && minor == 2:
		rest := info[4:]
		if len(rest) < 8 {
			return rc4Scheme{}, nil, nil, errCorrupt("encryption header is truncated")
		}
		headerSize := int(binary.LittleEndian.Uint32(rest[4:]))
		if headerSize < 32 || headerSize > len(rest)-8 {
			return rc4Scheme{}, nil, nil, errCorrupt("encryption header size is invalid")
		}
		header := rest[8 : 8+headerSize]
		keyBits := int(binary.LittleEndian.Uint32(header[16:]))
		if keyBits == 0 {
			keyBits = 40
		}
		if keyBits < 40 || keyBits > 128 || keyBits%8 != 0 {
			return rc4Scheme{}, nil, nil, errUnsupported("legacy Office key size")
		}
		verifier := rest[8+headerSize:]
		if len(verifier) < 4+16+16+4+20 || binary.LittleEndian.Uint32(verifier) != 16 {
			return rc4Scheme{}, nil, nil, errCorrupt("encryption verifier is invalid")
		}
		return rc4Scheme{cryptoAPI: true, keyBits: keyBits, salt: verifier[4:20]}, verifier[20:36], verifier[40:60], nil
	}
	return rc4Scheme{}, nil, nil, errUnsupported("legacy Office encryption method")
}

const wordHeaderSize = 0x44

func wordTableName(fib []byte) string {
	if binary.LittleEndian.Uint16(fib[0x0A:])&0x0200 != 0 {
		return "1Table"
	}
	return "0Table"
}

func wordEncrypted(file *cfbFile) (bool, error) {
	fib := file.read(file.stream("WordDocument"))
	if len(fib) < wordHeaderSize {
		return false, errCorrupt("Word document header is truncated")
	}
	return binary.LittleEndian.Uint16(fib[0x0A:])&0x0100 != 0, nil
}

func decryptWord(file *cfbFile, password string) ([]byte, error) {
	main := file.stream("WordDocument")
	fib := file.read(main)
	flags := binary.LittleEndian.Uint16(fib[0x0A:])
	if flags&0x8000 != 0 {
		return nil, errUnsupported("legacy Word XOR obfuscation; save the document with a modern password or without one")
	}
	table := file.stream(wordTableName(fib))
	if table == nil {
		return nil, errCorrupt("Word table stream is missing")
	}
	tableData := file.read(table)
	scheme, verifier, verifierHash, err := parseRC4Info(tableData)
	if err != nil {
		return nil, err
	}
	if !scheme.verify(password, verifier, verifierHash) {
		return nil, ErrIncorrectPassword
	}
	plain := scheme.decryptBlocks(password, fib, 512, func(offset int) bool { return offset < wordHeaderSize })
	binary.LittleEndian.PutUint16(plain[0x0A:], flags&^0x8100)
	binary.LittleEndian.PutUint32(plain[0x0E:], 0)
	file.write(main, plain)
	file.write(table, scheme.decryptBlocks(password, tableData, 512, nil))
	if data := file.stream("Data"); data != nil {
		file.write(data, scheme.decryptBlocks(password, file.read(data), 512, nil))
	}
	return file.data, nil
}

const (
	biffBOF        = 0x0809
	biffFilePass   = 0x002F
	biffBoundSheet = 0x0085
)

func biffRecordPlain(id uint16) bool {
	switch id {
	case biffBOF, biffFilePass, 0x005B, 0x0035, 0x00E1, 0x0138, 0x0889: // UsrExcl, FileLock, InterfaceHdr, RRDInfo, RRDHead
		return true
	}
	return false
}

func workbookEncrypted(file *cfbFile, workbook *cfbStream) (bool, error) {
	_, found, err := findFilePass(file.read(workbook))
	return found, err
}

// findFilePass returns the FilePass payload when the workbook globals contain one.
func findFilePass(data []byte) ([]byte, bool, error) {
	if len(data) < 4 || binary.LittleEndian.Uint16(data) != biffBOF {
		return nil, false, errCorrupt("workbook stream does not start with a BOF record")
	}
	for offset := 0; offset+4 <= len(data); {
		id, size := binary.LittleEndian.Uint16(data[offset:]), int(binary.LittleEndian.Uint16(data[offset+2:]))
		if offset+4+size > len(data) {
			return nil, false, errCorrupt("workbook contains a truncated record")
		}
		payload := data[offset+4 : offset+4+size]
		switch id {
		case biffFilePass:
			return payload, true, nil
		case 0x000A: // EOF ends the globals substream
			return nil, false, nil
		}
		offset += 4 + size
	}
	return nil, false, nil
}

func decryptWorkbook(file *cfbFile, workbook *cfbStream, password string) ([]byte, error) {
	data := file.read(workbook)
	filePass, _, err := findFilePass(data)
	if err != nil {
		return nil, err
	}
	if len(filePass) < 2 {
		return nil, errCorrupt("FilePass record is truncated")
	}
	switch binary.LittleEndian.Uint16(filePass) {
	case 0:
		return nil, errUnsupported("legacy Excel XOR obfuscation; save the workbook with a modern password or without one")
	case 1:
	default:
		return nil, errUnsupported("legacy Excel encryption method")
	}
	scheme, verifier, verifierHash, err := parseRC4Info(filePass[2:])
	if err != nil {
		return nil, err
	}
	if !scheme.verify(password, verifier, verifierHash) {
		return nil, ErrIncorrectPassword
	}

	// Record headers and the fields the format leaves plain still advance the
	// keystream, so the cipher runs over the whole stream and those bytes are
	// restored afterwards.
	plainBytes := make([]bool, len(data))
	for offset := 0; offset+4 <= len(data); {
		id, size := binary.LittleEndian.Uint16(data[offset:]), int(binary.LittleEndian.Uint16(data[offset+2:]))
		if offset+4+size > len(data) {
			return nil, errCorrupt("workbook contains a truncated record")
		}
		for i := offset; i < offset+4; i++ {
			plainBytes[i] = true
		}
		if biffRecordPlain(id) {
			for i := offset + 4; i < offset+4+size; i++ {
				plainBytes[i] = true
			}
		} else if id == biffBoundSheet {
			for i := offset + 4; i < min(offset+8, offset+4+size); i++ {
				plainBytes[i] = true
			}
		}
		offset += 4 + size
	}
	out := scheme.decryptBlocks(password, data, 1024, func(i int) bool { return plainBytes[i] })
	for offset := 0; offset+4 <= len(data); {
		id, size := binary.LittleEndian.Uint16(data[offset:]), int(binary.LittleEndian.Uint16(data[offset+2:]))
		if id == biffFilePass {
			// Neutralise the record so readers skip it, keeping the stream size.
			binary.LittleEndian.PutUint16(out[offset:], 0)
			clear(out[offset+4 : offset+4+size])
		}
		offset += 4 + size
	}
	file.write(workbook, out)
	return file.data, nil
}
