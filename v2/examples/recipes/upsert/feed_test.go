package upsert

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

func find(t *testing.T, ctx core.IContext, sku string) *Product {
	t.Helper()
	p, err := repository.New[Product](ctx).FindOne("sku = ?", sku)
	require.Nil(t, err)
	return p
}

// #region import
func TestImport_writesOnlyWhatChanged(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Product{}))
	_, err := Import(ctx, []FeedRow{{"A", "Pen", 1_000}, {"B", "Ink", 2_500}})
	require.Nil(t, err)
	require.Nil(t, repository.New[Product](ctx).Where("sku = ?", "A").Update("note", "top shelf"))
	penBefore, inkBefore := find(t, ctx, "A"), find(t, ctx, "B")

	res, err := Import(ctx, []FeedRow{{"A", "Pen", 1_200}, {"B", "Ink", 2_500}, {"C", "Paper", 300}})
	require.Nil(t, err)
	assert.Equal(t, Result{Received: 3, Written: 2, Unchanged: 1}, res)

	pen, ink := find(t, ctx, "A"), find(t, ctx, "B")
	assert.EqualValues(t, 1_200, pen.PriceSatang)
	assert.Equal(t, "top shelf", pen.Note)
	assert.Equal(t, penBefore.ID, pen.ID)
	assert.True(t, penBefore.CreatedAt.Equal(*pen.CreatedAt))
	assert.True(t, inkBefore.UpdatedAt.Equal(*ink.UpdatedAt), "an unchanged row keeps its updated_at")
}

// #endregion import

func TestImport_moreThanOneBatch(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Product{}))
	feed := make([]FeedRow, batchSize+7)
	for i := range feed {
		feed[i] = FeedRow{SKU: fmt.Sprintf("SKU-%05d", i), Name: "Item", PriceSatang: 100}
	}

	first, err := Import(ctx, feed)
	require.Nil(t, err)
	assert.EqualValues(t, len(feed), first.Written)

	again, err := Import(ctx, feed)
	require.Nil(t, err)
	assert.Equal(t, Result{Received: len(feed), Unchanged: int64(len(feed))}, again)
}

func TestImport_aRepeatedSKUKeepsTheLastRow(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Product{}))
	res, err := Import(ctx, []FeedRow{{"A", "Pen", 1_000}, {"A", "Pen", 900}})
	require.Nil(t, err)
	assert.Equal(t, Result{Received: 1, Written: 1}, res)
	assert.EqualValues(t, 900, find(t, ctx, "A").PriceSatang)
}

func TestPut_answersTheStoredID(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Product{}))
	first, err := Put(ctx, &Product{SKU: "A", Name: "Pen"})
	require.Nil(t, err)

	second := &Product{SKU: "A", Name: "Blue pen"}
	saved, err := Put(ctx, second)
	require.Nil(t, err)
	assert.Equal(t, first.ID, saved.ID)
	assert.NotEqual(t, first.ID, second.ID, "the struct handed to Create carries an id that is not in the table")
}
