package facts

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// asTheyAre are columns whose names are said the same in every language.
var asTheyAre = []string{"wwn", "hctl", "lid", "sm_lid", "port_guid"}

// The pages have a word for every fact and every column of one, in both languages. One without was made up of its key, in
// English, and nothing said so: a table had its head in English among others in Korean.
func TestThePagesNameEveryColumn(t *testing.T) {
	files, err := filepath.Glob("../../web/src/i18n/areas/*.ts")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	named := map[string]int{}
	word := regexp.MustCompile(`(?m)^\s*"((?:fact|factcol)\.[a-z0-9_.]+)": `)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range word.FindAllStringSubmatch(string(raw), -1) {
			named[m[1]]++
		}
	}
	var without []string
	need := func(key string) {
		if named[key] != 2 && !slices.Contains(without, key) {
			without = append(without, key)
		}
	}
	for _, f := range All() {
		need("fact." + f.Key)
		for _, c := range f.Columns {
			if !slices.Contains(asTheyAre, c.Key) {
				need("factcol." + c.Key)
			}
		}
	}
	if len(without) > 0 {
		t.Errorf("without a word in both languages: %s", strings.Join(without, ", "))
	}
}
