package gallery

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monbooru/monbooru/internal/db"
	"github.com/monbooru/monbooru/internal/tags"
)

func TestSyncReconciliationOrder(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "gallery.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.Bootstrap(database); err != nil {
		t.Fatal(err)
	}
	h := Handle{
		GalleryPath:    t.TempDir(),
		ThumbnailsPath: t.TempDir(),
		DB:             database,
		TagSvc:         tags.New(database, func() {}),
	}

	writePNG := func(name string, width int, mtime int64) {
		t.Helper()
		path := filepath.Join(h.GalleryPath, name)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		encodeErr := png.Encode(f, image.NewRGBA(image.Rect(0, 0, width, 8)))
		closeErr := f.Close()
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
		stamp := time.Unix(mtime, 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	imageID := func(name string) int64 {
		t.Helper()
		var id int64
		err := database.Read.QueryRow(
			"SELECT image_id FROM image_paths WHERE path = ?",
			filepath.Join(h.GalleryPath, name),
		).Scan(&id)
		if err != nil {
			t.Fatalf("look up %s: %v", name, err)
		}
		return id
	}
	sync := func() SyncResult {
		t.Helper()
		result, err := Sync(t.Context(), h, 0, Naming{}, func(int, int, string) {}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	const baseTime = 1700000000
	writePNG("canonical.png", 8, baseTime)
	writePNG("copy.png", 8, baseTime+10)
	sync()
	originalID := imageID("canonical.png")
	if id := imageID("copy.png"); id != originalID {
		t.Fatalf("copy image ID = %d, want %d", id, originalID)
	}

	// The copy is older, but the canonical path must claim the new bytes.
	writePNG("copy.png", 9, baseTime+20)
	writePNG("canonical.png", 9, baseTime+60)
	writePNG("a-newest.png", 10, baseTime+50)
	writePNG("b-tie.png", 11, baseTime+40)
	writePNG("c-tie.png", 12, baseTime+40)
	writePNG("z-oldest.png", 13, baseTime+30)
	result := sync()
	if result.Edited != 1 || result.Added != 4 || result.Conflicts != 0 {
		t.Fatalf("unexpected sync result: %+v", result)
	}
	for _, name := range []string{"canonical.png", "copy.png"} {
		if id := imageID(name); id != originalID {
			t.Errorf("%s image ID = %d, want %d", name, id, originalID)
		}
	}

	previous := originalID
	for _, name := range []string{"z-oldest.png", "b-tie.png", "c-tie.png", "a-newest.png"} {
		id := imageID(name)
		if id <= previous {
			t.Errorf("%s image ID = %d, want greater than %d", name, id, previous)
		}
		previous = id
	}
}
