package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Only the five editable colors are stored. Secondary colors follow the base
// colors so changing one field also updates hover, focus and selection states.
type themeSpec struct {
	Name       string `json:"name"`
	Background string `json:"background"`
	Sidebar    string `json:"sidebar"`
	Surface    string `json:"surface"`
	Text       string `json:"text"`
	Accent     string `json:"accent"`
}

type themeFile struct {
	Active string      `json:"active"`
	Custom []themeSpec `json:"custom,omitempty"`
}

func preset(name string, p palette) themeSpec {
	code := func(c ink) string { return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B) }
	return themeSpec{name, code(p.bg), code(p.rail), code(p.card), code(p.fg), code(p.accent)}
}

var presets = []themeSpec{
	preset("Dark", dark),
	preset("Light", light),
	{"Midnight", "#101722", "#0B1019", "#192334", "#E2EBFD", "#8CB7FF"},
	{"Forest", "#121E1B", "#0C1613", "#1D2B27", "#E1EDE6", "#8CDAB2"},
	{"Plum", "#201B26", "#19151E", "#2C2534", "#F1EAF8", "#D5ADFA"},
	{"Sand", "#FAF5EB", "#F0E9DB", "#FFFCF6", "#382F24", "#98441C"},
}

var colorLabels = [...]string{"Background", "Sidebar", "Surface", "Text", "Accent"}

func (t themeSpec) colors() [5]string {
	return [5]string{t.Background, t.Sidebar, t.Surface, t.Text, t.Accent}
}

func parseColor(value string) (ink, bool) {
	v := strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(v) != 6 {
		return ink{}, false
	}
	b, err := hex.DecodeString(v)
	if err != nil {
		return ink{}, false
	}
	return ink{R: b[0], G: b[1], B: b[2], A: 255}, true
}

func mix(a, b ink, percent int) ink {
	percent = min(100, max(0, percent))
	channel := func(x, y byte) byte {
		value := (int(x)*(100-percent) + int(y)*percent + 50) / 100
		return byte(value & 0xff)
	}
	return ink{R: channel(a.R, b.R), G: channel(a.G, b.G), B: channel(a.B, b.B), A: 255}
}

func luminance(c ink) float64 {
	linear := func(ch byte) float64 {
		v := float64(ch) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

func contrast(a, b ink) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func (t themeSpec) palette() (palette, error) {
	switch t.colors() {
	case presets[0].colors():
		return dark, nil
	case presets[1].colors():
		return light, nil
	}
	var colors [5]ink
	for i, value := range t.colors() {
		c, ok := parseColor(value)
		if !ok {
			return palette{}, fmt.Errorf("%s needs a six-digit hex color.", colorLabels[i])
		}
		colors[i] = c
	}
	p := palette{bg: colors[0], rail: colors[1], card: colors[2], fg: colors[3], accent: colors[4]}
	p.onAccent = rgb(0x000000)
	if contrast(p.accent, rgb(0xffffff)) > contrast(p.accent, p.onAccent) {
		p.onAccent = rgb(0xffffff)
	}
	p.warn = dark.warn
	if luminance(p.bg) > luminance(p.fg) {
		p.warn = light.warn
	}
	p.muted = mix(p.bg, p.fg, 76)
	for i, base := range colors[:3] {
		if contrast(p.fg, base) < 4.5 {
			return palette{}, fmt.Errorf("Increase contrast between text and %s.", strings.ToLower(colorLabels[i]))
		}
		if contrast(p.muted, base) < 4.5 {
			p.muted = p.fg
		}
	}
	p.hover = mix(p.bg, p.fg, 9)
	p.border = mix(p.bg, p.fg, 16)
	p.tint = mix(p.rail, p.accent, 12)
	return p, nil
}

func (f themeFile) all() []themeSpec {
	return append(slices.Clone(presets), f.Custom...)
}

func (f themeFile) validate() error {
	seen := make(map[string]bool)
	found := false
	for _, t := range f.all() {
		name := strings.ToLower(t.Name)
		if name == "" || strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > 40 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return errors.New("Use a theme name of 1 to 40 characters.")
		}
		if seen[name] {
			return errors.New("Choose a different theme name.")
		}
		seen[name] = true
		if _, err := t.palette(); err != nil {
			return err
		}
		found = found || t.Name == f.Active
	}
	if !found {
		return errors.New("The active theme is missing.")
	}
	return nil
}

func themesPath() (string, error) { return desktopPath("desktop-themes.json") }

func desktopPath(name string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".coolcode")
	if st, err := os.Lstat(dir); err == nil && !st.IsDir() {
		return "", errors.New("Expected a local .coolcode directory.")
	}
	return filepath.Join(dir, name), nil
}

func readThemes() (themeFile, error) {
	f := themeFile{Active: presets[0].Name}
	path, err := themesPath()
	if err != nil {
		return f, err
	}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return f, errors.New("Expected a regular desktop-themes.json under 1 MB.")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	var saved themeFile
	if err = json.Unmarshal(b, &saved); err != nil {
		return f, errors.New("Invalid JSON in desktop-themes.json.")
	}
	if err = saved.validate(); err != nil {
		return f, err
	}
	return saved, nil
}

func (f themeFile) save(previous themeFile) error {
	if err := f.validate(); err != nil {
		return err
	}
	current, err := readThemes()
	if err != nil {
		return err
	}
	if current.Active != previous.Active || !slices.Equal(current.Custom, previous.Custom) {
		return errors.New("Themes changed in another window. Reopen Themes to reload.")
	}
	path, err := themesPath()
	if err != nil {
		return err
	}
	return writePreferences(path, f)
}

// Keep local desktop preferences private, even on the first write.
func writePreferences(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > 1<<20 {
		return fmt.Errorf("%s exceeds 1 MB.", filepath.Base(path))
	}
	tmp, err := os.CreateTemp(dir, ".desktop-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(data, '\n'))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
