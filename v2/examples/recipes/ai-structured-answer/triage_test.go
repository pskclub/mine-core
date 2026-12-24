package aistructuredanswer

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

func with(t *testing.T, model core.ILLM) core.IContext {
	t.Helper()
	return coretest.NewContext(t,
		coretest.WithEnv(map[string]string{"triage_model": "small-1"}),
		coretest.WithAppOptions(core.WithLLM(model), core.WithCache("default", core.NewMemoryCache())))
}

// #region ai

func TestSort_returnsWhatTheModelDecided(t *testing.T) {
	model := core.NewMemoryLLM(`{"topic":"billing","urgent":true,"summary":"โดนตัดเงินสองครั้ง"}`)
	ctx := with(t, model)

	got := Sort(ctx, "ตัดบัตรไปสองรอบ")
	assert.Equal(t, Triage{Answer{"billing", true, "โดนตัดเงินสองครั้ง"}, "ai"}, got)
	assert.Equal(t, got, Sort(ctx, "ตัดบัตรไปสองรอบ"))

	calls := core.LLMCalls(model)
	require.Len(t, calls, 1, "the same ticket is paid for once")
	assert.Equal(t, "small-1", calls[0].Model)
	assert.Equal(t, maxOutput, calls[0].MaxTokens)
	assert.NotContains(t, calls[0].System, "ตัดบัตร", "the ticket stays out of the instructions")
}

// #endregion ai

// #region fallback

func TestSort_alwaysAnswers(t *testing.T) {
	down := core.NewMemoryLLM()
	core.QueueLLMReply(down, core.MemoryLLMReply{Err: core.New(503, "LLM_UNAVAILABLE", "overloaded")})

	for name, model := range map[string]core.ILLM{
		"not configured":         nil,
		"provider down":          down,
		"not JSON":               core.NewMemoryLLM("I think this is about billing!"),
		"a topic we do not know": core.NewMemoryLLM(`{"topic":"refunds","urgent":false,"summary":"x"}`),
		"no summary":             core.NewMemoryLLM(`{"topic":"billing","urgent":true,"summary":""}`),
	} {
		t.Run(name, func(t *testing.T) {
			got := Sort(with(t, model), "ขอคืนเงินครับ")
			assert.Equal(t, "rules", got.Source)
			assert.Equal(t, "billing", got.Topic)
			assert.Equal(t, "ขอคืนเงินครับ", got.Summary)
		})
	}
}

// #endregion fallback

// #region budget

func TestSort_stopsPayingAtTheDailyLimit(t *testing.T) {
	model := core.NewMemoryLLM()
	core.QueueLLMReply(model, core.MemoryLLMReply{
		Text:  `{"topic":"other","urgent":false,"summary":"x"}`,
		Usage: core.LLMUsage{InputTokens: dailyTokens},
	})
	ctx := with(t, model)
	assert.Equal(t, "ai", Sort(ctx, "first").Source)
	assert.Equal(t, "rules", Sort(ctx, "second").Source)
	assert.Len(t, core.LLMCalls(model), 1)

	key := "triage:tokens:" + time.Now().UTC().Format(time.DateOnly)
	used, err := ctx.Cache().Incr(key, 0, 0)
	require.Nil(t, err)
	assert.EqualValues(t, dailyTokens, used)
}

// #endregion budget

func TestSort_clipsALongTicketByCharacter(t *testing.T) {
	model := core.NewMemoryLLM(`{"topic":"other","urgent":false,"summary":"x"}`)
	Sort(with(t, model), strings.Repeat("ก", maxInput+50))
	sent := core.LLMCalls(model)[0].Messages[0].Text
	assert.Equal(t, maxInput, utf8.RuneCountInString(sent))
	assert.True(t, utf8.ValidString(sent))
}
