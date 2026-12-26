package utility

import "testing"

func TestHancomDocumentsAreAdmittedAsText(t *testing.T) {
	for _, name := range []string{"report.hwp", "REPORT.HWPX", "path/to/문서.hwp"} {
		if got := GetFileType(name); got != FileTypeTXT {
			t.Fatalf("GetFileType(%q) = %q, want %q", name, got, FileTypeTXT)
		}
		if got := FilenameType(name); got == FileTypeOTHER {
			t.Fatalf("FilenameType(%q) rejected a Hancom document", name)
		}
	}
	if got := FilenameType("report.hwpp"); got != FileTypeOTHER {
		t.Fatalf("FilenameType(report.hwpp) = %q, want OTHER", got)
	}
}
