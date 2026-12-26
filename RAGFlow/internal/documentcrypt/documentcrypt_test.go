package documentcrypt

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
)

func pw(value string) PasswordSource { return func() (string, error) { return value, nil } }

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sha(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func assertZipEntry(t *testing.T, data []byte, name string) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("decrypted package is not a ZIP: %v", err)
	}
	for _, f := range archive.File {
		if f.Name == name {
			return
		}
	}
	t.Fatalf("package has no %s", name)
}

// The files below are real documents produced by Microsoft Office-compatible
// writers (see testdata/NOTICE.txt). Expected digests come from the reference
// msoffcrypto-tool decryption of the same inputs.
func TestRealEncryptedOfficeFixtures(t *testing.T) {
	for _, c := range []struct{ name, digest string }{
		{"ecma376standard_password.docx", "ca1c0ebb465553361b9034e696d4081df0a2d41918f820060325b3ca634eb69b"},
		{"example_password.docx", "8c8212db6e624bfc69286e94d09b7e68c753ee86b6826e51427a33c841f133d1"},
		{"rc4cryptoapi_password.doc", "65eb884be862337c0e51e78bf57be6cb6601040a16055a87d1e4dd3de4c04303"},
		{"rc4cryptoapi_password.xls", "ccaf6545a3abe5b42ca48b6513239d3fcda5ee900d8623eb20e5d604f4702f43"},
	} {
		t.Run(c.name, func(t *testing.T) {
			input := fixture(t, c.name)
			before := sha(input)
			out, err := Prepare(c.name, input, pw("Password1234_"))
			if err != nil {
				t.Fatal(err)
			}
			if sha(out) != c.digest {
				t.Fatalf("decrypted digest %s, want %s", sha(out), c.digest)
			}
			if sha(input) != before {
				t.Fatal("source bytes were modified")
			}
			if strings.HasSuffix(c.name, "x") {
				assertZipEntry(t, out, "[Content_Types].xml")
			}
			if _, err := Prepare(c.name, input, pw("Password1234")); !errors.Is(err, ErrIncorrectPassword) {
				t.Fatalf("wrong password: %v", err)
			}
			if _, err := Prepare(c.name, input, nil); !errors.Is(err, ErrPasswordRequired) {
				t.Fatalf("missing password: %v", err)
			}
			if _, err := Prepare(c.name, input, pw("")); !errors.Is(err, ErrPasswordRequired) {
				t.Fatalf("empty password: %v", err)
			}
		})
	}
}

func TestUnsupportedLegacyOfficeSchemesAreExplicit(t *testing.T) {
	// A FilePass record of type 0 is Excel's XOR obfuscation.
	xorWorkbook := append(biffRecord(biffBOF, make([]byte, 16)), biffRecord(biffFilePass, make([]byte, 6))...)
	for name, input := range map[string][]byte{
		"rc4cryptoapi_password.ppt": fixture(t, "rc4cryptoapi_password.ppt"),
		"xor.xls":                   buildCFB(map[string][]byte{"Workbook": xorWorkbook}),
	} {
		_, err := Prepare(name, input, pw("Password1234_"))
		if !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%s: want ErrUnsupported, got %v", name, err)
		}
	}
}

func TestPlainDocumentsPassThroughWithoutPassword(t *testing.T) {
	called := false
	source := func() (string, error) { called = true; return "", errors.New("must not be called") }
	for name, data := range map[string][]byte{
		"plain.docx": zipFiles(map[string][]byte{"[Content_Types].xml": []byte("<x/>")}),
		"legacy.doc": buildCFB(map[string][]byte{"WordDocument": make([]byte, 0x100)}),
		"legacy.xls": buildCFB(map[string][]byte{"Workbook": biffRecord(biffBOF, make([]byte, 16))}),
		"note.txt":   []byte("hello"),
	} {
		out, err := Prepare(name, data, source)
		if err != nil || !bytes.Equal(out, data) {
			t.Fatalf("%s: err=%v unchanged=%v", name, err, bytes.Equal(out, data))
		}
	}
	if called {
		t.Fatal("password was requested for a plain document")
	}
}

