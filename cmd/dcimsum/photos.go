package main

// The commands for photos of racks and devices: listing them, adding files, saving them into a
// folder, and changing what is said of one.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/kanggu12/dcimsum/internal/picture"
)

// photo is the part of a photo these commands read.
type photo struct {
	ID      int64  `json:"id"`
	Version int64  `json:"version"`
	Caption string `json:"caption"`
	Type    string `json:"type"`
	WPx     int64  `json:"w_px"`
	HPx     int64  `json:"h_px"`
	Bytes   int64  `json:"bytes"`
	By      string `json:"created_by"`
	At      string `json:"created_at"`
	Device  string `json:"device_name"`
	Rack    string `json:"rack_name"`
	Room    string `json:"room_name"`
}

// file is the name a photo is saved under: what it is of and its number, with nothing in it that
// leads elsewhere, as the names are the server's.
func (p *photo) file() string {
	of := p.Device
	if of == "" {
		of = p.Rack
	}
	of = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, of)
	kind := map[string]string{"image/png": "png", "image/webp": "webp"}[p.Type]
	if kind == "" {
		kind = "jpg"
	}
	return fmt.Sprintf("%s-%d.%s", strings.TrimLeft(of, "."), p.ID, kind)
}

// photosCmd lists photos, and saves them.
func photosCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum photos", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dev := fs.String("device", "", "only the photos of this device")
	inRack := fs.String("rack", "", "only the photos of this rack and of the devices in it")
	in := fs.String("room", "", "only the photos of this room; with --rack, the room it is in")
	to := fs.String("out", "", "save the photos into this folder, which is made when it is not there")
	asJSON := fs.Bool("json", false, "print JSON, one array, for scripts")
	text, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if len(text) > 0 {
		q.Set("q", strings.Join(text, " "))
	}
	if *inRack != "" {
		r, err := c.rackNamed(*inRack, *in)
		if err != nil {
			return err
		}
		q.Set("rack_id", strconv.FormatInt(r.ID, 10))
	} else if *in != "" {
		r, err := findRoom(c, *in)
		if err != nil {
			return err
		}
		q.Set("room_id", strconv.FormatInt(r.ID, 10))
	}
	if *dev != "" {
		id, err := findDevice(c, *dev)
		if err != nil {
			return err
		}
		q.Set("device_id", strconv.FormatInt(id, 10))
	}
	raw, err := listAll(c, "/photos", q)
	if err != nil {
		return err
	}
	photos, err := readAs[photo](raw)
	if err != nil {
		return err
	}
	if *to != "" {
		if err := os.MkdirAll(*to, 0o755); err != nil {
			return err
		}
		for _, p := range photos {
			if err := saveTo(filepath.Join(*to, p.file()), stderr, func(w io.Writer) error {
				_, err := c.do(http.MethodGet, fmt.Sprintf("/photos/%d/file", p.ID), nil, w)
				return err
			}); err != nil {
				return err
			}
		}
	}
	if *asJSON {
		return printItems(stdout, raw)
	}
	if *to != "" {
		fmt.Fprintln(stderr, count(int64(len(photos)), "photo"))
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tROOM\tRACK\tDEVICE\tCAPTION\tPIXELS\tKB\tADDED\tBY")
	for _, p := range photos {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%d x %d\t%d\t%s\t%s\n", p.ID, visible(p.Room), visible(p.Rack), visible(p.Device), visible(p.Caption),
			p.WPx, p.HPx, (p.Bytes+1023)/1024, when(p.At), visible(p.By))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(stderr, count(int64(len(photos)), "photo"))
	return nil
}

// addPhotosCmd adds files as photos of a rack or a device.
func addPhotosCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum add-photos", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dev := fs.String("device", "", "the device they are of")
	inRack := fs.String("rack", "", "the rack they are of")
	in := fs.String("room", "", "with --rack, the room of it")
	caption := fs.String("caption", "", "what is to be seen on them")
	files, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(files) == 0 || (*dev == "") == (*inRack == "") {
		return errors.New("give PNG, JPEG or WebP files and what they are of: dcimsum add-photos FILE... --rack NAME, or --device NAME")
	}
	// All are read first, so that a file that is none of these adds nothing.
	data := make([][]byte, len(files))
	for i, name := range files {
		if data[i], err = os.ReadFile(name); err != nil {
			return err
		}
		if _, err := picture.Read(data[i]); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	body := map[string]any{"caption": *caption}
	of := ""
	if *dev != "" {
		id, err := findDevice(c, *dev)
		if err != nil {
			return err
		}
		body["device_id"], of = id, *dev
	} else {
		r, err := c.rackNamed(*inRack, *in)
		if err != nil {
			return err
		}
		body["rack_id"], of = r.ID, r.Name
	}
	for i, name := range files {
		body["file"] = data[i]
		var p photo
		if _, err := c.do(http.MethodPost, "/photos", body, &p); err != nil {
			if i > 0 {
				return fmt.Errorf("%d photos added before this; %s: %w", i, name, err)
			}
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Fprintf(stdout, "Added %s to %s as photo %d, %d x %d pixels.\n", name, visible(of), p.ID, p.WPx, p.HPx)
	}
	return nil
}

// addPicturesCmd sends pictures to put into texts and prints the line of Markdown for each.
func addPicturesCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum add-pictures", flag.ContinueOnError)
	fs.SetOutput(stderr)
	files, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("give PNG, JPEG or WebP files: dcimsum add-pictures FILE... prints the line for each")
	}
	data := make([][]byte, len(files))
	for i, name := range files {
		if data[i], err = os.ReadFile(name); err != nil {
			return err
		}
		if _, err := picture.Read(data[i]); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	for i, name := range files {
		var p struct {
			Src string `json:"src"`
		}
		if _, err := c.do(http.MethodPost, "/pictures", map[string]any{"file": data[i]}, &p); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		// A name as it stands in Markdown: what would end it there is left out.
		base := filepath.Base(name)
		alt := strings.Map(func(r rune) rune {
			if strings.ContainsRune("[]\\\n\r", r) {
				return -1
			}
			return r
		}, strings.TrimSuffix(base, filepath.Ext(base)))
		fmt.Fprintf(stdout, "![%s](%s)\n", visible(alt), p.Src)
	}
	return nil
}

// setPhotoCmd changes the caption of a photo, or deletes it.
func setPhotoCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dcimsum set-photo", flag.ContinueOnError)
	fs.SetOutput(stderr)
	caption := fs.String("caption", "", "what is to be seen on it")
	remove := fs.Bool("delete", false, "delete the photo")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	said := false
	fs.Visit(func(f *flag.Flag) { said = said || f.Name == "caption" })
	if len(names) != 1 || said == *remove {
		return errors.New("give the number of a photo and one change: dcimsum set-photo ID --caption TEXT, or --delete")
	}
	id, err := strconv.ParseInt(names[0], 10, 64)
	if err != nil || id < 1 {
		return fmt.Errorf("%q is not the number of a photo (dcimsum photos lists them)", names[0])
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	at := fmt.Sprintf("/photos/%d", id)
	var p photo
	if _, err := c.do(http.MethodGet, at, nil, &p); err != nil {
		// Named, as the other commands name what they did not find.
		if ae := (*apiError)(nil); errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			return fmt.Errorf("there is no photo %d (dcimsum photos lists them)", id)
		}
		return err
	}
	if *remove {
		if _, err := c.ask(http.MethodDelete, at, p.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted photo %d.\n", id)
		return nil
	}
	if _, err := c.ask(http.MethodPut, at, p.Version, map[string]any{"caption": *caption}, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Changed the caption of photo %d.\n", id)
	return nil
}
