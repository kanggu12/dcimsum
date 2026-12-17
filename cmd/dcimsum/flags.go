package main

import (
	"flag"
	"fmt"
	"strings"
)

// parseFlags parses the flags of fs wherever they stand among args, and gives back the other
// arguments in their order. The usage writes flags after the names, as in "dcimsum devices cn
// --status planned", and Go's flag package stops at the first argument that is not a flag: the
// flags after it were taken as names, or dropped, and a list came back empty with no error.
// After "--" everything is an argument, as with flag.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		// "-" on its own is an argument to flag too (standard input, by custom).
		if len(a) < 2 || a[0] != '-' {
			rest = append(rest, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		// --name=value carries its value; a flag fs does not know is left to Parse to refuse.
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil || isBoolFlag(f) {
			continue
		}
		// A flag with a value takes the next argument, whatever it looks like, as flag does:
		// "--user -x" signs in as "-x". With nothing after it, Parse says the value is missing.
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	if err := fs.Parse(flags); err != nil {
		return nil, err
	}
	return rest, nil
}

// isBoolFlag is whether f stands alone, like --json, rather than taking the next argument.
func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// parseOnlyFlags is parseFlags for a command that takes flags and nothing else: a word left
// over is a mistake, and passing over it would also pass over the flags after it.
func parseOnlyFlags(fs *flag.FlagSet, args []string) error {
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("%s takes no %q (%s -h lists its flags)", strings.TrimPrefix(fs.Name(), "dcimsum "), rest[0], fs.Name())
	}
	return nil
}
