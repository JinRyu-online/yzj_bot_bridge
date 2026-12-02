package config

import (
	"strings"
	"testing"
)

func quoteBotYAML(extra string) []byte {
	return []byte("defaults:\n  yzj_cli:\n    quote_context:\n      fetch_full_text: true\nbots:\n  - id: b\n    send_msg_url: \"https://www.yunzhijia.com/gateway/robot/webhook/send?yzjtype=0&yzjtoken=abc\"\n" + extra)
}

func TestQuoteSettingsDefaultsKeepMissingFields(t *testing.T) {
	// Nested defaults are shallow-merged: user only writes fetch_full_text,
	// enabled/max_runes must still fall back to code defaults.
	f, err := ParseYAML(quoteBotYAML("    quote_context_max_runes: 300\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfgs, err := ExpandBots(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfgs) != 1 {
		t.Fatalf("bots=%d", len(cfgs))
	}
	c := cfgs[0]
	if !c.QuoteEnabled {
		t.Fatalf("enabled must default true")
	}
	if c.QuoteMaxRunes != 300 {
		t.Fatalf("bot flat max_runes must win, got %d", c.QuoteMaxRunes)
	}
	if !c.QuoteFetchFull {
		t.Fatalf("nested fetch_full_text must apply")
	}
}

func TestQuoteSettingsDefaultsWhenAbsent(t *testing.T) {
	f, err := ParseYAML([]byte("bots:\n  - id: b2\n    send_msg_url: \"https://www.yunzhijia.com/gateway/robot/webhook/send?yzjtype=0&yzjtoken=abc\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfgs, err := ExpandBots(f)
	if err != nil {
		t.Fatal(err)
	}
	c := cfgs[0]
	if !c.QuoteEnabled || c.QuoteMaxRunes != 1200 || c.QuoteFetchFull {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestQuoteSettingsClampAndDisable(t *testing.T) {
	f, err := ParseYAML(quoteBotYAML("    quote_context_enabled: false\n    quote_context_max_runes: 50\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfgs, err := ExpandBots(f)
	if err != nil {
		t.Fatal(err)
	}
	c := cfgs[0]
	if c.QuoteEnabled {
		t.Fatalf("bot disable must win")
	}
	if c.QuoteMaxRunes != 200 {
		t.Fatalf("low max_runes must clamp to 200, got %d", c.QuoteMaxRunes)
	}

	huge := strings.Replace(string(quoteBotYAML("    quote_context_max_runes: 99999\n")), "quote_context_max_runes: 300", "quote_context_max_runes: 99999", 1)
	f2, err := ParseYAML([]byte(huge))
	if err != nil {
		t.Fatal(err)
	}
	cfgs2, err := ExpandBots(f2)
	if err != nil {
		t.Fatal(err)
	}
	if cfgs2[0].QuoteMaxRunes != 4000 {
		t.Fatalf("high max_runes must clamp to 4000, got %d", cfgs2[0].QuoteMaxRunes)
	}
}