func TestSyntheticAgileAndStandard(t *testing.T) {
	pkg := zipFiles(map[string][]byte{"[Content_Types].xml": []byte("<x/>"), "word/document.xml": bytes.Repeat([]byte("본문 "), 9000)})
	for _, c := range []struct {
		name      string
		container map[string][]byte
		password  string
	}{
		{"agile-ko.docx", encryptAgile(pkg, "한글암호🔐", 1000, true), "한글암호🔐"},
		{"agile-no-integrity.xlsx", encryptAgile(pkg, "secret", 10, false), "secret"},
		{"standard.pptx", encryptStandard(pkg, "표준 암호"), "표준 암호"},
	} {
		t.Run(c.name, func(t *testing.T) {
			input := buildCFB(c.container)
			out, err := Prepare(c.name, input, pw(c.password))
			if err != nil || !bytes.Equal(out, pkg) {
				t.Fatalf("decrypt failed: err=%v equal=%v", err, bytes.Equal(out, pkg))
			}
			if _, err := Prepare(c.name, input, pw(c.password+"x")); !errors.Is(err, ErrIncorrectPassword) {
				t.Fatalf("wrong password: %v", err)
			}
		})
	}
}

func TestAgileDamageAndLimits(t *testing.T) {
	pkg := zipFiles(map[string][]byte{"a": []byte("payload")})
	container := encryptAgile(pkg, "secret", 10, true)
	damaged := append([]byte(nil), container["EncryptedPackage"]...)
	damaged[len(damaged)-1] ^= 0xFF
	_, err := Prepare("d.docx", buildCFB(map[string][]byte{"EncryptionInfo": container["EncryptionInfo"], "EncryptedPackage": damaged}), pw("secret"))
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("tampered package: %v", err)
	}
	truncated := container["EncryptedPackage"][:20]
	if _, err = Prepare("d.docx", buildCFB(map[string][]byte{"EncryptionInfo": container["EncryptionInfo"], "EncryptedPackage": truncated}), pw("secret")); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("truncated package: %v", err)
	}
	hugeSpin := encryptAgile(pkg, "secret", 10, false)
	hugeSpin["EncryptionInfo"] = bytes.Replace(hugeSpin["EncryptionInfo"], []byte(`spinCount="10"`), []byte(`spinCount="999999999"`), 1)
	if _, err = Prepare("d.docx", buildCFB(hugeSpin), pw("secret")); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("spin count limit: %v", err)
	}
	for _, input := range [][]byte{buildCFB(container)[:700], append(append([]byte(nil), cfbSignature...), make([]byte, 600)...)} {
		if _, err = Prepare("d.docx", input, pw("secret")); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("damaged compound file: %v", err)
		}
	}
}

func TestSyntheticLegacyWorkbook(t *testing.T) {
	salt := bytes.Repeat([]byte{0x21}, 16)
	for name, scheme := range map[string]rc4Scheme{
		"rc4":         {salt: salt},
		"cryptoapi":   {cryptoAPI: true, keyBits: 128, salt: salt},
		"cryptoapi40": {cryptoAPI: true, keyBits: 40, salt: salt},
	} {
		t.Run(name, func(t *testing.T) {
			password := "비밀번호-123"
			plain, encrypted := buildWorkbook(scheme, password, "한글 셀 값")
			input := buildCFB(map[string][]byte{"Workbook": encrypted, "SummaryInformation": []byte("summary")})
			before := sha(input)
			out, err := Prepare("book.xls", input, pw(password))
			if err != nil {
				t.Fatal(err)
			}
			if sha(input) != before {
				t.Fatal("source bytes were modified")
			}
			file, err := parseCFB(out)
			if err != nil {
				t.Fatal(err)
			}
			got := file.read(file.stream("Workbook"))
			if len(got) != len(plain) {
				t.Fatalf("length %d, want %d", len(got), len(plain))
			}
			// FilePass is neutralised; everything else must equal the original plaintext.
			filePass := bytes.Index(plain, []byte{0x2F, 0x00})
			if !bytes.Equal(got[:filePass], plain[:filePass]) || !bytes.Contains(got, []byte("한글 셀 값")) {
				t.Fatal("decrypted workbook content differs")
			}
			if _, err := Prepare("book.xls", input, pw(password+"!")); !errors.Is(err, ErrIncorrectPassword) {
				t.Fatalf("wrong password: %v", err)
			}
		})
	}
}

