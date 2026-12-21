package upnp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

func TestParseSearchResponse(t *testing.T) {
	ok := "HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=120\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\nLOCATION: http://192.168.1.1:5000/rootDesc.xml\r\n\r\n"
	if got := ParseSearchResponse([]byte(ok)); got != "http://192.168.1.1:5000/rootDesc.xml" {
		t.Fatalf("got %q", got)
	}
	public := "HTTP/1.1 200 OK\r\nLOCATION: http://203.0.113.9/desc.xml\r\n\r\n"
	if got := ParseSearchResponse([]byte(public)); got != "" {
		t.Fatalf("public address accepted: %q", got)
	}
	if got := ParseSearchResponse([]byte("NOTIFY * HTTP/1.1\r\n\r\n")); got != "" {
		t.Fatal("non-response accepted")
	}
}

// fakeIGD is a router with two port mappings.
func fakeIGD(t *testing.T) *httptest.Server {
	mappings := []string{
		`<NewExternalPort>11434</NewExternalPort><NewProtocol>TCP</NewProtocol><NewInternalPort>11434</NewInternalPort><NewInternalClient>192.168.1.20</NewInternalClient><NewEnabled>1</NewEnabled><NewPortMappingDescription>ollama</NewPortMappingDescription>`,
		`<NewExternalPort>3074</NewExternalPort><NewProtocol>UDP</NewProtocol><NewInternalPort>3074</NewInternalPort><NewInternalClient>192.168.1.33</NewInternalClient><NewEnabled>1</NewEnabled><NewPortMappingDescription>console</NewPortMappingDescription>`,
	}
	reIndex := regexp.MustCompile(`<NewPortMappingIndex>(\d+)</NewPortMappingIndex>`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rootDesc.xml":
			fmt.Fprint(w, `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device><deviceList><device><deviceList><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>/ctl/IPConn</controlURL></service></serviceList></device></deviceList></device></deviceList></device></root>`)
		case "/ctl/IPConn":
			b, _ := io.ReadAll(r.Body)
			m := reIndex.FindSubmatch(b)
			var i int
			fmt.Sscan(string(m[1]), &i)
			if i >= len(mappings) {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError><errorCode>713</errorCode></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
				return
			}
			fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetGenericPortMappingEntryResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1">%s</u:GetGenericPortMappingEntryResponse></s:Body></s:Envelope>`, mappings[i])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestControlAndMappings(t *testing.T) {
	AllowLoopback = true
	defer func() { AllowLoopback = false }()
	srv := fakeIGD(t)
	c := Client()
	ctrl, typ, err := Control(context.Background(), c, srv.URL+"/rootDesc.xml")
	if err != nil {
		t.Fatal(err)
	}
	if ctrl != srv.URL+"/ctl/IPConn" || typ != "urn:schemas-upnp-org:service:WANIPConnection:1" {
		t.Fatalf("%s %s", ctrl, typ)
	}
	ms, err := Mappings(context.Background(), c, ctrl, typ)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || ms[0].ExternalPort != 11434 || ms[0].InternalClient != "192.168.1.20" || !ms[0].Enabled || ms[1].Protocol != "UDP" {
		t.Fatalf("%+v", ms)
	}
}

func TestClientRefusesPublicAndLoopback(t *testing.T) {
	srv := fakeIGD(t)
	resp, err := Client().Get(srv.URL + "/rootDesc.xml")
	if err == nil {
		resp.Body.Close()
		t.Fatal("loopback allowed without AllowLoopback")
	}
	resp, err = Client().Get("http://203.0.113.9/")
	if err == nil {
		resp.Body.Close()
		t.Fatal("public address allowed")
	}
}
