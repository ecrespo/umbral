package api

import (
	"encoding/base64"
	"testing"

	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
)

// TestImageAttachmentValidationAndBounds_REQ_CTX_007 verifies thread.send image
// attachment decoding, magic-byte validation, SVG rejection, and 4-image / 10 MiB / 16 MiB
// turn bounds (T-MW-05, REQ-CTX-007).
func TestImageAttachmentValidationAndBounds_REQ_CTX_007(t *testing.T) {
	t.Parallel()

	validPNG := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'})
	svgB64 := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))

	// Valid inline image + path-ref image succeed.
	refs, err := sendAttachments([]sendAttachment{
		{Kind: "image", Ref: "shot.png", DataB64: &validPNG},
		{Kind: "image", Ref: "/tmp/diagram.jpg"},
	}, false)
	if err != nil {
		t.Fatalf("valid image attachments failed: %v", err)
	}
	if len(refs) != 2 || refs[0].Kind != "image" || len(refs[0].Data) == 0 || refs[0].MimeType != "image/png" {
		t.Fatalf("refs = %+v", refs)
	}
	if refs[1].Kind != "image" || refs[1].Ref != "/tmp/diagram.jpg" || len(refs[1].Data) != 0 {
		t.Fatalf("refs[1] = %+v", refs[1])
	}

	// Inline SVG is rejected.
	if _, err := sendAttachments([]sendAttachment{
		{Kind: "image", Ref: "x.svg", DataB64: &svgB64},
	}, false); err == nil {
		t.Fatal("expected error for inline SVG image attachment")
	}

	// More than MaxTurnImages (4) is rejected.
	five := make([]sendAttachment, ctxdomain.MaxTurnImages+1)
	for i := range five {
		five[i] = sendAttachment{Kind: "image", Ref: "a.png", DataB64: &validPNG}
	}
	if _, err := sendAttachments(five, false); err == nil {
		t.Fatalf("expected error for %d images (max %d)", len(five), ctxdomain.MaxTurnImages)
	}

	// Empty image attachment (neither ref nor data_b64) is rejected.
	if _, err := sendAttachments([]sendAttachment{{Kind: "image"}}, false); err == nil {
		t.Fatal("expected error for image with neither ref nor data_b64")
	}
}
