package inbound

import (
	"strings"
	"sync"
	"testing"
	"time"

	"yzj-bridge/internal/bot"
	"yzj-bridge/internal/dedupe"
	"yzj-bridge/internal/jobs"
	"yzj-bridge/internal/orchestrator"
	"yzj-bridge/internal/quote"
	"yzj-bridge/internal/registry"
	"yzj-bridge/internal/yzjout"
)

// quoteBackend records every prompt handed to the engine and blocks until
// release is closed, so tests can drive queue/merge paths deterministically.
type quoteBackend struct {
	mu      sync.Mutex
	prompts []string
	release chan struct{}
}

func (b *quoteBackend) CreateSession() (string, error) { return "s", nil }
func (b *quoteBackend) ClearSession(string) (string, error) {
	return "s", nil
}
func (b *quoteBackend) Run(prompt string, opts bot.RunOpts) bot.RunResult {
	b.mu.Lock()
	b.prompts = append(b.prompts, prompt)
	b.mu.Unlock()
	<-b.release
	return bot.RunResult{Reply: "ok", Status: "ok"}
}

func (b *quoteBackend) snapshot() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.prompts...)
}

func newQuoteDispatcher(t *testing.T, enabled bool, extraBots ...*bot.Bot) (*Dispatcher, *quoteBackend, *[]sentMsg, *sync.Mutex) {
	t.Helper()
	reg := registry.New()
	b := &bot.Bot{
		Config: bot.Config{
			ID: "qbot", Name: "QBot", RoleID: "qbot", Group: "g",
			SessionMode: "per_user", AckPending: false, MentionOnReply: false,
			CommandsEnabled: true, SendMsgURL: "http://example.invalid",
			QuoteEnabled: enabled, QuoteMaxRunes: 1200,
		},
		Backend: &quoteBackend{release: make(chan struct{})},
	}
	bots := []*bot.Bot{b}
	bots = append(bots, extraBots...)
	reg.Replace(bots)
	var mu sync.Mutex
	var sent []sentMsg
	d := &Dispatcher{
		Reg:    reg,
		Orch:   &orchestrator.Orchestrator{Reg: reg},
		Dedupe: dedupe.New(),
		Jobs:   jobs.New(),
		SendText: func(url, content, openID string, reply *yzjout.ReplyMeta) error {
			mu.Lock()
			sent = append(sent, sentMsg{OpenID: openID, Content: content})
			mu.Unlock()
			return nil
		},
	}
	return d, b.Backend.(*quoteBackend), &sent, &mu
}

func testQuote() *quote.Quote {
	return &quote.Quote{MsgID: "BOT-6b0f8bc5", OpenID: "BOT-6a850de1", PersonName: "寄件日志查询", Summary: "有，共 2 次 status=10 回调", IsBot: true}
}

func waitPrompts(t *testing.T, b *quoteBackend, n int) []string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got := b.snapshot(); len(got) >= n {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %d prompts, got %v", n, b.snapshot())
	return nil
}

func TestNormalizeQuoteFromWSSFrame(t *testing.T) {
	raw := map[string]any{
		"cmd": "directPush", "type": "robotMessage",
		"msg": map[string]any{
			"msgId": "m1", "openId": "u1", "operatorName": "甲", "content": "看下这2次",
			"msgParam": "{\"replyMsgId\":\"BOT-1\",\"replyOpenId\":\"BOT-6a85\",\"replyPersonName\":\"寄件日志查询\",\"replySummary\":\"结论\"}",
		},
	}
	n, ok := Normalize(raw)
	if !ok {
		t.Fatal("normalize failed")
	}
	if n.Quote == nil || n.Quote.MsgID != "BOT-1" || !n.Quote.IsBot || n.Quote.PersonName != "寄件日志查询" || n.Quote.Summary != "结论" {
		t.Fatalf("unexpected quote: %+v", n.Quote)
	}
}

func TestNormalizeQuoteFromWebhookParamObject(t *testing.T) {
	raw := map[string]any{
		"msgId": "m2", "openId": "u2", "operatorName": "乙", "content": "继续",
		"param": map[string]any{"replyMsgId": "BOT-2", "replyOpenId": "BOT-999", "replyPersonName": "机器人", "replySummary": "摘要"},
	}
	n, ok := Normalize(raw)
	if !ok {
		t.Fatal("normalize failed")
	}
	if n.Quote == nil || n.Quote.MsgID != "BOT-2" || !n.Quote.IsBot {
		t.Fatalf("unexpected quote: %+v", n.Quote)
	}
}

func TestNormalizeQuoteFromFlatFields(t *testing.T) {
	raw := map[string]any{
		"msgId": "m3", "openId": "u3", "content": "继续",
		"replyMsgId": "BOT-3", "replyOpenId": "BOT-777", "replySummary": "摘要",
	}
	n, ok := Normalize(raw)
	if !ok {
		t.Fatal("normalize failed")
	}
	if n.Quote == nil || n.Quote.MsgID != "BOT-3" || !n.Quote.IsBot {
		t.Fatalf("unexpected quote: %+v", n.Quote)
	}
}

func TestNormalizeNoQuote(t *testing.T) {
	n, ok := Normalize(map[string]any{"msgId": "m4", "openId": "u4", "content": "普通问题"})
	if !ok || n.Quote != nil {
		t.Fatalf("expected nil quote, got %+v", n.Quote)
	}
}

