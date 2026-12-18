//go:build windows

package main

import (
	"encoding/base64"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// speakWithSystemVoice uses the Windows SAPI System.Speech synthesizer through
// Windows PowerShell. The utterance travels as base64 in an env variable, so
// untrusted task text can never become PowerShell code.
func speakWithSystemVoice(text, voice string, rate float64) {
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(exe); err != nil {
		exe = "powershell.exe"
	}
	script := "Add-Type -AssemblyName System.Speech; " +
		"$s=New-Object System.Speech.Synthesis.SpeechSynthesizer; " +
		"if($env:EDDY_SPEAK_VOICE){try{$s.SelectVoice($env:EDDY_SPEAK_VOICE)}catch{}}; " +
		"try{$s.Rate=[int]$env:EDDY_SPEAK_RATE}catch{}; " +
		"$t=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:EDDY_SPEAK_TEXT)); $s.Speak($t)"
	cmd := exec.Command(exe, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(),
		"EDDY_SPEAK_TEXT="+base64.StdEncoding.EncodeToString([]byte(text)),
		"EDDY_SPEAK_VOICE="+voice,
		"EDDY_SPEAK_RATE="+strconv.Itoa(speechRate(rate)),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = cmd.Run()
}

func speechRate(rate float64) int {
	if rate < 0 {
		rate = 0
	}
	if rate > 1 {
		rate = 1
	}
	return int(math.Round(rate*20 - 10))
}
