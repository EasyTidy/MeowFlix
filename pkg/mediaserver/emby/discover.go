package emby

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// PublicUser is one entry from a server's unauthenticated /Users/Public
// endpoint. HasPassword is false when the user can sign in without a password.
type PublicUser struct {
	Name        string `json:"name"`
	HasPassword bool   `json:"has_password"`
}

// DiscoveredServer is an Emby/Jellyfin server found on the local network.
type DiscoveredServer struct {
	Name       string       `json:"name"`
	Type       string       `json:"type"` // emby | jellyfin
	Address    string       `json:"address"`
	Version    string       `json:"version,omitempty"`
	Users      []PublicUser `json:"users"`
	NoAuthUser string       `json:"no_auth_user,omitempty"`
	NeedsAuth  bool         `json:"needs_auth"`
	// SkipTLSVerify is set when an https server was only reachable without
	// certificate verification (self-signed certificate).
	SkipTLSVerify bool `json:"skip_tls_verify,omitempty"`
}

// NormalizeAddress turns what a server advertises ("192.168.1.5:8096",
// "http://nas", "https://emby.example.com/") into a clean base URL. It
// returns "" when nothing usable is left.
func NormalizeAddress(raw string) string {
	s := strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), `"`))
	if s == "" {
		return ""
	}
	hadScheme := strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
	if !hadScheme {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	// A bare host without a scheme is what UDP discovery advertises; those
	// use the default HTTP port. An explicit scheme keeps the URL's own
	// default port (80/443) for reverse-proxied servers.
	if !hadScheme && u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), "8096")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

// ProbeServer reads /System/Info/Public and /Users/Public from an address and
// reports what kind of server it is and whether a password-free user exists.
func ProbeServer(ctx context.Context, address string, skipTLS bool) (DiscoveredServer, error) {
	var out DiscoveredServer
	addr := NormalizeAddress(address)
	if addr == "" {
		return out, fmt.Errorf("invalid server address")
	}
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	hc := probeHTTPClient(skipTLS, 1500*time.Millisecond)

	var info struct {
		ServerName  string `json:"ServerName"`
		Version     string `json:"Version"`
		ProductName string `json:"ProductName"`
		Id          string `json:"Id"`
	}
	if err := getJSON(pctx, hc, addr+"/System/Info/Public", &info); err != nil {
		return out, err
	}
	if strings.TrimSpace(info.ServerName) == "" && strings.TrimSpace(info.Id) == "" {
		return out, fmt.Errorf("not an Emby or Jellyfin server")
	}
	typ := "emby"
	if strings.Contains(strings.ToLower(info.ProductName), "jellyfin") {
		typ = "jellyfin"
	}
	name := strings.TrimSpace(info.ServerName)
	if name == "" {
		name = addr
	}
	out = DiscoveredServer{
		Name:    name,
		Type:    typ,
		Address: addr,
		Version: strings.TrimSpace(info.Version),
		Users:   []PublicUser{},
	}

	var rawUsers []struct {
		Name                  string `json:"Name"`
		HasPassword           *bool  `json:"HasPassword"`
		HasConfiguredPassword *bool  `json:"HasConfiguredPassword"`
	}
	if err := getJSON(pctx, hc, addr+"/Users/Public", &rawUsers); err == nil {
		for _, u := range rawUsers {
			name := strings.TrimSpace(u.Name)
			if name == "" {
				continue
			}
			// Servers that omit both flags are treated as password-protected;
			// guessing "no password" would save a server that cannot sign in.
			hasPassword := true
			switch {
			case u.HasPassword != nil:
				hasPassword = *u.HasPassword
			case u.HasConfiguredPassword != nil:
				hasPassword = *u.HasConfiguredPassword
			}
			out.Users = append(out.Users, PublicUser{Name: name, HasPassword: hasPassword})
			if !hasPassword && out.NoAuthUser == "" {
				out.NoAuthUser = name
			}
		}
	}
	out.NeedsAuth = out.NoAuthUser == ""
	return out, nil
}

