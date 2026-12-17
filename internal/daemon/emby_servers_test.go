package daemon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func pngFixture(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// icoWithPNG builds an ICO whose single entry is a PNG payload.
func icoWithPNG(data []byte) []byte {
	out := make([]byte, 22+len(data))
	binary.LittleEndian.PutUint16(out[2:], 1) // type icon
	binary.LittleEndian.PutUint16(out[4:], 1) // one entry
	out[6] = 2
	out[7] = 2
	binary.LittleEndian.PutUint16(out[10:], 1) // planes
	binary.LittleEndian.PutUint16(out[12:], 32)
	binary.LittleEndian.PutUint32(out[14:], uint32(len(data)))
	binary.LittleEndian.PutUint32(out[18:], 22)
	copy(out[22:], data)
	return out
}

// icoWithBMP builds a 32bpp BMP-style ICO (the common Emby/Jellyfin favicon).
func icoWithBMP(t *testing.T) []byte {
	t.Helper()
	const w, h = 2, 2
	dib := 40
	xor := w * h * 4
	maskRow := ((w + 31) / 32) * 4
	mask := maskRow * h
	data := make([]byte, dib+xor+mask)
	binary.LittleEndian.PutUint32(data[0:], 40)
	binary.LittleEndian.PutUint32(data[4:], w)
	binary.LittleEndian.PutUint32(data[8:], h*2) // XOR + AND masks
	binary.LittleEndian.PutUint16(data[12:], 1)
	binary.LittleEndian.PutUint16(data[14:], 32)
	binary.LittleEndian.PutUint32(data[20:], uint32(xor))
	// Bottom-up BGRA rows (green, opaque).
	for i := dib; i < dib+xor; i += 4 {
		data[i+0] = 0
		data[i+1] = 255
		data[i+2] = 0
		data[i+3] = 255
	}
	out := make([]byte, 22+len(data))
	binary.LittleEndian.PutUint16(out[2:], 1)
	binary.LittleEndian.PutUint16(out[4:], 1)
	out[6] = w
	out[7] = h
	binary.LittleEndian.PutUint16(out[10:], 1)
	binary.LittleEndian.PutUint16(out[12:], 32)
	binary.LittleEndian.PutUint32(out[14:], uint32(len(data)))
	binary.LittleEndian.PutUint32(out[18:], 22)
	copy(out[22:], data)
	return out
}

func TestDecodeICOPNGAndBMP(t *testing.T) {
	pngData := pngFixture(t, color.RGBA{R: 255, A: 255})
	for name, ico := range map[string][]byte{
		"png payload": icoWithPNG(pngData),
		"bmp payload": icoWithBMP(t),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := decodeICO(ico)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatalf("decoded bytes are not PNG: %v", err)
			}
			if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 2 {
				t.Fatalf("size = %v", img.Bounds())
			}
		})
	}
	if _, err := decodeICO([]byte("not an icon")); err == nil {
		t.Fatal("damaged ico decoded without error")
	}
}

