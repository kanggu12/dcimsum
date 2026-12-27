// Command notices writes docs/THIRD_PARTY_NOTICES.md: the license of everything a release
// build of dcimsum carries that is not dcimsum's own. That is the Go modules linked into the
// binary on any of the systems it is released for, the Go standard library, the library that the list of
// device models is made of, and the npm packages whose code or fonts are in the web pages the binary embeds; and what
// the demo on the web has besides. The release archives carry the file next to the binary, and the demo's site has it. Run it from the repository after changing dependencies,
// with the web app's packages installed (npm ci in web/):
//
//	make notices
//
// It stops on a component without a license file or with a license it does not know, so that
// a new dependency under other terms is looked at before it ships.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kanggu12/dcimsum/internal/catalog"
)

// out is the file written, relative to the repository.
const out = "docs/THIRD_PARTY_NOTICES.md"

// targets are the processors a release is built for, all on Linux: a module linked on one of them
// only is in that release's binary.
var targets = []string{"amd64", "arm64"}

// bundledTools are npm packages of the build whose own code ends up in the pages, with what of
// theirs: the rest of the build tools only shape the code and leave nothing of theirs in it.
var bundledTools = map[string]string{
	// The generated stylesheet starts with Tailwind's base styles and keeps its banner.
	"tailwindcss": "the base styles in the stylesheet",
	// Vite adds its module preload helper to the entry script.
	"vite": "the module preload helper in the entry script",
}

// ownPart marks where a bundled tool's license file goes on to the licenses of the packages in
// its own published files, none of which is in the pages: the text is cut there.
var ownPart = map[string]string{
	"vite": "# Licenses of bundled dependencies",
}

// known are the licenses a component may have, by the SPDX names npm uses. Fonts come under
// the SIL Open Font License, which allows embedding them in software.
var known = []string{"MIT", "MIT-0", "BSD-2-Clause", "BSD-3-Clause", "Apache-2.0", "ISC", "MPL-2.0", "OFL-1.1"}

// component is one entry of the file.
type component struct {
	name, version, license, source, what string
	text                                 []byte
	more                                 []notice // further terms the package carries
}

// notice is a file of terms beside a package's own license.
type notice struct {
	name string
	text []byte
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

func run() error {
	// Run from anywhere in the repository: the paths below are relative to its top.
	top, err := output("go", "list", "-m", "-f", "{{.Dir}}")
	if err != nil {
		return err
	}
	if err := os.Chdir(strings.TrimSpace(top)); err != nil {
		return err
	}
	if err := testDataStaysOut(); err != nil {
		return err
	}
	var release [][]string
	for _, t := range targets {
		release = append(release, []string{"GOOS=linux", "GOARCH=" + t, "CGO_ENABLED=0"})
	}
	mods, err := goModules("./cmd/dcimsum", release)
	if err != nil {
		return err
	}
	demo, err := inDemo(mods)
	if err != nil {
		return err
	}
	std, err := goStd()
	if err != nil {
		return err
	}
	npm, err := npmPackages()
	if err != nil {
		return err
	}
	models, err := deviceModels()
	if err != nil {
		return err
	}
	var b bytes.Buffer
	write(&b, mods, std, models, npm, demo)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	// Written beside the file and moved over it, so that a failed run leaves the old one.
	tmp := out + ".tmp"
	if err := os.WriteFile(tmp, b.Bytes(), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, out); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d Go modules, %d npm packages, %d more in the demo)\n", out, len(mods), len(npm), len(demo))
	return nil
}

// testDataStaysOut checks that no file the binary embeds is test data: the recorded answers in
// the testdata folders come under licenses of their own, kept next to them, and are not
// distributed with the binary.
func testDataStaysOut() error {
	list, err := output("go", "list", "-deps", "-f", `{{$p := .ImportPath}}{{range .EmbedFiles}}{{$p}} {{.}}{{"\n"}}{{end}}`, "./cmd/dcimsum")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(list, "\n") {
		if strings.Contains(line, "testdata/") {
			return fmt.Errorf("the binary embeds test data, which has a license of its own: %s", line)
		}
	}
	return nil
}

