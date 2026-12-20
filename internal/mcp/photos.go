package mcp

import (
	"cmp"
	"context"
	"encoding/base64"
	"mime"
	"net/http"
)

// photoTools look at the photos of racks and devices.
func photoTools() []*tool {
	return []*tool{
		define("list_photos", "List photos",
			"Lists the photos of racks and devices with their captions, the last one added first.",
			reads, viewer, listPhotos),
		define("show_photo", "Show a photo",
			"Shows one photo, small, as a picture: its long side has 480 pixels.",
			reads, viewer, showPhoto),
	}
}

// photo is a photo as the API has it.
type photo struct {
	ID         int64  `json:"id"`
	Caption    string `json:"caption"`
	DeviceName string `json:"device_name"`
	RackName   string `json:"rack_name"`
	RoomName   string `json:"room_name"`
	WPx        int64  `json:"w_px"`
	HPx        int64  `json:"h_px"`
	Bytes      int64  `json:"bytes"`
	CreatedAt  string `json:"created_at"`
	CreatedBy  string `json:"created_by"`
}

// photoRow is a photo in an answer.
type photoRow struct {
	ID      int64  `json:"id"`
	Caption string `json:"caption"`
	Device  string `json:"device"`
	Rack    string `json:"rack"`
	Room    string `json:"room"`
	Width   int64  `json:"width_px"`
	Height  int64  `json:"height_px"`
	Added   string `json:"added_at"`
	By      string `json:"added_by"`
	// File is where the photo itself is: a tool shows the small one alone.
	File string `json:"file"`
}

func (p *photo) row() photoRow {
	return photoRow{ID: p.ID, Caption: p.Caption, Device: p.DeviceName, Rack: p.RackName, Room: p.RoomName, Width: p.WPx, Height: p.HPx,
		Added: p.CreatedAt, By: p.CreatedBy, File: "GET /api/v1" + byID("/photos", p.ID, "/file")}
}

type listPhotosInput struct {
	Query string `json:"query,omitempty" maxLength:"200" doc:"Words in the caption or in the name of the device, the rack, the room or the person who added it."`
	Scope
	Pages
}

func listPhotos(ctx context.Context, c *call, in *listPhotosInput) (any, error) {
	device, rack, room, err := in.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var page paged[photo]
	if err := c.get(ctx, "/photos", query("q", in.Query, "device_id", num(device), "rack_id", num(rack), "room_id", num(room),
		"limit", num(in.size()), "offset", num(in.Offset)), &page); err != nil {
		return nil, err
	}
	out := make([]photoRow, len(page.Items))
	for i := range page.Items {
		out[i] = page.Items[i].row()
	}
	return &list{total: page.Total, rows: rows(out), offset: in.Offset, narrow: "limit, device, rack, room and query"}, nil
}

type showPhotoInput struct {
	Photo int64 `json:"photo" minimum:"1" doc:"The photo's id, from list_photos."`
}

// maxShown is the largest picture put into an answer. A small one is far below; a photo the server
// made no small one of comes whole.
const maxShown = 1 << 20

// seen is an answer with a picture beside its text.
type seen struct {
	about any
	kind  string
	data  []byte
}

// content is the parts of the answer, as the protocol has them.
func (s *seen) content() ([]map[string]any, error) {
	text, err := render(s.about)
	if err != nil {
		return nil, err
	}
	out := content(text)
	if len(s.data) > 0 {
		out = append(out, map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(s.data), "mimeType": s.kind})
	}
	return out, nil
}

func showPhoto(ctx context.Context, c *call, in *showPhotoInput) (any, error) {
	var p photo
	if err := c.get(ctx, byID("/photos", in.Photo), nil, &p); err != nil {
		return nil, err
	}
	resp, err := c.request(ctx, &Request{Method: http.MethodGet, Path: byID("/photos", in.Photo, "/thumbnail")})
	if err != nil {
		return nil, err
	}
	if len(resp.Body) > maxShown {
		return map[string]any{"photo": p.row(), "note": "There is no small picture of this photo. A request for its file, with a token, fetches it."}, nil
	}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return &seen{about: map[string]any{"photo": p.row()}, kind: cmp.Or(kind, "image/jpeg"), data: resp.Body}, nil
}