func TestSyntheticLegacyWord(t *testing.T) {
	salt := bytes.Repeat([]byte{0x31}, 16)
	for name, scheme := range map[string]rc4Scheme{
		"rc4":       {salt: salt},
		"cryptoapi": {cryptoAPI: true, keyBits: 128, salt: salt},
	} {
		t.Run(name, func(t *testing.T) {
			password := "워드 암호"
			plain, encrypted := buildWord(scheme, password, "한글 본문")
			out, err := Prepare("memo.doc", buildCFB(encrypted), pw(password))
			if err != nil {
				t.Fatal(err)
			}
			file, err := parseCFB(out)
			if err != nil {
				t.Fatal(err)
			}
			main := file.read(file.stream("WordDocument"))
			if binary.LittleEndian.Uint16(main[0x0A:])&0x8100 != 0 || binary.LittleEndian.Uint32(main[0x0E:]) != 0 || !bytes.Equal(main[0x44:], plain["WordDocument"][0x44:]) {
				t.Fatal("WordDocument was not restored")
			}
			headerLen := len(rc4Info(scheme, password))
			if !bytes.Equal(file.read(file.stream("1Table"))[headerLen:], plain["1Table"][headerLen:]) {
				t.Fatal("table stream was not restored")
			}
			if !bytes.Equal(file.read(file.stream("Data")), plain["Data"]) || string(file.read(file.stream("SummaryInformation"))) != "summary" {
				t.Fatal("data or summary stream differs")
			}
			if _, err := Prepare("memo.doc", buildCFB(encrypted), pw("틀린 암호")); !errors.Is(err, ErrIncorrectPassword) {
				t.Fatalf("wrong password: %v", err)
			}
		})
	}
}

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

func TestErrorsNeverContainThePassword(t *testing.T) {
	const secret = "Sup3r-S3cret-Pa55"
	pkg := zipFiles(map[string][]byte{"a": []byte("x")})
	inputs := map[string][]byte{
		"a.docx": buildCFB(encryptAgile(pkg, "other", 10, true)),
		"b.docx": buildCFB(encryptStandard(pkg, "other")),
		"c.hwpx": hwpxPackage("other"),
		"d.doc":  fixture(t, "rc4cryptoapi_password.doc"),
		"e.ppt":  fixture(t, "rc4cryptoapi_password.ppt"),
	}
	for name, input := range inputs {
		_, err := Prepare(name, input, pw(secret))
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("%s: err=%v", name, err)
		}
	}
	_, err := Prepare("a.docx", inputs["a.docx"], func() (string, error) { return "", errors.New("storage unavailable") })
	if err == nil || !strings.Contains(err.Error(), "storage unavailable") {
		t.Fatalf("password source failure was hidden: %v", err)
	}
}

func TestSupportsPassword(t *testing.T) {
	for name, want := range map[string]bool{"a.PDF": true, "a.docx": true, "a.XLS": true, "a.pptx": true, "a.hwp": true, "a.hwpx": true, "a.txt": false, "a.rtf": false, "a": false} {
		if SupportsPassword(name) != want {
			t.Fatalf("%s: want %v", name, want)
		}
	}
}
