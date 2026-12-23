package importer

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The page has a name for each field that a column of a sheet can be, in both languages: one that had
// none stood in the list of them as "transfer.field.stand_side".
func TestFieldsHaveThePagesWords(t *testing.T) {
	files, _ := filepath.Glob("../../web/src/i18n/areas/*.ts")
	words := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		en, ko, _ := strings.Cut(string(b), "\n  ko: {")
		words["English"] += en
		words["Korean"] += ko
	}
	for _, f := range TableFields {
		for lang, part := range words {
			if !strings.Contains(part, `"transfer.field.`+f.Name+`": "`) {
				t.Errorf("%s has no %s name on the page", f.Name, lang)
			}
		}
	}
}

// The page says each note in its own words, in English and Korean: every code of a note has them, and
// they ask for no value that the note does not carry.
func TestNotesHaveThePagesWords(t *testing.T) {
	words, err := os.ReadFile("../../web/src/i18n/areas/notes.ts")
	if err != nil {
		t.Fatal(err)
	}
	en, ko, ok := strings.Cut(string(words), "\n  ko: {")
	if !ok {
		t.Fatal("the file of words has no Korean part")
	}
	files, _ := filepath.Glob("*.go")
	made := regexp.MustCompile(`\.note\([^\n]*?"([a-z_]+)", (nil|Values\{[^\n]*?\}), `)
	names := regexp.MustCompile(`"([a-z]+)": `)
	asked := regexp.MustCompile(`\{([a-z]+)\}`)
	codes := map[string][]string{"made_on": {"n"}, "installed_on": {"n"}}
	calls := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		calls += strings.Count(string(b), "c.note(")
		for _, m := range made.FindAllStringSubmatch(string(b), -1) {
			var has []string
			for _, n := range names.FindAllStringSubmatch(m[2], -1) {
				has = append(has, n[1])
			}
			// A code of both sources has the values that both give.
			if was, ok := codes[m[1]]; ok && !slices.Equal(was, has) {
				t.Errorf("%s is made with %v and with %v", m[1], was, has)
			}
			codes[m[1]] = has
		}
	}
	// Each call but the one that makes two codes in a loop is one of those found.
	if calls < 30 || len(codes) < 35 {
		t.Fatalf("%d calls, %d codes: the test no longer finds how notes are made", calls, len(codes))
	}
	for lang, part := range map[string]string{"en": en, "ko": ko} {
		said := map[string]bool{}
		for _, m := range regexp.MustCompile(`"import\.note\.([a-z_]+)": "([^"]*)"`).FindAllStringSubmatch(part, -1) {
			code := strings.TrimSuffix(m[1], "_one")
			said[code] = true
			has, ok := codes[code]
			if !ok {
				t.Errorf("%s: words for %s, which no note has", lang, code)
			}
			for _, a := range asked.FindAllStringSubmatch(m[2], -1) {
				if !slices.Contains(has, a[1]) {
					t.Errorf("%s: %s asks for {%s}; the note has %v", lang, code, a[1], has)
				}
			}
		}
		for code := range codes {
			if !said[code] {
				t.Errorf("%s: no words for %s", lang, code)
			}
		}
	}
}