// inDemo lists what the demo is made of that the release is not: the Go modules of the server in the browser, and
// the npm package that unpacks it there.
func inDemo(release []component) ([]component, error) {
	mods, err := goModules("./cmd/dcimsum-demo", [][]string{{"GOOS=js", "GOARCH=wasm"}})
	if err != nil {
		return nil, err
	}
	mods = slices.DeleteFunc(mods, func(m component) bool {
		return slices.ContainsFunc(release, func(r component) bool { return r.name == m.name })
	})
	b, err := os.ReadFile("web/package-lock.json")
	if err != nil {
		return nil, err
	}
	var lock struct {
		Packages map[string]lockEntry `json:"packages"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, fmt.Errorf("web/package-lock.json: %w", err)
	}
	const name = "xz-decompress"
	e, ok := lock.Packages["node_modules/"+name]
	if !ok || !slices.Contains(known, e.License) {
		return nil, fmt.Errorf("web/package-lock.json has no %s under a license that is known, which the demo is unpacked with", name)
	}
	text, err := os.ReadFile("web/demo/xz-decompress-LICENSE.txt")
	if err != nil {
		return nil, err
	}
	return append(mods, component{name: name, version: e.Version, license: e.License, source: "https://www.npmjs.com/package/" + name, text: text}), nil
}

// goModules lists the modules linked into a program as it is built with any of the environments, with their licenses.
func goModules(program string, builds [][]string) ([]component, error) {
	dirs := map[string]string{}
	for _, env := range builds {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}", program)
		cmd.Env = append(os.Environ(), env...)
		cmd.Stderr = os.Stderr
		b, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list for %s: %w", strings.Join(env, " "), err)
		}
		sc := bufio.NewScanner(bytes.NewReader(b))
		for sc.Scan() {
			f := strings.SplitN(sc.Text(), " ", 3)
			if len(f) == 3 {
				dirs[f[0]+" "+f[1]] = f[2]
			}
		}
	}
	keys := make([]string, 0, len(dirs))
	for k := range dirs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var mods []component
	for _, k := range keys {
		path, version, _ := strings.Cut(k, " ")
		text, err := licenseText(dirs[k])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		kind, err := kindOf(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		more, err := otherNotices(dirs[k], text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		mods = append(mods, component{name: path, version: version, license: kind, source: "https://pkg.go.dev/" + path, text: text, more: more})
	}
	return mods, nil
}

// goStd is the Go standard library, at the Go that releases are built with: go.mod's toolchain
// line, not the Go of this machine, so that the file reads the same wherever it is written.
// The release build checks that its Go is not older.
func goStd() (component, error) {
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		return component{}, err
	}
	version := ""
	for _, line := range strings.Split(string(mod), "\n") {
		if v, ok := strings.CutPrefix(line, "toolchain go"); ok {
			version = strings.TrimSpace(v)
		}
	}
	if version == "" {
		return component{}, errors.New("go.mod has no toolchain line")
	}
	root, err := output("go", "env", "GOROOT")
	if err != nil {
		return component{}, err
	}
	text, err := os.ReadFile(filepath.Join(strings.TrimSpace(root), "LICENSE"))
	if err != nil {
		return component{}, err
	}
	kind, err := kindOf(text)
	if err != nil {
		return component{}, fmt.Errorf("the Go license: %w", err)
	}
	return component{name: "Go standard library", version: version, license: kind, source: "https://go.dev", text: text}, nil
}

// deviceModels is the list of device models in the binary (internal/catalog), with the license file of the
// library it was made of beside it. The version is the commit it was made at.
func deviceModels() (component, error) {
	text, err := os.ReadFile("internal/catalog/LICENSE-devicetype-library.txt")
	if err != nil {
		return component{}, err
	}
	commit, date := catalog.Version()
	return component{name: "NetBox community device type library", version: commit[:12] + " of " + date, license: "CC0-1.0", source: catalog.Source, what: "the definitions of the devices that stand in racks, without the pictures", text: text}, nil
}

// lockEntry is a package in web/package-lock.json.
type lockEntry struct {
	Version     string `json:"version"`
	License     string `json:"license"`
	Dev         bool   `json:"dev"`
	DevOptional bool   `json:"devOptional"`
}

// npmPackages lists the npm packages in the built pages: every package the app depends on at
// run time, as the lock file marks them (the ones not only for development), and the build
// tools that put code of their own in. Their license files are read from web/node_modules.
func npmPackages() ([]component, error) {
	b, err := os.ReadFile("web/package-lock.json")
	if err != nil {
		return nil, err
	}
	var lock struct {
		Packages map[string]lockEntry `json:"packages"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, fmt.Errorf("web/package-lock.json: %w", err)
	}
	var keys []string
	for k, e := range lock.Packages {
		// The app itself has the key "". A package in another's folder is another version of
		// it for that package alone, and in the pages as well when that package is.
		if !strings.HasPrefix(k, "node_modules/") {
			continue
		}
		if (!e.Dev && !e.DevOptional) || bundledTools[npmName(k)] != "" {
			keys = append(keys, k)
		}
	}
	// By name, then version; one version in two folders is listed once.
	sort.Slice(keys, func(i, j int) bool {
		a, b := npmName(keys[i]), npmName(keys[j])
		if a != b {
			return a < b
		}
		return lock.Packages[keys[i]].Version < lock.Packages[keys[j]].Version
	})
	keys = slices.CompactFunc(keys, func(a, b string) bool {
		return npmName(a) == npmName(b) && lock.Packages[a].Version == lock.Packages[b].Version
	})
	for tool := range bundledTools {
		if _, ok := lock.Packages["node_modules/"+tool]; !ok {
			return nil, fmt.Errorf("web/package-lock.json has no %s, which the pages are built with", tool)
		}
	}
	var pkgs []component
	for _, k := range keys {
		e := lock.Packages[k]
		name := npmName(k)
		dir := filepath.Join("web", filepath.FromSlash(k))
		if _, err := os.Stat(dir); err != nil {
			return nil, fmt.Errorf("%s is not installed; run npm ci in web first", name)
		}
		text, err := licenseText(dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if mark := ownPart[name]; mark != "" {
			i := bytes.Index(text, []byte("\n"+mark))
			// A license file laid out otherwise is looked at, not cut at a guess.
			if i < 0 {
				return nil, fmt.Errorf("%s: the license file no longer has %q", name, mark)
			}
			text = text[:i]
		}
		if !slices.Contains(known, e.License) {
			return nil, fmt.Errorf("%s is under %q, which is not one of %s", name, e.License, strings.Join(known, ", "))
		}
		pkgs = append(pkgs, component{name: name, version: e.Version, license: e.License, source: "https://www.npmjs.com/package/" + name, what: bundledTools[name], text: text})
	}
	// Fonts kept in the repository rather than taken from npm: a cut of one, each with its
	// license beside it.
	for _, v := range vendored {
		text, err := os.ReadFile(filepath.FromSlash(v.file))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", v.name, err)
		}
		pkgs = append(pkgs, component{name: v.name, version: v.version, license: "OFL-1.1", source: v.source, what: v.what, text: text})
	}
	return pkgs, nil
}

