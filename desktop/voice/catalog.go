package voice

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Pinned transcribe.cpp downloads. A model file is data only. Native libraries
// always come from the verified runtime archive, never from a model directory.
type Model struct {
	Name, Description, File string
	Size                    int64
	repo, revision, digest  string
}

var Catalog = []Model{
	{"Parakeet Unified English 0.6B", "English dictation", "parakeet-unified-en-0.6b-Q8_0.gguf", 731357568, "handy-computer/parakeet-unified-en-0.6b-gguf", "843b1b175ace04f5a89d379c79e2518c0d065b25", "4b50b6dd862bf6e346929aaf4f5eaacec003bfa3f56462d6c874b41ef2f38795"},
	{"Cohere Transcribe 2 Nano", "14 languages · choose a language", "cohere-transcribe-2.0-nano-Q8_0.gguf", 527797280, "handy-computer/cohere-transcribe-2.0-nano-gguf", "e964315c3683c5c767418452ccce0819f455ac11", "2afb16bce03e75f2c25aefc3dbc0eaba8734a98a6ddb3bba50147d6b6fcbcd89"},
	{"Qwen3 ASR 1.7B", "Multilingual · higher memory use", "Qwen3-ASR-1.7B-Q8_0.gguf", 2185030624, "handy-computer/Qwen3-ASR-1.7B-gguf", "0e0a596e3959c3f3f2ab7d443a5b6f0f4a4bba6f", "9a0d81792dfea2d5f278b8a63deb3ea6e02139ce42c2301f32ea19c4f77526b7"},
	{"Cohere Transcribe 2", "14 languages · choose a language", "cohere-transcribe-2.0-Q8_0.gguf", 2352361856, "handy-computer/cohere-transcribe-2.0-gguf", "c5ee570b152bafdede71a08da15a10526d889209", "5541edf296d1c2eac72aa299d653ad750dc1161c8986e1a3df560c3f1507d9ca"},
	{"Nemotron 3.5 ASR", "Multilingual · short recordings", "nemotron-3.5-asr-streaming-0.6b-Q8_0.gguf", 751094240, "handy-computer/nemotron-3.5-asr-streaming-0.6b-gguf", "53ce288f69326b415aeef030cfcb02a08a8096dd", "b94545b313b3223fda7b2857a52681da813935c2127643d1e9ff0c23d988089c"},
	{"Parakeet TDT v3", "Multilingual · European languages", "parakeet-tdt-0.6b-v3-Q8_0.gguf", 739508576, "handy-computer/parakeet-tdt-0.6b-v3-gguf", "d8d8c32cb2017c57e5307767343e97870f8a7f53", "5859f77944efcd8eafa23a6350731960b2b55b2203df51f319665c807d802cc7"},
	{"Moonshine Tiny", "English · small download", "moonshine-tiny-Q8_0.gguf", 35466912, "handy-computer/moonshine-tiny-gguf", "c71a93b8f1cb2b7f7336f31bb54bc96960c16f41", "2fd348d7b38f97d309cc3ec6848f3f57f537b80244950f07d2637e463f95a3a1"},
}
var bundles = map[string]struct {
	target string
	size   int64
	digest string
}{
	"linux/arm64":   {"linux-aarch64-cpu-vulkan", 18271700, "22f68478b923c78cb3a9bd2e7a014dc3f978397db81cffc379d47c53299184f4"},
	"linux/amd64":   {"linux-x86_64-cpu-vulkan", 22614272, "6c5825c73f98f7413c66450fabb31e9c3213434f9491356aa78e09ea8964da6d"},
	"darwin/arm64":  {"macos-arm64-metal", 2823711, "fd0449374270bf29e38669dbb503d9ab646b0ee6f04a6fff208f2e76c41bde2a"},
	"darwin/amd64":  {"macos-x86_64-cpu", 1913238, "0b5382a82b973c6d2bed58a6fb309af0eb863fc3296a220d5f548dc2c7c3967f"},
	"windows/amd64": {"windows-x86_64-cpu-vulkan", 18044508, "d30604227513b5b6545544940806379b5d4e2349efd47265d4db6611cdab453f"},
}

