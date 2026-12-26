package documentcrypt

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	maxHancomEntrySize    = 256 << 20
	maxHancomExpandedSize = 512 << 20
	maxHancomXMLSize      = 64 << 20
	maxHancomManifestSize = 4 << 20
	maxHancomEntries      = 4096
	maxHWPXEncrypted      = 512
	maxXMLElements        = 1_000_000
	maxPBKDFIterations    = 1_000_000
	maxPBKDFTotal         = 8_000_000
	maxHWPXSaltSize       = 64
	maxHWPFileSize        = 256 << 20
	maxHWPStreams         = 4096
	maxHWPSections        = 1024
	maxHWPRecords         = 2_000_000
	hwpParaTextTag        = 67
	hwpFlagCompressed     = 1 << 0
	hwpFlagPassword       = 1 << 1
	hwpFlagDistribution   = 1 << 2
	hwpFlagCertEncrypted  = 1 << 8
	manifestNamespace     = "urn:oasis:names:tc:opendocument:xmlns:manifest:1.0"
)

// ---- HWPX ----

type xmlNode struct {
	name     string
	attr     map[string]string
	children []*xmlNode
	text     string // character data; for mixed content a node with name "" holds a text run
}

func parseXML(data []byte) (*xmlNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true
	var root *xmlNode
	var stack []*xmlNode
	count := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errCorrupt("XML is invalid")
		}
		switch t := token.(type) {
		case xml.StartElement:
			count++
			if count > maxXMLElements {
				return nil, errCorrupt("XML contains too many elements")
			}
			node := &xmlNode{name: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				node.attr[a.Name.Local] = a.Value
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			} else if root == nil {
				root = node
			}
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 && len(t) > 0 {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, &xmlNode{text: string(t)})
			}
		case xml.Directive:
			return nil, errCorrupt("XML directives are not allowed")
		}
	}
	if root == nil {
		return nil, errCorrupt("XML is empty")
	}
	return root, nil
}

func (n *xmlNode) walk(visit func(*xmlNode)) {
	visit(n)
	for _, child := range n.children {
		child.walk(visit)
	}
}

func hwpxParagraphText(p *xmlNode) string {
	labels := map[string]string{"footNote": "[Footnote] ", "endNote": "[Endnote] ", "header": "[Header] ", "footer": "[Footer] "}
	var out strings.Builder
	var run func(*xmlNode)
	run = func(n *xmlNode) {
		for _, child := range n.children {
			switch child.name {
			case "":
				out.WriteString(child.text)
			case "lineBreak", "br":
				out.WriteString("\n")
			case "tab":
				out.WriteString("\t")
			default:
				run(child)
			}
		}
	}
	var visit func(*xmlNode)
	visit = func(n *xmlNode) {
		if n.name == "" {
			return
		}
		if label, ok := labels[n.name]; ok {
			out.WriteString(label)
		}
		switch n.name {
		case "t":
			run(n)
			return
		case "lineBreak", "br":
			out.WriteString("\n")
		case "tab":
			out.WriteString("\t")
		}
		for _, child := range n.children {
			visit(child)
		}
	}
	visit(p)
	return strings.TrimSpace(out.String())
}

func hwpxTable(table *xmlNode) string {
	var rows [][]string
	table.walk(func(n *xmlNode) {
		if n.name != "tr" {
			return
		}
		var cells []string
		for _, cell := range n.children {
			if cell.name != "tc" {
				continue
			}
			var paragraphs []string
			cell.walk(func(p *xmlNode) {
				if p.name == "p" {
					if text := hwpxParagraphText(p); text != "" {
						paragraphs = append(paragraphs, text)
					}
				}
			})
			text := strings.Join(paragraphs, " ")
			cells = append(cells, strings.ReplaceAll(strings.ReplaceAll(text, "|", `\|`), "\n", " "))
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
		}
	})
	if len(rows) == 0 {
		return ""
	}
	width := 0
	for _, row := range rows {
		width = max(width, len(row))
	}
	for i := range rows {
		for len(rows[i]) < width {
			rows[i] = append(rows[i], "")
		}
	}
	lines := []string{"| " + strings.Join(rows[0], " | ") + " |", "| " + strings.Join(repeat("---", width), " | ") + " |"}
	for _, row := range rows[1:] {
		lines = append(lines, "| "+strings.Join(row, " | ")+" |")
	}
	return strings.Join(lines, "\n")
}

func repeat(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}

