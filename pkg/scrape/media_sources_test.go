package scrape

import (
	"path/filepath"
	"testing"
)

func TestMediaSourcesCRUD(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.SaveMediaSource(MediaSourceRow{Kind: "webdav", Name: "NAS", ConfigJSON: `{"url":"http://nas"}`, Enabled: true})
	if err != nil || id <= 0 {
		t.Fatalf("save id=%d err=%v", id, err)
	}
	row, err := st.MediaSource(id)
	if err != nil || row == nil || row.Kind != "webdav" || !row.Enabled {
		t.Fatalf("row = %+v err=%v", row, err)
	}
	row.Enabled = false
	row.Name = "NAS2"
	if _, err := st.SaveMediaSource(*row); err != nil {
		t.Fatal(err)
	}
	list, err := st.MediaSources()
	if err != nil || len(list) != 1 || list[0].Name != "NAS2" || list[0].Enabled {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if err := st.DeleteMediaSource(id); err != nil {
		t.Fatal(err)
	}
	if row, _ := st.MediaSource(id); row != nil {
		t.Fatalf("deleted row = %+v", row)
	}
}
