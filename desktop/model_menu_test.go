package main

import (
	"bytes"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"testing"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"golang.org/x/exp/shiny/iconvg"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func TestModelPresentation(t *testing.T) {
	for _, tc := range []struct{ id, label, brand string }{
		{"gpt-4o-mini", "GPT-4o Mini", "openai"},
		{"o3-mini", "O3 Mini", "openai"},
		{"anthropic/claude-sonnet-4-5", "Anthropic/Claude Sonnet 4.5", "anthropic"},
		{"claude-3-5-haiku-20241022", "Claude 3.5 Haiku 20241022", "anthropic"},
		{"google/gemini-2.5-pro", "Google/Gemini 2.5 Pro", "google"},
		{"qwen3-coder", "Qwen3 Coder", "alibaba"},
		{"deepseek-chat", "DeepSeek Chat", "deepseek"},
		{"x-ai/grok-4", "X-ai/Grok 4", "xai"},
		{"équipe-V2", "Équipe-V2", ""},
		{"private/gpt-5", "Private/GPT-5", ""},
	} {
		if label := modelLabel(tc.id); label != tc.label {
			t.Errorf("%q displays as %q, want %q", tc.id, label, tc.label)
		}
		want := icons.HardwareMemory
		if tc.brand != "" {
			want = modelLogos[tc.brand]
		}
		if len(want) == 0 || !bytes.Equal(modelLogo(tc.id), want) {
			t.Errorf("wrong logo for %q", tc.id)
		}
	}
	for name, data := range modelLogos {
		if err := iconvg.Decode(nil, data, nil); err != nil {
			t.Errorf("invalid %s logo: %v", name, err)
		}
	}
	for i, label := range []string{"Configured", "Provider Default", "Minimal", "Low", "Medium", "High", "Extra High"} {
		if got := defaultLabel(modelEfforts("", "")[i]); got != label {
			t.Errorf("reasoning label %q, want %q", got, label)
		}
	}
}

func TestModelPickerKeepsBothLabelsAtMaximumZoom(t *testing.T) {
	var router input.Router
	size := image.Pt(600, 520)
	s, press := keyboardRouter(t, size, 2, &router)
	s.zoom = 100
	s.info = info{connected: true, provider: fixtureProvider, model: "gpt-6-astra", effort: "xhigh", fast: true}
	press(key.NameF10, 0)
	for _, label := range []string{"GPT-6 Astra", "Extra High"} {
		var bounds image.Rectangle
		for _, node := range router.AppendSemantics(nil) {
			if node.Desc.Label == label {
				bounds = node.Desc.Bounds.Intersect(image.Rectangle{Max: size})
			}
		}
		if bounds.Dx() < 100 || bounds.Dy() < 18 {
			t.Errorf("insufficient space for %q at 200%%: %v", label, bounds)
		}
	}
}

func TestChatModelLabelsKeepExactSelection(t *testing.T) {
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(1300, 810), 2, &router)
	s.info = info{connected: true, provider: fixtureProvider, model: "gpt-6-astra", effort: "xhigh",
		models: []llm.ModelInfo{{ID: "gpt-6-astra"}, {ID: "gpt-5-mini"}, {ID: "claude-sonnet-4-5"}}}
	s.editor.SetText("my draft")
	visible := func(label string) bool {
		for _, node := range router.AppendSemantics(nil) {
			if node.Desc.Label == label {
				return true
			}
		}
		return false
	}
	press(key.NameF10, 0)
	if !visible("GPT-6 Astra") || !visible("Extra High") {
		t.Fatal("missing composer model or reasoning label")
	}
	press("M", key.ModShortcut)
	if !visible("GPT-5 Mini") {
		t.Fatal("picker did not format the other model")
	}
	s.modelMenu.search.SetText("Claude Sonnet 4.5")
	if ids := s.modelOptions(); len(ids) != 1 || ids[0] != "claude-sonnet-4-5" {
		t.Fatalf("search by version returned %v", ids)
	}
	for _, query := range []string{"gpt-5-mini", "GPT-5 Mini"} {
		s.modelMenu.search.SetText(query)
		if ids := s.modelOptions(); len(ids) != 1 || ids[0] != "gpt-5-mini" {
			t.Fatalf("search %q returned %v", query, ids)
		}
	}
	press(key.NameReturn, 0)
	if s.current.action != "model" || s.current.value != "gpt-5-mini" || s.editor.Text() != "my draft" {
		t.Fatal("selecting a formatted label changed the model ID or draft")
	}
}

