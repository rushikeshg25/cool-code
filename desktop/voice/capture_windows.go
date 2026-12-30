package voice

import (
	"context"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows desktop build does not require a C compiler. Use the default
// WaveIn capture device, and pin both the header and PCM until reset.
func Capture(ctx context.Context, finish <-chan struct{}) ([]byte, error) {
	dll := windows.NewLazySystemDLL("winmm.dll")
	var handle uintptr
	call := func(name string, args ...uintptr) error {
		code, _, _ := dll.NewProc("waveIn" + name).Call(args...)
		if code != 0 {
			return fmt.Errorf("Microphone %s failed (code %d). Check Windows recording permissions.", name, code)
		}
		return nil
	}
	format := [9]uint16{1, 1, 16000, 0, 32000, 0, 2, 16, 0}
	data := make([]byte, maxPCM)
	var hdr struct {
		Data             *byte
		Length, Recorded uint32
		User             uintptr
		Flags, Loops     uint32
		Next, Reserved   uintptr
	}
	hdr.Data, hdr.Length = &data[0], uint32(len(data))
	var pins runtime.Pinner
	pins.Pin(&data[0])
	pins.Pin(&hdr)
	pins.Pin(&format)
	pins.Pin(&handle)
	defer pins.Unpin()
	if err := call("Open", uintptr(unsafe.Pointer(&handle)), 0xffffffff, uintptr(unsafe.Pointer(&format)), 0, 0, 0); err != nil {
		return nil, err
	}
	defer call("Close", handle)
	ptr, size := uintptr(unsafe.Pointer(&hdr)), unsafe.Sizeof(hdr)
	if err := call("PrepareHeader", handle, ptr, size); err != nil {
		return nil, err
	}
	defer call("UnprepareHeader", handle, ptr, size)
	if err := call("AddBuffer", handle, ptr, size); err != nil {
		return nil, err
	}
	if err := call("Start", handle); err != nil {
		_ = call("Reset", handle)
		return nil, err
	}
	select {
	case <-ctx.Done():
	case <-finish:
	case <-time.After(45 * time.Second):
	}
	if err := call("Reset", handle); err != nil {
		return nil, err
	}
	return data[:min(hdr.Recorded, hdr.Length)], ctx.Err()
}
