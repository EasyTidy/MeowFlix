package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/hirochachacha/go-smb2"
)

// SMB is a read-only SMB2/3 source. URL format: smb://host[:port]/share (or
// \\host\share); Root is an optional subdirectory inside the share.
type SMB struct {
	addr, share string
	root        string
	user, pass  string
	domain      string
}

func NewSMB(cfg Config) (*SMB, error) {
	raw := strings.TrimSpace(cfg.URL)
	if raw == "" {
		return nil, errors.New("source: smb url is required")
	}
	var host, port, share string
	if strings.HasPrefix(raw, `\\`) {
		parts := strings.FieldsFunc(strings.TrimPrefix(raw, `\\`), func(r rune) bool { return r == '\\' || r == '/' })
		if len(parts) < 2 {
			return nil, errors.New("source: smb url must be \\\\host\\share")
		}
		host, share = parts[0], parts[1]
		port = "445"
	} else {
		if !strings.Contains(raw, "://") {
			raw = "smb://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return nil, errors.New("source: invalid smb url")
		}
		host = u.Hostname()
		port = u.Port()
		if port == "" {
			port = "445"
		}
		share = strings.Trim(strings.Split(strings.TrimPrefix(u.Path, "/"), "/")[0], "/")
	}
	if share == "" {
		return nil, errors.New("source: smb share is required")
	}
	root := "/"
	if clean, err := CleanPath(cfg.Root); err == nil {
		root = clean
	}
	user, domain := splitSMBUser(cfg.Username)
	return &SMB{
		addr:   net.JoinHostPort(host, port),
		share:  share,
		root:   strings.Trim(root, "/"),
		user:   user,
		pass:   cfg.Password,
		domain: domain,
	}, nil
}

func splitSMBUser(raw string) (user, domain string) {
	raw = strings.TrimSpace(raw)
	if i := strings.IndexAny(raw, `\`); i >= 0 {
		return raw[i+1:], raw[:i]
	}
	if i := strings.LastIndex(raw, "@"); i > 0 {
		return raw[:i], raw[i+1:]
	}
	return raw, ""
}

func (s *SMB) Type() string { return "smb" }

func (s *SMB) dial(ctx context.Context) (net.Conn, *smb2.Session, *smb2.Share, error) {
	d := &net.Dialer{Timeout: 15 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return nil, nil, nil, err
	}
	dialer := &smb2.Dialer{
		Initiator: &smb2.NTLMInitiator{
			User:     s.user,
			Password: s.pass,
			Domain:   s.domain,
		},
	}
	sess, err := dialer.DialContext(ctx, conn)
	if err != nil {
		conn.Close()
		return nil, nil, nil, err
	}
	sh, err := sess.Mount(s.share)
	if err != nil {
		_ = sess.Logoff()
		conn.Close()
		return nil, nil, nil, fmt.Errorf("smb mount %s: %w", s.share, err)
	}
	return conn, sess, sh, nil
}

func closeSMB(conn net.Conn, sess *smb2.Session, sh *smb2.Share) {
	if sh != nil {
		_ = sh.Umount()
	}
	if sess != nil {
		_ = sess.Logoff()
	}
	if conn != nil {
		_ = conn.Close()
	}
}

// remotePath maps a virtual source path to a share-relative path (no leading
// slash; go-smb2 normalizes separators).
func (s *SMB) remotePath(p string) (string, string, error) {
	clean, err := CleanPath(p)
	if err != nil {
		return "", "", err
	}
	rel := strings.TrimPrefix(clean, "/")
	switch {
	case s.root == "":
		return clean, rel, nil
	case rel == "":
		return clean, s.root, nil
	default:
		return clean, s.root + "/" + rel, nil
	}
}

func (s *SMB) Test(ctx context.Context) error {
	conn, sess, sh, err := s.dial(ctx)
	if err != nil {
		return err
	}
	defer closeSMB(conn, sess, sh)
	_, remote, err := s.remotePath("/")
	if err != nil {
		return err
	}
	fi, err := sh.Stat(remote)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("smb root is not a directory: %s", remote)
	}
	return nil
}

func (s *SMB) Stat(ctx context.Context, p string) (Entry, error) {
	conn, sess, sh, err := s.dial(ctx)
	if err != nil {
		return Entry{}, err
	}
	defer closeSMB(conn, sess, sh)
	clean, remote, err := s.remotePath(p)
	if err != nil {
		return Entry{}, err
	}
	fi, err := sh.Stat(remote)
	if err != nil {
		return Entry{}, err
	}
	return Entry{Path: clean, Name: fi.Name(), IsDir: fi.IsDir(), Size: fi.Size(), ModTime: formatTime(fi.ModTime())}, nil
}

func (s *SMB) ReadDir(ctx context.Context, p string) ([]Entry, error) {
	conn, sess, sh, err := s.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer closeSMB(conn, sess, sh)
	clean, remote, err := s.remotePath(p)
	if err != nil {
		return nil, err
	}
	fis, err := sh.ReadDir(remote)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(clean, "/")
	out := make([]Entry, 0, len(fis))
	for _, fi := range fis {
		child, err := CleanPath(base + "/" + fi.Name())
		if err != nil {
			continue
		}
		out = append(out, Entry{
			Path: child, Name: fi.Name(), IsDir: fi.IsDir(),
			Size: fi.Size(), ModTime: formatTime(fi.ModTime()),
		})
	}
	return out, nil
}

type smbReadCloser struct {
	r    io.Reader
	file *smb2.File
	conn net.Conn
	sess *smb2.Session
	sh   *smb2.Share
}

func (c *smbReadCloser) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *smbReadCloser) Close() error {
	_ = c.file.Close()
	closeSMB(c.conn, c.sess, c.sh)
	return nil
}

func (s *SMB) OpenRange(ctx context.Context, p string, offset, length int64) (io.ReadCloser, int64, error) {
	conn, sess, sh, err := s.dial(ctx)
	if err != nil {
		return nil, 0, err
	}
	_, remote, err := s.remotePath(p)
	if err != nil {
		closeSMB(conn, sess, sh)
		return nil, 0, err
	}
	f, err := sh.Open(remote)
	if err != nil {
		closeSMB(conn, sess, sh)
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		closeSMB(conn, sess, sh)
		return nil, 0, err
	}
	size := fi.Size()
	if offset < 0 {
		offset = 0
	}
	if offset > size {
		f.Close()
		closeSMB(conn, sess, sh)
		return nil, 0, io.EOF
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		f.Close()
		closeSMB(conn, sess, sh)
		return nil, 0, err
	}
	if length <= 0 || offset+length > size {
		length = size - offset
	}
	return &smbReadCloser{
		r: io.LimitReader(f, length), file: f, conn: conn, sess: sess, sh: sh,
	}, length, nil
}

func (s *SMB) ReadFile(ctx context.Context, p string, maxBytes int64) ([]byte, error) {
	rc, _, err := s.OpenRange(ctx, p, 0, maxBytes)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxBytes))
}