func probeHTTPClient(skipTLS bool, timeout time.Duration) *http.Client {
	tr := &http.Transport{}
	if skipTLS {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // LAN discovery probe only
	}
	return &http.Client{Timeout: timeout, Transport: tr}
}

func getJSON(ctx context.Context, hc *http.Client, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MeowFlix")
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %d", u, resp.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(out); err != nil {
			return err
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	}
	return nil
}

// Discover finds Emby/Jellyfin servers on the local network: it asks the
// standard UDP discovery port (7359) for replies and probes the local /24
// networks on port 8096. Every candidate is then probed over HTTP for its
// name, type, version and password-free users.
func Discover(ctx context.Context, timeout time.Duration) []DiscoveredServer {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	var mu sync.Mutex
	addrs := map[string]bool{}
	add := func(list []string) {
		mu.Lock()
		defer mu.Unlock()
		for _, a := range list {
			if a != "" {
				addrs[a] = true
			}
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		add(discoverUDP(ctx, timeout))
	}()
	go func() {
		defer wg.Done()
		add(discoverScan(ctx, timeout))
	}()
	wg.Wait()

	list := make([]string, 0, len(addrs))
	for a := range addrs {
		list = append(list, a)
	}
	out := make([]DiscoveredServer, 0, len(list))
	var omu sync.Mutex
	var pwg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, a := range list {
		a := a
		pwg.Add(1)
		go func() {
			defer pwg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			srv, err := ProbeServer(ctx, a, false)
			if err != nil && strings.HasPrefix(a, "https://") {
				if srv2, err2 := ProbeServer(ctx, a, true); err2 == nil {
					srv, err, srv2.SkipTLSVerify = srv2, nil, true
				}
			}
			if err == nil {
				omu.Lock()
				out = append(out, srv)
				omu.Unlock()
			}
		}()
	}
	pwg.Wait()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Address < out[j].Address
	})
	return out
}

func discoveryTargets() []*net.UDPAddr {
	set := map[string]bool{"255.255.255.255": true}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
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
			mask := ipnet.Mask
			if ip4 == nil || len(mask) != 4 {
				continue
			}
			b := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				b[i] = ip4[i] | ^mask[i]
			}
			set[b.String()] = true
		}
	}
	out := make([]*net.UDPAddr, 0, len(set))
	for ip := range set {
		if addr, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(ip, "7359")); err == nil {
			out = append(out, addr)
		}
	}
	return out
}

func discoverUDP(ctx context.Context, timeout time.Duration) []string {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil
	}
	defer conn.Close()
	targets := discoveryTargets()
	send := func() {
		for _, t := range targets {
			for _, m := range discoveryMessages {
				_, _ = conn.WriteToUDP([]byte(m), t)
			}
		}
	}
	send()
	resend := time.AfterFunc(500*time.Millisecond, send)
	defer resend.Stop()
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	seen := map[string]bool{}
	var out []string
	buf := make([]byte, 4096)
	for {
		_ = conn.SetReadDeadline(deadline)
		n, _, rerr := conn.ReadFromUDP(buf)
		if rerr != nil {
			// A read timeout can also be an expired context; stop either way.
			break
		}
		addr := parseDiscoveryReply(buf[:n])
		if addr == "" || seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
	}
	return out
}

// discoveryMessages is the UDP discovery protocol spoken by Emby and
// Jellyfin on port 7359. The reply carries the address with the server's
// actual HTTP port, so a server moved off 8096 is still found.
var discoveryMessages = []string{"Who is EmbyServer?", "Who is JellyfinServer?"}

// parseDiscoveryReply decodes one UDP discovery reply ("Address", "Id",
// "Name") into a normalized base URL, or "" when the packet is unrelated.
func parseDiscoveryReply(data []byte) string {
	var resp struct {
		Address string `json:"Address"`
		Id      string `json:"Id"`
		Name    string `json:"Name"`
	}
	if json.Unmarshal(data, &resp) != nil {
		return ""
	}
	return NormalizeAddress(resp.Address)
}

