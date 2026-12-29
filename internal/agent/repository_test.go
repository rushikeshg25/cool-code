package agent

import (
	"fmt"
	"github.com/rushikeshg25/cool-code/internal/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFocusedMap(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 650; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("irrelevant_%04d_example.go", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{".gitignore": "*excluded*", "zz_checkout.go": "package store\nfunc CompleteCheckout() { secretBody() }", "checkout_excluded.go": "func ExcludedFunction() {}", "checkout.env": "DONTSEND"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := newTestProcessor(t, root, nil, types.ModeAgent)
	p.ctxMgr.addUser("repair checkout")
	s := p.ctxMgr.buildSystem()
	if !strings.Contains(s, "CompleteCheckout") || strings.Contains(s, "secretBody") || strings.Contains(s, "ExcludedFunction") || strings.Contains(s, "checkout_excluded.go") || len(s) > 25000 {
		t.Fatal("map missed symbol, leaked contents or exceeded budget")
	}
}
