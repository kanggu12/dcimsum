//go:build ignore

// printscript prints the probe as the collector sends it, for capturing the outputs in
// parse/testdata on throwaway containers:
//
//	go run ./internal/collect/probe/testdata/printscript.go [sudo mode] [password] > probe.txt
//	go run ./internal/collect/probe/testdata/printscript.go status > status.txt
package main

import (
	"os"

	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

func main() {
	o := probe.Options{Nonce: "fixture", Sudo: "none"}
	if len(os.Args) > 1 {
		o.Sudo = os.Args[1]
		o.Status = os.Args[1] == "status"
	}
	if len(os.Args) > 2 {
		o.Password = os.Args[2]
	}
	os.Stdout.Write(probe.Script(o))
}
