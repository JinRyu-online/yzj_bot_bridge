package yzjcli

import (
	"fmt"
	"testing"
)

func TestRecentCacheLookupAndTrim(t *testing.T) {
	w := &Watcher{}
	w.cacheRecent([]Message{
		{MsgID: "m1", Content: "全文一"},
		{MsgID: "m2", Content: "全文二"},
	})
	if got := w.QuotedContent("m1"); got != "全文一" {
		t.Fatalf("cache lookup failed: %q", got)
	}
	if got := w.QuotedContent("missing"); got != "" {
		t.Fatalf("missing id must return empty, got %q", got)
	}

	var many []Message
	for i := 0; i < recentCacheLimit+10; i++ {
		many = append(many, Message{MsgID: fmt.Sprintf("x%d", i), Content: "c"})
	}
	w.cacheRecent(many)
	if got := w.QuotedContent("x0"); got != "" {
		t.Fatalf("oldest entry should be evicted, got %q", got)
	}
	if got := w.QuotedContent(fmt.Sprintf("x%d", recentCacheLimit+9)); got != "c" {
		t.Fatalf("newest entry missing: %q", got)
	}
}
