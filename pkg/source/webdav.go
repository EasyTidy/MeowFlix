package source

import (
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

type WebDAV struct {
	base, root, user, pass, basePath string
	client                           *http.Client
}

func NewWebDAV(cfg Config) *WebDAV {
	tr := &http.Transport{}
	if cfg.SkipTLSVerify {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	basePath := "/"
	if u, err := url.Parse(cfg.URL); err == nil && u.Path != "" {
		basePath = strings.TrimRight(u.Path, "/")
		if basePath == "" {
			basePath = "/"
		}
	}
	return &WebDAV{
		base: strings.TrimRight(cfg.URL, "/"), root: strings.TrimRight(cfg.Root, "/"),
		user: cfg.Username, pass: cfg.Password, basePath: basePath,
		client: &http.Client{Timeout: 30 * time.Second, Transport: tr},
	}
}

func (w *WebDAV) Type() string { return "webdav" }

func (w *WebDAV) urlFor(p string) (string, error) {
	clean, err := CleanPath(p)
	if err != nil {
		return "", err
	}
	rel := strings.Trim(strings.TrimPrefix(clean, "/"), "/")
	full := w.base + w.root
	if rel != "" {
		full += "/" + rel
	}
	return full, nil
}

func (w *WebDAV) auth(req *http.Request) {
	if w.user != "" || w.pass != "" {
		req.SetBasicAuth(w.user, w.pass)
	}
}

func (w *WebDAV) Test(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", strings.TrimRight(w.base+w.root, "/")+"/", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Depth", "0")
	w.auth(req)
	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 207 && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return fmt.Errorf("webdav test: HTTP %d", resp.StatusCode)
	}
	return nil
}

type davMultistatus struct {
	Responses []davResponse `xml:"response"`
}
type davResponse struct {
	Href     string        `xml:"href"`
	Propstat []davPropstat `xml:"propstat"`
}
type davPropstat struct {
	Prop davProp `xml:"prop"`
}
type davProp struct {
	Length   int64  `xml:"getcontentlength"`
	Modified string `xml:"getlastmodified"`
	Resource struct {
		Collection *struct{} `xml:"collection"`
	} `xml:"resourcetype"`
}

func (w *WebDAV) propfind(ctx context.Context, target, depth string) ([]Entry, error) {
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", target, strings.NewReader(`<?xml version="1.0"?><d:propfind xmlns:d="DAV:"><d:prop><d:getcontentlength/><d:getlastmodified/><d:resourcetype/></d:prop></d:propfind>`))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Depth", depth)
	req.Header.Set("Content-Type", "application/xml")
	w.auth(req)
	resp, err := w.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 207 && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return nil, fmt.Errorf("webdav propfind: HTTP %d", resp.StatusCode)
	}
	var ms davMultistatus
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&ms); err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(ms.Responses))
	for _, r := range ms.Responses {
		u, err := url.Parse(r.Href)
		if err != nil {
			continue
		}
		href, _ := url.PathUnescape(u.Path)
		rel := href
		if strings.HasPrefix(rel, w.basePath) {
			rel = strings.TrimPrefix(rel, w.basePath)
		}
		rel = strings.TrimPrefix(rel, "/")
		if root := strings.Trim(w.root, "/"); root != "" {
			if rel == root {
				rel = ""
			} else if strings.HasPrefix(rel, root+"/") {
				rel = strings.TrimPrefix(rel, root+"/")
			}
		}
		clean, err := CleanPath(rel)
		if err != nil {
			continue
		}
		var prop davProp
		if len(r.Propstat) > 0 {
			prop = r.Propstat[0].Prop
		}
		isDir := prop.Resource.Collection != nil || strings.HasSuffix(r.Href, "/")
		mt := int64(0)
		if t, err := http.ParseTime(prop.Modified); err == nil {
			mt = formatTime(t)
		}
		out = append(out, Entry{Path: clean, Name: path.Base(strings.TrimRight(clean, "/")), IsDir: isDir, Size: prop.Length, ModTime: mt})
	}
	return out, nil
}

func (w *WebDAV) Stat(ctx context.Context, p string) (Entry, error) {
	target, err := w.urlFor(p)
	if err != nil {
		return Entry{}, err
	}
	entries, err := w.propfind(ctx, target, "0")
	if err != nil {
		return Entry{}, err
	}
	if len(entries) == 0 {
		return Entry{}, errors.New("webdav: not found")
	}
	clean, _ := CleanPath(p)
	e := entries[0]
	e.Path = clean
	return e, nil
}

func (w *WebDAV) ReadDir(ctx context.Context, p string) ([]Entry, error) {
	target, err := w.urlFor(p)
	if err != nil {
		return nil, err
	}
	base, _ := CleanPath(p)
	entries, err := w.propfind(ctx, strings.TrimRight(target, "/")+"/", "1")
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.Path == base {
			continue
		}
		if !strings.HasPrefix(e.Path, strings.TrimRight(base, "/")+"/") {
			e.Path = strings.TrimRight(base, "/") + "/" + strings.TrimPrefix(e.Path, "/")
		}
		out = append(out, e)
	}
	return out, nil
}

func (w *WebDAV) OpenRange(ctx context.Context, p string, offset, length int64) (io.ReadCloser, int64, error) {
	target, err := w.urlFor(p)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, 0, err
	}
	w.auth(req)
	if offset > 0 || length > 0 {
		if length > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+length-1))
		} else {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		}
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		resp.Body.Close()
		return nil, 0, fmt.Errorf("webdav get: HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == 200 && (offset > 0 || length > 0) {
		if offset > 0 {
			if _, err := io.CopyN(io.Discard, resp.Body, offset); err != nil {
				resp.Body.Close()
				return nil, 0, err
			}
		}
		if length > 0 {
			return readCloser{Reader: io.LimitReader(resp.Body, length), Closer: resp.Body}, length, nil
		}
		return resp.Body, -1, nil
	}
	return resp.Body, resp.ContentLength, nil
}

func (w *WebDAV) ReadFile(ctx context.Context, p string, maxBytes int64) ([]byte, error) {
	target, err := w.urlFor(p)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	w.auth(req)
	resp, err := w.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("webdav get: HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}
