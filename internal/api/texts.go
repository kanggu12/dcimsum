package api

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/picture"
	"github.com/kanggu12/dcimsum/internal/store"
)

// textPictureBody is a picture to put into a text.
type textPictureBody struct {
	File []byte `json:"file" doc:"The picture: PNG, JPEG or WebP, at most 8 MB and 64 megapixels. Only the picture in it is stored, as of a photo."`
}

// registerTexts declares the pictures that stand in texts: sending one, and its file.
func (s *Server) registerTexts(api huma.API) {
	post := op("addTextPicture", http.MethodPost, "/pictures", operator, "Add a picture to put into a text", "Photos")
	post.Description += " Notes, descriptions and reports are Markdown. The answer's src names the picture in one of them, as ![the rack from behind](src) on a line of its own. A picture that no text has named for 30 days is deleted."
	post.DefaultStatus = http.StatusCreated
	takesUpTo(&post, maxPictureBody)
	huma.Register(api, post, func(ctx context.Context, in *CreateInput[textPictureBody]) (*One[model.TextPicture], error) {
		// Before the write, which others wait for.
		data, small, err := store.CleanPhoto(in.Body.File)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		by := ""
		if p := principal(ctx); p != nil {
			by = p.Actor()
		}
		var out *model.TextPicture
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			// It is of no place until a text names it, and that text is looked at when it is saved.
			store.Theirs(ctx)
			if out, err = s.store.CreateTextPicture(ctx, tx, data, small, by); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "text_picture", ID: out.ID, Summary: out.Key, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.TextPicture]{Body: out}, nil
	})

	type FileInput struct {
		Key   string `path:"key" maxLength:"64" pattern:"^[0-9]{1,5}x[0-9]{1,5}-[a-z0-9]{16,40}$" doc:"The picture's key: what stands in the text after /pictures/."`
		Small bool   `query:"small" doc:"A JPEG with a long side of 480 pixels, or the picture itself when the server could make none of it."`
		Known string `header:"If-None-Match" doc:"The ETag of the file that is there already: if it is still the one, the answer is 304 without it."`
	}
	get := op("getTextPicture", http.MethodGet, "/pictures/{key}", viewer, "The file of a picture in a text", "Photos")
	get.Responses = pictureAnswers("The picture.")
	huma.Register(api, get, func(ctx context.Context, in *FileInput) (*pictureFile, error) {
		data, err := s.store.TextPictureFile(ctx, s.store.Read(), in.Key, in.Small)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		info, err := picture.Read(data)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		part := ""
		if in.Small {
			part = "-small"
		}
		// The file of a key never changes: a page keeps it for good.
		asked := PictureAsked{Hash: in.Key, Known: in.Known}
		return asked.answer(data, info.Type, in.Key, part, "picture-"+in.Key), nil
	})
}