func TestModelSearchPrefersExactIDOverPinnedPrefix(t *testing.T) {
	for _, query := range []string{"gpt-6", "GPT-6", "GPT-6 Mini"} {
		t.Run(query, func(t *testing.T) {
			s, press := keyboard(t)
			s.info = info{connected: true, provider: fixtureProvider, model: "gpt-6-mini-preview",
				models: []llm.ModelInfo{{ID: "gpt-6-mini-preview", Name: "Current preview"}, {ID: "gpt-6-mini"}, {ID: "gpt-6"}}}
			press("M", key.ModShortcut)
			m := s.modelMenu
			if ids := s.modelOptions(); len(ids) != 3 || ids[0] != m.current {
				t.Fatalf("unfiltered list %v", ids)
			}
			m.search.SetText("current preview")
			if ids := s.modelOptions(); len(ids) != 1 || ids[0] != m.current {
				t.Errorf("active model missing from name search: %v", ids)
			}
			m.search.SetText(query)
			press(key.NameReturn, 0)
			want := "gpt-6"
			if query == "GPT-6 Mini" {
				want = "gpt-6-mini"
			}
			if s.current.action != "model" || s.current.value != want {
				t.Fatalf("%q selected %q instead of %q", query, s.current.value, want)
			}
		})
	}
}

func TestModelSearchStaysPutAndExplainsEmptyResults(t *testing.T) {
	var router input.Router
	s, press := keyboardRouter(t, image.Pt(1310, 810), 2, &router)
	s.info = info{connected: true, provider: fixtureProvider, model: "gpt-6"}
	s.messages = []entry{{role: "Cool-Code", body: "Hi"}}
	for i := range 12 {
		s.models = append(s.models, llm.ModelInfo{ID: fmt.Sprintf("gpt-test-%d", i)})
	}
	press("M", key.ModShortcut)
	bounds := func(label string) image.Rectangle {
		t.Helper()
		for _, node := range router.AppendSemantics(nil) {
			if node.Desc.Label == label {
				return node.Desc.Bounds
			}
		}
		t.Fatalf("missing %s", label)
		return image.Rectangle{}
	}
	before := bounds("Refresh models")
	for _, text := range []string{"gpt-test-11", "no such model"} {
		s.modelMenu.search.SetText(text)
		press(key.NameF10, 0)
		if after := bounds("Refresh models"); after.Min.Y != before.Min.Y {
			t.Errorf("model search moved from %v to %v", before, after)
		}
	}
	bounds("No matching models")
	press(key.NameReturn, 0)
	if s.modelMenu == nil || s.busy() {
		t.Fatal("empty results triggered a model switch")
	}
}

