package source

import (
	"bufio"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
)

// Discovered is a media source/device found on the local network.
type Discovered struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // smb | webdav | openlist | upnp
	Host   string `json:"host,omitempty"`
	Port   int    `json:"port,omitempty"`
	URL    string `json:"url,omitempty"`
	Origin string `json:"origin"` // mdns | ssdp
}

var discoveryServices = []struct {
	service string
	kind    string
	scheme  string
	port    int
}{
	{"_smb._tcp.local.", "smb", "smb", 445},
	{"_webdav._tcp.local.", "webdav", "http", 80},
	{"_webdavs._tcp.local.", "webdav", "https", 443},
	{"_openlist._tcp.local.", "openlist", "http", 5244},
	{"_alist._tcp.local.", "openlist", "http", 5244},
}

func discoverURL(kind, scheme, host string, port int) string {
	if host == "" {
		return ""
	}
	hostPort := host
	if port > 0 && !((scheme == "http" && port == 80) || (scheme == "https" && port == 443) || (scheme == "smb" && port == 445)) {
		hostPort = net.JoinHostPort(host, fmt.Sprint(port))
	}
	if kind == "smb" {
		return "smb://" + hostPort + "/share"
	}
	return scheme + "://" + hostPort
}

func discoverMDNS(ctx context.Context, timeout time.Duration) []Discovered {
	var mu sync.Mutex
	var out []Discovered
	seen := map[string]bool{}
	var wg sync.WaitGroup
	for _, svc := range discoveryServices {
		svc := svc
		wg.Add(1)
		go func() {
			defer wg.Done()
			resolver, err := zeroconf.NewResolver(nil)
			if err != nil {
				return
			}
			entries := make(chan *zeroconf.ServiceEntry, 16)
			bctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			go func() {
				for e := range entries {
					if e == nil || len(e.AddrIPv4) == 0 {
						continue
					}
					host := e.AddrIPv4[0].String()
					name := strings.TrimSuffix(e.Instance, ".")
					if name == "" {
						name = e.HostName
					}
					port := e.Port
					url := discoverURL(svc.kind, svc.scheme, host, port)
					key := svc.kind + "|" + url
					mu.Lock()
					if !seen[key] {
						seen[key] = true
						out = append(out, Discovered{
							Name: name, Kind: svc.kind, Host: host, Port: port,
							URL: url, Origin: "mdns",
						})
					}
					mu.Unlock()
				}
			}()
			_ = resolver.Browse(bctx, svc.service, "local.", entries)
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout + 300*time.Millisecond):
	case <-ctx.Done():
	}
	return out
}

type ssdpDeviceXML struct {
	Device struct {
		FriendlyName string `xml:"friendlyName"`
		ModelName    string `xml:"modelName"`
		DeviceType   string `xml:"deviceType"`
	} `xml:"device"`
}

func parseSSDPResponse(raw string) (location, server, usn string) {
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := sc.Text()
		i := strings.IndexByte(line, ':')
		if i <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(line[:i]))
		v := strings.TrimSpace(line[i+1:])
		switch k {
		case "location":
			location = v
		case "server":
			server = v
		case "usn":
			usn = v
		}
	}
	return
}

func discoverSSDP(ctx context.Context, timeout time.Duration) []Discovered {
	addr, err := net.ResolveUDPAddr("udp4", "239.255.255.250:1900")
	if err != nil {
		return nil
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil
	}
	defer conn.Close()
	msg := "M-SEARCH * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: 1\r\n" +
		"ST: urn:schemas-upnp-org:device:MediaServer:1\r\n\r\n"
	_, _ = conn.WriteToUDP([]byte(msg), addr)
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	seen := map[string]bool{}
	var out []Discovered
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	for {
		_ = conn.SetReadDeadline(deadline)
		buf := make([]byte, 4096)
		n, _, rerr := conn.ReadFromUDP(buf)
		if rerr != nil {
			break
		}
		loc, server, _ := parseSSDPResponse(string(buf[:n]))
		if loc == "" {
			continue
		}
		u, err := url.Parse(loc)
		if err != nil || u.Hostname() == "" || seen[loc] {
			continue
		}
		seen[loc] = true
		name := server
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, loc, nil)
		if resp, gerr := client.Do(req); gerr == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
			resp.Body.Close()
			var doc ssdpDeviceXML
			if xml.Unmarshal(body, &doc) == nil && strings.TrimSpace(doc.Device.FriendlyName) != "" {
				name = strings.TrimSpace(doc.Device.FriendlyName)
				if doc.Device.ModelName != "" {
					name += " (" + strings.TrimSpace(doc.Device.ModelName) + ")"
				}
			}
		}
		if name == "" {
			name = u.Hostname()
		}
		out = append(out, Discovered{
			Name: name, Kind: "upnp", Host: u.Hostname(), URL: loc, Origin: "ssdp",
		})
	}
	return out
}

// DiscoverLAN finds SMB/WebDAV/OpenList advertisers via mDNS and UPnP media
// servers via SSDP within timeout.
func DiscoverLAN(ctx context.Context, timeout time.Duration) []Discovered {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	var mu sync.Mutex
	var out []Discovered
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		items := discoverMDNS(ctx, timeout)
		mu.Lock()
		out = append(out, items...)
		mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		items := discoverSSDP(ctx, timeout)
		mu.Lock()
		out = append(out, items...)
		mu.Unlock()
	}()
	wg.Wait()
	return out
}

var _ = Discovered{}
