// Package needpdf skips tests where a PDF cannot be read.
package needpdf

import (
	"context"
	"os"
	"testing"

	"github.com/SniksaX/Konsolai/internal/pdftext"
	"github.com/SniksaX/Konsolai/internal/pdftext/pdftest"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// Here skips a test without a sandbox or without pdftotext. With
// KONSOLAI_TEST_SANDBOX set, as in CI, a machine without a sandbox fails.
func Here(t *testing.T) {
	t.Helper()
	_, err := pdftext.Shared().Text(context.Background(), pdftest.Make("Is it there?"))
	switch {
	case err == nil:
	case sandbox.SystemTool("pdftotext") == "", os.Getenv("KONSOLAI_TEST_SANDBOX") == "":
		t.Skip(err)
	default:
		t.Fatal(err)
	}
}
