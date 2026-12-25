package component

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"ragflow/internal/clientocr"
	"ragflow/internal/ingestion/component/schema"
	"ragflow/internal/parser/parser"
	"ragflow/internal/utility"
)

func TestPersonalOCRPolicyRejectsServerImageModelBeforeLoading(t *testing.T) {
	t.Setenv("LIG_CLIENT_OCR_ONLY", "true")
	_, handled, err := maybeDispatchImage(context.Background(), nil, nil, utility.FileTypeVISUAL, "scan.png", []byte{1}, nil, map[string]schema.ParserSetup{"image": {"ocr_enabled": true}}, false, visionSettings{})
	if !handled || err == nil {
		t.Fatal("company image OCR must not load server DeepDOC")
	}
}

func TestPersonalOCRPolicyKeepsPlainTextSpellings(t *testing.T) {
	t.Setenv("LIG_CLIENT_OCR_ONLY", "true")
	for _, method := range []string{"Plain Text", "plain text", "PLAIN_TEXT", " plaintext "} {
		_, handled, err := maybeDispatchPersonalPDF(context.Background(), nil, "text.pdf", nil, nil, schema.ParserSetup{"parse_method": method})
		if handled || err != nil {
			t.Fatalf("plain text treated as server OCR: %q %v", method, err)
		}
	}
}

func TestPersonalOCRPolicyAllowsRegisteredExternalPDFModels(t *testing.T) {
	t.Setenv("LIG_CLIENT_OCR_ONLY", "true")
	for _, selector := range []string{"corporate-paddle-model-id", "PaddleOCR-VL@corporate@PaddleOCR", "paddleocr"} {
		_, handled, err := maybeDispatchPersonalPDF(t.Context(), nil, "document.pdf", nil, nil, schema.ParserSetup{"parse_method": selector})
		if handled || err != nil {
			t.Fatalf("external OCR blocked by server inference policy: %q, %v", selector, err)
		}
	}
	_, handled, err := maybeDispatchPersonalPDF(t.Context(), nil, "document.pdf", nil, nil, schema.ParserSetup{"parse_method": "Docling"})
	if !handled || err == nil {
		t.Fatal("unregistered server built-in parser was allowed")
	}
}

func TestPersonalOCRPageSelectionIsOrderedAndDeduplicated(t *testing.T) {
	if got := personalOCRPages(6, [][]int{{2, 4}, {4, 6}}); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5}) {
		t.Fatal(got)
	}
	if got := personalOCRPages(3, nil); !reflect.DeepEqual(got, []int{0, 1, 2}) {
		t.Fatal(got)
	}
}

func TestPersonalOCRCanonicalResultKeepsTextTablesAndCoordinates(t *testing.T) {
	var payload clientocr.Result
	if err := json.Unmarshal([]byte(`{"protocol":2,"items":[{"doc_type_kwd":"text","text":"한국어 본문","positions":[[1,10,100,20,40]]},{"doc_type_kwd":"table","table":{"rows":[{"cells":[{"text":"문서"}]}]},"positions":[[1,10,100,50,80]]},{"doc_type_kwd":"text","text":"마지막 문단","positions":[[2,10,100,90,120]]}]}`), &payload); err != nil {
		t.Fatal(err)
	}
	result, err := personalOCRResult(&payload, 2)
	if err != nil || len(result.JSON) != 3 {
		t.Fatalf("conversion: %v", err)
	}
	if result.JSON[0].ToMap()["text"] != "한국어 본문" || result.JSON[1].ToMap()["table"] == nil || result.JSON[2].ToMap()["text"] != "마지막 문단" {
		t.Fatal("reading order, text or table lost")
	}
	position := parser.PDFPositionRows(result.JSON[1].ToMap()["positions"])[0]
	if position[0] != float64(1) || position[3] != float64(50) {
		t.Fatal("coordinates changed", position)
	}
	if result.File["page_count"] != 2 {
		t.Fatal("page count lost")
	}
}

func TestPersonalOCRResultRejectsInvalidProtocolAndCoordinates(t *testing.T) {
	for _, data := range []string{
		`{"sections":[["old Python payload",""]]}`,
		`{"protocol":2,"items":[{"doc_type_kwd":"text","text":"x","positions":[[0,10,100,20,40]]}]}`,
		`{"protocol":2,"items":[{"doc_type_kwd":"text","text":"x","positions":[[1,100,10,20,40]]}]}`,
		`{"protocol":2,"items":[{"doc_type_kwd":"text","text":"x","page_number":3}]}`,
		`{"protocol":2,"items":[null]}`,
	} {
		var payload clientocr.Result
		if err := json.Unmarshal([]byte(data), &payload); err != nil {
			t.Fatal(err)
		}
		if _, err := personalOCRResult(&payload, 2); err == nil {
			t.Fatal("invalid OCR result accepted", data)
		}
	}
}