func TestChatDefaultOnlyAffectsNewThreads(t *testing.T) {
	w, b := testWorkspace(t)
	s, press := keyboard(t)
	s.info = w.info()
	s.show("Chat")
	press(key.NameF10, 0)
	s.buttons["default-effort"].Click()
	press(key.NameF10, 0)
	s.buttons["default-high"].Click()
	press(key.NameF10, 0)
	if s.effort != "" || w.info().effort != "" || s.busy() {
		t.Fatal("preference changed current chat")
	}
	if err := w.run(t.Context(), request{action: "open"}, b); err != nil || w.info().effort != "high" {
		t.Fatal("new chat did not get the saved preference", err)
	}
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	saved := w.active.id
	s.setChat(chatOptions{DefaultEffort: "low"})
	for range 2 {
		if err := w.run(t.Context(), request{action: "open"}, b); err != nil || w.info().effort != "low" {
			t.Fatal("second default not applied", err)
		}
		if err := w.save(); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.open(saved); err != nil || w.info().effort != "high" {
		t.Fatal("lost original effort on eviction", err)
	}
	for _, tc := range []struct{ provider, value, want string }{
		{fixtureProvider, "", "medium"}, {fixtureProvider, "invalid", "medium"}, {fixtureProvider, "default", ""}, {"google", "high", "medium"}, {"anthropic", "high", "medium"},
	} {
		cfg := config.LLM{Provider: tc.provider, ReasoningEffort: "medium"}
		applyDefaultEffort(&cfg, tc.value)
		if cfg.ReasoningEffort != tc.want {
			t.Errorf("preference %+v got %q", tc, cfg.ReasoningEffort)
		}
	}
}

func TestChatFastTierAndProviderSwitch(t *testing.T) {
	w, b := testWorkspace(t)
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/models" {
			t.Error("unexpected inference")
			http.Error(out, "bad request", 400)
			return
		}
		fmt.Fprint(out, `{"data":[{"id":"gpt-5","supported_service_tiers":["default","priority"]},{"id":"gpt-x","service_tiers":["fast"]},{"id":"gpt-other","service_tiers":{"unexpected":true}}]}`)
	}))
	defer srv.Close()
	t.Setenv("COOLCODE_API_BASE_URL", srv.URL+"/v1")
	if w.info().canFast || w.run(t.Context(), request{action: "fast"}, b) == nil {
		t.Fatal("enabled without a known capability")
	}
	run := func(r request) {
		t.Helper()
		if err := w.run(t.Context(), r, b); err != nil {
			t.Fatal(err)
		}
	}
	run(request{action: "catalog", provider: fixtureProvider})
	if !w.info().canFast || w.info().fast {
		t.Fatal("discovery should expose the toggle but leave it off")
	}
	run(request{action: "fast"})
	run(request{action: "effort", value: "high"})
	if cfg := w.active.proc.LLMConfig(); cfg.ServiceTier != "priority" || cfg.ReasoningEffort != "high" {
		t.Fatal("effort changed the selected service tier")
	}
	run(request{action: "fast"})
	if w.info().fast {
		t.Fatal("toggle did not clear tier")
	}
	run(request{action: "model", provider: fixtureProvider, value: "gpt-x"})
	run(request{action: "fast"})
	if w.active.proc.LLMConfig().ServiceTier != "fast" {
		t.Fatal("wrong service tier")
	}
	run(request{action: "model", provider: fixtureProvider, value: "gpt-other"})
	if state := w.info(); state.fast || state.canFast || state.effort != "high" {
		t.Fatal("model switch leaked fast mode or lost effort")
	}
	if err := w.run(t.Context(), request{action: "model", provider: fixtureProvider, value: " "}, b); err == nil {
		t.Fatal("blank model accepted")
	}
}

func TestFirstConnectionUsesChatPicker(t *testing.T) {
	w, b := testWorkspace(t)
	s, press := keyboard(t)
	s.info = w.info()
	s.connected = false
	s.editor.SetText("leave me here")
	press("M", key.ModShortcut)
	s.buttons["apply"].Click()
	press(key.NameF10, 0)
	if !s.busy() || s.current.action != "connect" {
		t.Fatal("missing credential check")
	}
	j := <-s.jobs
	if err := w.run(j.ctx, j.req, b); err != nil {
		t.Fatal(err)
	}
	state := w.info()
	state.connected = false
	s.receive(event{kind: "done", state: &state})
	if s.panel != "" || s.modelMenu == nil || s.current.action != "catalog" || s.current.provider != fixtureProvider {
		t.Fatal("setup did not continue in chat")
	}
	<-s.jobs
	s.receive(event{kind: "Error", failed: true, text: "catalog unavailable"})
	s.receive(event{kind: "done", state: &state, failed: true})
	press(key.NameF10, 0)
	press(key.NameReturn, 0)
	if s.busy() || s.pageError == "" || s.modelMenu == nil {
		t.Fatal("blank model should not be applied")
	}
	s.modelMenu.search.SetText("private-model")
	press(key.NameReturn, 0)
	if !s.busy() || s.current.action != "model" || s.current.value != "private-model" || s.editor.Text() != "leave me here" {
		t.Fatal("manual fallback lost model or draft")
	}
}

