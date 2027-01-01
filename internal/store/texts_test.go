package store

import (
	"context"
	"database/sql"
	"regexp"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Every column in which people write is looked through for pictures: one that is not would lose them after a month.
func TestWrittenColumnsAreKnown(t *testing.T) {
	s := open(t)
	// What has such a name and is written by the program, each with what it is.
	byProgram := map[string]string{
		"jobs.summary": "what a job did", "runs.error_detail": "", "scan_finds.sign_in_detail": "", "power_actions.error_detail": "", "fact_missing.reason": "",
		"issues.detail": "what was found", "alert_channels.read_detail": "", "alert_sends.detail": "", "audit.summary": "the name of a thing",
		"clusters.detail": "how the last reading went", "cluster_nodes.reason": "the scheduler's own", "netboxes.detail": "", "netbox_runs.detail": "",
		"power_steps.detail": "", "secret_stores.detail": "", "events.body": "", "rma_items.detail": "",
	}
	like := regexp.MustCompile(`^(.*_)?(note|notes|text|description|summary|impact|lessons|reason|whys|fault|detail|body|comment|remarks?|plan|issue|said)$`)
	if s.kind != SQLite {
		t.Skip("the schema is read from SQLite")
	}
	rows, err := s.Read().QueryContext(context.Background(), "SELECT m.name, c.name FROM sqlite_schema m JOIN pragma_table_info(m.name) c WHERE m.type = 'table' AND c.type = 'TEXT' ORDER BY 1, 2")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	there := map[string]bool{}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		there[table+"."+column] = true
		known := false
		for _, c := range written[table] {
			known = known || c == column
		}
		if _, ok := byProgram[table+"."+column]; like.MatchString(column) && !known && !ok {
			t.Errorf("%s.%s: is it a text that people write? It belongs in written then", table, column)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for table, columns := range written {
		for _, c := range columns {
			if !there[table+"."+c] {
				t.Errorf("there is no %s.%s", table, c)
			}
		}
	}
}

func TestPicturesOfTexts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	add := func() (p *model.TextPicture) {
		t.Helper()
		data, small, err := CleanPhoto(onePNG)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Write(ctx, func(tx *sql.Tx) error { p, err = s.CreateTextPicture(ctx, tx, data, small, "ops"); return err }); err != nil {
			t.Fatal(err)
		}
		return p
	}
	kept, inList, over, young := add(), add(), add(), add()
	if !regexp.MustCompile(`^/pictures/1x1-[a-z0-9]{20}$`).MatchString(kept.Src) || kept.Src == over.Src {
		t.Errorf("the name of a picture: %q %q", kept.Src, over.Src)
	}
	now := time.Now()
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "Seoul", Description: "From the gate:\n\n![the gate](" + kept.Src + "#w50)\n\nand on."}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO rcas (title, started_at, created_at, updated_at) VALUES ('a', 1, 1, 1)"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO rca_causes (rca_id, seq, role, text, whys) SELECT id, 1, 'root', 'b', ? FROM rcas`, model.Lines{"![](" + inList.Src + ")"}); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE text_pictures SET created_at = ?, unused_since = ? WHERE id <> ?", now.Add(-31*24*time.Hour).UnixMilli(), now.Add(-31*24*time.Hour).UnixMilli(), young.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.PruneTextPictures(ctx, now); err != nil || n != 1 {
		t.Fatalf("deleted %d of them: %v", n, err)
	}
	for _, c := range []struct {
		p    *model.TextPicture
		want error
	}{{kept, nil}, {inList, nil}, {young, nil}, {over, ErrNotFound}} {
		data, err := s.TextPictureFile(ctx, s.Read(), c.p.Key, false)
		if err != c.want || (err == nil && int64(len(data)) != c.p.Bytes) {
			t.Errorf("%s: %d bytes of %d, %v", c.p.Key, len(data), c.p.Bytes, err)
		}
	}
	// Nothing is left to look for.
	if n, err := s.PruneTextPictures(ctx, now); err != nil || n != 0 {
		t.Errorf("a second time %d: %v", n, err)
	}
	// One that was in a text for long stays for a month from when it is taken out, and for good once it is back.
	say := func(text string) {
		t.Helper()
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "UPDATE sites SET description = ?", text)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	there := func(after time.Duration, want bool) {
		t.Helper()
		if _, err := s.PruneTextPictures(ctx, now.Add(after)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.TextPictureFile(ctx, s.Read(), kept.Key, false); (err == nil) != want {
			t.Errorf("after %s: %v", after, err)
		}
	}
	const day = 24 * time.Hour
	say("")
	there(0, true)
	there(29*day, true)
	say("![](" + kept.Src + ")")
	there(31*day, true)
	say("")
	there(32*day, true)
	there(61*day, true)
	there(63*day, false)
}
