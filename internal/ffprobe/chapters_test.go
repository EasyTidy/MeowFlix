package ffprobe

import "testing"

func TestParseChaptersJSON(t *testing.T) {
	data := []byte(`{"chapters":[
		{"start_time":"0.000000","end_time":"15.500000","tags":{"title":"Cold Open"}},
		{"start":15.5,"end":95,"tags":{"title":" Opening Credits "}},
		{"start":95,"end":600,"tags":{}}
	]}`)
	chs, err := parseChaptersJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(chs) != 3 {
		t.Fatalf("chapters = %d, want 3", len(chs))
	}
	if chs[0].Start != 0 || chs[0].End != 15.5 || chs[0].Title != "Cold Open" {
		t.Fatalf("ch0 = %+v", chs[0])
	}
	if chs[1].Start != 15.5 || chs[1].End != 95 || chs[1].Title != "Opening Credits" {
		t.Fatalf("ch1 = %+v", chs[1])
	}
	if chs[2].Title != "" {
		t.Fatalf("ch2 title = %q", chs[2].Title)
	}
}

func TestParseChaptersJSONNoChapters(t *testing.T) {
	chs, err := parseChaptersJSON([]byte(`{"chapters":[]}`))
	if err != nil || len(chs) != 0 {
		t.Fatalf("empty: %v %v", chs, err)
	}
	if _, err := parseChaptersJSON([]byte("not json")); err == nil {
		t.Fatal("bad json should fail")
	}
}
