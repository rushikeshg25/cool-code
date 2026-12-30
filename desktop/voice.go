package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/widget"
	"github.com/rushikeshg25/cool-code/desktop/voice"
)

type voicePreferences struct {
	Model, Language, Dictionary string
	CPU                         bool
	IdleMinutes                 int
}
type speechState struct {
	config                        voicePreferences
	engine                        voice.Engine
	ready, loaded, selectedExists bool
	loadErr                       error
	available                     map[string]string
	query, path, terms, language  widget.Editor
	task                          *speechTask
	message, problem              string
}

type speechTask struct {
	cancel             context.CancelFunc
	finish             chan struct{}
	dictation, preview bool
	thread             string
}

var languageCode = regexp.MustCompile("^[a-z]{2,3}(-[a-z]{2})?$")

func (v *speechState) load() {
	if v.loaded {
		return
	}
	v.loaded = true
	v.config.IdleMinutes = 15
	path, err := desktopPath("desktop-voice.json")
	if err == nil {
		var data []byte
		if st, statErr := os.Lstat(path); statErr == nil && (!st.Mode().IsRegular() || st.Size() > 65536) {
			err = fmt.Errorf("Expected a small, regular preferences file.")
		} else {
			data, err = os.ReadFile(path)
		}
		if os.IsNotExist(err) {
			err = nil
		} else if err == nil {
			err = json.Unmarshal(data, &v.config)
		}
	}
	if err != nil {
		v.loadErr = err
		v.problem = "Cannot read voice preferences. " + err.Error()
		return
	}
	v.ready = voice.Ready()
	v.query.SingleLine, v.path.SingleLine, v.terms.SingleLine, v.language.SingleLine = true, true, true, true
	v.terms.MaxLen = 2048
	v.language.MaxLen = 8
	v.terms.SetText(v.config.Dictionary)
	v.language.SetText(v.config.Language)
}
func (v *speechState) refresh() {
	v.load()
	v.ready = voice.Ready()
	v.selectedExists = voice.Validate(v.config.Model) == nil
	v.available = make(map[string]string)
	for _, m := range voice.Catalog {
		v.available[m.File] = m.Locate()
	}
}

func (v *speechState) save(next voicePreferences) {
	if v.loadErr != nil || v.task != nil {
		return
	}
	next.Language = strings.ToLower(strings.TrimSpace(next.Language))
	if next.Language != "" && !languageCode.MatchString(next.Language) {
		v.problem = "Use a language code such as en, or leave the field blank."
		return
	}
	path, err := desktopPath("desktop-voice.json")
	if err == nil {
		err = writePreferences(path, next)
	}
	if err != nil {
		v.problem = err.Error()
		return
	}
	if next != v.config {
		v.engine.Unload()
	}
	v.config = next
	v.selectedExists = voice.Validate(next.Model) == nil
	v.problem = ""
	v.message = "Voice preferences saved."
}
func (v *speechState) choose(path string) {
	if err := voice.Validate(path); err != nil {
		v.problem = err.Error()
		return
	}
	next := v.config
	next.Model = path
	next.Language = ""
	if strings.HasPrefix(filepath.Base(path), "cohere-transcribe") {
		next.Language = "en"
	}
	v.save(next)
	v.language.SetText(v.config.Language)
}

