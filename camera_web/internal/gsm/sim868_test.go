package gsm

import (
	"math"
	"testing"
)

func TestValidateSMSWordCapAndPhone(t *testing.T) {
	to, msg, words, err := ValidateSMS("+94 76-872-8494", "  Hello   from RodentCam   Pi4  ")
	if err != nil {
		t.Fatalf("expected valid SMS, got %v", err)
	}
	if to != "+94768728494" || msg != "Hello from RodentCam Pi4" || words != 4 {
		t.Fatalf("unexpected cleaned SMS: to=%q msg=%q words=%d", to, msg, words)
	}

	// Exactly 20 words should succeed
	twenty := "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty"
	if _, _, w, err := ValidateSMS("+94768728494", twenty); err != nil || w != 20 {
		t.Fatalf("expected 20-word SMS to succeed, got w=%d err=%v", w, err)
	}

	// 21 words must be rejected
	twentyOne := twenty + " extra"
	if _, _, _, err := ValidateSMS("+94768728494", twentyOne); err == nil {
		t.Fatal("expected 21-word SMS to fail validation")
	}

	// Bad phone number must be rejected
	if _, _, _, err := ValidateSMS("abc123", "test"); err == nil {
		t.Fatal("expected invalid phone number to fail")
	}
}

func TestParseATResponses(t *testing.T) {
	rssi, dbm, pct, ok := ParseCSQ("\r\n+CSQ: 18,0\r\n\r\nOK\r\n")
	if rssi != 18 || dbm == nil || *dbm != -77 || pct < 55 || !ok {
		t.Fatalf("unexpected CSQ parse: rssi=%d dbm=%v pct=%d ok=%v", rssi, dbm, pct, ok)
	}

	label, reg := ParseCREG("\r\n+CREG: 0,1\r\nOK\r\n")
	if !reg || label != "Registered (Home)" {
		t.Fatalf("unexpected CREG: %q reg=%v", label, reg)
	}

	if op := ParseCOPS("\r\n+COPS: 0,0,\"DIALOG\"\r\nOK\r\n"); op != "DIALOG" {
		t.Fatalf("unexpected COPS: %q", op)
	}
}

func TestParseCGNSINF(t *testing.T) {
	sample := "\r\n+CGNSINF: 1,1,20261215053012.000,6.902214,79.861128,12.400,0.35,120.5,1,,1.1,1.4,0.9,,11,7,2,,38,,\r\nOK\r\n"
	g := ParseCGNSINF(sample)
	if !g.Powered || !g.HasFix {
		t.Fatalf("expected powered+fix, got %+v", g)
	}
	if g.Latitude == nil || math.Abs(*g.Latitude-6.902214) > 1e-6 {
		t.Fatalf("unexpected lat: %+v", g.Latitude)
	}
	if g.Longitude == nil || math.Abs(*g.Longitude-79.861128) > 1e-6 {
		t.Fatalf("unexpected lon: %+v", g.Longitude)
	}
	if g.SatsInView != 11 || g.SatsUsed != 9 {
		t.Fatalf("unexpected sats: view=%d used=%d", g.SatsInView, g.SatsUsed)
	}
	if g.UTCTime != "2026-12-15 05:30:12 UTC" {
		t.Fatalf("unexpected UTC time: %q", g.UTCTime)
	}
}
