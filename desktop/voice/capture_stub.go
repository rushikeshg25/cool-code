//go:build !cgo && !windows

package voice

import (
	"context"
	"errors"
)

func Capture(ctx context.Context, finish <-chan struct{}) ([]byte, error) {
	return nil, errors.New("Microphone capture requires a desktop build with cgo.")
}
