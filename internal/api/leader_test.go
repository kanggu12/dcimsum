package api

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// here are the operations that ask what is started on the leader alone, and are right on any server:
// each with why.
var here = map[string]string{
	"endQuietTime":        "its text ends before the next operation, where a check of an address asks what the sender is told of this host",
	"matchClusterNode":    "the function after it is that of testCluster",
	"listPowerOutlets":    "asks whether an outlet can be switched, which is in the settings and the credentials",
	"getPDULoad":          "asks whether an outlet can be switched",
	"previewAlertChannel": "words a message out of the database, and sends nothing",
	"listBackups":         "asks each of the servers",
	"getBackup":           "is passed on to the server that has it (oneCopy)",
	"deleteBackup":        "is passed on to the server that has it (oneCopy)",
	"getNetBoxRun":        "the functions after it are those of previewNetBox and tryNetBox, and netboxRunning asks the jobs",
}

// Every operation that uses what is in the memory of the leader, or its way to the devices, is passed
// on to it. One that is not would show what the server that was asked has of it, which is nothing.
func TestLeaderOperations(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	uses := regexp.MustCompile(`\bs\.(collect|scans|backups|consoles|screens|present|netboxes|clusters|alerts|jobs|gateways)\b`)
	begins := regexp.MustCompile(`op\("([A-Za-z]+)"`)
	there := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		at := begins.FindAllSubmatchIndex(b, -1)
		for i, m := range at {
			id, end := string(b[m[2]:m[3]]), len(b)
			if i+1 < len(at) {
				end = at[i+1][0]
			}
			there[id] = true
			if _, ok := here[id]; !ok && uses.Match(b[m[0]:end]) && !leaderOperations[id] {
				t.Errorf("%s in %s uses %s and is not passed on to the leader", id, f, uses.Find(b[m[0]:end]))
			}
		}
	}
	for id := range leaderOperations {
		if !there[id] {
			t.Errorf("there is no operation %s", id)
		}
	}
}