// vendored are the fonts in web/src/styles/fonts: the files there are cut from the font named,
// and the license file is the one its project publishes.
var vendored = []struct{ name, version, source, what, file string }{
	{"Unbounded", "1.701", "https://github.com/googlefonts/unbounded", "font, Latin letters, weights 500 to 800", "web/src/styles/fonts/Unbounded-OFL.txt"},
	{"JetBrains Mono", "2.304", "https://github.com/JetBrains/JetBrainsMono", "font, the lines, blocks and arrows, weights 400 and 500", "web/src/styles/fonts/JetBrainsMono-OFL.txt"},
}

// npmName is the name of the package at a path of the lock file: what follows its last
// node_modules folder, @scope/name for a scoped one.
func npmName(key string) string {
	if i := strings.LastIndex(key, "node_modules/"); i >= 0 {
		return key[i+len("node_modules/"):]
	}
	return key
}

// licenseText reads the license file of the package in dir: at its top, or in its dist folder,
// where the Pretendard package keeps it beside the fonts.
func licenseText(dir string) ([]byte, error) {
	for _, d := range []string{dir, filepath.Join(dir, "dist")} {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		// The names packages use, in the order they are looked for; the match ignores case.
		for _, want := range []string{"license", "license.txt", "license.md", "licence", "licence.txt", "licence.md", "copying", "ofl.txt"} {
			for _, e := range entries {
				if !e.IsDir() && strings.EqualFold(e.Name(), want) {
					return os.ReadFile(filepath.Join(d, e.Name()))
				}
			}
		}
	}
	return nil, errors.New("no license file")
}

// otherNotices are the further files of terms a module carries beside its own license: the ones of
// code it was made from (modernc.org/libc is musl in Go, and says so in LICENSE-3RD-PARTY.md), and
// the NOTICE an Apache license asks to be passed on. They go into the binary with the module.
func otherNotices(dir string, own []byte) ([]notice, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []notice
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		// A logo's license is of a picture that is not in the binary.
		if e.IsDir() || strings.Contains(name, "logo") || !strings.HasPrefix(name, "license") && !strings.HasPrefix(name, "licence") && !strings.HasPrefix(name, "copying") && !strings.HasPrefix(name, "notice") {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(text)) == 0 || bytes.Equal(text, own) {
			continue
		}
		out = append(out, notice{name: e.Name(), text: text})
	}
	return out, nil
}

