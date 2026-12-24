package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The page has words of its own for every setting, in both languages: one without them was shown by its key.
func TestThePageNamesEverySetting(t *testing.T) {
	files, err := filepath.Glob("../../web/src/i18n/areas/*.ts")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	words := ""
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		words += string(raw)
	}
	for _, d := range Catalog {
		if n := strings.Count(words, `"settings.key.`+d.Key+`": `); n != 2 {
			t.Errorf("%s has %d names on the page, want one in each language", d.Key, n)
		}
	}
}
