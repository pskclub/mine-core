package csvimportexport

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

func seed(t *testing.T, ctx core.IContext, n int) {
	rows := make([]Product, n)
	for i := range rows {
		rows[i] = Product{ID: fmt.Sprintf("p%05d", i), SKU: fmt.Sprintf("A-%05d", i), Name: "กาแฟคั่วกลาง", Stock: int64(i)}
	}
	require.Nil(t, repository.New[Product](ctx).CreateInBatches(&rows, 100))
}

func stocks(t *testing.T, ctx core.IContext) map[string]int64 {
	all, err := repository.New[Product](ctx).FindAll()
	require.Nil(t, err)
	out := map[string]int64{}
	for _, p := range all {
		out[p.SKU] = p.Stock
	}
	return out
}

// #region import
func TestImport_reportsEveryBadRowAndWritesNothing(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Product{}))
	file := "\ufeffรหัสสินค้า,ชื่อสินค้า,คงเหลือ\n" + // row 1
		"A-1,กาแฟ,10\n" + // 2: fine
		"A-2,,abc\n" + // 3: no name, not a number
		",,\n" + // 4: a row cleared in Excel
		"A-1,ชา,5\n" // 5: same sku as row 2

	n, err := Import(ctx, []byte(file))
	coretest.RequireCode(t, err, "INVALID_PARAMS")
	assert.Zero(t, n)
	for _, want := range []string{"rows.3.name", "rows.3.stock", "rows.5.sku: same sku as row 2"} {
		assert.Contains(t, err.Error(), want)
	}
	assert.NotContains(t, err.Error(), "rows.4")
	assert.Empty(t, stocks(t, ctx), "row 2 was fine and still must not be saved")
}

// #endregion import

func TestImport_updatesBySKU(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Product{}))
	seed(t, ctx, 2)
	n, err := Import(ctx, []byte("ชื่อสินค้า,รหัสสินค้า,คงเหลือ\nกาแฟ,A-00001,99\nชา,B-1,7\n")) // columns may move
	require.Nil(t, err)
	assert.Equal(t, 2, n)
	assert.Equal(t, map[string]int64{"A-00000": 0, "A-00001": 99, "B-1": 7}, stocks(t, ctx))
}

func TestImport_databaseFailureInTheSecondBatchUndoesTheFirst(t *testing.T) {
	// without GORM's own transaction, so it is ours that is being tested
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Product{}), coretest.WithoutDefaultTransaction())
	calls := 0
	require.NoError(t, ctx.DB().Callback().Create().Before("gorm:create").Register("test:fail", func(tx *gorm.DB) {
		if calls++; calls == 2 {
			_ = tx.AddError(errors.New("disk full"))
		}
	}))
	var file strings.Builder
	file.WriteString("รหัสสินค้า,ชื่อสินค้า,คงเหลือ\n")
	for i := range batchSize + 1 {
		fmt.Fprintf(&file, "A-%d,กาแฟ,1\n", i)
	}
	_, err := Import(ctx, []byte(file.String()))
	coretest.RequireStatus(t, err, http.StatusInternalServerError)
	assert.Empty(t, stocks(t, ctx))
}

func TestImport_refusesFilesItCannotRead(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Product{}))
	const head = "รหัสสินค้า,ชื่อสินค้า,คงเหลือ\n"
	for name, tc := range map[string]struct {
		file string
		want *core.Error
	}{
		"windows-874": {"A-1,\xa1\xd2\xe1\xbf,1\n", ErrFileEncoding}, // กาแฟ, as Excel's plain CSV saves it
		"stray quote": {"A-1,ถุง 5\" ใหญ่,1\n", ErrFileFormat},
		"too long":    {strings.Repeat("A,B,1\n", maxImportRows+1), ErrTooManyRows},
	} {
		_, err := Import(ctx, []byte(head+tc.file))
		coretest.RequireStatus(t, err, http.StatusBadRequest)
		assert.ErrorIs(t, err, tc.want, name)
	}
}

// #region export
func TestExport_everyRowAndExcelSafe(t *testing.T) {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Product{}))
	Mount(srv.Server)
	empty := srv.Get("/products.csv").RequireStatus(http.StatusOK)
	assert.Equal(t, "\ufeffรหัสสินค้า,ชื่อสินค้า,คงเหลือ\n", empty.String())

	seed(t, srv.Context(), batchSize*2+1)
	evil := Product{ID: "z", SKU: "Z", Name: `=HYPERLINK("http://evil.test","คลิก")`, Stock: 1}
	require.Nil(t, repository.New[Product](srv.Context()).Create(&evil))

	file := srv.Get("/products.csv").RequireStatus(http.StatusOK)
	assert.Equal(t, 1+batchSize*2+2, strings.Count(file.String(), "\n"))
	assert.Contains(t, file.String(), `"'=HYPERLINK(`, "text to Excel, not a formula")

	n, err := Import(srv.Context(), file.Body) // the file loads back as it was
	require.Nil(t, err)
	assert.Equal(t, batchSize*2+2, n)
	back, err := repository.New[Product](srv.Context()).FindOne("sku = ?", "Z")
	require.Nil(t, err)
	assert.Equal(t, evil.Name, back.Name)
}

// #endregion export

// #region cut
func TestExport_failureHalfwayBreaksTheDownload(t *testing.T) {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Product{}))
	Mount(srv.Server)
	seed(t, srv.Context(), batchSize+1)
	failOn, calls := 2, 0
	require.NoError(t, srv.Context().DB().Callback().Query().Before("gorm:query").Register("test:fail", func(tx *gorm.DB) {
		if calls++; calls == failOn {
			_ = tx.AddError(errors.New("connection lost"))
		}
	}))
	live := httptest.NewServer(srv) // a real connection: a recorder cannot be cut
	defer live.Close()

	res, err := http.Get(live.URL + "/products.csv")
	require.NoError(t, err)
	_, err = io.ReadAll(res.Body)
	_ = res.Body.Close()
	require.ErrorIs(t, err, io.ErrUnexpectedEOF, "the client can tell the file is not whole")

	failOn, calls = 1, 0 // before the first byte it is an ordinary error
	res, err = http.Get(live.URL + "/products.csv")
	require.NoError(t, err)
	_ = res.Body.Close()
	assert.Equal(t, http.StatusInternalServerError, res.StatusCode)
	assert.Empty(t, res.Header.Get("Content-Disposition"))
}

// #endregion cut

func TestImportRoute(t *testing.T) {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Product{}))
	Mount(srv.Server)
	upload := func(file string) *coretest.Response {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("file", "products.csv")
		_, _ = io.WriteString(part, file)
		_ = form.Close()
		return srv.Post("/products/import", body.Bytes(), map[string]string{"Content-Type": form.FormDataContentType()})
	}
	const head = "รหัสสินค้า,ชื่อสินค้า,คงเหลือ\n"
	upload(head + "A-1,กาแฟ,10\n").RequireStatus(http.StatusOK)
	assert.Contains(t, upload(head+"A-1,กาแฟ,x\n").RequireStatus(http.StatusBadRequest).FieldCodes(), "rows.2.stock")
	upload(strings.Repeat("x", 3<<20)).RequireStatus(http.StatusRequestEntityTooLarge)
}
