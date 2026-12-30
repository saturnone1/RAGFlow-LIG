package documentcrypt

import (
	"bytes"
	"compress/flate"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestHWPX(t *testing.T) {
	want := "보안 문서 첫 문단\n\n줄바꿈\n이후 텍스트\n\n| 항목 | 값\\|1 |\n| --- | --- |\n| A | B |\n\n[Embedded object: BinData/image1.png]"
	for _, c := range []struct{ name, password string }{{"plain", ""}, {"encrypted", "한글 암호 🔐"}} {
		t.Run(c.name, func(t *testing.T) {
			input := hwpxPackage(c.password)
			out, err := Prepare("doc.HWPX", input, pw(c.password))
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != want {
				t.Fatalf("text:\n%s\nwant:\n%s", out, want)
			}
			if c.password == "" {
				return
			}
			if _, err := Prepare("doc.hwpx", input, pw("틀림")); !errors.Is(err, ErrIncorrectPassword) {
				t.Fatalf("wrong password: %v", err)
			}
			if _, err := Prepare("doc.hwpx", input, nil); !errors.Is(err, ErrPasswordRequired) {
				t.Fatalf("missing password: %v", err)
			}
		})
	}
}

func TestHWPXRejectsUnsafeOrDamagedPackages(t *testing.T) {
	for name, input := range map[string][]byte{
		"not a zip":     []byte("PK\x03\x04 not really"),
		"unsafe path":   zipFiles(map[string][]byte{"../evil.xml": []byte("x"), "Contents/section0.xml": []byte(sectionXML)}),
		"no section":    zipFiles(map[string][]byte{"mimetype": []byte("x")}),
		"broken xml":    zipFiles(map[string][]byte{"Contents/section0.xml": []byte("<a><b></a>")}),
		"xml directive": zipFiles(map[string][]byte{"Contents/section0.xml": []byte(`<!DOCTYPE a [<!ENTITY x "y">]><a>&x;</a>`)}),
		"empty":         zipFiles(map[string][]byte{"Contents/section0.xml": []byte("<a/>")}),
	} {
		if _, err := Prepare("d.hwpx", input, nil); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestHWP(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		properties := uint32(0)
		if compressed {
			properties = hwpFlagCompressed
		}
		out, err := Prepare("doc.hwp", hwpDocument(properties, compressed), nil)
		if err != nil {
			t.Fatal(err)
		}
		text := string(out)
		if !strings.HasPrefix(text, "한글 문서 본문\n긴 본문 긴 본문") || !strings.HasSuffix(text, "[Embedded object: BinData/BIN0001.png]") {
			t.Fatalf("compressed=%v unexpected text %q", compressed, text[:min(len(text), 80)])
		}
	}
	for name, properties := range map[uint32]string{hwpFlagPassword: "password", hwpFlagDistribution: "distribution", hwpFlagCertEncrypted: "certificate"} {
		if _, err := Prepare("doc.hwp", hwpDocument(name, false), pw("anything")); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%s: %v", properties, err)
		}
	}
	for name, input := range map[string][]byte{
		"not ole":     []byte("plain text"),
		"no header":   buildCFB(map[string][]byte{"Other": []byte("x")}),
		"bad deflate": buildCFB(map[string][]byte{"FileHeader": append([]byte("HWP Document File"), make([]byte, 240)...), "BodyText/Section0": []byte("garbage")}),
	} {
		if _, err := Prepare("doc.hwp", input, nil); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}

func TestHancomSupportsPasswordWithoutLeakingIt(t *testing.T) {
	for _, name := range []string{"a.hwp", "a.HWPX"} {
		if !SupportsPassword(name) {
			t.Fatalf("%s must accept a saved password", name)
		}
	}
	const secret = "Sup3r-S3cret-Pa55"
	if _, err := Prepare("c.hwpx", hwpxPackage("other"), pw(secret)); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("c.hwpx: err=%v", err)
	}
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
