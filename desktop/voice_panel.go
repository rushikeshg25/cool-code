package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"gioui.org/layout"
	"github.com/rushikeshg25/cool-code/desktop/voice"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func (s *screen) micButton(g C) D {
	if t := s.speech.task; t != nil && t.dictation {
		if t.finish != nil {
			return s.toolButton("voice-finish", "Finish dictation", icons.AVStop, s.toggleSpeech)(g)
		}
		return s.toolButton("voice-wait", "Transcribing", icons.ActionHourglassEmpty, nil)(g)
	}
	return s.toolButton("voice-mic", "Dictate · "+shortcutLabel("Shift+Space"), icons.AVMic, s.toggleSpeech)(g)
}

func (s *screen) voiceStatus(g C) D {
	v := &s.speech
	text, color := v.message, s.muted
	if v.problem != "" {
		text, color = v.problem, s.warn
	} else if v.task != nil && v.task.finish != nil {
		color = s.warn
	}
	close := s.button("voice-dismiss", "", icons.NavigationClose, false, func() { v.abort(); v.problem = ""; v.message = "" })
	label := s.label(text, 13, color, false)
	if s.panel == "Voice" {
		label = s.caption(short(text, 250), color)
	}
	return pad(8, 1, row(flex(label), rigid(close)))(g)
}

func (s *screen) voiceView(g C) D {
	v := &s.speech
	cfg := v.config
	idle := func(fn func()) func() {
		if v.task != nil || v.loadErr != nil {
			return nil
		}
		return fn
	}
	button := func(id, label string, icon []byte, fn func()) W {
		return surface(s.card, s.border, 7, s.button("voice-"+id, label, icon, false, fn))
	}
	engine, action := "Local speech engine", "Install engine"
	var install func()
	if v.ready {
		action = "Installed"
	} else {
		install = idle(func() { s.downloadVoice(nil) })
	}
	title := "Choose a model below"
	if cfg.Model != "" {
		title = filepath.Base(cfg.Model)
		for _, m := range voice.Catalog {
			if title == m.File {
				title = m.Name
			}
		}
	}
	test, icon, fn := "Test model", icons.AVMic, s.toggleSpeech
	if !v.ready || cfg.Model == "" || !v.selectedExists || v.loadErr != nil {
		fn = nil
	}
	if v.task != nil {
		fn = nil
		if v.task.finish != nil {
			test, icon, fn = "Finish", icons.AVStop, s.toggleSpeech
		}
	}
	hardware := "Auto"
	if cfg.CPU {
		hardware = "CPU"
	}
	delay := fmt.Sprintf("After %d minutes", cfg.IdleMinutes)
	if cfg.IdleMinutes == 0 {
		delay = "Immediately"
	}
	installButton := button("install", action, icons.FileFileDownload, install)
	if v.ready {
		installButton = pad(8, 6, row(rigid(s.icon(icons.ActionDone, s.muted, 16)), gap(6), rigid(s.label("Installed", 13, s.muted, false))))
	}
	rows := []W{
		s.group("Transcription",
			s.setting(engine, "Record up to 45 seconds. Audio stays on this device.", installButton),
			s.setting("Model", title, button("test", test, icon, fn)),
			s.setting("Hardware", "Use available acceleration or require CPU inference.", button("hardware", hardware, icons.ImageTune, idle(func() { cfg.CPU = !cfg.CPU; v.save(cfg) }))),
			s.setting("Unload model", "Release memory after the last recording.", button("idle", delay, icons.ActionSchedule, idle(func() {
				cfg.IdleMinutes = map[int]int{0: 5, 5: 15, 15: 0}[cfg.IdleMinutes]
				v.save(cfg)
			}))),
			s.setting("Model memory", "Reload on the next recording.", button("unload", "Unload now", nil, idle(func() { v.engine.Unload(); v.message = "Model unloaded." }))),
		),
		pad(15, 6, s.label("Models", 17, s.fg, true)),
		pad(12, 0, s.edit(&v.query, "Search models or languages")),
	}
	q := strings.ToLower(strings.TrimSpace(v.query.Text()))
	count := 0
	for _, m := range voice.Catalog {
		if !strings.Contains(strings.ToLower(m.Name+" "+m.Description), q) {
			continue
		}
		count++
		file := v.available[m.File]
		label, ic, act := "Download", icons.FileFileDownload, idle(func() { s.downloadVoice(&m) })
		if file != "" {
			label, ic, act = "Select", icons.ActionDone, idle(func() { v.choose(file) })
		}
		if cfg.Model != "" && filepath.Base(cfg.Model) == m.File && (file == cfg.Model || v.selectedExists) {
			label, ic, act = "Selected", icons.ActionDone, nil
		}
		info := fmt.Sprintf("%s  ·  %d MB", m.Description, (m.Size+1<<19)>>20)
		if file != "" && strings.Contains(file, string(filepath.Separator)+".t3"+string(filepath.Separator)) {
			info += "  ·  Found in T3"
		}
		rows = append(rows, wide(surface(s.rail, ink{}, 8, s.setting(m.Name, info, button(m.File, label, ic, act)))))
	}
	if count == 0 {
		rows = append(rows, s.section("No matching speech models"))
	}
	save := button("save", "Save", icons.ActionDone, idle(func() {
		cfg.Language = v.language.Text()
		cfg.Dictionary = v.terms.Text()
		v.save(cfg)
	}))
	dictionary := col(rigid(s.label("Your dictionary", 14, s.fg, true)), gap(6),
		rigid(s.caption("Separate spellings with commas. Use spoken=written for replacements.", s.muted)), gap(8),
		rigid(s.edit(&v.terms, "Gio, cool code=Cool-Code")), gap(8), rigid(row(space(), rigid(save))))
	local := button("local", "Use existing", nil, idle(func() { v.choose(strings.TrimSpace(v.path.Text())) }))
	rows = append(rows,
		pad(12, 4, row(flex(s.edit(&v.path, "Absolute path to a trusted .gguf model")), gap(6), rigid(local))),
		s.group("Language and vocabulary",
			s.setting("Language", "Optional language code. Use en for English with Cohere.", width(114, s.edit(&v.language, "Default"))),
			pad(16, 10, dictionary)),
	)
	list := s.list(&s.panelList, len(rows), func(g C, i int) D { return pad(2, 3, rows[i])(g) })
	body := []layout.FlexChild{flex(list)}
	if v.message != "" || v.problem != "" {
		body = append(body, rigid(s.lineRule), rigid(s.voiceStatus))
	}
	return layout.N.Layout(g, width(910, pad(16, 12, col(body...))))
}