func root() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	base := home
	for _, part := range []string{".coolcode", "voice"} {
		base = filepath.Join(base, part)
		st, err := os.Lstat(base)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if err == nil && !st.IsDir() {
			return "", errors.New("Voice storage must be a local directory.")
		}
	}
	return base, nil
}
func runtimeDir() (string, error) {
	base, err := root()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "transcribe-0.6.0-"+runtime.GOOS+"-"+runtime.GOARCH), nil
}
func Ready() bool {
	dir, err := runtimeDir()
	if err != nil {
		return false
	}
	st, err := os.Lstat(filepath.Join(dir, library()))
	return err == nil && st.Mode().IsRegular()
}

func Validate(path string) error {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".gguf") {
		return errors.New("Choose the absolute path of a trusted speech model (.gguf).")
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("Select a regular GGUF file.")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var buf [4]byte
	if _, err := io.ReadFull(f, buf[:]); err != nil || string(buf[:]) != "GGUF" {
		return errors.New("This file is not a GGUF model.")
	}
	return nil
}

// Locate known downloads without scanning projects or importing other apps'
// settings. An external file is only used after the user selects it.
func (m Model) Locate() string {
	base, err := root()
	if err != nil {
		return ""
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{base, filepath.Join(home, ".t3", "userdata", "speech", "models")} {
		path := filepath.Join(dir, m.File)
		if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() && st.Size() == m.Size {
			return path
		}
	}
	return ""
}

type Progress func(done, total int64)
type countWriter struct {
	n, total int64
	report   Progress
	last     time.Time
}

func (c *countWriter) Write(b []byte) (int, error) {
	c.n += int64(len(b))
	if c.report != nil && (time.Since(c.last) > 120*time.Millisecond || c.n == c.total) {
		c.last = time.Now()
		c.report(c.n, c.total)
	}
	return len(b), nil
}

func download(ctx context.Context, url string, size int64, digest string, progress Progress) (string, error) {
	base, err := root()
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", errors.New("Download failed. Check the connection and retry.")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("Download failed (HTTP %d).", res.StatusCode)
	}
	tmp, err := os.CreateTemp(base, ".download-*")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h, &countWriter{total: size, report: progress}), io.LimitReader(res.Body, size+1))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil && (n != size || fmt.Sprintf("%x", h.Sum(nil)) != digest) {
		err = errors.New("Download verification failed. Retry the download.")
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

func (m Model) Download(ctx context.Context, progress Progress) (string, error) {
	url := "https://huggingface.co/" + m.repo + "/resolve/" + m.revision + "/" + m.File + "?download=true"
	tmp, err := download(ctx, url, m.Size, m.digest, progress)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	dest := filepath.Join(filepath.Dir(tmp), m.File)
	// A second window may have completed the same download.
	if err := os.Link(tmp, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func Install(ctx context.Context, progress Progress) error {
	if Ready() {
		return nil
	}
	bundle, ok := bundles[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return errors.New("No speech engine available for this platform.")
	}
	url := "https://github.com/handy-computer/transcribe.cpp/releases/download/v0.6.0/transcribe-native-0.6.0-" + bundle.target + ".tar.gz?download=1"
	archive, err := download(ctx, url, bundle.size, bundle.digest, progress)
	if err != nil {
		return err
	}
	defer os.Remove(archive)
	dir, err := runtimeDir()
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".runtime-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	// Bound both the unpacked stream (including tar metadata) and the
	// logical bytes written to disk, which can be larger for sparse files.
	const maxRuntime = 512 << 20
	stream := &io.LimitedReader{R: gz, N: maxRuntime}
	if err := extractRuntime(stream, stage, maxRuntime); err != nil {
		return err
	}
	if stream.N == 0 {
		return errors.New("voice runtime archive exceeds the extraction limit")
	}
	if _, err := os.Stat(filepath.Join(stage, library())); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := os.Rename(stage, dir); err != nil && !Ready() {
		return err
	}
	return nil
}

func extractRuntime(src io.Reader, stage string, remaining int64) error {
	tr := tar.NewReader(src)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		_, name, ok := strings.Cut(header.Name, "/")
		if !ok || !filepath.IsLocal(name) || header.Typeflag != tar.TypeReg {
			return errors.New("Invalid voice runtime archive.")
		}
		if header.Size < 0 || header.Size > remaining {
			return errors.New("voice runtime contents exceed the extraction limit")
		}
		remaining -= header.Size
		dest := filepath.Join(stage, name)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.CopyN(file, tr, header.Size)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}
