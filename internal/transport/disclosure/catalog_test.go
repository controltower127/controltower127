package disclosure_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/controltower127/controltower127/internal/transport/disclosure"
)

// TestCatalogueMatchesPRD keeps the served strings and the specification from
// drifting. The PRD is the operator-facing promise; if this fails, one of the
// two changed without the other, and both the text and the version need a look.
func TestCatalogueMatchesPRD(t *testing.T) {
	path := filepath.Join("..", "..", "..", "PRD.md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("PRD not available from %s: %v", path, err)
	}
	prd := string(b)
	for name, s := range map[string]string{
		"local_web": disclosure.LocalWeb.KO,
		"lan_app":   disclosure.LANApp.KO,
		"telegram":  disclosure.Telegram.KO,
	} {
		if !strings.Contains(prd, s) {
			t.Errorf("%s disclosure differs from PRD.md:\n%s", name, s)
		}
	}
	if disclosure.Version < 1 {
		t.Fatal("version must be >= 1")
	}
}

func TestGuidesAreNumbered(t *testing.T) {
	for name, g := range map[string][]disclosure.GuideStep{
		"local_web": disclosure.LocalWebGuide,
		"lan_app":   disclosure.LANAppGuide,
		"telegram":  disclosure.TelegramGuide,
	} {
		if len(g) == 0 {
			t.Fatalf("%s has no guide", name)
		}
		for i, step := range g {
			if step.N != i+1 {
				t.Fatalf("%s step %d is numbered %d", name, i+1, step.N)
			}
			if step.KO == "" || step.EN == "" {
				t.Fatalf("%s step %d is not bilingual", name, i+1)
			}
		}
	}
}
