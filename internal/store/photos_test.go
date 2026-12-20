package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// onePNG is the smallest PNG there is, one gray point.
var onePNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x00\x00\x00\x00\x3a\x7e\x9b\x55" +
	"\x00\x00\x00\nIDAT\x78\x9c\x63\x68\x00\x00\x00\x82\x00\x81\x77\xcd\x72\xb6\x00\x00\x00\x00IEND\xae\x42\x60\x82")

// A photo is of one thing, whoever writes it: the store refuses the rest before a database does,
// as not every one of them does.
func TestPhotoOfOneThing(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	_, _, rack := fixture(t, s)
	var dev int64
	write(t, s, func(tx *sql.Tx) (err error) {
		in := device("cam")
		dev, err = s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	for name, in := range map[string]NewPhoto{
		"of both":    {RackID: &rack, DeviceID: &dev},
		"of nothing": {},
		"of no rack": {RackID: ptr(int64(999))},
	} {
		in.Data = onePNG
		err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := s.CreatePhoto(ctx, tx, &in)
			return err
		})
		var f *FieldError
		if !errors.As(err, &f) {
			t.Errorf("a photo %s: %v", name, err)
		}
	}
}

// A backup has the photos in it, files and all, and goes into another database with them.
func TestPhotosInABackup(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	_, _, rack := fixture(t, s)
	// A file of eight megabytes, the largest there is, and more than one of them: a copy writes them
	// in as many statements as a server takes.
	large := append(bytes.Clone(onePNG), bytes.Repeat([]byte{0, 1, 0xff, '\''}, (8<<20-len(onePNG))/4)...)
	write(t, s, func(tx *sql.Tx) error {
		for _, file := range [][]byte{onePNG, large, large} {
			if _, err := s.CreatePhoto(ctx, tx, &NewPhoto{PhotoInput: model.PhotoInput{Caption: "앞면"}, RackID: &rack, By: "someone", Data: file, Small: []byte("\xff\x00small")}); err != nil {
				return err
			}
		}
		return nil
	})
	dest := filepath.Join(t.TempDir(), "backup.db")
	if err := s.Backup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	b, err := openDB(ctx, dest, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	got, n, err := b.ListPhotos(ctx, b.Read(), PhotoFilter{RackID: rack})
	if err != nil || n != 3 || got[2].Caption != "앞면" || got[0].Bytes != int64(len(large)) {
		t.Fatalf("%d photos: %+v, %v", n, got, err)
	}
	if file, hash, err := b.PhotoFile(ctx, b.Read(), got[0].ID, false); err != nil || !bytes.Equal(file, large) || hash != PictureHash(large) {
		t.Errorf("the file is %d bytes, %s: %v", len(file), hash, err)
	}
	if small, _, err := b.PhotoFile(ctx, b.Read(), got[1].ID, true); err != nil || string(small) != "\xff\x00small" {
		t.Errorf("the small one is %q: %v", small, err)
	}
	if s.d == nil {
		return
	}
	// Back into the server they came from.
	if err := s.Replace(ctx, b, &model.AuditEntry{Action: "backup.restore", Entity: "backup"}); err != nil {
		t.Fatal(err)
	}
	if file, _, err := s.PhotoFile(ctx, s.Read(), got[0].ID, false); err != nil || !bytes.Equal(file, large) {
		t.Errorf("after the restore the file is %d bytes: %v", len(file), err)
	}
}
