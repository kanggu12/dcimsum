package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/kanggu12/dcimsum/internal/model"
)

// storageCmd shows what the data takes and how fast it grows, looks at it anew, and has the file of an
// SQLite database give back what is free in it.
func storageCmd(args []string, stdout, stderr io.Writer) error {
	l := newLook("storage", stdout, stderr)
	measure := l.Bool("measure", false, "look at it now, and not only once a day")
	compact := l.Bool("compact", false, "give what is free in the database's file back to the disk; what is stored meanwhile waits, for about ten seconds for each gigabyte")
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	if *measure && *compact {
		return errors.New("it is either --measure or --compact")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	method, path := http.MethodGet, "/storage"
	switch {
	case *measure:
		method, path = http.MethodPost, "/storage/measure"
	case *compact:
		method, path = http.MethodPost, "/storage/compact"
	}
	var v model.Storage
	if _, err := c.do(method, path, nil, &v); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(v)
	}
	rows := make([][]string, 0, len(v.Kinds))
	for _, k := range v.Kinds {
		kept := "always"
		if k.KeepDays > 0 {
			kept = count(k.KeepDays, "day")
		}
		rows = append(rows, []string{k.Kind, sizeText(k.Bytes), growthText(k.PerDay), strconv.FormatInt(k.Rows, 10), kept})
	}
	if err := l.table([]string{"DATA", "SIZE", "A DAY", "ROWS", "KEPT"}, rows); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "\nThe database has %s", sizeText(v.Bytes))
	if v.Unused > 0 {
		fmt.Fprintf(stdout, ", of which %s are free inside its file", sizeText(v.Unused))
	}
	fmt.Fprintf(stdout, ". %s with %s.\n", count(v.Backups, "backup"), sizeText(v.BackupBytes))
	if v.DiskBytes > 0 {
		fmt.Fprintf(stdout, "%s of %s are free on the disk", sizeText(v.DiskFree), sizeText(v.DiskBytes))
		if v.DaysLeft != nil {
			fmt.Fprintf(stdout, ", which is full in about %s at the pace of the last week", count(*v.DaysLeft, "day"))
		}
		fmt.Fprintln(stdout, ".")
	}
	return nil
}

// sizeText is a number of bytes in the largest unit that leaves a whole one, as the pages write it.
func sizeText(n int64) string {
	f, unit := float64(n), 0
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	for f >= 1024 && unit < len(units)-1 {
		f /= 1024
		unit++
	}
	if unit == 0 || f >= 100 {
		return fmt.Sprintf("%.0f %s", f, units[unit])
	}
	return fmt.Sprintf("%.1f %s", f, units[unit])
}

func growthText(n *int64) string {
	switch {
	case n == nil:
		return ""
	case *n < 0:
		return "-" + sizeText(-*n)
	}
	return "+" + sizeText(*n)
}
