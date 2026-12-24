package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Content-Disposition is one of the headers S3 signs, and a header is ASCII:
// a storage that reads the raw bytes any other way than the client did computes
// a different signature and refuses the upload. The Thai name belongs in
// filename*, which is percent-encoded; filename carries a stand-in.
func TestAttachmentHeader_isASCII(t *testing.T) {
	header := attachmentHeader("รายงาน 2026.pdf")

	for i := 0; i < len(header); i++ {
		assert.True(t, header[i] >= 0x20 && header[i] <= 0x7e,
			"byte %#x at %d of %q cannot travel in a header", header[i], i, header)
	}
	assert.Contains(t, header, `filename="______ 2026.pdf"`, "the extension survives for a client that only reads this one")
	assert.Contains(t, header,
		"filename*=UTF-8''%E0%B8%A3%E0%B8%B2%E0%B8%A2%E0%B8%87%E0%B8%B2%E0%B8%99%202026.pdf",
		"the real name is still there")
}

func TestAttachmentHeader_leavesAnASCIINameAlone(t *testing.T) {
	assert.Equal(t, `attachment; filename="report 1.pdf"; filename*=UTF-8''report%201.pdf`,
		attachmentHeader("report 1.pdf"))
	assert.Contains(t, attachmentHeader(`a"b.pdf`), `filename="ab.pdf"`, "a quote would end the value early")
}
