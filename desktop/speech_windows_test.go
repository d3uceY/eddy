//go:build windows

package main

import "testing"

func TestSpeechRateMapping(t *testing.T) {
	if speechRate(0) != -10 || speechRate(0.5) != 0 || speechRate(1) != 10 {
		t.Fatalf("rates: %d %d %d", speechRate(0), speechRate(0.5), speechRate(1))
	}
	if speechRate(-3) != -10 || speechRate(3) != 10 {
		t.Fatal("clamping")
	}
}
