// Package voice implements local dictation for the desktop. A separate
// process owns the native runtime, so unloading it also releases GPU memory.
package voice

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

type Options struct {
	Model    string
	Language string
	CPU      bool
	Idle     time.Duration
}
type result struct{ Text, Problem string }

type Engine struct {
	mu        sync.Mutex
	current   Options
	process   *exec.Cmd
	requests  *json.Encoder
	responses *json.Decoder
	idle      *time.Timer
}

func (e *Engine) close() {
	if e.process == nil {
		return
	}
	if e.idle != nil {
		e.idle.Stop()
		e.idle = nil
	}
	_ = e.process.Process.Kill()
	_ = e.process.Wait()
	e.process = nil
	e.requests = nil
	e.responses = nil
}
func (e *Engine) Unload() { e.mu.Lock(); defer e.mu.Unlock(); e.close() }

// One request at a time. Only the local subprocess receives microphone PCM.
// A failed or cancelled worker is never reused.
func (e *Engine) Transcribe(ctx context.Context, opt Options, pcm []byte) (string, error) {
	if len(pcm) < 6400 || len(pcm) > maxPCM || len(pcm)%2 != 0 {
		return "", errors.New("Record at least a moment of speech and try again.")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if e.idle != nil {
		e.idle.Stop()
		e.idle = nil
	}
	if e.current != opt {
		e.close()
	}
	if e.process == nil {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		dir, err := runtimeDir()
		if err != nil {
			return "", err
		}
		cmd := exec.Command(exe, "--voice-worker")
		cmd.Dir = dir
		input, err := cmd.StdinPipe()
		if err != nil {
			return "", err
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			input.Close()
			return "", err
		}
		if err := cmd.Start(); err != nil {
			return "", err
		}
		e.requests = json.NewEncoder(input)
		e.responses = json.NewDecoder(output)
		e.process, e.current = cmd, opt
		if err := e.requests.Encode(opt); err != nil {
			e.close()
			return "", err
		}
	}
	child := e.process.Process
	stop := context.AfterFunc(ctx, func() { _ = child.Kill() })
	var res result
	err := e.requests.Encode(pcm)
	if err == nil {
		err = e.responses.Decode(&res)
	}
	if !stop() || ctx.Err() != nil {
		e.close()
		return "", ctx.Err()
	}
	if err != nil {
		e.close()
		return "", errors.New("Speech engine stopped. Check the model or try CPU mode.")
	}
	if res.Problem != "" {
		e.close()
		return "", errors.New(res.Problem)
	}
	if opt.Idle <= 0 {
		e.close()
	} else {
		var timer *time.Timer
		timer = time.AfterFunc(opt.Idle, func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.idle == timer {
				e.close()
			}
		})
		e.idle = timer
	}
	if strings.TrimSpace(res.Text) == "" {
		return "", errors.New("No speech detected. Check the microphone and try again.")
	}
	return strings.TrimSpace(res.Text), nil
}

const maxPCM = 16000 * 2 * 45

// Worker runs only in the helper process. Its stdout is reserved for JSON.
func Worker(in io.Reader, out io.Writer) error {
	runtime.LockOSThread()
	dec, enc := json.NewDecoder(in), json.NewEncoder(out)
	var opt Options
	if err := dec.Decode(&opt); err != nil {
		return err
	}
	var run func([]byte) (string, error)
	for {
		var data []byte
		if err := dec.Decode(&data); err != nil {
			return err
		}
		if len(data) == 0 || len(data) > maxPCM || len(data)%2 != 0 {
			return errors.New("invalid PCM")
		}
		var err error
		if run == nil {
			run, err = load(opt)
		}
		var res result
		if err == nil {
			res.Text, err = run(data)
		}
		clear(data)
		if err != nil {
			res.Problem = err.Error()
		}
		if err := enc.Encode(res); err != nil {
			return err
		}
	}
}

// Transcribe.cpp v0.6.0 C ABI. Initialize parameter blocks using the
// library defaults and verify their sizes before assigning optional fields.
type loadParams struct {
	Size    uint64
	Backend int32
	_       [20]byte
}
type runParams struct {
	Size     uint64
	_        [24]byte
	Language *byte
	_        [72]byte
}

func load(opt Options) (func([]byte) (string, error), error) {
	dir, err := runtimeDir()
	if err != nil {
		return nil, err
	}
	lib, err := openNative(dir)
	if err != nil {
		return nil, fmt.Errorf("Cannot load the voice engine: %w", err)
	}
	var size func(int32) uintptr
	var initBackends func(string) int32
	var loadInit func(*loadParams)
	var runInit func(*runParams)
	var modelLoad func(string, *loadParams, *uintptr) int32
	var sessionInit func(uintptr, uintptr, *uintptr) int32
	var run func(uintptr, *float32, int32, *runParams) int32
	var text func(uintptr) string
	var status func(int32) string
	bind := func(fn any, symbol string) { purego.RegisterLibFunc(fn, lib, "transcribe_"+symbol) }
	bind(&size, "abi_struct_size")
	bind(&initBackends, "init_backends")
	bind(&loadInit, "model_load_params_init")
	bind(&runInit, "run_params_init")
	bind(&modelLoad, "model_load_file")
	bind(&sessionInit, "session_init")
	bind(&run, "run")
	bind(&text, "full_text")
	bind(&status, "status_string")
	var lp loadParams
	var rp runParams
	if size(0) != unsafe.Sizeof(lp) || size(2) != unsafe.Sizeof(rp) {
		return nil, fmt.Errorf("Unexpected speech ABI (%d/%d). Reinstall the engine.", size(0), size(2))
	}
	check := func(code int32) error {
		if code == 0 {
			return nil
		}
		return fmt.Errorf("Voice engine: %s", status(code))
	}
	if err := check(initBackends(dir)); err != nil {
		return nil, err
	}
	loadInit(&lp)
	if opt.CPU {
		lp.Backend = 1
	}
	var model, session uintptr
	if err := check(modelLoad(opt.Model, &lp, &model)); err != nil {
		return nil, err
	}
	if err := check(sessionInit(model, 0, &session)); err != nil {
		return nil, err
	}
	runInit(&rp)
	if opt.Language != "" {
		rp.Language = &append([]byte(opt.Language), 0)[0]
	}
	return func(data []byte) (string, error) {
		samples := pcmSamples(data)
		defer clear(samples)
		n := len(samples)
		if n < 1 || n > maxPCM/2 {
			return "", errors.New("invalid speech sample count")
		}
		if err := check(run(session, &samples[0], int32(n), &rp)); err != nil {
			return "", err
		}
		return text(session), nil
	}, nil
}

func pcmSamples(data []byte) []float32 {
	samples := make([]float32, len(data)/2)
	for i := range samples {
		// Decode signed little-endian PCM without narrowing an unsigned value.
		v := int32(binary.LittleEndian.Uint16(data[2*i:]))
		if v >= 1<<15 {
			v -= 1 << 16
		}
		samples[i] = float32(v) / 32768
	}
	return samples
}
