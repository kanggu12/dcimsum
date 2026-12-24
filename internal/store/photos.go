package store

// Photos of racks and devices. What is said of one is read without its files, which are read one
// at a time when they are asked for.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/picture"
)

// MaxPhotos is the most photos of one rack or device: a page shows them all, and each is up to
// eight megabytes of every backup.
const MaxPhotos = 100

// PhotoFilter chooses photos; the zero value is all of them.
type PhotoFilter struct {
	DeviceID int64
	// RackID is a rack and the devices in it, RoomID a room with its racks and their devices.
	RackID int64
	RoomID int64
	// Q is words that are each in the caption or a name: the device's, the rack's, the room's, or
	// that of who added it.
	Q      string
	Limit  int
	Offset int
}

// photoFrom joins a photo to where it is: the device, the rack it is of or its device is in, and
// that one's room.
const photoFrom = ` FROM photos p LEFT JOIN devices d ON d.id = p.device_id
	LEFT JOIN racks r ON r.id = coalesce(p.rack_id, d.rack_id) LEFT JOIN rooms m ON m.id = r.room_id`

// ListPhotos lists photos, the last one added first, and how many there are in all.
func (s *Store) ListPhotos(ctx context.Context, q querier, f PhotoFilter) ([]model.Photo, int64, error) {
	var conds []string
	var args []any
	add := func(cond string, of ...any) { conds, args = append(conds, cond), append(args, of...) }
	if f.DeviceID != 0 {
		add("p.device_id = ?", f.DeviceID)
	}
	if f.RackID != 0 {
		add("r.id = ?", f.RackID)
	}
	if f.RoomID != 0 {
		add("m.id = ?", f.RoomID)
	}
	for _, w := range strings.Fields(f.Q) {
		like := "%" + likeEscape(w) + "%"
		add(`(p.caption LIKE ? ESCAPE '\' OR p.created_by LIKE ? ESCAPE '\' OR d.name LIKE ? ESCAPE '\' OR r.name LIKE ? ESCAPE '\' OR m.name LIKE ? ESCAPE '\')`, like, like, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int64
	if err := q.QueryRowContext(ctx, "SELECT count(*)"+photoFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	cols := []string{}
	for _, c := range columnsOf(typeFor[model.Photo]()) {
		cols = append(cols, "p."+c.name)
	}
	out, err := queryAll[model.Photo](ctx, q, "SELECT "+strings.Join(cols, ", ")+photoFrom+where+
		" ORDER BY p.id DESC LIMIT "+itoa(pageLimit(f.Limit, MaxPage))+" OFFSET "+itoa(max(f.Offset, 0)), args...)
	if err != nil {
		return nil, 0, err
	}
	return out, total, placePhotos(ctx, q, out)
}

// placePhotos adds the names of where photos are.
func placePhotos(ctx context.Context, q querier, photos []model.Photo) error {
	for start := 0; start < len(photos); start += fillChunk {
		some := photos[start:min(start+fillChunk, len(photos))]
		at := map[int64]*model.Photo{}
		ids := make([]any, len(some))
		for i := range some {
			at[some[i].ID], ids[i] = &some[i], some[i].ID
		}
		rows, err := q.QueryContext(ctx, "SELECT p.id, coalesce(d.name, ''), r.id, coalesce(r.name, ''), m.id, coalesce(m.name, '')"+photoFrom+" WHERE p.id IN ("+marks(len(ids))+")", ids...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var v model.Photo
			if err := rows.Scan(&id, &v.DeviceName, &v.RackID, &v.RackName, &v.RoomID, &v.RoomName); err != nil {
				_ = rows.Close()
				return err
			}
			p := at[id]
			p.DeviceName, p.RackID, p.RackName, p.RoomID, p.RoomName = v.DeviceName, v.RackID, v.RackName, v.RoomID, v.RoomName
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
	}
	return nil
}

// GetPhoto is what is stored of a photo, without its files.
func (s *Store) GetPhoto(ctx context.Context, q querier, id int64) (*model.Photo, error) {
	p, err := queryOne[model.Photo](ctx, q, selectFrom[model.Photo]("photos")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Photo{*p}
	err = placePhotos(ctx, q, one)
	return &one[0], err
}

// PhotoFile is the file of a photo, or the small one for lists, with the hash of the photo. A photo
// without a small one gives its file for both.
func (s *Store) PhotoFile(ctx context.Context, q querier, id int64, small bool) (data []byte, hash string, err error) {
	column := "data"
	if small {
		column = "CASE WHEN length(thumb) > 0 THEN thumb ELSE data END"
	}
	err = q.QueryRowContext(ctx, "SELECT "+column+", hash FROM photos WHERE id = ?", id).Scan(&data, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return data, hash, err
}

// NewPhoto is a photo to add: of a device or of a rack, its file, and the small one, which may be
// empty.
type NewPhoto struct {
	model.PhotoInput
	DeviceID, RackID *int64
	By               string
	Data, Small      []byte
}

// CreatePhoto adds a photo. Its files are stored as they are given: what is to be taken out of them
// is out already (picture.Clean).
func (s *Store) CreatePhoto(ctx context.Context, tx *sql.Tx, in *NewPhoto) (*model.Photo, error) {
	table, column, of := "racks", "rack_id", in.RackID
	if in.DeviceID != nil {
		table, column, of = "devices", "device_id", in.DeviceID
	}
	if (in.DeviceID == nil) == (in.RackID == nil) {
		return nil, &FieldError{Code: "invalid", Field: column, Detail: "a photo is of one rack or of one device"}
	}
	if err := mustExist(ctx, tx, table, of, column); err != nil {
		return nil, err
	}
	var there int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM photos WHERE "+column+" = ?", *of).Scan(&there); err != nil {
		return nil, err
	}
	if there >= MaxPhotos {
		return nil, &FieldError{Code: "too_many_photos", Field: column, Detail: fmt.Sprintf("there are %d photos of it, the most there can be", there)}
	}
	info, err := readPicture(in.Data)
	if err != nil {
		return nil, err
	}
	small := in.Small
	if small == nil {
		small = []byte{}
	}
	now := model.Now()
	id, err := insertID(ctx, tx, `INSERT INTO photos (rack_id, device_id, caption, type, w_px, h_px, bytes, hash, created_by, version, created_at, updated_at, thumb, data)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`,
		in.RackID, in.DeviceID, in.Caption, info.Type, info.W, info.H, len(in.Data), PictureHash(in.Data), in.By, now, now, small, in.Data)
	if err != nil {
		return nil, err
	}
	if err := stays(ctx, tx, "photos", id); err != nil {
		return nil, err
	}
	return s.GetPhoto(ctx, tx, id)
}

// UpdatePhoto changes what is said of a photo, if it is still at version.
func (s *Store) UpdatePhoto(ctx context.Context, tx *sql.Tx, id, version int64, in *model.PhotoInput) error {
	return updateRow(ctx, tx, "photos", id, version, in, func() (any, error) { return s.GetPhoto(ctx, seen{tx}, id) })
}

// DeletePhoto deletes a photo, if it is still at version.
func (s *Store) DeletePhoto(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "photos", id, version, func() (any, error) { return s.GetPhoto(ctx, seen{tx}, id) })
}

// SmallSide is how long the long side of a photo's small one is, in pixels.
const SmallSide = 480

// CleanPhoto is the file of a photo with nothing in it but the picture, and its small one. What is
// no picture, or too large, is a problem of the field file.
func CleanPhoto(data []byte) (file, small []byte, err error) {
	if _, err := readPicture(data); err != nil {
		return nil, nil, err
	}
	if file, err = picture.Clean(data); err == nil {
		small, err = picture.Small(file, SmallSide)
	}
	if err != nil {
		return nil, nil, &FieldError{Code: "not_a_picture", Field: "file", Detail: err.Error()}
	}
	return file, small, nil
}