func TestEmbyServerImageChain(t *testing.T) {
	red := pngFixture(t, color.RGBA{R: 255, A: 255})
	blue := pngFixture(t, color.RGBA{B: 255, A: 255})
	green := pngFixture(t, color.RGBA{G: 255, A: 255})
	ico := icoWithPNG(green)

	var avatar, splash, favicon bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Users/AuthenticateByName":
			w.Write([]byte(`{"AccessToken":"tok","User":{"Id":"u1"}}`))
		case "/Users/u1/Images/Primary":
			if !avatar {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(red)
		case "/Branding/Splashscreen":
			if !splash {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(blue)
		case "/favicon.ico":
			if !favicon {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/x-icon")
			w.Write(ico)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{}
	d.local.Store(st)
	add := func() int64 {
		id, err := st.AddEmbyServer(scrape.EmbyServer{
			Name: "test", Type: "emby", Address: srv.URL,
			Username: "u", Password: "p", DeviceName: "d",
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(id int64, want []byte, wantType string) {
		t.Helper()
		data, ctype, err := d.EmbyServerImage(id)
		if err != nil {
			t.Fatal(err)
		}
		if ctype != wantType || !bytes.Equal(data, want) {
			t.Fatalf("image = %d bytes %q, want %d bytes %q", len(data), ctype, len(want), wantType)
		}
	}

	avatar, splash, favicon = true, true, true
	check(add(), red, "image/png")

	avatar, splash, favicon = false, true, true
	check(add(), blue, "image/png")

	avatar, splash, favicon = false, false, true
	// favicon is converted from ICO to PNG.
	out, ctype, err := d.EmbyServerImage(add())
	if err != nil || ctype != "image/png" {
		t.Fatalf("favicon: %q %v", ctype, err)
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("favicon is not png: %v", err)
	}

	avatar, splash, favicon = false, false, false
	if _, _, err := d.EmbyServerImage(add()); err == nil {
		t.Fatal("no image available but no error")
	}
}

func TestEmbyServerName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/System/Info/Public" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"ServerName":"Living Room"}`))
	}))
	defer srv.Close()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{}
	d.local.Store(st)
	id, err := st.AddEmbyServer(scrape.EmbyServer{
		Name: "saved", Type: "jellyfin", Address: srv.URL,
		Username: "u", Password: "p", DeviceName: "d",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.EmbyServerName(id); got != "Living Room" {
		t.Fatalf("name = %q", got)
	}
}

func TestEmbyServerNameCachesFailure(t *testing.T) {
	var fail = true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"ServerName":"Back"}`))
	}))
	defer srv.Close()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{}
	d.local.Store(st)
	id, err := st.AddEmbyServer(scrape.EmbyServer{
		Name: "saved", Type: "emby", Address: srv.URL, Username: "u", Password: "p", DeviceName: "d",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.EmbyServerName(id); got != "" {
		t.Fatalf("first name = %q", got)
	}
	fail = false
	if got := d.EmbyServerName(id); got != "" {
		t.Fatalf("failure was not cached, got %q", got)
	}
}

func TestEmbyServerImageBlankAlphaICO(t *testing.T) {
	// A 32bpp ICO whose pixels are all alpha 0 (transparency lives in the mask)
	// must not decode to a fully transparent PNG.
	ico := icoWithBMP(t)
	// Zero every alpha byte of the pixel block (22 + 40 header offset).
	for i := 22 + 40 + 3; i < len(ico); i += 4 {
		ico[i] = 0
	}
	out, err := decodeICO(ico)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, a := img.At(0, 0).RGBA()
	if a == 0 {
		t.Fatal("fully transparent output")
	}
}

func TestEmbyServersFetchesAutoName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/System/Info/Public" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"ServerName":"Living Room"}`))
	}))
	defer srv.Close()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{}
	d.local.Store(st)
	autoID, err := st.AddEmbyServer(scrape.EmbyServer{
		Name: srv.URL, Type: "emby", Address: srv.URL, NameAuto: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	customID, err := st.AddEmbyServer(scrape.EmbyServer{
		Name: "My Server", Type: "emby", Address: srv.URL, NameAuto: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Fresh cache so the test does not depend on earlier tests.
	embyNameCache.Lock()
	embyNameCache.m = map[int64]serverNameEntry{}
	embyNameCache.Unlock()

	out, err := d.EmbyServers()
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Servers) != 2 {
		t.Fatalf("servers = %+v", out.Servers)
	}
	if out.Servers[0].Name != "Living Room" {
		t.Fatalf("auto server name = %q, want Living Room", out.Servers[0].Name)
	}
	if out.Servers[1].Name != "My Server" {
		t.Fatalf("custom server name = %q, want My Server", out.Servers[1].Name)
	}
	stored, err := st.EmbyServerByID(autoID)
	if err != nil || stored == nil || stored.Name != "Living Room" || !stored.NameAuto {
		t.Fatalf("stored auto server = %+v %v", stored, err)
	}
	custom, err := st.EmbyServerByID(customID)
	if err != nil || custom == nil || custom.Name != "My Server" || custom.NameAuto {
		t.Fatalf("stored custom server = %+v %v", custom, err)
	}
}

func TestSaveEmbyServerKeepsAutoNameFlag(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{opts: Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")}}
	d.local.Store(st)

	id, err := d.SaveEmbyServer(0, ui.EmbyServerInput{
		Type: "emby", Address: "http://192.168.1.10:8096", Username: "rick",
	})
	if err != nil {
		t.Fatal(err)
	}
	row, _ := st.EmbyServerByID(id)
	if row == nil || !row.NameAuto || row.Name != "http://192.168.1.10:8096" {
		t.Fatalf("new auto server = %+v", row)
	}
	if err := st.UpdateEmbyServerAutoName(id, "Living Room"); err != nil {
		t.Fatal(err)
	}
	// Saving the dialog back with the fetched name must keep it automatic.
	if _, err := d.SaveEmbyServer(id, ui.EmbyServerInput{
		Name: "Living Room", Type: "emby", Address: "http://192.168.1.10:8096", Username: "rick",
	}); err != nil {
		t.Fatal(err)
	}
	row, _ = st.EmbyServerByID(id)
	if row == nil || !row.NameAuto || row.Name != "Living Room" {
		t.Fatalf("auto server after save = %+v", row)
	}
	// An explicit user-entered name turns automatic renaming off.
	if _, err := d.SaveEmbyServer(id, ui.EmbyServerInput{
		Name: "Cinema", Type: "emby", Address: "http://192.168.1.10:8096", Username: "rick",
	}); err != nil {
		t.Fatal(err)
	}
	row, _ = st.EmbyServerByID(id)
	if row == nil || row.NameAuto || row.Name != "Cinema" {
		t.Fatalf("custom server after save = %+v", row)
	}
}
