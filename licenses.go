// Package dcimsum holds what a release has to carry with the program: its license, and those of what it is built from.
// They are at the top of the repository and in docs, where people look for them, and a Go file can take in only what is
// beside or below it.
package dcimsum

import _ "embed"

// License is the license of dcimsum itself.
//
//go:embed LICENSE
var License string

// Notices are the licenses of the libraries, the fonts and the list of device models in the program, which `make notices`
// writes.
//
//go:embed docs/THIRD_PARTY_NOTICES.md
var Notices string