// kindOf names a Go module's license from words every copy of it carries; Go modules have no
// field that says it.
func kindOf(text []byte) (string, error) {
	s := string(text)
	switch {
	case strings.Contains(s, "Apache License"):
		return "Apache-2.0", nil
	case strings.Contains(s, "Mozilla Public License"):
		return "MPL-2.0", nil
	case strings.Contains(s, "MIT No Attribution"):
		return "MIT-0", nil
	case strings.Contains(s, "Permission is hereby granted, free of charge"):
		return "MIT", nil
	case strings.Contains(s, "Permission to use, copy, modify, and/or distribute"), strings.Contains(s, "Permission to use, copy, modify, and distribute"):
		return "ISC", nil
	case strings.Contains(s, "Neither the name"), strings.Contains(s, "names of its contributors may"):
		return "BSD-3-Clause", nil
	case strings.Contains(s, "Redistribution and use in source and binary forms"):
		return "BSD-2-Clause", nil
	}
	return "", fmt.Errorf("a license that is not one of %s", strings.Join(known, ", "))
}

// write puts the file together: a table of everything, then each license in full.
func write(b *bytes.Buffer, mods []component, std, models component, npm, demo []component) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format+"\n", a...) }
	p("# Third-party notices")
	p("")
	p("dcimsum's own code is under the MIT License ([LICENSE](../LICENSE)). The dcimsum binary is built from the Go")
	p("modules and the Go standard library below, and embeds a list of device models made of the library below, and web")
	p("pages built from the npm packages below, the fonts Pretendard and JetBrains Mono among them, and the font Unbounded.")
	p("The font DcimsumKor in those pages is a part of Pretendard under another name, and under its license.")
	p("Their licenses follow. `make notices` writes this file from what a release is built from.")
	p("")
	p("The recorded answers some tests read are under licenses of their own, kept beside them in the repository")
	p("(`internal/hw/redfish/testdata`, `internal/importer/testdata/netbox`). They are not part of the binary.")
	p("")
	p("## In the binary")
	p("")
	p("| Component | Version | License | Source |")
	p("|:---|:---:|:---:|:---|")
	for _, m := range mods {
		p("| `%s` | %s | %s | %s |", m.name, m.version, m.license, m.source)
	}
	p("| %s | %s | %s | %s |", std.name, std.version, std.license, std.source)
	p("| %s (%s) | %s | %s | %s |", models.name, models.what, models.version, models.license, models.source)
	p("")
	p("## In the web pages")
	p("")
	p("| Component | Version | License | Source |")
	p("|:---|:---:|:---:|:---|")
	for _, n := range npm {
		name := "`" + n.name + "`"
		if n.what != "" {
			name += " (" + n.what + ")"
		}
		p("| %s | %s | %s | %s |", name, n.version, n.license, n.source)
	}
	p("")
	p("## In the demo on the web besides")
	p("")
	p("The demo is the server and the pages above in a browser, less some of the modules, and has these too. The Go")
	p("module go-sqlite3-wasm is SQLite, which is in the public domain, made into Go.")
	p("")
	p("| Component | Version | License | Source |")
	p("|:---|:---:|:---:|:---|")
	for _, m := range demo {
		p("| `%s` | %s | %s | %s |", m.name, m.version, m.license, m.source)
	}
	p("")
	p("## License texts")
	for _, c := range slices.Concat(mods, []component{std, models}, npm, demo) {
		p("")
		p("### %s %s", c.name, c.version)
		p("")
		full(b, c.text)
		for _, n := range c.more {
			p("")
			p("Beside it, `%s`:", n.name)
			p("")
			full(b, n.text)
		}
	}
}

// full writes a text as it is, in a fence longer than any run of backticks in it, so that none ends
// it early.
func full(b *bytes.Buffer, text []byte) {
	fence := "```"
	for bytes.Contains(text, []byte(fence)) {
		fence += "`"
	}
	fmt.Fprintf(b, "%stext\n%s\n%s\n", fence, bytes.TrimRight(bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n")), "\n"), fence)
}

// output runs a command and gives back what it printed; its errors go to stderr.
func output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return string(b), nil
}
