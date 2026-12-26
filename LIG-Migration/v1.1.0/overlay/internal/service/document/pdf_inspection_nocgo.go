//go:build !cgo

package document

import "context"

func inspectPDF(context.Context, []byte) string { return "inspection_unavailable" }
