package documentcrypt

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"
)

// ---- compound file writer (test only) ----

type cfbNode struct {
	name     string
	isDir    bool
	data     []byte
	children []*cfbNode
}

func cfbLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return strings.ToUpper(a) < strings.ToUpper(b)
}

func buildCFB(streams map[string][]byte) []byte {
	root := &cfbNode{isDir: true, name: "Root Entry"}
	paths := make([]string, 0, len(streams))
	for p := range streams {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		parts := strings.Split(p, "/")
		dir := root
		for _, part := range parts[:len(parts)-1] {
			var next *cfbNode
			for _, c := range dir.children {
				if c.isDir && c.name == part {
					next = c
				}
			}
			if next == nil {
				next = &cfbNode{isDir: true, name: part}
				dir.children = append(dir.children, next)
			}
			dir = next
		}
		dir.children = append(dir.children, &cfbNode{name: parts[len(parts)-1], data: streams[p]})
	}

	var nodes []*cfbNode
	var assign func(n *cfbNode)
	assign = func(n *cfbNode) {
		nodes = append(nodes, n)
		sort.Slice(n.children, func(i, j int) bool { return cfbLess(n.children[i].name, n.children[j].name) })
		for _, c := range n.children {
			assign(c)
		}
	}
	assign(root)
	index := map[*cfbNode]int{}
	for i, n := range nodes {
		index[n] = i
	}

	const sector = 512
	var big [][]byte
	var mini []byte
	var miniFat []uint32
	type loc struct{ start uint32 }
	locs := map[*cfbNode]uint32{}
	for _, n := range nodes[1:] {
		if n.isDir || len(n.data) == 0 {
			locs[n] = cfbEndOfChain
			continue
		}
		if len(n.data) < 4096 {
			start := uint32(len(miniFat))
			count := (len(n.data) + 63) / 64
			for i := 0; i < count; i++ {
				if i == count-1 {
					miniFat = append(miniFat, cfbEndOfChain)
				} else {
					miniFat = append(miniFat, start+uint32(i)+1)
				}
			}
			padded := make([]byte, count*64)
			copy(padded, n.data)
			mini = append(mini, padded...)
			locs[n] = start
		} else {
			big = append(big, n.data)
			locs[n] = 0 // assigned below
		}
	}

	sectorsFor := func(n int) int { return (n + sector - 1) / sector }
	bigSectors := 0
	for _, d := range big {
		bigSectors += sectorsFor(len(d))
	}
	miniSectors := sectorsFor(len(mini))
	miniFatSectors := sectorsFor(len(miniFat) * 4)
	dirSectors := (len(nodes) + 3) / 4
	fatSectors := 1
	for (bigSectors+miniSectors+miniFatSectors+dirSectors+fatSectors)+0 > fatSectors*128 {
		fatSectors++
	}
	total := bigSectors + miniSectors + miniFatSectors + dirSectors + fatSectors
	fat := make([]uint32, fatSectors*128)
	for i := range fat {
		fat[i] = cfbFreeSect
	}
	chain := func(start, count int) {
		for i := 0; i < count; i++ {
			if i == count-1 {
				fat[start+i] = cfbEndOfChain
			} else {
				fat[start+i] = uint32(start + i + 1)
			}
		}
	}

	next := 0
	file := make([]byte, (total+1)*sector)
	put := func(sectorIndex int, data []byte) { copy(file[(sectorIndex+1)*sector:], data) }
	bigIndex := 0
	for _, n := range nodes[1:] {
		if n.isDir || len(n.data) < 4096 {
			continue
		}
		count := sectorsFor(len(n.data))
		locs[n] = uint32(next)
		put(next, n.data)
		chain(next, count)
		next += count
		bigIndex++
	}
	miniStart := uint32(cfbEndOfChain)
	if miniSectors > 0 {
		miniStart = uint32(next)
		put(next, mini)
		chain(next, miniSectors)
		next += miniSectors
	}
	miniFatStart := uint32(cfbEndOfChain)
	if miniFatSectors > 0 {
		miniFatStart = uint32(next)
		buf := make([]byte, miniFatSectors*sector)
		for i := range buf {
			buf[i] = 0xFF
		}
		for i, v := range miniFat {
			binary.LittleEndian.PutUint32(buf[4*i:], v)
		}
		put(next, buf)
		chain(next, miniFatSectors)
		next += miniFatSectors
	}
	dirStart := next
	dir := make([]byte, dirSectors*sector)
	for i := range dir {
		dir[i] = 0
	}
	for i := 0; i < dirSectors*4; i++ {
		entry := dir[i*128 : (i+1)*128]
		binary.LittleEndian.PutUint32(entry[68:], cfbNoStream)
		binary.LittleEndian.PutUint32(entry[72:], cfbNoStream)
		binary.LittleEndian.PutUint32(entry[76:], cfbNoStream)
	}
	for i, n := range nodes {
		entry := dir[i*128 : (i+1)*128]
		units := utf16.Encode([]rune(n.name))
		for j, u := range units {
			binary.LittleEndian.PutUint16(entry[2*j:], u)
		}
		binary.LittleEndian.PutUint16(entry[64:], uint16(2*len(units)+2))
		switch {
		case i == 0:
			entry[66] = 5
		case n.isDir:
			entry[66] = 1
		default:
			entry[66] = 2
		}
		entry[67] = 1
		child := uint32(cfbNoStream)
		if len(n.children) > 0 {
			child = uint32(index[n.children[0]])
		}
		binary.LittleEndian.PutUint32(entry[76:], child)
		for j, c := range n.children {
			right := uint32(cfbNoStream)
			if j+1 < len(n.children) {
				right = uint32(index[n.children[j+1]])
			}
			ce := dir[index[c]*128 : (index[c]+1)*128]
			binary.LittleEndian.PutUint32(ce[72:], right)
		}
		start, size := uint32(cfbEndOfChain), uint64(0)
		switch {
		case i == 0:
			start, size = miniStart, uint64(len(mini))
		case !n.isDir && len(n.data) > 0:
			start, size = locs[n], uint64(len(n.data))
		}
		binary.LittleEndian.PutUint32(entry[116:], start)
		binary.LittleEndian.PutUint64(entry[120:], size)
	}
	put(dirStart, dir)
	chain(dirStart, dirSectors)
	next += dirSectors
	fatStart := next
	for i := 0; i < fatSectors; i++ {
		fat[fatStart+i] = cfbFatSect
	}
	fatBytes := make([]byte, fatSectors*sector)
	for i, v := range fat {
		binary.LittleEndian.PutUint32(fatBytes[4*i:], v)
	}
	put(fatStart, fatBytes)

	copy(file, cfbSignature)
	binary.LittleEndian.PutUint16(file[24:], 0x3E)
	binary.LittleEndian.PutUint16(file[26:], 3)
	binary.LittleEndian.PutUint16(file[28:], 0xFFFE)
	binary.LittleEndian.PutUint16(file[30:], 9)
	binary.LittleEndian.PutUint16(file[32:], 6)
	binary.LittleEndian.PutUint32(file[44:], uint32(fatSectors))
	binary.LittleEndian.PutUint32(file[48:], uint32(dirStart))
	binary.LittleEndian.PutUint32(file[56:], 4096)
	binary.LittleEndian.PutUint32(file[60:], miniFatStart)
	binary.LittleEndian.PutUint32(file[64:], uint32(miniFatSectors))
	binary.LittleEndian.PutUint32(file[68:], cfbEndOfChain)
	for i := 0; i < 109; i++ {
		v := uint32(cfbFreeSect)
		if i < fatSectors {
			v = uint32(fatStart + i)
		}
		binary.LittleEndian.PutUint32(file[76+4*i:], v)
	}
	return file
}

