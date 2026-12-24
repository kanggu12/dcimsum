package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/picture"
	"github.com/kanggu12/dcimsum/internal/store"
)

// photoBody is a photo to add.
type photoBody struct {
	Caption  string `json:"caption,omitempty" maxLength:"500" doc:"What is to be seen on it."`
	DeviceID *int64 `json:"device_id,omitempty" minimum:"1" doc:"The device it is of. Either this or rack_id."`
	RackID   *int64 `json:"rack_id,omitempty" minimum:"1" doc:"The rack it is of."`
	File     []byte `json:"file" doc:"The photo: PNG, JPEG or WebP, at most 8 MB and 64 megapixels. Only the picture in it is stored: where, when and with what it was taken is left out, and so is its color profile."`
}

// registerPhotos declares the photos of racks and devices: the list, the files, and adding,
// captioning and deleting them.
func (s *Server) registerPhotos(api huma.API) {
	type ListInput struct {
		DeviceID int64  `query:"device_id" minimum:"0" doc:"Only the photos of this device."`
		RackID   int64  `query:"rack_id" minimum:"0" doc:"Only the photos of this rack and of the devices in it."`
		RoomID   int64  `query:"room_id" minimum:"0" doc:"Only the photos of the racks in this room and of the devices in them."`
		Q        string `query:"q" maxLength:"200" doc:"Words that are each in the caption or in the name of the device, the rack, the room or the person who added it."`
		Limit    int    `query:"limit" minimum:"0" maximum:"1000" default:"100"`
		Offset   int    `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listPhotos", http.MethodGet, "/photos", viewer, "List photos of racks and devices, the last one added first", "Photos"),
		func(ctx context.Context, in *ListInput) (*List[model.Photo], error) {
			items, total, err := s.store.ListPhotos(ctx, s.store.Read(), store.PhotoFilter{DeviceID: in.DeviceID, RackID: in.RackID, RoomID: in.RoomID, Q: in.Q, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[model.Photo]{Body: Page[model.Photo]{Items: nonNil(items), Total: total}}, nil
		})

	huma.Register(api, op("getPhoto", http.MethodGet, "/photos/{id}", viewer, "Get a photo, without its file", "Photos"),
		func(ctx context.Context, in *IDInput) (*One[model.Photo], error) {
			p, err := s.store.GetPhoto(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[model.Photo]{ETag: etag(p.Version), Body: p}, nil
		})

	type FileInput struct {
		IDInput
		PictureAsked
	}
	file := func(small bool, part string) func(context.Context, *FileInput) (*pictureFile, error) {
		return func(ctx context.Context, in *FileInput) (*pictureFile, error) {
			data, hash, err := s.store.PhotoFile(ctx, s.store.Read(), in.ID, small)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			info, err := picture.Read(data)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return in.answer(data, info.Type, hash, part, "photo-"+itoa(int(in.ID))), nil
		}
	}
	whole := op("getPhotoFile", http.MethodGet, "/photos/{id}/file", viewer, "The file of a photo", "Photos")
	whole.Responses = pictureAnswers("The photo.")
	huma.Register(api, whole, file(false, ""))
	small := op("getPhotoThumbnail", http.MethodGet, "/photos/{id}/thumbnail", viewer, "A small picture of a photo, for lists", "Photos")
	small.Responses = pictureAnswers("A JPEG with a long side of 480 pixels, or the photo itself when the server does not read its kind (WebP) or it has more than 16 megapixels.")
	huma.Register(api, small, file(true, "-small"))

	post := op("createPhoto", http.MethodPost, "/photos", operator, "Add a photo to a rack or a device", "Photos")
	post.DefaultStatus = http.StatusCreated
	takesUpTo(&post, maxPictureBody)
	huma.Register(api, post, func(ctx context.Context, in *CreateInput[photoBody]) (*One[model.Photo], error) {
		// Before the write, which others wait for.
		data, small, err := store.CleanPhoto(in.Body.File)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		add := &store.NewPhoto{PhotoInput: model.PhotoInput{Caption: strings.TrimSpace(in.Body.Caption)}, DeviceID: in.Body.DeviceID, RackID: in.Body.RackID, Data: data, Small: small}
		if p := principal(ctx); p != nil {
			add.By = p.Actor()
		}
		var out *model.Photo
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if out, err = s.store.CreatePhoto(ctx, tx, add); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "photo", ID: out.ID, Summary: photoOf(out), After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.Photo]{ETag: etag(out.Version), Body: out}, nil
	})

	huma.Register(api, op("updatePhoto", http.MethodPut, "/photos/{id}", operator, "Change the caption of a photo", "Photos"),
		func(ctx context.Context, in *WriteInput[model.PhotoInput]) (*One[model.Photo], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			in.Body.Caption = strings.TrimSpace(in.Body.Caption)
			var out *model.Photo
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				was, err := s.store.GetPhoto(ctx, store.Seen(tx), in.ID)
				if err != nil {
					return nil, err
				}
				if err := s.store.UpdatePhoto(ctx, tx, in.ID, version, &in.Body); err != nil {
					return nil, err
				}
				if out, err = s.store.GetPhoto(ctx, store.Seen(tx), in.ID); err != nil {
					return nil, err
				}
				return &edit{Action: "update", Entity: "photo", ID: in.ID, Summary: photoOf(out), Before: was, After: out}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.Photo]{ETag: etag(out.Version), Body: out}, nil
		})

	del := op("deletePhoto", http.MethodDelete, "/photos/{id}", operator, "Delete a photo", "Photos")
	del.DefaultStatus = http.StatusNoContent
	huma.Register(api, del, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			was, err := s.store.GetPhoto(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.DeletePhoto(ctx, tx, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "photo", ID: in.ID, Summary: photoOf(was), Before: was}, nil
		})
		return nil, err
	})
}

// photoOf names a photo in the audit log: what it is of, and its caption.
func photoOf(p *model.Photo) string {
	name := p.RackName
	if p.DeviceID != nil {
		name = p.DeviceName
	}
	if p.Caption != "" {
		name += ": " + p.Caption
	}
	return name
}
