package model

// TextPicture is a picture that stands in a text, as a note or a report.
type TextPicture struct {
	ID int64 `db:"id" json:"-"`
	// Key is what it is asked for by.
	Key       string `db:"name" json:"key" doc:"What it is asked for by: its size and what nobody guesses."`
	Src       string `db:"-" json:"src" doc:"How a text names it, on a line of its own: ![what it shows](src). With #w50 after it, it is shown half as wide as the text."`
	Type      string `db:"type" json:"type" enum:"image/png,image/jpeg,image/webp"`
	WPx       int64  `db:"w_px" json:"w_px"`
	HPx       int64  `db:"h_px" json:"h_px"`
	Bytes     int64  `db:"bytes" json:"bytes"`
	CreatedBy string `db:"created_by" json:"created_by"`
	CreatedAt Millis `db:"created_at" json:"created_at"`
}
