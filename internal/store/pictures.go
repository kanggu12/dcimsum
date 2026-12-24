package store

// The picture under a room's plan. What is said of it is read with its room; the file only when
// it is asked for.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/picture"
)

// pictureQuery selects pictures without their files.
var pictureQuery = selectFrom[model.RoomPicture]("room_pictures")

// PictureHash is what a picture's file is known by.
func PictureHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// FitPicture is where a picture lies that was not told where: in the middle of the room, as large
// as it goes in whole.
func FitPicture(room *model.Room, w, h int64) model.RoomPictureInput {
	width := room.WidthMM
	if h*width > room.DepthMM*w {
		width = max(10, room.DepthMM*w/h)
	}
	return model.RoomPictureInput{XMM: (room.WidthMM - width) / 2, YMM: (room.DepthMM - width*h/w) / 2, WidthMM: width, Opacity: 50}
}

// GetRoomPicture is what is stored of a room's picture, without the file.
func (s *Store) GetRoomPicture(ctx context.Context, q querier, roomID int64) (*model.RoomPicture, error) {
	return queryOne[model.RoomPicture](ctx, q, pictureQuery+" WHERE id = ?", roomID)
}

// RoomPictureFile is the file of a room's picture and its media type.
func (s *Store) RoomPictureFile(ctx context.Context, q querier, roomID int64) (data []byte, kind string, err error) {
	err = q.QueryRowContext(ctx, "SELECT data, type FROM room_pictures WHERE id = ?", roomID).Scan(&data, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return data, kind, err
}

// CreateRoomPicture puts a picture under the plan of a room that has none.
func (s *Store) CreateRoomPicture(ctx context.Context, tx *sql.Tx, roomID int64, data []byte, in *model.RoomPictureInput) error {
	if err := mayChange(ctx, tx, "rooms", roomID); err != nil {
		return err
	}
	info, err := readPicture(data)
	if err != nil {
		return err
	}
	now := model.Now()
	_, err = tx.ExecContext(ctx, `INSERT INTO room_pictures (id, type, w_px, h_px, hash, x_mm, y_mm, width_mm, opacity, created_at, updated_at, data)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		roomID, info.Type, info.W, info.H, PictureHash(data), in.XMM, in.YMM, in.WidthMM, in.Opacity, now, now, data)
	return mapError(err)
}

// UpdateRoomPicture moves a room's picture, and takes another file for it when data is not nil,
// if it is still at version.
func (s *Store) UpdateRoomPicture(ctx context.Context, tx *sql.Tx, roomID, version int64, data []byte, in *model.RoomPictureInput) error {
	if err := updateRow(ctx, tx, "room_pictures", roomID, version, in, func() (any, error) { return s.GetRoomPicture(ctx, seen{tx}, roomID) }); err != nil || data == nil {
		return err
	}
	info, err := readPicture(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE room_pictures SET type = ?, w_px = ?, h_px = ?, hash = ?, data = ? WHERE id = ?", info.Type, info.W, info.H, PictureHash(data), data, roomID)
	return mapError(err)
}

// DeleteRoomPicture takes the picture from under a room's plan.
func (s *Store) DeleteRoomPicture(ctx context.Context, tx *sql.Tx, roomID, version int64) error {
	return deleteRow(ctx, tx, "room_pictures", roomID, version, func() (any, error) { return s.GetRoomPicture(ctx, seen{tx}, roomID) })
}

// readPicture is picture.Read with what is wrong as a problem of the file.
func readPicture(data []byte) (picture.Info, error) {
	info, err := picture.Read(data)
	if err != nil {
		if errors.Is(err, picture.ErrUnknown) {
			return info, &FieldError{Code: "not_a_picture", Field: "file", Detail: err.Error()}
		}
		return info, &FieldError{Code: "picture_too_large", Field: "file", Detail: err.Error()}
	}
	return info, nil
}
