//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// recognizeSpeechOnce runs one Windows dictation pass. It listens for an
// utterance (Windows ends it at silence) and returns the recognized text.
// The classic System.Speech recognizer is the one installed by Windows.
func recognizeSpeechOnce(language string) (string, error) {
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(ps); err != nil {
		ps = "powershell.exe"
	}
	script := "[Console]::OutputEncoding=[Text.Encoding]::UTF8; Add-Type -AssemblyName System.Speech; " +
		"$r=$null; if($env:EDDY_ASR_LANG){try{$ri=[System.Speech.Recognition.SpeechRecognitionEngine]::InstalledRecognizers() | Where-Object { $_.Culture.TwoLetterISOLanguageName -eq $env:EDDY_ASR_LANG -or $_.Culture.Name -eq $env:EDDY_ASR_LANG } | Select-Object -First 1; if($ri){$r=New-Object -TypeName System.Speech.Recognition.SpeechRecognitionEngine -ArgumentList $ri.Culture}}catch{}}; " +
		"if(-not $r){$r=New-Object System.Speech.Recognition.SpeechRecognitionEngine}; " +
		"$r.LoadGrammar((New-Object System.Speech.Recognition.DictationGrammar)); " +
		"$r.SetInputToDefaultAudioDevice(); " +
		"try { $x=$r.Recognize([TimeSpan]::FromSeconds(8)); if($x){[Console]::Out.Write($x.Text)} } finally { $r.Dispose() }"
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "EDDY_ASR_LANG="+strings.TrimSpace(language))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
