package emsgs

import (
	"net/http"

	core "github.com/pskclub/mine-core/v2"
)

// Errors of the attachment module.
var (
	FileRequired    = core.New(http.StatusBadRequest, "FILE_REQUIRED", "send the file as multipart field \"file\"")
	FileUnsupported = core.New(http.StatusUnsupportedMediaType, "FILE_UNSUPPORTED", "only PNG, JPEG, PDF and plain text files are accepted")
)
