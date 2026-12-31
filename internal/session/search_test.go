package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMessageSearch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var ids []string
	for _, root := range []string{"one", "two", "one"} {
		d := Data{Cwd: root, ID: NewID(), Messages: json.RawMessage(`[{"role":"user","text":"same title"},{"role":"tool","text":"École"},{"role":"user","text":"[SYSTEM: École]"},{"role":"assistant","text":"École apiKey: hardcoded-secret-value"},{"role":"user","text":"[User-selected image, available on this request only] École"}]`)}
		if err := Save(d); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	if err := os.WriteFile(filepath.Join(dir(), NewID()+".json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir()), "desktop-threads.json"), []byte(fmt.Sprintf(`{"%s":{"Archived":true}}`, ids[2])), 0600); err != nil {
		t.Fatal(err)
	}
	for i, allowed := range []map[string]bool{nil, {ids[2]: true}} {
		var hits []MessageHit
		_, err := SearchMessages(t.Context(), "one", "éCOLE", allowed, func(h MessageHit) { hits = append(hits, h) })
		if err != nil || len(hits) != 1 || hits[0].ID != ids[2*i] || hits[0].Index != 3 || hits[0].Title != "same title" || strings.Contains(hits[0].Excerpt, "hardcoded") {
			t.Fatal(hits, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := SearchMessages(ctx, "one", "école", nil, func(MessageHit) { t.Fatal("unexpected hit") }); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestPreviewOnlyVisibleTextInCurrentProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := Data{ID: NewID(), Cwd: "mine", Messages: json.RawMessage("[" + strings.Repeat("{\"role\":\"user\",\"text\":\"first\"},", 6) +
		"{\"role\":\"assistant\",\"text\":\"reply apiKey: hardcoded-secret-value\"}," +
		"{\"role\":\"user\",\"text\":\"[SYSTEM: hidden]\"}," +
		"{\"role\":\"user\",\"text\":\"[User-selected image, private]\"}," +
		"{\"role\":\"tool\",\"text\":\"log\"}]")}
	if err := Save(d); err != nil {
		t.Fatal(err)
	}
	rows, err := PreviewMessages("mine", d.ID)
	if err != nil || len(rows) != 6 || rows[0].Index != 1 || rows[5].Role != "assistant" || !strings.Contains(rows[5].Excerpt, "reply") || strings.Contains(rows[5].Excerpt, "hardcoded") {
		t.Fatal(rows, err)
	}
	if _, err := PreviewMessages("other", d.ID); err == nil {
		t.Fatal("previewed another project")
	}
	path, _ := pathFor(d.ID)
	if err := os.Truncate(path, 8<<20+1); err != nil {
		t.Fatal(err)
	}
	if _, err := PreviewMessages("mine", d.ID); err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatal(err)
	}
}

func BenchmarkSearch1000(b *testing.B) {
	b.Setenv("HOME", b.TempDir())
	for i := range 1000 {
		query := ""
		if i%20 == 0 {
			query = "uniqueTerm"
		}
		raw := fmt.Sprintf(`[{"role":"user","text":"fix tests"},{"role":"assistant","text":"%s%s"}]`, strings.Repeat("sample ", 512), query)
		if err := Save(Data{ID: NewID(), Cwd: "project", Messages: json.RawMessage(raw)}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	var total time.Duration
	b.ResetTimer()
	for range b.N {
		start := time.Now()
		hits := 0
		_, err := SearchMessages(b.Context(), "project", "uniqueterm", nil, func(h MessageHit) {
			if hits == 0 {
				total += time.Since(start)
			}
			hits++
		})
		if err != nil || hits != 50 {
			b.Fatal(err, hits)
		}
	}
	b.ReportMetric(float64(total.Microseconds())/float64(b.N), "us/first-hit")
}