func TestModelPopoverDoesNotDisturbSplit(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(1300, 800))
	s.info = info{connected: true, provider: "google", model: "gemini", models: []llm.ModelInfo{{Provider: "google", ID: "gemini"}}}
	s.editor.SetText("untouched")
	s.show(launcher)
	press(key.NameF10, 0)
	press("M", key.ModShortcut)
	if !s.split || s.modelMenu == nil || s.buttons["chat-reasoning"] != nil || s.buttons["chat-fast"] != nil {
		t.Fatal("lost dock or showed unsupported controls")
	}
	press(key.NameEscape, 0)
	if s.modelMenu != nil || s.panel != launcher || !s.split || s.editor.Text() != "untouched" {
		t.Fatal("dismissal changed workspace")
	}
}

func TestModelPickerReflowsWithWindow(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(980, 680))
	s.info = info{connected: true, provider: fixtureProvider, model: "gpt-5", models: []llm.ModelInfo{{ID: "gpt-5"}}}
	s.show(launcher)
	press(key.NameF10, 0)
	press("M", key.ModShortcut)
	m := s.modelMenu
	if m == nil || !s.split || s.compact {
		t.Fatal("expected split view with visible sidebar")
	}
	m.search.SetText("keep")
	s.zoom = 20 // A change to the available width in dp, independent of shortcut routing.
	press(key.NameF10, 0)
	if !s.compact || !s.split || !m.centered {
		t.Errorf("stale picker layout: compact=%v split=%v centered=%v", s.compact, s.split, m.centered)
	}
	press("0", key.ModShortcut)
	if s.modelMenu != m || m.search.Text() != "keep" || s.zoom != 0 || s.compact || !s.split || m.centered {
		t.Fatal("zoom reset failed to restore layout and preserve picker input")
	}
}

func TestModelPickerShortcutsSwitchPages(t *testing.T) {
	s, press := keyboard(t)
	s.info = info{connected: true, provider: fixtureProvider, model: "gpt-5", models: []llm.ModelInfo{{ID: "gpt-5"}}}
	press("M", key.ModShortcut)
	m := s.modelMenu
	m.search.SetText("local")
	press("E", key.ModShortcut|key.ModShift)
	if s.modelMenu != m || !m.reasoning {
		t.Fatal("reasoning shortcut ignored in model picker")
	}
	press("M", key.ModShortcut)
	if s.modelMenu != m || m.reasoning || m.search.Text() != "local" || s.busy() {
		t.Fatal("switching pages lost the search or applied a selection")
	}
}

func TestModelPickerRevealsKeyboardSelectionAtMaximumZoom(t *testing.T) {
	s, press := keyboardAtSize(t, image.Pt(600, 520))
	s.zoom = 100
	s.info = info{connected: true, provider: fixtureProvider, model: "current", canFast: true, effort: "xhigh"}
	for i := range 10 {
		s.models = append(s.models, llm.ModelInfo{ID: fmt.Sprintf("gpt-test-%d-on-device-tool-calling-text-and-vision-version-1", i)})
	}
	press("M", key.ModShortcut)
	check := func() {
		t.Helper()
		m := s.modelMenu
		p := m.list.Position
		last := p.First + p.Count - 1
		if m.index < p.First || m.index > last || m.index == p.First && p.Offset > 0 || m.index == last && p.OffsetLast < 0 {
			t.Fatalf("picker clipped selection %d in %+v", m.index, p)
		}
	}
	for range 5 {
		press(key.NameDownArrow, 0)
		check()
		if p := s.modelMenu.list.Position; p.Count < 2 || p.Count == 2 && p.OffsetLast < 0 {
			t.Fatalf("expected two readable model choices at maximum zoom: %+v", p)
		}
	}
	press("E", key.ModShortcut|key.ModShift)
	check()
	if p := s.modelMenu.list.Position; p.First != 0 || p.Offset != 0 || p.Count != len(s.modelOptions()) || p.OffsetLast < 0 {
		t.Fatalf("reasoning options should all fit at maximum zoom: %+v", p)
	}
	press(key.NameUpArrow, 0)
	check()
}
