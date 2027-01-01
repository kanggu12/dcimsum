package store

// The pictures that stand in the texts people write. A text is Markdown and names one by its key; nothing else says which
// texts those are, so that a picture is there for as long as some text has its name.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// unusedPictures is how long a picture stays from when no text names it any more: one is sent before the text it is for is
// saved, and a text that was changed can be put back from the audit log.
const unusedPictures = 30 * 24 * time.Hour

// written are the columns that people write texts in, by table: also those of a planned device or cable, and of an issue as it
// was, which are JSON.
var written = map[string][]string{
	"sites": {"description"}, "rooms": {"description"}, "racks": {"description"}, "devices": {"description"}, "device_roles": {"description"},
	"cables": {"description"}, "prefixes": {"description"}, "ip_reservations": {"description"}, "teams": {"description"}, "clusters": {"description"},
	"access_paths": {"description"}, "credentials": {"description"}, "gateways": {"description"}, "secret_stores": {"description"},
	"netboxes": {"description"}, "opendcims": {"description"}, "snmp_definitions": {"description"}, "custom_fields": {"description"},
	"power_sources": {"description"}, "power_panels": {"description"}, "power_circuits": {"description"}, "spares": {"description"},
	"field_values": {"value"}, "issues": {"ack_note"}, "quiet_times": {"reason"}, "rack_reservations": {"note"}, "rack_check_items": {"note"},
	"work_orders": {"notes"}, "work_steps": {"text", "plan"}, "firmware_wants": {"note"}, "energy_months": {"note"}, "disposals": {"note"},
	"rmas": {"note"}, "rma_items": {"fault", "issue"}, "rma_notes": {"text"},
	"label_templates": {"logo"}, "rcas": {"summary", "impact", "lessons"}, "rca_causes": {"text", "whys"}, "rca_actions": {"text"}, "rca_issues": {"issue"}, "rca_entries": {"text", "said"},
}

// PicturePath is what stands in a text before the key of a picture.
const PicturePath = "/pictures/"

var pictureIn = regexp.MustCompile(PicturePath + `(\d{1,5}x\d{1,5}-[a-z0-9]{16,40})`)

// pictureKey is a key for a picture of a size.
func pictureKey(w, h int64) (string, error) {
	const signs = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 20)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(signs))))
		if err != nil {
			return "", err
		}
		b[i] = signs[n.Int64()]
	}
	return fmt.Sprintf("%dx%d-%s", w, h, b), nil
}

// CreateTextPicture stores a picture for a text: its file and its small one, as CleanPhoto made them.
func (s *Store) CreateTextPicture(ctx context.Context, tx *sql.Tx, data, small []byte, by string) (*model.TextPicture, error) {
	info, err := readPicture(data)
	if err != nil {
		return nil, err
	}
	if small == nil {
		small = []byte{}
	}
	p := &model.TextPicture{Type: info.Type, WPx: info.W, HPx: info.H, Bytes: int64(len(data)), CreatedBy: by, CreatedAt: model.Now()}
	if p.Key, err = pictureKey(info.W, info.H); err != nil {
		return nil, err
	}
	p.Src = PicturePath + p.Key
	p.ID, err = insertID(ctx, tx, "INSERT INTO text_pictures (name, type, w_px, h_px, bytes, created_by, created_at, unused_since, thumb, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		p.Key, p.Type, p.WPx, p.HPx, p.Bytes, p.CreatedBy, p.CreatedAt, p.CreatedAt, small, data)
	return p, err
}

// TextPictureFile is the file of a picture in a text, or its small one: that is the file itself where none could be made.
func (s *Store) TextPictureFile(ctx context.Context, q querier, key string, small bool) ([]byte, error) {
	column := "data"
	if small {
		column = "CASE WHEN length(thumb) > 0 THEN thumb ELSE data END"
	}
	var data []byte
	err := q.QueryRowContext(ctx, "SELECT "+column+" FROM text_pictures WHERE name = ?", key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return data, err
}

// picturesIn adds to named the keys of the pictures that the texts of a column name.
func picturesIn(ctx context.Context, q querier, table, column string, named map[string]bool) error {
	rows, err := q.QueryContext(ctx, "SELECT "+column+" FROM "+table+" WHERE "+column+" LIKE ?", "%"+PicturePath+"%")
	if err != nil {
		return err
	}
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			_ = rows.Close()
			return err
		}
		for _, m := range pictureIn.FindAllStringSubmatch(text, -1) {
			named[m[1]] = true
		}
	}
	return errors.Join(rows.Err(), rows.Close())
}

// namedPictures are the keys of the pictures that the texts of any table name.
func namedPictures(ctx context.Context, q querier) (map[string]bool, error) {
	named := map[string]bool{}
	for table, columns := range written {
		for _, c := range columns {
			if err := picturesIn(ctx, q, table, c, named); err != nil {
				return nil, err
			}
		}
	}
	return named, nil
}

// PruneTextPictures notes which pictures no text names any more, deletes those of which that was noted a month ago, and
// says how many that were.
func (s *Store) PruneTextPictures(ctx context.Context, now time.Time) (int64, error) {
	rows, err := s.Read().QueryContext(ctx, "SELECT id, name, unused_since FROM text_pictures")
	if err != nil {
		return 0, err
	}
	type kept struct {
		name  string
		since sql.NullInt64
	}
	all := map[int64]kept{}
	for rows.Next() {
		var id int64
		var k kept
		if err := rows.Scan(&id, &k.name, &k.since); err != nil {
			_ = rows.Close()
			return 0, err
		}
		all[id] = k
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(all) == 0 {
		return 0, err
	}
	named, err := namedPictures(ctx, s.Read())
	if err != nil {
		return 0, err
	}
	before := now.Add(-unusedPictures).UnixMilli()
	var unused, used, over []any
	for id, k := range all {
		switch {
		case named[k.name] && k.since.Valid:
			used = append(used, id)
		case named[k.name]:
		case !k.since.Valid:
			unused = append(unused, id)
		case k.since.Int64 < before:
			over = append(over, id)
		}
	}
	if len(unused)+len(used)+len(over) == 0 {
		return 0, nil
	}
	var gone int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		gone = 0
		if len(over) > 0 {
			// Once more in the write: a text that names one of them may have been saved since.
			again, err := namedPictures(ctx, tx)
			if err != nil {
				return err
			}
			over = slices.DeleteFunc(over, func(id any) bool { return again[all[id.(int64)].name] })
		}
		for _, do := range []struct {
			query string
			ids   []any
		}{
			{"UPDATE text_pictures SET unused_since = " + strconv.FormatInt(now.UnixMilli(), 10) + " WHERE id IN (", unused},
			{"UPDATE text_pictures SET unused_since = NULL WHERE id IN (", used},
			{"DELETE FROM text_pictures WHERE id IN (", over},
		} {
			for some := range slices.Chunk(do.ids, fillChunk) {
				res, err := tx.ExecContext(ctx, do.query+marks(len(some))+")", some...)
				if err != nil {
					return err
				}
				if strings.HasPrefix(do.query, "DELETE") {
					n, err := res.RowsAffected()
					if err != nil {
						return err
					}
					gone += n
				}
			}
		}
		return nil
	})
	return gone, err
}
