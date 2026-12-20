package source

import (
	"bufio"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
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

type probePort struct {
	port   int
	kind   string
	scheme string
}

var lanProbePorts = []probePort{
	{445, "smb", "smb"},
	{5005, "webdav", "http"},
	{5006, "webdav", "https"},
	{5244, "openlist", "http"},
	{5255, "openlist", "http"},
	{8096, "emby", "http"},
}

// localScanIPs returns host addresses from the machine's private IPv4 /24
// networks (capped at /24 to keep a scan quick).
func localScanIPs() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seenNet := map[string]bool{}
	localIPs := map[string]bool{}
	for _, iface := range ifaces {
		if addrs, err := iface.Addrs(); err == nil {
			for _, a := range addrs {
				if ipnet, ok := a.(*net.IPNet); ok {
					if ip4 := ipnet.IP.To4(); ip4 != nil {
						localIPs[ip4.String()] = true
					}
				}
			}
		}
	}
	var out []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lowerName := strings.ToLower(iface.Name)
		skip := false
		for _, needle := range []string{"vethernet", "hyper-v", "wsl", "virtual", "vmware", "vbox", "docker", "tailscale", "bluetooth"} {
			if strings.Contains(lowerName, needle) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || !ip4.IsPrivate() {
				continue
			}
			ones, _ := ipnet.Mask.Size()
			var base net.IP
			if ones < 24 {
				base = net.IPv4(ip4[0], ip4[1], ip4[2], 0)
			} else {
				base = ip4.Mask(net.CIDRMask(24, 32))
			}
			key := base.String()
			if seenNet[key] {
				continue
			}
			seenNet[key] = true
			b := base.To4()
			for host := 1; host <= 254; host++ {
				cand := net.IPv4(b[0], b[1], b[2], byte(host))
				if localIPs[cand.String()] {
					continue
				}
				out = append(out, cand)
			}
		}
	}
	return out
}

func probeHost(ctx context.Context, ip net.IP) []Discovered {
	host := ip.String()
	type result struct {
		p  probePort
		ok bool
	}
	results := make(chan result, len(lanProbePorts))
	for _, p := range lanProbePorts {
		p := p
		go func() {
			d := net.Dialer{Timeout: 350 * time.Millisecond}
			conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprint(p.port)))
			if err != nil {
				results <- result{p: p}
				return
			}
			conn.Close()
			results <- result{p: p, ok: true}
		}()
	}
	var open []probePort
	for i := 0; i < len(lanProbePorts); i++ {
		r := <-results
		if r.ok {
			open = append(open, r.p)
		}
	}
	if len(open) == 0 {
		return nil
	}
	name := ""
	rctx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	if names, err := net.DefaultResolver.LookupAddr(rctx, host); err == nil && len(names) > 0 {
		name = strings.TrimSuffix(names[0], ".")
	}
	cancel()
	httpClient := &http.Client{Timeout: 600 * time.Millisecond}
	// Prefer the server's advertised friendly name for Emby/OpenList.
	for _, p := range open {
		switch p.kind {
		case "emby":
			u := "http://" + net.JoinHostPort(host, fmt.Sprint(p.port)) + "/System/Info/Public"
			if req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil); err == nil {
				if resp, err := httpClient.Do(req); err == nil {
					var info struct {
						ServerName string `json:"ServerName"`
					}
					if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info) == nil && info.ServerName != "" {
						name = info.ServerName
					}
					resp.Body.Close()
				}
			}
		case "openlist":
			if name == "" {
				name = "OpenList"
			}
		}
	}
	if name == "" {
		name = host
	}
	var out []Discovered
	for _, p := range open {
		url := discoverURL(p.kind, p.scheme, host, p.port)
		display := name
		if len(open) > 1 {
			display = name + " (" + strings.ToUpper(p.kind) + ")"
		}
		out = append(out, Discovered{
			Name: display, Kind: p.kind, Host: host, Port: p.port,
			URL: url, Origin: "scan",
		})
		// OpenList/AList exposes its WebDAV endpoint at /dav; list it too so
		// WebDAV-capable clients/users can pick it without digging in docs.
		if p.kind == "openlist" {
			out = append(out, Discovered{
				Name: name + " (WEBDAV)", Kind: "webdav", Host: host, Port: p.port,
				URL: url + "/dav", Origin: "scan",
			})
		}
	}
	return out
}

func discoverActive(ctx context.Context, timeout time.Duration) []Discovered {
	ips := localScanIPs()
	if len(ips) == 0 {
		return nil
	}
	hosts := make(chan net.IP)
	var mu sync.Mutex
	var out []Discovered
	var wg sync.WaitGroup
	workers := 64
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range hosts {
				items := probeHost(ctx, ip)
				if len(items) > 0 {
					mu.Lock()
					out = append(out, items...)
					mu.Unlock()
				}
			}
		}()
	}
	sctx, cancel := context.WithTimeout(ctx, timeout+1500*time.Millisecond)
	defer cancel()
loop:
	for _, ip := range ips {
		select {
		case hosts <- ip:
		case <-sctx.Done():
			break loop
		}
	}
	close(hosts)
	wg.Wait()
	return out
}

// DiscoverLAN finds SMB/WebDAV/OpenList advertisers via mDNS, UPnP media
// servers via SSDP, and services on the local /24 via a quick active probe.
func DiscoverLAN(ctx context.Context, timeout time.Duration) []Discovered {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	var mu sync.Mutex
	var out []Discovered
	seen := map[string]bool{}
	add := func(items []Discovered) {
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			key := it.Kind + "|" + strings.ToLower(it.URL)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, it)
		}
	}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		add(discoverMDNS(ctx, timeout))
	}()
	go func() {
		defer wg.Done()
		add(discoverSSDP(ctx, timeout))
	}()
	go func() {
		defer wg.Done()
		add(discoverActive(ctx, timeout))
	}()
	wg.Wait()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].URL < out[j].URL
	})
	return out
}

var _ = Discovered{}