// ---- OOXML encryptors ----

func pkcs(data []byte, n int) []byte {
	if r := len(data) % n; r != 0 {
		data = append(append([]byte(nil), data...), make([]byte, n-r)...)
	}
	return data
}

func cbc(key, iv, data []byte) []byte {
	block, _ := aes.NewCipher(key)
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, data)
	return out
}

func le32(v uint32) []byte { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }

// encryptAgile builds an encrypted OOXML container (EncryptionInfo/EncryptedPackage).
func encryptAgile(pkg []byte, password string, spin int, withIntegrity bool) map[string][]byte {
	keySalt, dataSalt := bytes.Repeat([]byte{0x11}, 16), bytes.Repeat([]byte{0x22}, 16)
	secret := bytes.Repeat([]byte{0x5a}, 32)
	verifierInput := bytes.Repeat([]byte{0x33}, 16)

	h := sha512.Sum512(append(append([]byte(nil), keySalt...), utf16le(password)...))
	digest := h[:]
	for i := 0; i < spin; i++ {
		n := sha512.Sum512(append(le32(uint32(i)), digest...))
		digest = n[:]
	}
	derive := func(block []byte) []byte {
		n := sha512.Sum512(append(append([]byte(nil), digest...), block...))
		return n[:32]
	}
	verifierHash := sha512.Sum512(verifierInput)
	encInput := cbc(derive([]byte{0xfe, 0xa7, 0xd2, 0x76, 0x3b, 0x4b, 0x9e, 0x79}), keySalt, verifierInput)
	encValue := cbc(derive([]byte{0xd7, 0xaa, 0x0f, 0x6d, 0x30, 0x61, 0x34, 0x4e}), keySalt, pkcs(verifierHash[:], 16))
	encKey := cbc(derive([]byte{0x14, 0x6e, 0x0b, 0xe7, 0xab, 0xac, 0xd0, 0xd6}), keySalt, secret)

	padded := pkcs(pkg, 16)
	body := make([]byte, 0, len(padded))
	for i, off := 0, 0; off < len(padded); i, off = i+1, off+4096 {
		end := min(off+4096, len(padded))
		iv := sha512.Sum512(append(append([]byte(nil), dataSalt...), le32(uint32(i))...))
		body = append(body, cbc(secret, iv[:16], padded[off:end])...)
	}
	stream := append(binary.LittleEndian.AppendUint64(nil, uint64(len(pkg))), body...)

	integrity := ""
	if withIntegrity {
		hmacKey := bytes.Repeat([]byte{0x77}, 64)
		mac := hmac.New(sha512.New, hmacKey)
		mac.Write(stream)
		iv := func(block []byte) []byte {
			s := sha512.Sum512(append(append([]byte(nil), dataSalt...), block...))
			return s[:16]
		}
		encHmacKey := cbc(secret, iv([]byte{0x5f, 0xb2, 0xad, 0x01, 0x0c, 0xb9, 0xe1, 0xf6}), hmacKey)
		encHmacValue := cbc(secret, iv([]byte{0xa0, 0x67, 0x7f, 0x02, 0xb2, 0x2c, 0x84, 0x33}), mac.Sum(nil))
		integrity = fmt.Sprintf(`<dataIntegrity encryptedHmacKey="%s" encryptedHmacValue="%s"/>`,
			base64.StdEncoding.EncodeToString(encHmacKey), base64.StdEncoding.EncodeToString(encHmacValue))
	}
	b := base64.StdEncoding.EncodeToString
	xmlDoc := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><encryption xmlns="http://schemas.microsoft.com/office/2006/encryption" xmlns:p="http://schemas.microsoft.com/office/2006/keyEncryptor/password">`+
		`<keyData saltSize="16" blockSize="16" keyBits="256" hashSize="64" cipherAlgorithm="AES" cipherChaining="ChainingModeCBC" hashAlgorithm="SHA512" saltValue="%s"/>%s`+
		`<keyEncryptors><keyEncryptor uri="http://schemas.microsoft.com/office/2006/keyEncryptor/password"><p:encryptedKey spinCount="%d" saltSize="16" blockSize="16" keyBits="256" hashSize="64" cipherAlgorithm="AES" cipherChaining="ChainingModeCBC" hashAlgorithm="SHA512" saltValue="%s" encryptedVerifierHashInput="%s" encryptedVerifierHashValue="%s" encryptedKeyValue="%s"/></keyEncryptor></keyEncryptors></encryption>`,
		b(dataSalt), integrity, spin, b(keySalt), b(encInput), b(encValue), b(encKey))
	info := append([]byte{4, 0, 4, 0, 0x40, 0, 0, 0}, xmlDoc...)
	return map[string][]byte{"EncryptionInfo": info, "EncryptedPackage": stream}
}

// encryptStandard builds an ECMA-376 Standard (AES-128) container.
func encryptStandard(pkg []byte, password string) map[string][]byte {
	salt := bytes.Repeat([]byte{0x44}, 16)
	h := sha1.Sum(append(append([]byte(nil), salt...), utf16le(password)...))
	digest := h[:]
	for i := 0; i < 50000; i++ {
		n := sha1.Sum(append(le32(uint32(i)), digest...))
		digest = n[:]
	}
	final := sha1.Sum(append(append([]byte(nil), digest...), 0, 0, 0, 0))
	buf := bytes.Repeat([]byte{0x36}, 64)
	for i := range final {
		buf[i] ^= final[i]
	}
	derived := sha1.Sum(buf)
	key := derived[:16]
	block, _ := aes.NewCipher(key)
	ecb := func(data []byte) []byte {
		out := make([]byte, len(data))
		for i := 0; i < len(data); i += 16 {
			block.Encrypt(out[i:], data[i:])
		}
		return out
	}
	verifier := bytes.Repeat([]byte{0x55}, 16)
	verifierHash := sha1.Sum(verifier)
	header := append(le32(0x24), le32(0)...)
	header = append(header, le32(0x660E)...)
	header = append(header, le32(0x8004)...)
	header = append(header, le32(128)...)
	header = append(header, le32(0x18)...)
	header = append(header, le32(0)...)
	header = append(header, le32(0)...)
	for _, u := range utf16.Encode([]rune("Microsoft Enhanced RSA and AES Cryptographic Provider")) {
		header = binary.LittleEndian.AppendUint16(header, u)
	}
	header = append(header, 0, 0)
	info := append([]byte{4, 0, 2, 0}, le32(0x24)...)
	info = append(info, le32(uint32(len(header)))...)
	info = append(info, header...)
	info = append(info, le32(16)...)
	info = append(info, salt...)
	info = append(info, ecb(verifier)...)
	info = append(info, le32(20)...)
	info = append(info, ecb(pkcs(verifierHash[:], 16))...)
	stream := append(binary.LittleEndian.AppendUint64(nil, uint64(len(pkg))), ecb(pkcs(pkg, 16))...)
	return map[string][]byte{"EncryptionInfo": info, "EncryptedPackage": stream}
}

// ---- legacy Office builders ----

func verifierBlock(s rc4Scheme, password string) (verifier, hashed []byte) {
	plain := bytes.Repeat([]byte{0x66}, 16)
	var sum []byte
	if s.cryptoAPI {
		d := sha1.Sum(plain)
		sum = d[:]
	} else {
		d := md5.Sum(plain)
		sum = d[:]
	}
	all := rc4Apply(s.key(password, 0), append(append([]byte(nil), plain...), sum...))
	return all[:16], all[16:]
}

func rc4Info(s rc4Scheme, password string) []byte {
	verifier, hashed := verifierBlock(s, password)
	if !s.cryptoAPI {
		out := []byte{1, 0, 1, 0}
		return append(append(append(out, s.salt...), verifier...), hashed...)
	}
	header := append(le32(0x24), le32(0)...)
	header = append(header, le32(0x6801)...)
	header = append(header, le32(0x8004)...)
	header = append(header, le32(uint32(s.keyBits))...)
	header = append(header, le32(1)...)
	header = append(header, le32(0)...)
	header = append(header, le32(0)...)
	header = append(header, 0, 0)
	out := []byte{4, 0, 2, 0}
	out = append(out, le32(0x24)...)
	out = append(out, le32(uint32(len(header)))...)
	out = append(out, header...)
	out = append(out, le32(16)...)
	out = append(out, s.salt...)
	out = append(out, verifier...)
	out = append(out, le32(20)...)
	return append(out, hashed...)
}

func biffRecord(id uint16, payload []byte) []byte {
	out := binary.LittleEndian.AppendUint16(nil, id)
	out = binary.LittleEndian.AppendUint16(out, uint16(len(payload)))
	return append(out, payload...)
}

// buildWorkbookStream returns plaintext and encrypted BIFF streams.
func buildWorkbook(s rc4Scheme, password string, label string) (plain, encrypted []byte) {
	filePass := binary.LittleEndian.AppendUint16(nil, 1)
	filePass = append(filePass, rc4Info(s, password)...)
	body := biffRecord(biffBOF, make([]byte, 16))
	passOffset := len(body)
	body = append(body, biffRecord(biffFilePass, filePass)...)
	sheet := append(le32(0x1234), []byte{0, 0, 3, 0, 'S', 'h', '1'}...)
	body = append(body, biffRecord(biffBoundSheet, sheet)...)
	labelRecord := append([]byte{0, 0, 0, 0, 0, 0}, []byte(label)...)
	for i := 0; i < 400; i++ {
		body = append(body, biffRecord(0x0204, labelRecord)...)
	}
	body = append(body, biffRecord(0x000A, nil)...)
	plain = append([]byte(nil), body...)

	plainBytes := make([]bool, len(body))
	for offset := 0; offset+4 <= len(body); {
		id, size := binary.LittleEndian.Uint16(body[offset:]), int(binary.LittleEndian.Uint16(body[offset+2:]))
		for i := offset; i < offset+4; i++ {
			plainBytes[i] = true
		}
		if biffRecordPlain(id) {
			for i := offset + 4; i < offset+4+size; i++ {
				plainBytes[i] = true
			}
		} else if id == biffBoundSheet {
			for i := offset + 4; i < offset+8; i++ {
				plainBytes[i] = true
			}
		}
		offset += 4 + size
	}
	_ = passOffset
	encrypted = s.decryptBlocks(password, body, 1024, func(i int) bool { return plainBytes[i] })
	return plain, encrypted
}

func buildWord(s rc4Scheme, password string, text string) (plain map[string][]byte, encrypted map[string][]byte) {
	fib := make([]byte, 0x100)
	binary.LittleEndian.PutUint16(fib, 0xA5EC)
	binary.LittleEndian.PutUint16(fib[0x0A:], 0x0200)
	copy(fib[0x44:], []byte("main-text:"+text))
	header := rc4Info(s, password)
	table := append(append([]byte(nil), header...), []byte("table-text:"+text)...)
	table = append(table, make([]byte, 1500)...)
	data := []byte("data-stream:" + text)
	data = append(data, make([]byte, 2000)...)
	plain = map[string][]byte{"WordDocument": fib, "1Table": table, "Data": data, "SummaryInformation": []byte("summary")}

	encFib := s.decryptBlocks(password, fib, 512, func(o int) bool { return o < wordHeaderSize })
	binary.LittleEndian.PutUint16(encFib[0x0A:], 0x0300)
	binary.LittleEndian.PutUint32(encFib[0x0E:], uint32(len(header)))
	encTable := s.decryptBlocks(password, table, 512, func(o int) bool { return o < len(header) })
	encrypted = map[string][]byte{"WordDocument": encFib, "1Table": encTable, "Data": s.decryptBlocks(password, data, 512, nil), "SummaryInformation": []byte("summary")}
	return plain, encrypted
}

// ---- Hancom builders ----

func zipFiles(files map[string][]byte) []byte {
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f, _ := w.Create(n)
		f.Write(files[n])
	}
	w.Close()
	return out.Bytes()
}

const sectionXML = `<?xml version="1.0" encoding="UTF-8"?><hs:sec xmlns:hs="http://www.hancom.co.kr/hwpml/2011/section" xmlns:hp="http://www.hancom.co.kr/hwpml/2011/paragraph">` +
	`<hp:p><hp:run><hp:t>보안 문서 첫 문단</hp:t></hp:run></hp:p>` +
	`<hp:p><hp:run><hp:t>줄바꿈<hp:lineBreak/>이후 텍스트</hp:t></hp:run></hp:p>` +
	`<hp:tbl><hp:tr><hp:tc><hp:p><hp:run><hp:t>항목</hp:t></hp:run></hp:p></hp:tc><hp:tc><hp:p><hp:run><hp:t>값|1</hp:t></hp:run></hp:p></hp:tc></hp:tr>` +
	`<hp:tr><hp:tc><hp:p><hp:run><hp:t>A</hp:t></hp:run></hp:p></hp:tc><hp:tc><hp:p><hp:run><hp:t>B</hp:t></hp:run></hp:p></hp:tc></hp:tr></hp:tbl></hs:sec>`

func hwpxPackage(password string) []byte {
	files := map[string][]byte{"mimetype": []byte("application/hwp+zip"), "Contents/section0.xml": []byte(sectionXML), "BinData/image1.png": []byte("png")}
	if password == "" {
		return zipFiles(files)
	}
	salt, iv := bytes.Repeat([]byte{0x9}, 16), bytes.Repeat([]byte{0x7}, 16)
	start := sha256.Sum256([]byte(password))
	key, _ := pbkdf2.Key(sha1.New, string(start[:]), salt, 1024, 32)
	var compressed bytes.Buffer
	fw, _ := flate.NewWriter(&compressed, flate.DefaultCompression)
	fw.Write([]byte(sectionXML))
	fw.Close()
	files["Contents/section0.xml"] = cbc(key, iv, pkcs(compressed.Bytes(), 16))
	sum := sha256.Sum256([]byte(sectionXML)[:min(len(sectionXML), 1024)])
	b := base64.StdEncoding.EncodeToString
	files["META-INF/manifest.xml"] = []byte(fmt.Sprintf(`<?xml version="1.0"?><manifest:manifest xmlns:manifest="%s"><manifest:file-entry manifest:full-path="Contents/section0.xml" manifest:size="%d">`+
		`<manifest:encryption-data manifest:checksum-type="%s#sha256-1k" manifest:checksum="%s"><manifest:algorithm manifest:algorithm-name="http://www.w3.org/2001/04/xmlenc#aes256-cbc" manifest:initialisation-vector="%s"/>`+
		`<manifest:key-derivation manifest:key-derivation-name="%s#pbkdf2" manifest:key-size="32" manifest:iteration-count="1024" manifest:salt="%s"/>`+
		`<manifest:start-key-generation manifest:start-key-generation-name="http://www.w3.org/2000/09/xmldsig#sha256" manifest:key-size="32"/></manifest:encryption-data></manifest:file-entry></manifest:manifest>`,
		manifestNamespace, len(sectionXML), manifestNamespace, b(sum[:]), b(iv), manifestNamespace, b(salt)))
	return zipFiles(files)
}

func hwpRecord(tag int, payload []byte) []byte {
	header := uint32(tag) | uint32(len(payload))<<20
	if len(payload) >= 0xFFF {
		header = uint32(tag) | 0xFFF<<20
		return append(append(le32(header), le32(uint32(len(payload)))...), payload...)
	}
	return append(le32(header), payload...)
}

func hwpText(text string, controls bool) []byte {
	var units []uint16
	if controls {
		units = append(units, 2, 0, 0, 0, 0, 0, 0, 0) // extended control consumes 8 units
	}
	units = append(units, utf16.Encode([]rune(text))...)
	units = append(units, 13)
	out := make([]byte, 2*len(units))
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[2*i:], u)
	}
	return out
}

func hwpDocument(properties uint32, compressed bool) []byte {
	header := make([]byte, 256)
	copy(header, "HWP Document File")
	binary.LittleEndian.PutUint32(header[32:], 0x05000300)
	binary.LittleEndian.PutUint32(header[36:], properties)
	var body []byte
	body = append(body, hwpRecord(66, []byte{1, 2, 3})...)
	body = append(body, hwpRecord(hwpParaTextTag, hwpText("한글 문서 본문", true))...)
	body = append(body, hwpRecord(hwpParaTextTag, hwpText(strings.Repeat("긴 본문 ", 1500), false))...)
	if compressed {
		var out bytes.Buffer
		fw, _ := flate.NewWriter(&out, flate.DefaultCompression)
		fw.Write(body)
		fw.Close()
		body = out.Bytes()
	}
	return buildCFB(map[string][]byte{"FileHeader": header, "BodyText/Section0": body, "BinData/BIN0001.png": []byte("png")})
}
