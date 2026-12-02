package yzjout

import (
	"strings"
	"testing"

	"yzj-bridge/internal/jobs"
	"yzj-bridge/internal/quote"
)

func TestFormatJobListStripsQuoteBlocks(t *testing.T) {
	block := quote.Quote{MsgID: "BOT-1", PersonName: "机器人", Summary: "结论"}.PromptBlock(0)
	snap := jobs.Snapshot{
		Current: jobs.Item{OpenID: "u1", Name: "甲", Content: block + "\n\n当前正文"},
		Extra:   block + "\n\n补充正文",
		Queue:   []jobs.Item{{OpenID: "u2", Name: "乙", Content: block + "\n\n排队正文"}},
	}
	got := FormatJobList(snap)
	if strings.Contains(got, quote.BlockHeadPrefix) {
		t.Fatalf("quote block leaked into /jobs: %q", got)
	}
	for _, want := range []string{"当前正文", "补充正文", "排队正文"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}
