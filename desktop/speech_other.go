//go:build !windows

package main

func speakWithSystemVoice(text, voice string, rate float64) {}
func speechRate(rate float64) int                           { return 0 }