func hwpxBlocks(n *xmlNode, blocks *[]string) {
	switch n.name {
	case "tbl":
		if table := hwpxTable(n); table != "" {
			*blocks = append(*blocks, table)
		}
		return
	case "p":
		if text := hwpxParagraphText(n); text != "" {
			*blocks = append(*blocks, text)
		}
		return
	}
	for _, child := range n.children {
		if child.name != "" {
			hwpxBlocks(child, blocks)
		}
	}
}

func safeArchivePath(name string) (string, error) {
	cleaned := path.Clean(name)
	if name == "" || strings.HasPrefix(name, "/") || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(name, `\`) {
		return "", errCorrupt("HWPX package contains an unsafe entry path")
	}
	return cleaned, nil
}

func readZipEntry(file *zip.File, limit uint64) ([]byte, error) {
	if file.UncompressedSize64 > limit {
		return nil, errCorrupt("HWPX entry is too large to process safely")
	}
	reader, err := file.Open()
	if err != nil {
		return nil, errCorrupt("HWPX entry cannot be opened")
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil {
		return nil, errCorrupt("HWPX entry is damaged")
	}
	if uint64(len(data)) > limit {
		return nil, errCorrupt("HWPX entry expanded beyond its safe limit")
	}
	return data, nil
}

func prepareHWPX(data []byte, password PasswordSource) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errCorrupt("HWPX is not a valid ZIP package")
	}
	if len(archive.File) > maxHancomEntries {
		return nil, errCorrupt("HWPX package contains too many entries")
	}
	byName := make(map[string]*zip.File, len(archive.File))
	var expanded uint64
	for _, file := range archive.File {
		name, err := safeArchivePath(file.Name)
		if err != nil {
			return nil, err
		}
		if byName[name] != nil {
			return nil, errCorrupt("HWPX package contains duplicate entry names")
		}
		if file.UncompressedSize64 > maxHancomEntrySize {
			return nil, errCorrupt("HWPX entry is too large to process safely")
		}
		expanded += file.UncompressedSize64
		if expanded > maxHancomExpandedSize {
			return nil, errCorrupt("expanded HWPX package is too large to process safely")
		}
		byName[name] = file
	}

	decrypted, err := decryptHWPXEntries(byName, password)
	if err != nil {
		return nil, err
	}
	sectionPattern := regexp.MustCompile(`(?i)^Contents/section(\d+)\.xml$`)
	type section struct {
		index int
		name  string
	}
	var sections []section
	var media []string
	for name := range byName {
		if m := sectionPattern.FindStringSubmatch(name); m != nil {
			index, _ := strconv.Atoi(m[1])
			sections = append(sections, section{index, name})
		}
		lower := strings.ToLower(name)
		if !strings.HasSuffix(name, "/") && (strings.HasPrefix(lower, "bindata/") || strings.HasPrefix(lower, "attachments/") || strings.HasPrefix(lower, "embeddedfiles/")) {
			media = append(media, name)
		}
	}
	if len(sections) == 0 {
		return nil, errCorrupt("HWPX contains no body sections")
	}
	sort.Slice(sections, func(i, j int) bool { return sections[i].index < sections[j].index })
	sort.Strings(media)

	var blocks []string
	total := 0
	for _, s := range sections {
		payload, ok := decrypted[s.name]
		if !ok {
			if payload, err = readZipEntry(byName[s.name], maxHancomXMLSize); err != nil {
				return nil, err
			}
		}
		if len(payload) > maxHancomXMLSize {
			return nil, errCorrupt("HWPX body section is too large to process safely")
		}
		if total += len(payload); total > maxHancomEntrySize {
			return nil, errCorrupt("HWPX body is too large to process safely")
		}
		root, err := parseXML(payload)
		if err != nil {
			return nil, err
		}
		hwpxBlocks(root, &blocks)
	}
	for _, name := range media {
		blocks = append(blocks, "[Embedded object: "+name+"]")
	}
	return finishText(strings.Join(blocks, "\n\n"), "HWPX")
}

var (
	trailingSpaces = regexp.MustCompile(`[ \t]+\n`)
	blankRuns      = regexp.MustCompile(`\n{3,}`)
)

func finishText(text, kind string) ([]byte, error) {
	text = blankRuns.ReplaceAllString(trailingSpaces.ReplaceAllString(text, "\n"), "\n\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errCorrupt("no text could be extracted from the " + kind + " document")
	}
	return []byte(text), nil
}

func decryptHWPXEntries(byName map[string]*zip.File, password PasswordSource) (map[string][]byte, error) {
	manifestFile := byName["META-INF/manifest.xml"]
	if manifestFile == nil {
		return nil, nil
	}
	manifestData, err := readZipEntry(manifestFile, maxHancomManifestSize)
	if err != nil {
		return nil, err
	}
	manifest, err := parseXML(manifestData)
	if err != nil {
		return nil, errCorrupt("HWPX encryption manifest is invalid")
	}
	type encrypted struct{ entry, data *xmlNode }
	var entries []encrypted
	for _, entry := range manifest.children {
		if entry.name != "file-entry" {
			continue
		}
		for _, child := range entry.children {
			if child.name == "encryption-data" {
				entries = append(entries, encrypted{entry, child})
			}
		}
	}
	if len(entries) == 0 {
		return nil, nil
	}
	if len(entries) > maxHWPXEncrypted {
		return nil, errCorrupt("HWPX package contains too many encrypted entries")
	}
	pw, err := resolvePassword(password)
	if err != nil {
		return nil, err
	}
	startKey := sha256.Sum256([]byte(pw))

	find := func(n *xmlNode, name string) *xmlNode {
		for _, child := range n.children {
			if child.name == name {
				return child
			}
		}
		return nil
	}
	b64 := func(n *xmlNode, attr string) ([]byte, error) {
		value, err := base64.StdEncoding.DecodeString(n.attr[attr])
		if err != nil {
			return nil, errCorrupt("HWPX encryption manifest has an invalid " + attr + " value")
		}
		return value, nil
	}
	out := make(map[string][]byte, len(entries))
	var totalExpected, totalCipher, totalIterations uint64
	for _, e := range entries {
		algorithm, derivation, start := find(e.data, "algorithm"), find(e.data, "key-derivation"), find(e.data, "start-key-generation")
		if algorithm == nil || derivation == nil || start == nil {
			return nil, errCorrupt("HWPX encryption manifest is incomplete")
		}
		if algorithm.attr["algorithm-name"] != "http://www.w3.org/2001/04/xmlenc#aes256-cbc" ||
			derivation.attr["key-derivation-name"] != manifestNamespace+"#pbkdf2" ||
			start.attr["start-key-generation-name"] != "http://www.w3.org/2000/09/xmldsig#sha256" {
			return nil, errUnsupported("HWPX encryption algorithm")
		}
		keySize, e1 := strconv.Atoi(derivation.attr["key-size"])
		iterations, e2 := strconv.Atoi(derivation.attr["iteration-count"])
		expectedSize, e3 := strconv.ParseUint(e.entry.attr["size"], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil {
			return nil, errCorrupt("HWPX encryption parameters are invalid")
		}
		if keySize != 32 || iterations < 1 || iterations > maxPBKDFIterations {
			return nil, errUnsupported("HWPX encryption parameters are outside the supported range")
		}
		if totalIterations += uint64(iterations); totalIterations > maxPBKDFTotal {
			return nil, errCorrupt("HWPX password derivation workload is too large to process safely")
		}
		if totalExpected += expectedSize; totalExpected > maxHancomEntrySize || expectedSize > maxHancomEntrySize {
			return nil, errCorrupt("encrypted HWPX body is too large to process safely")
		}
		name, err := safeArchivePath(e.entry.attr["full-path"])
		if err != nil {
			return nil, err
		}
		salt, err := b64(derivation, "salt")
		if err != nil {
			return nil, err
		}
		iv, err := b64(algorithm, "initialisation-vector")
		if err != nil {
			return nil, err
		}
		if len(salt) < 8 || len(salt) > maxHWPXSaltSize || len(iv) != aes.BlockSize {
			return nil, errCorrupt("HWPX encryption manifest has an invalid salt or IV")
		}
		file := byName[name]
		if file == nil {
			return nil, errCorrupt("HWPX encrypted payload is missing")
		}
		if totalCipher += file.UncompressedSize64; totalCipher > maxHancomEntrySize {
			return nil, errCorrupt("HWPX encrypted payload is too large to process safely")
		}
		ciphertext, err := readZipEntry(file, maxHancomEntrySize)
		if err != nil {
			return nil, err
		}
		if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
			return nil, errCorrupt("encrypted HWPX payload is invalid")
		}
		key, err := pbkdf2.Key(sha1.New, string(startKey[:]), salt, iterations, keySize)
		if err != nil {
			return nil, errUnsupported("HWPX key derivation")
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, errUnsupported("HWPX encryption key")
		}
		compressed := make([]byte, len(ciphertext))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(compressed, ciphertext)
		plain, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(compressed)), int64(expectedSize)+1))
		if err != nil {
			return nil, ErrIncorrectPassword
		}
		if uint64(len(plain)) != expectedSize {
			return nil, ErrIncorrectPassword
		}
		checksum, err := b64(e.data, "checksum")
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(plain[:min(len(plain), 1024)])
		if len(checksum) != sha256.Size || e.data.attr["checksum-type"] != manifestNamespace+"#sha256-1k" || !bytes.Equal(sum[:], checksum) {
			return nil, ErrIncorrectPassword
		}
		out[name] = plain
	}
	return out, nil
}

// ---- HWP 5 (binary) ----

func prepareHWP(data []byte, password PasswordSource) ([]byte, error) {
	if len(data) > maxHWPFileSize {
		return nil, errCorrupt("HWP file is too large to process safely")
	}
	file, err := parseCFB(data)
	if err != nil {
		return nil, errCorrupt("HWP file is not a valid HWP 5 document")
	}
	headerStream := file.stream("FileHeader")
	if headerStream == nil {
		return nil, errCorrupt("HWP file is not a valid HWP 5 document")
	}
	header := file.read(headerStream)
	if !bytes.HasPrefix(header, []byte("HWP Document File")) || len(header) < 40 {
		return nil, errUnsupported("only HWP 5 documents are supported")
	}
	properties := binary.LittleEndian.Uint32(header[36:])
	switch {
	case properties&hwpFlagDistribution != 0:
		return nil, errUnsupported("HWP distribution documents are permission-protected")
	case properties&hwpFlagCertEncrypted != 0:
		return nil, errUnsupported("certificate-encrypted HWP documents")
	case properties&hwpFlagPassword != 0:
		return nil, errUnsupported("password-encrypted binary HWP; save it as HWPX or DOCX and upload it again")
	}
	if len(file.streams) > maxHWPStreams {
		return nil, errCorrupt("HWP file contains too many streams")
	}

	sectionPattern := regexp.MustCompile(`(?i)^bodytext/section(\d+)$`)
	type section struct {
		index  int
		stream *cfbStream
	}
	var sections []section
	var embedded []string
	for key, stream := range file.streams {
		if m := sectionPattern.FindStringSubmatch(key); m != nil {
			index, _ := strconv.Atoi(m[1])
			sections = append(sections, section{index, stream})
		}
		if strings.HasPrefix(key, "bindata/") {
			embedded = append(embedded, stream.path)
		}
	}
	if len(sections) > maxHWPSections {
		return nil, errCorrupt("HWP file contains too many body sections")
	}
	sort.Slice(sections, func(i, j int) bool { return sections[i].index < sections[j].index })
	sort.Strings(embedded)

	var output []string
	expanded, records := 0, 0
	for _, s := range sections {
		body := file.read(s.stream)
		if properties&hwpFlagCompressed != 0 {
			remaining := maxHancomEntrySize - expanded
			inflated, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(body)), int64(remaining)+1))
			if err != nil || len(inflated) > remaining {
				return nil, errCorrupt("HWP body is damaged or too large")
			}
			body = inflated
		}
		expanded += len(body)
		for offset := 0; offset+4 <= len(body); {
			if records++; records > maxHWPRecords {
				return nil, errCorrupt("HWP body contains too many records")
			}
			recordHeader := binary.LittleEndian.Uint32(body[offset:])
			offset += 4
			tag, size := int(recordHeader&0x3FF), int(recordHeader>>20)&0xFFF
			if size == 0xFFF {
				if offset+4 > len(body) {
					return nil, errCorrupt("HWP body contains a truncated record")
				}
				size = int(binary.LittleEndian.Uint32(body[offset:]))
				offset += 4
			}
			if size < 0 || offset+size > len(body) {
				return nil, errCorrupt("HWP body contains an invalid record size")
			}
			if tag == hwpParaTextTag {
				if text := strings.TrimSpace(cleanHWPText(body[offset : offset+size])); text != "" {
					output = append(output, text)
				}
			}
			offset += size
		}
	}
	for _, name := range embedded {
		output = append(output, "[Embedded object: "+name+"]")
	}
	text := strings.TrimSpace(strings.Join(output, "\n"))
	if text == "" {
		return nil, errCorrupt("no text could be extracted from the HWP document")
	}
	return []byte(text), nil
}

func cleanHWPText(payload []byte) string {
	units := make([]uint16, len(payload)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(payload[2*i:])
	}
	extended := map[uint16]bool{1: true, 2: true, 3: true, 4: true, 5: true, 6: true, 7: true, 8: true, 11: true, 12: true, 14: true, 15: true, 16: true, 17: true, 18: true, 21: true, 22: true, 23: true}
	var kept []uint16
	for i := 0; i < len(units); {
		code := units[i]
		switch {
		case extended[code]:
			i += 8
			continue
		case code == 9:
			kept = append(kept, '\t')
		case code == 10 || code == 13:
			kept = append(kept, '\n')
		case code >= 32:
			kept = append(kept, code)
		}
		i++
	}
	return string(utf16.Decode(kept))
}
