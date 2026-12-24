// Package csvimportexport exports a table of any size as CSV and loads an
// edited copy back, all of it or none of it.
package csvimportexport

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

const (
	batchSize     = 500
	maxImportRows = 2000
)

var (
	ErrFileRequired = core.New(http.StatusBadRequest, "FILE_REQUIRED", "attach the CSV as the file field")
	ErrFileEncoding = core.New(http.StatusBadRequest, "FILE_NOT_UTF8", "save the file as CSV UTF-8 and try again")
	ErrFileFormat   = core.New(http.StatusBadRequest, "FILE_NOT_CSV", "the file is not valid CSV")
	ErrTooManyRows  = core.Newf(http.StatusBadRequest, "TOO_MANY_ROWS", "one file may hold %d rows", maxImportRows)
)

type Product struct {
	ID        string    `gorm:"column:id;primaryKey"`
	SKU       string    `gorm:"column:sku;uniqueIndex"`
	Name      string    `gorm:"column:name"`
	Stock     int64     `gorm:"column:stock"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (Product) TableName() string { return "products" }

// Row is one line of the file, both ways. Every column is text: a typed column
// makes CSVEach stop at the first bad cell, without saying which row it was.
type Row struct {
	SKU   Text   `csv:"รหัสสินค้า"`
	Name  Text   `csv:"ชื่อสินค้า"`
	Stock string `csv:"คงเหลือ"`
}

// #region text
// Text is a cell a user typed. Excel runs a cell that starts like a formula, so
// it goes out behind an apostrophe and loses it again on the way in.
type Text string

func (t Text) MarshalText() ([]byte, error) {
	if looksLikeFormula(string(t)) {
		return []byte("'" + string(t)), nil
	}
	return []byte(t), nil
}

func (t *Text) UnmarshalText(b []byte) error {
	s := strings.TrimSpace(string(b))
	if rest, ok := strings.CutPrefix(s, "'"); ok && looksLikeFormula(rest) {
		s = rest
	}
	*t = Text(s)
	return nil
}

func looksLikeFormula(s string) bool { return s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) }

// #endregion text

// #region export
func Export(c core.IHTTPContext) error {
	var out *core.CSVWriter[Row]
	// opened after the first query, so a database that is down is still a JSON 500
	open := func() (err core.IError) {
		if out == nil {
			h := c.Response().Header()
			h.Set("Content-Type", "text/csv; charset=utf-8")
			h.Set("Content-Disposition", `attachment; filename="products.csv"`)
			// without the BOM, Excel reads Thai in the machine's old code page
			out, err = core.NewCSVWriter[Row](c.Response(), core.CSVOptions{BOM: true})
		}
		return err
	}

	var batch []Product // reused: one batch is all that is ever in memory
	err := repository.New[Product](c).FindInBatches(&batch, batchSize, func(*gorm.DB, int) error {
		if err := open(); err != nil {
			return err
		}
		for _, p := range batch {
			row := Row{SKU: Text(p.SKU), Name: Text(p.Name), Stock: strconv.FormatInt(p.Stock, 10)}
			if err := out.Write(row); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		err = open() // an empty table is a file with a header, not an empty file
	}
	if err == nil {
		err = out.Flush()
	}
	if err == nil {
		return nil
	}
	if c.Err() != nil {
		err = errmsgs.RequestCanceled // the tab was closed: nobody's incident
	}
	err = c.NewError(err, err)
	if out == nil {
		return err
	}
	// 200 has gone out already. Returning would end the body normally and the
	// browser would keep half a file as if it were whole; this breaks the download.
	panic(http.ErrAbortHandler)
}

// #endregion export

// #region import
func Import(ctx core.IContext, file []byte) (int, core.IError) {
	if !utf8.Valid(file) {
		return 0, ctx.NewError(nil, ErrFileEncoding) // Excel's plain "CSV" is windows-874 on a Thai machine
	}

	v := valid.New(ctx)
	seen := map[Text]int{}
	products := make([]Product, 0, 64)
	line := 1 // the header; from here on, the number Excel shows beside the row
	err := core.CSVEach(bytes.NewReader(file), func(row Row) error {
		line++
		if line > maxImportRows+1 {
			return ErrTooManyRows
		}
		if row == (Row{}) {
			return nil // Excel leaves ",," behind when a row is cleared
		}
		at := "rows." + strconv.Itoa(line) + "."
		sku, name := string(row.SKU), string(row.Name)
		v.Str(at+"sku", &sku).Required().Max(50)
		v.Str(at+"name", &name).Required().Max(200)
		stock, perr := strconv.ParseInt(strings.TrimSpace(row.Stock), 10, 64)
		v.Must(at+"stock", "INVALID_NUMBER", perr == nil && stock >= 0).
			Message("stock must be a whole number, 0 or more")
		if first, dup := seen[row.SKU]; dup {
			v.Must(at+"sku", "DUPLICATE_IN_FILE", false).Message("same sku as row " + strconv.Itoa(first))
		}
		seen[row.SKU] = line

		products = append(products, Product{ID: utils.NewUUID(), SKU: sku, Name: name, Stock: stock})
		return nil
	})
	var bad *csv.ParseError
	switch {
	case errors.As(err, &bad): // a stray quote; it says which line
		return 0, ctx.NewError(err, ErrFileFormat.WithMessage(bad.Error()))
	case errors.Is(err, ErrTooManyRows):
		return 0, ctx.NewError(nil, ErrTooManyRows)
	case err != nil:
		return 0, ctx.NewError(err, err)
	}
	if err := v.Error(); err != nil {
		return 0, err // every bad row at once, and nothing written
	}
	if len(products) == 0 {
		return 0, nil
	}

	err = core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		return repository.New[Product](ctx).UpsertInBatches(products, batchSize,
			repository.OnConflict("sku").Update("name", "stock")) // updated_at moves along by itself
	})
	if err != nil {
		return 0, ctx.NewError(err, err)
	}
	return len(products), nil
}

// #endregion import

func Mount(srv *core.Server) {
	srv.GET("/products.csv", Export)
	srv.POST("/products/import", func(c core.IHTTPContext) error {
		fh, err := c.FormFile("file")
		if err != nil {
			return c.NewError(err, ErrFileRequired)
		}
		f, err := fh.Open()
		if err != nil {
			return c.NewError(err, ErrFileRequired)
		}
		defer func() { _ = f.Close() }()
		// whole file in memory on purpose: the route caps it at 2 MB
		file, err := io.ReadAll(f)
		if err != nil {
			return c.NewError(err, ErrFileRequired)
		}
		n, ierr := Import(c, file)
		if ierr != nil {
			return ierr
		}
		return c.JSON(http.StatusOK, map[string]any{"imported": n})
	}, core.BodyLimit(2<<20))
}
