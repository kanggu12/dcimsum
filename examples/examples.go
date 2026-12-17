// Package examples holds the example installation a first run can start with: a dcimsum file,
// the same form an export writes, so that it can also be read by hand or imported anywhere.
package examples

import _ "embed"

// Example is the example installation as a dcimsum file.
//
//go:embed example.json
var Example []byte