// discoverUnicast asks every host in the local /24 on the discovery port
// directly. Unlike a broadcast it reaches hosts on networks where broadcast is
// filtered and still returns the server's configured HTTP port.
func discoverUnicast(ctx context.Context, ips []net.IP, timeout time.Duration) []string {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil
	}
	defer conn.Close()
	send := func() {
		for _, ip := range ips {
			target := &net.UDPAddr{IP: ip, Port: 7359}
			for _, m := range discoveryMessages {
				_, _ = conn.WriteToUDP([]byte(m), target)
			}
		}
	}
	send()
	resend := time.AfterFunc(500*time.Millisecond, send)
	defer resend.Stop()
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	seen := map[string]bool{}
	var out []string
	buf := make([]byte, 4096)
	for {
		_ = conn.SetReadDeadline(deadline)
		n, _, rerr := conn.ReadFromUDP(buf)
		if rerr != nil {
			break
		}
		addr := parseDiscoveryReply(buf[:n])
		if addr == "" || seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
	}
	return out
}

// localProbeIPs lists host addresses on the machine's private IPv4 /24
// networks, skipping virtual adapters.
func localProbeIPs() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	local := map[string]bool{}
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok {
				if ip4 := ipnet.IP.To4(); ip4 != nil {
					local[ip4.String()] = true
				}
			}
		}
	}
	seenNet := map[string]bool{}
	var out []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lower := strings.ToLower(iface.Name)
		skip := false
		for _, needle := range []string{"vethernet", "hyper-v", "wsl", "virtual", "vmware", "vbox", "docker", "tailscale", "bluetooth"} {
			if strings.Contains(lower, needle) {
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
			base := ip4.Mask(net.CIDRMask(24, 32)).To4()
			key := base.String()
			if base == nil || seenNet[key] {
				continue
			}
			seenNet[key] = true
			for host := 1; host <= 254; host++ {
				cand := net.IPv4(base[0], base[1], base[2], byte(host))
				if local[cand.String()] {
					continue
				}
				out = append(out, cand)
			}
		}
	}
	return out
}

func discoverScan(ctx context.Context, timeout time.Duration) []string {
	ips := localProbeIPs()
	if len(ips) == 0 {
		return nil
	}
	var mu sync.Mutex
	seen := map[string]bool{}
	var out []string
	add := func(addr string) {
		if addr == "" {
			return
		}
		mu.Lock()
		if !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
		mu.Unlock()
	}
	var wg sync.WaitGroup
	// Unicast UDP discovery reaches custom ports even when broadcast is
	// filtered.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, a := range discoverUnicast(ctx, ips, timeout) {
			add(a)
		}
	}()
	// TCP fallback for servers with UDP discovery disabled: the default
	// Emby/Jellyfin ports (HTTP 8096, HTTPS 8920).
	type scanPort struct {
		port   string
		scheme string
	}
	ports := []scanPort{{"8096", "http"}, {"8920", "https"}}
	hosts := make(chan net.IP)
	var twg sync.WaitGroup
	for i := 0; i < 96; i++ {
		twg.Add(1)
		go func() {
			defer twg.Done()
			for ip := range hosts {
				for _, p := range ports {
					hostPort := net.JoinHostPort(ip.String(), p.port)
					d := net.Dialer{Timeout: 300 * time.Millisecond}
					conn, err := d.DialContext(ctx, "tcp", hostPort)
					if err != nil {
						continue
					}
					conn.Close()
					add(p.scheme + "://" + hostPort)
				}
			}
		}()
	}
	sctx, cancel := context.WithTimeout(ctx, timeout+1200*time.Millisecond)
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
	twg.Wait()
	wg.Wait()
	return out
}
