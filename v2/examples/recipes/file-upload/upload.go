// Package fileupload takes a small file through the API, keeps it private and
// answers with a link that expires.
package fileupload

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/utils"
)

const (
	maxFile = 5 << 20 // 5 MB
	linkTTL = 15 * time.Minute
)

// #region routes
var (
	ErrFileRequired    = core.New(http.StatusBadRequest, "FILE_REQUIRED", "send the file in the form field \"file\"")
	ErrFileTooLarge    = core.New(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file must be 5 MB or smaller")
	ErrUnsupportedFile = core.New(http.StatusBadRequest, "UNSUPPORTED_FILE", "only PNG, JPEG and PDF files are accepted")
)

func Routes(e *core.Server, auth *core.Auth) {
	// the server's own limit is 10 MB for every route; this one is tighter, with
	// room for the form around the file
	e.POST("/attachments", upload, auth.Middleware(), core.BodyLimit(maxFile+64<<10))
}

func upload(c core.IHTTPContext) error {
	header, err := c.FormFile("file")
	switch {
	case errors.Is(err, http.ErrMissingFile) || errors.Is(err, http.ErrNotMultipart):
		return ErrFileRequired
	case err != nil:
		return c.NewError(err, errmsgs.BadRequest) // a body over the limit stays a 413
	case header.Size > maxFile:
		return ErrFileTooLarge
	}

	attachment, iErr := Save(c, header)
	if iErr != nil {
		return iErr
	}
	return c.JSON(http.StatusCreated, attachment)
}

// #endregion routes

// #region save
type Attachment struct {
	Key  string `json:"key"` // keep this in the database, never the URL: links expire
	Name string `json:"name"`
	URL  string `json:"url"`
}

// what a file really is, and the extension it is stored with
var accepted = map[string]string{
	"image/png":       ".png",
	"image/jpeg":      ".jpg",
	"application/pdf": ".pdf",
}

func Save(ctx core.IContext, header *multipart.FileHeader) (*Attachment, core.IError) {
	file, err := header.Open()
	if err != nil {
		return nil, ctx.NewError(err, errmsgs.InternalServerError)
	}
	defer file.Close()

	// the client's Content-Type and extension are only what it claims
	contentType, err := sniff(file)
	if err != nil {
		return nil, ctx.NewError(err, errmsgs.BadRequest)
	}
	ext, ok := accepted[contentType]
	if !ok {
		return nil, ErrUnsupportedFile
	}

	// a key of our own: nobody can guess it, overwrite another file or climb out
	// of the folder with a name like ../../x
	key := "attachments/" + utils.NewUUID() + ext
	if err := ctx.Storage().Put(key, file, core.StoragePutOptions{
		ContentType: contentType,
		Attachment:  header.Filename, // downloads get their name back
	}); err != nil {
		return nil, ctx.NewError(err, err)
	}
	url, iErr := ctx.Storage().PresignGet(key, linkTTL)
	if iErr != nil {
		return nil, ctx.NewError(iErr, iErr)
	}
	return &Attachment{Key: key, Name: header.Filename, URL: url}, nil
}

// sniff reads the type from the first bytes and rewinds, so that Put still
// stores the whole file.
func sniff(file io.ReadSeeker) (string, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	_, err = file.Seek(0, io.SeekStart)
	return http.DetectContentType(head[:n]), err
}

// #endregion save