// Entries are literal spellings or spoken=written pairs, never commands.
func applyDictionary(text, entries string) string {
	if entries == "" || len(entries) > 8192 {
		return text
	}
	var phrases []string
	replacements := map[string]string{}
	for _, item := range strings.Split(entries, ",") {
		spoken, written, ok := strings.Cut(item, "=")
		if !ok {
			written = spoken
		}
		spoken, written = strings.TrimSpace(spoken), strings.TrimSpace(written)
		if spoken == "" || written == "" {
			continue
		}
		phrases = append(phrases, regexp.QuoteMeta(spoken))
		replacements[strings.ToLower(spoken)] = written
	}
	if len(phrases) == 0 {
		return text
	}
	re, err := regexp.Compile("(?i)" + strings.Join(phrases, "|"))
	if err != nil {
		return text
	}
	re.Longest()
	var out strings.Builder
	start := 0
	for _, loc := range re.FindAllStringIndex(text, -1) {
		a, b := loc[0], loc[1]
		left, _ := utf8.DecodeLastRuneInString(text[:a])
		right, _ := utf8.DecodeRuneInString(text[b:])
		written, ok := replacements[strings.ToLower(text[a:b])]
		if !ok || isWord(left) || isWord(right) {
			continue
		}
		out.WriteString(text[start:a])
		out.WriteString(written)
		start = b
		if out.Len() > 64000 {
			return text
		}
	}
	out.WriteString(text[start:])
	return out.String()
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

func (v *speechState) abort() {
	if v.task != nil {
		v.task.cancel()
		v.task = nil
		v.message = ""
	}
}
func (v *speechState) stopDictation() {
	if v.task != nil && v.task.dictation {
		v.abort()
	}
}
func (v *speechState) shutdown() { v.abort(); v.engine.Unload() }

type speechResult struct {
	task                 *speechTask
	progress, text, path string
	err                  error
}

func (s *screen) startSpeech(task *speechTask, status string, work func(context.Context, func(string)) speechResult) {
	v := &s.speech
	if v.task != nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.lifetime, 30*time.Minute)
	task.cancel = cancel
	v.task, v.message, v.problem = task, status, ""
	send := func(e speechResult) {
		e.task = task
		select {
		case s.events <- event{kind: "speech", speech: &e}:
			if s.invalidate != nil {
				s.invalidate()
			}
		case <-s.lifetime.Done():
		}
	}
	go func() {
		defer cancel()
		send(work(ctx, func(msg string) { send(speechResult{progress: msg}) }))
	}()
}

func (s *screen) downloadVoice(m *voice.Model) {
	title := "Installing speech engine"
	if m != nil {
		title = "Downloading " + m.Name
	}
	s.startSpeech(&speechTask{}, title+"…", func(ctx context.Context, progress func(string)) speechResult {
		report := func(n, total int64) { progress(fmt.Sprintf("%s · %d%%", title, 100*n/total)) }
		if m == nil {
			return speechResult{err: voice.Install(ctx, report)}
		}
		path, err := m.Download(ctx, report)
		return speechResult{err: err, path: path}
	})
}

func (s *screen) toggleSpeech() {
	v := &s.speech
	if s.pending != nil {
		return
	}
	if t := v.task; t != nil {
		if t.finish != nil {
			close(t.finish)
			t.finish = nil
			v.message = "Transcribing…"
		}
		return
	}
	preview := s.panel == "Voice"
	if !preview && s.panel != "" && !s.split {
		return
	}
	v.load()
	v.ready = voice.Ready()
	if !v.ready || v.config.Model == "" || v.loadErr != nil {
		if !preview {
			s.show("Voice")
		}
		return
	}
	if err := voice.Validate(v.config.Model); err != nil {
		if !preview {
			s.show("Voice")
		}
		v.problem = err.Error()
		return
	}
	finish := make(chan struct{})
	task := &speechTask{finish: finish, dictation: true, preview: preview, thread: s.active.id}
	opt := voice.Options{Model: v.config.Model, CPU: v.config.CPU, Language: v.config.Language, Idle: time.Duration(v.config.IdleMinutes) * time.Minute}
	s.startSpeech(task, "Recording · press the mic again to finish", func(ctx context.Context, progress func(string)) speechResult {
		pcm, err := voice.Capture(ctx, finish)
		if err != nil {
			return speechResult{err: err}
		}
		defer clear(pcm)
		progress("Transcribing…")
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		text, err := v.engine.Transcribe(ctx, opt, pcm)
		return speechResult{text: text, err: err}
	})
}
func (s *screen) receiveSpeech(r speechResult) {
	v := &s.speech
	t := v.task
	if r.task != t || t == nil {
		return
	}
	if r.progress != "" {
		if t.dictation {
			t.finish = nil
		}
		v.message = r.progress
		return
	}
	v.abort()
	if r.err != nil {
		v.problem = r.err.Error()
		return
	}
	if !t.dictation {
		v.refresh()
		if r.path != "" {
			v.choose(r.path)
		} else {
			v.message = "Speech engine ready."
		}
		return
	}
	if t.thread != s.active.id || s.pending != nil || strings.TrimSpace(r.text) == "" {
		return
	}
	text := applyDictionary(strings.TrimSpace(r.text), v.config.Dictionary)
	if t.preview {
		v.message = "Test recording · " + text
		return
	}
	// Append even if the user edited or selected part of the draft during inference.
	// Dictation never triggers submit, tool dispatch, or an approval.
	if last, _ := utf8.DecodeLastRuneInString(s.editor.Text()); s.editor.Len() > 0 && !unicode.IsSpace(last) {
		text = " " + text
	}
	s.editor.SetCaret(s.editor.Len(), s.editor.Len())
	s.editor.Insert(text)
	s.focus = &s.editor
}
