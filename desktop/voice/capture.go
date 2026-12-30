//go:build cgo && !windows

package voice

import (
	"context"
	"fmt"
	"github.com/gen2brain/malgo"
	"time"
)

// Capture opens only an input device. The callback copies mono 16 kHz PCM
// into bounded memory and never blocks on disk, inference or the UI.
func Capture(ctx context.Context, finish <-chan struct{}) ([]byte, error) {
	audio, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("Cannot initialize audio: %w", err)
	}
	defer audio.Free()
	defer audio.Uninit()
	cfg := malgo.DefaultDeviceConfig(malgo.Capture)
	cfg.SampleRate = 16000
	cfg.Capture.Channels = 1
	cfg.Capture.Format = malgo.FormatS16
	data := make([]byte, 0, maxPCM)
	callback := malgo.DeviceCallbacks{Data: func(_ []byte, in []byte, _ uint32) {
		data = append(data, in[:min(len(in), cap(data)-len(data))]...)
	}}
	mic, err := malgo.InitDevice(audio.Context, cfg, callback)
	if err != nil {
		return nil, fmt.Errorf("Check the default microphone and recording permission: %w", err)
	}
	if ctx.Err() != nil {
		mic.Uninit()
		return nil, ctx.Err()
	}
	if err := mic.Start(); err != nil {
		mic.Uninit()
		return nil, fmt.Errorf("Cannot start the microphone: %w", err)
	}
	select {
	case <-ctx.Done():
	case <-finish:
	case <-time.After(45 * time.Second):
	}
	mic.Uninit()
	return data, ctx.Err()
}
