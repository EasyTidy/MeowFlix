package source

import "testing"

func TestDiscoverHelpers(t *testing.T) {
	if got := discoverURL("smb", "smb", "192.168.1.5", 445); got != "smb://192.168.1.5/share" {
		t.Fatalf("smb url = %q", got)
	}
	if got := discoverURL("webdav", "https", "nas.local", 5006); got != "https://nas.local:5006" {
		t.Fatalf("webdav url = %q", got)
	}
	loc, server, usn := parseSSDPResponse("HTTP/1.1 200 OK\r\nLOCATION: http://192.168.1.5:5000/desc.xml\r\nSERVER: Linux UPnP/1.0\r\nUSN: uuid:1\r\n")
	if loc != "http://192.168.1.5:5000/desc.xml" || server != "Linux UPnP/1.0" || usn != "uuid:1" {
		t.Fatalf("loc=%q server=%q usn=%q", loc, server, usn)
	}
}
