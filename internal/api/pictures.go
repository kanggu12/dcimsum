package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// maxPictureBody holds a picture of the largest size taken, as base64 in JSON. It comes so and not
// as it is, as every body of the API: see jsonBody.
const maxPictureBody = 12 << 20

// pictureBody is a picture to put under a plan, or a change of where the one there lies.
type pictureBody struct {
	File    []byte `json:"file,omitempty" doc:"The picture: PNG, JPEG or WebP, at most 8 MB and 64 megapixels. Left out, the one there stays and only its place changes."`
	XMM     *int64 `json:"x_mm,omitempty" minimum:"-1000000" maximum:"2000000" doc:"Its left edge on the floor. Left out, as are the others, it stays as it is; a new picture is put in the middle of the room, as large as it goes in whole."`
	YMM     *int64 `json:"y_mm,omitempty" minimum:"-1000000" maximum:"2000000"`
	WidthMM *int64 `json:"width_mm,omitempty" minimum:"10" maximum:"2000000" doc:"How wide it is on the floor; its depth follows."`
	Opacity *int64 `json:"opacity,omitempty" minimum:"5" maximum:"100" doc:"In percent; 50 for a new picture."`
}

// on is a place with what the body gives of it.
func (b *pictureBody) on(in model.RoomPictureInput) model.RoomPictureInput {
	for to, v := range map[*int64]*int64{&in.XMM: b.XMM, &in.YMM: b.YMM, &in.WidthMM: b.WidthMM, &in.Opacity: b.Opacity} {
		if v != nil {
			*to = *v
		}
	}
	return in
}

// pictureFile is a file of someone's as an answer, to be looked at and nothing else.
type pictureFile struct {
	Status       int
	ETag         string `header:"ETag"`
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Policy       string `header:"Content-Security-Policy"`
	Disposition  string `header:"Content-Disposition"`
	Body         []byte
}

// PictureAsked is how a file is asked for: by the hash it is known to have, or with the tag of the
// one that is kept.
type PictureAsked struct {
	Hash  string `query:"v" maxLength:"64" doc:"The picture's hash: with it the answer may be kept for good, as another picture has another."`
	Known string `header:"If-None-Match" doc:"The ETag of the file that is there already: if it is still the one, the answer is 304 without it."`
}

// answer is the file as it goes out. Opened by itself, it may run and load nothing. The tag is the
// hash, with part for a second file of the same hash.
func (in *PictureAsked) answer(data []byte, kind, hash, part, name string) *pictureFile {
	out := &pictureFile{Status: http.StatusOK, ETag: `"` + hash + part + `"`, ContentType: kind, CacheControl: "private, no-cache",
		Policy: "default-src 'none'; sandbox", Disposition: `inline; filename="` + name + "." + strings.TrimPrefix(kind, "image/") + `"`, Body: data}
	if in.Hash == hash {
		out.CacheControl = "private, max-age=31536000, immutable"
	}
	if in.Known == out.ETag {
		out.Status, out.Body = http.StatusNotModified, nil
	}
	return out
}

// pictureAnswers describes the answers of an operation that gives a file.
func pictureAnswers(what string) map[string]*huma.Response {
	bytes := &huma.MediaType{Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}}
	return map[string]*huma.Response{
		"200": {Description: what, Content: map[string]*huma.MediaType{"image/png": bytes, "image/jpeg": bytes, "image/webp": bytes}},
		"304": {Description: "The file of the tag in If-None-Match is still the one."},
	}
}

// registerPictures declares the picture under a room's plan: the file itself to look at, and
// putting, moving and taking it.
func (s *Server) registerPictures(api huma.API) {
	get := op("getRoomPicture", http.MethodGet, "/rooms/{id}/picture", viewer, "The picture under a room's plan, the file itself", "Places")
	get.Responses = pictureAnswers("The picture, as it was put in.")
	type FileInput struct {
		IDInput
		PictureAsked
	}
	huma.Register(api, get, func(ctx context.Context, in *FileInput) (*pictureFile, error) {
		data, kind, err := s.store.RoomPictureFile(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return in.answer(data, kind, store.PictureHash(data), "", "plan-"+itoa(int(in.ID))), nil
	})

	type PutInput struct {
		ID      int64  `path:"id" minimum:"1"`
		IfMatch string `header:"If-Match" doc:"The version of the picture there now, when there is one."`
		Body    pictureBody
	}
	put := op("putRoomPicture", http.MethodPut, "/rooms/{id}/picture", operator, "Put a picture under a room's plan, or move the one there", "Places")
	takesUpTo(&put, maxPictureBody)
	huma.Register(api, put, func(ctx context.Context, in *PutInput) (*One[model.RoomPicture], error) {
		var out *model.RoomPicture
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			room, err := s.store.GetRoom(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			e := &edit{Action: "create", Entity: "room_picture", ID: in.ID, Summary: room.Name}
			if was := room.Picture; was != nil {
				version, err := ifMatch(in.IfMatch)
				if err != nil {
					return nil, err
				}
				place := in.Body.on(was.RoomPictureInput)
				if err := s.store.UpdateRoomPicture(ctx, tx, in.ID, version, in.Body.File, &place); err != nil {
					return nil, err
				}
				e.Action, e.Before = "update", was
			} else {
				if len(in.Body.File) == 0 {
					return nil, &store.FieldError{Code: "required", Field: "file", Detail: "the room has no picture yet: give one"}
				}
				// Its size is not known before it is stored, so it goes in anywhere first.
				if err := s.store.CreateRoomPicture(ctx, tx, in.ID, in.Body.File, &model.RoomPictureInput{WidthMM: room.WidthMM, Opacity: 50}); err != nil {
					return nil, err
				}
				now, err := s.store.GetRoomPicture(ctx, store.Seen(tx), in.ID)
				if err != nil {
					return nil, err
				}
				place := in.Body.on(store.FitPicture(room, now.WPx, now.HPx))
				if err := s.store.UpdateRoomPicture(ctx, tx, in.ID, now.Version, nil, &place); err != nil {
					return nil, err
				}
			}
			if out, err = s.store.GetRoomPicture(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			e.After = out
			return e, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.RoomPicture]{ETag: etag(out.Version), Body: out}, nil
	})

	del := op("deleteRoomPicture", http.MethodDelete, "/rooms/{id}/picture", operator, "Take the picture from under a room's plan", "Places")
	del.DefaultStatus = http.StatusNoContent
	huma.Register(api, del, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			room, err := s.store.GetRoom(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if room.Picture == nil {
				return nil, store.ErrNotFound
			}
			if err := s.store.DeleteRoomPicture(ctx, tx, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "room_picture", ID: in.ID, Summary: room.Name, Before: room.Picture}, nil
		})
		return nil, err
	})
}
