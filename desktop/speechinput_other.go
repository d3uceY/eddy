//go:build !windows

package main

import "errors"

func recognizeSpeechOnce(language string) (string, error) {
	return "", errors.New("speech recognition is Windows-only")
}
