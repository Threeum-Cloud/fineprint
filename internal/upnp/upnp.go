// Package upnp asks the home router (an Internet Gateway Device) which
// ports it forwards from the internet, using SSDP discovery and the
// standard GetGenericPortMappingEntry action. It is read-only: it never
// adds or deletes a mapping.
//
// It talks only to private (RFC 1918) and link-local addresses on the local
// network, and Fineprint uses it only with --router.
package upnp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Mapping is one port forwarding rule on the router.
type Mapping struct {
	ExternalPort   int    `json:"external_port"`
	Protocol       string `json:"protocol"`
	InternalPort   int    `json:"internal_port"`
	InternalClient string `json:"internal_client"`
	Enabled        bool   `json:"enabled"`
	Description    string `json:"description"`
}

// AllowLoopback lets tests run a fake router on 127.0.0.1.
var AllowLoopback = false

func allowedIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return AllowLoopback
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// Client returns an HTTP client that refuses anything but local-network
// addresses, ignores proxies and refuses redirects.
func Client() *http.Client {
	d := &net.Dialer{Timeout: 3 * time.Second}
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, _, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				if !allowedIP(net.ParseIP(host)) {
					return nil, errors.New("router check only connects to local-network addresses")
				}
				return d.DialContext(ctx, network, addr)
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") },
	}
}

const searchTarget = "urn:schemas-upnp-org:device:InternetGatewayDevice:1"

// Discover sends an SSDP M-SEARCH and returns the description URLs of the
// gateways that answer within wait.
func Discover(ctx context.Context, wait time.Duration) ([]string, error) {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: " + searchTarget + "\r\n\r\n"
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	for i := 0; i < 2; i++ {
		if _, err := conn.WriteTo([]byte(msg), dst); err != nil {
			return nil, err
		}
	}
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	seen := map[string]bool{}
	var out []string
	buf := make([]byte, 4096)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			break // deadline
		}
		if loc := ParseSearchResponse(buf[:n]); loc != "" && !seen[loc] {
			seen[loc] = true
			out = append(out, loc)
		}
	}
	return out, nil
}

// ParseSearchResponse returns the LOCATION of an SSDP response for a
// gateway on the local network, or "".
func ParseSearchResponse(b []byte) string {
	r := bufio.NewReader(bytes.NewReader(b))
	status, err := r.ReadString('\n')
	if err != nil || !strings.HasPrefix(status, "HTTP/1.1 200") {
		return ""
	}
	loc := ""
	for {
		line, err := r.ReadString('\n')
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "location") {
			loc = strings.TrimSpace(v)
		}
		if err != nil || strings.TrimSpace(line) == "" {
			break
		}
	}
	u, err := url.Parse(loc)
	if err != nil || u.Scheme != "http" || !allowedIP(net.ParseIP(u.Hostname())) {
		return ""
	}
	return loc
}

type device struct {
	URLBase string `xml:"URLBase"`
	Device  dev    `xml:"device"`
}

type dev struct {
	Services []service `xml:"serviceList>service"`
	Devices  []dev     `xml:"deviceList>device"`
}

type service struct {
	Type       string `xml:"serviceType"`
	ControlURL string `xml:"controlURL"`
}

// Control finds the WAN connection service of the gateway described at
// location and returns its control URL and service type.
func Control(ctx context.Context, c *http.Client, location string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var d device
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&d); err != nil {
		return "", "", fmt.Errorf("router description: %w", err)
	}
	svc := findService(d.Device)
	if svc == nil {
		return "", "", errors.New("router does not offer port mapping over UPnP")
	}
	base := location
	if d.URLBase != "" {
		base = d.URLBase
	}
	bu, err := url.Parse(base)
	if err != nil {
		return "", "", err
	}
	cu, err := bu.Parse(svc.ControlURL)
	if err != nil {
		return "", "", err
	}
	if !allowedIP(net.ParseIP(cu.Hostname())) {
		return "", "", errors.New("router control URL is not on the local network")
	}
	return cu.String(), svc.Type, nil
}

func findService(d dev) *service {
	for i := range d.Services {
		t := d.Services[i].Type
		if strings.Contains(t, ":WANIPConnection:") || strings.Contains(t, ":WANPPPConnection:") {
			return &d.Services[i]
		}
	}
	for _, sub := range d.Devices {
		if s := findService(sub); s != nil {
			return s
		}
	}
	return nil
}

// Mappings lists every port mapping (at most 256).
func Mappings(ctx context.Context, c *http.Client, controlURL, serviceType string) ([]Mapping, error) {
	var out []Mapping
	for i := 0; i < 256; i++ {
		m, err := entry(ctx, c, controlURL, serviceType, i)
		if errors.Is(err, errNoMore) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out = append(out, m)
	}
	return out, nil
}

var errNoMore = errors.New("no more entries")

func entry(ctx context.Context, c *http.Client, controlURL, serviceType string, index int) (Mapping, error) {
	body := `<?xml version="1.0"?>` +
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">` +
		`<s:Body><u:GetGenericPortMappingEntry xmlns:u="` + xmlEscape(serviceType) + `">` +
		`<NewPortMappingIndex>` + strconv.Itoa(index) + `</NewPortMappingIndex>` +
		`</u:GetGenericPortMappingEntry></s:Body></s:Envelope>`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, controlURL, strings.NewReader(body))
	if err != nil {
		return Mapping{}, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+serviceType+`#GetGenericPortMappingEntry"`)
	resp, err := c.Do(req)
	if err != nil {
		return Mapping{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return Mapping{}, err
	}
	if resp.StatusCode == http.StatusInternalServerError {
		return Mapping{}, errNoMore // SpecifiedArrayIndexInvalid (713) ends the list
	}
	if resp.StatusCode != http.StatusOK {
		return Mapping{}, fmt.Errorf("router answered HTTP %d", resp.StatusCode)
	}
	return parseEntry(data)
}

func parseEntry(data []byte) (Mapping, error) {
	var env struct {
		Body struct {
			Resp struct {
				ExternalPort   string `xml:"NewExternalPort"`
				Protocol       string `xml:"NewProtocol"`
				InternalPort   string `xml:"NewInternalPort"`
				InternalClient string `xml:"NewInternalClient"`
				Enabled        string `xml:"NewEnabled"`
				Description    string `xml:"NewPortMappingDescription"`
			} `xml:",any"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(data, &env); err != nil {
		return Mapping{}, err
	}
	r := env.Body.Resp
	ext, _ := strconv.Atoi(strings.TrimSpace(r.ExternalPort))
	in, _ := strconv.Atoi(strings.TrimSpace(r.InternalPort))
	return Mapping{
		ExternalPort: ext, Protocol: strings.ToUpper(strings.TrimSpace(r.Protocol)),
		InternalPort: in, InternalClient: strings.TrimSpace(r.InternalClient),
		Enabled: strings.TrimSpace(r.Enabled) != "0", Description: strings.TrimSpace(r.Description),
	}, nil
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// LocalIPs returns this computer's own unicast addresses.
func LocalIPs() map[string]bool {
	out := map[string]bool{}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() {
			out[n.IP.String()] = true
		}
	}
	return out
}