func TestHandleInjectsQuoteBlock(t *testing.T) {
	d, be, _, _ := newQuoteDispatcher(t, true)
	n := Normalized{OpenID: "u1", Name: "甲", MsgID: "m1", Content: "看下这2次回调的重量", Quote: testQuote()}
	d.Handle("qbot", n)
	close(be.release)
	got := waitPrompts(t, be, 1)[0]
	want := testQuote().PromptBlock(1200) + "\n\n看下这2次回调的重量"
	if got != want {
		t.Fatalf("prompt mismatch\n got: %q\nwant: %q", got, want)
	}
}

func TestHandleDisabledNoInjection(t *testing.T) {
	d, be, _, _ := newQuoteDispatcher(t, false)
	d.Handle("qbot", Normalized{OpenID: "u1", Name: "甲", MsgID: "m1", Content: "看下这2次回调的重量", Quote: testQuote()})
	close(be.release)
	got := waitPrompts(t, be, 1)[0]
	if got != "看下这2次回调的重量" {
		t.Fatalf("disabled quote must not change prompt: %q", got)
	}
}

func TestHandlePlaceholderOnlyNoInjection(t *testing.T) {
	d, be, _, _ := newQuoteDispatcher(t, true)
	d.Handle("qbot", Normalized{OpenID: "u1", Name: "甲", MsgID: "m1", Content: "[图片]", Quote: testQuote()})
	close(be.release)
	got := waitPrompts(t, be, 1)[0]
	if got != "[图片]" {
		t.Fatalf("placeholder-only message must not inject: %q", got)
	}
}

func TestHandleFilePlaceholderWithTextInjects(t *testing.T) {
	d, be, _, _ := newQuoteDispatcher(t, true)
	d.Handle("qbot", Normalized{OpenID: "u1", Name: "甲", MsgID: "m1", Content: "[文件]:示例文件.json 帮我看下字段", Quote: testQuote()})
	close(be.release)
	got := waitPrompts(t, be, 1)[0]
	if !strings.HasPrefix(got, quote.BlockHeadPrefix) {
		t.Fatalf("file placeholder with text should inject: %q", got)
	}
}

func TestHandlePureCommandNoInjection(t *testing.T) {
	d, be, _, _ := newQuoteDispatcher(t, true)
	d.Handle("qbot", Normalized{OpenID: "u1", Name: "甲", MsgID: "m1", Content: "/clear", Quote: testQuote()})
	time.Sleep(80 * time.Millisecond)
	if got := be.snapshot(); len(got) != 0 {
		t.Fatalf("pure command must not dispatch a run: %v", got)
	}
}

func TestHandleQuoteDoesNotChangeMentionRouting(t *testing.T) {
	other := &bot.Bot{
		Config:  bot.Config{ID: "other", Name: "OtherBot", RoleID: "other", Group: "g"},
		Backend: &quoteBackend{release: make(chan struct{})},
	}
	d, be, _, _ := newQuoteDispatcher(t, true, other)
	q := testQuote()
	q.Summary = "@OtherBot 的结论"
	d.Handle("qbot", Normalized{OpenID: "u1", Name: "甲", MsgID: "m1", Content: "看下这2次", Quote: q})
	close(be.release)
	got := waitPrompts(t, be, 1)[0]
	if !strings.HasPrefix(got, quote.BlockHeadPrefix) {
		t.Fatalf("expected qbot to handle the message: %q", got)
	}
	if otherBackend := other.Backend.(*quoteBackend); len(otherBackend.snapshot()) != 0 {
		t.Fatalf("quote content must not route to another bot")
	}
}

func TestQueuedUpdatedInterleavedBlocks(t *testing.T) {
	d, be, _, _ := newQuoteDispatcher(t, true)
	d1 := &bot.Bot{Config: bot.Config{ID: "qbot", Name: "QBot", RoleID: "qbot", Group: "g", SessionMode: "shared", AckPending: false, MentionOnReply: false, QuoteEnabled: true, QuoteMaxRunes: 1200, SendMsgURL: "http://example.invalid"}, Backend: be}
	reg := registry.New()
	reg.Replace([]*bot.Bot{d1})
	d.Reg = reg
	d.Orch = &orchestrator.Orchestrator{Reg: reg}
	d.Jobs = jobs.New()

	q1 := testQuote()
	q2 := &quote.Quote{MsgID: "BOT-2", OpenID: "BOT-9", PersonName: "机器人B", Summary: "结论二", IsBot: true}

	// A occupies the channel queue.
	d.Handle("qbot", Normalized{OpenID: "a", Name: "甲", MsgID: "m1", Content: "A 的问题", Quote: q1})
	waitPrompts(t, be, 1)

	// B queues twice; the second message merges into B's queued item.
	d.Handle("qbot", Normalized{OpenID: "b", Name: "乙", MsgID: "m2", Content: "B 的问题一", Quote: q1})
	d.Handle("qbot", Normalized{OpenID: "b", Name: "乙", MsgID: "m3", Content: "B 的问题二", Quote: q2})

	close(be.release)
	deadline := time.Now().Add(3 * time.Second)
	var interleaved string
	for time.Now().Before(deadline) {
		for _, p := range be.snapshot() {
			if strings.Contains(p, "B 的问题一") && strings.Contains(p, "B 的问题二") {
				interleaved = p
			}
		}
		if interleaved != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if interleaved == "" {
		t.Fatalf("merged queued prompt not seen: %v", be.snapshot())
	}
	if n := strings.Count(interleaved, quote.BlockHeadPrefix); n != 2 {
		t.Fatalf("expected 2 quote blocks in merged prompt, got %d: %q", n, interleaved)
	}
	if got := quote.StripAll(interleaved); strings.Contains(got, quote.BlockHeadPrefix) {
		t.Fatalf("StripAll left a block in merged prompt: %q", got)
	}
}
