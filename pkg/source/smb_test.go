package source

import "testing"

func TestNewSMBParsesURLAndUser(t *testing.T) {
	src, err := NewSMB(Config{URL: "smb://nas.local:445/Movies", Root: "/4K", Username: `WORKGROUP\alice`, Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if src.addr != "nas.local:445" || src.share != "Movies" || src.root != "4K" {
		t.Fatalf("src = %+v", src)
	}
	if src.user != "alice" || src.domain != "WORKGROUP" {
		t.Fatalf("user=%q domain=%q", src.user, src.domain)
	}
	if _, remote, err := src.remotePath("/Movie/a.mkv"); err != nil || remote != "4K/Movie/a.mkv" {
		t.Fatalf("remote=%q err=%v", remote, err)
	}
	if _, err := NewSMB(Config{URL: `\\nas\share`, Username: "bob@corp"}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSMB(Config{URL: "smb://nas"}); err == nil {
		t.Fatal("missing share accepted")
	}
	if _, err := NewSMB(Config{}); err == nil {
		t.Fatal("missing url accepted")
	}
	if _, err := New(Config{Kind: "smb", URL: "smb://nas/share"}); err != nil {
		t.Fatal(err)
	}
}
