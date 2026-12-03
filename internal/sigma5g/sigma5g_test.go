package sigma5g

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/org/sigma/pkg/sigma-core/sba/n11"
	"github.com/org/sigma/pkg/sigma-core/sba/nrf"
)

func TestRegisterDiscoverAndN11(t *testing.T) {
	var registered bool

	smf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/nsmf-pdusession/v1/sm-contexts") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"pduSessionId": 7, "cause": "OK"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer smf.Close()
	smfPort := smf.Listener.Addr().(*net.TCPAddr).Port

	nrfServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/nnrf-nfm/v1/nf-instances"):
			registered = true
			w.WriteHeader(http.StatusCreated)
		case strings.HasPrefix(r.URL.Path, "/nnrf-disc/v1/nf-instances"):
			profile := &nrf.NFProfile{
				NFInstanceID: "smf-1",
				NFType:       "SMF",
				NFStatus:     "REGISTERED",
				NFServiceList: []nrf.NFService{{
					ServiceInstanceID: "smf-1-svc",
					ServiceName:       "nsmf-pdusession",
					Scheme:            "http",
					NFServiceStatus:   "REGISTERED",
					APIPrefix:         "/",
					IPEndPoints:       []nrf.IPEndPoint{{IPv4Address: "127.0.0.1", Port: smfPort}},
				}},
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"nfInstances": []*nrf.NFProfile{profile}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer nrfServer.Close()

	svc, err := NewService(&Config{
		NRFURL:  nrfServer.URL,
		Profile: &nrf.NFProfile{NFInstanceID: "sigma-5g-test", NFType: "SMF", NFStatus: "REGISTERED"},
	}, nil, nil, nil)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	if err := svc.Register(context.Background()); err != nil {
		t.Fatalf("register: %v", err)
	}
	if !registered {
		t.Fatal("NRF did not receive the registration")
	}

	instances, err := svc.Discover(context.Background(), &nrf.DiscoveryParams{TargetNFType: "SMF"})
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(instances) != 1 || instances[0].NFInstanceID != "smf-1" {
		t.Fatalf("instances = %+v", instances)
	}

	response, err := svc.CreatePDUSession(context.Background(), &n11.CreatePDUSessionRequest{Supi: "imsi-123", PduSessionID: 7, Dnn: "internet"})
	if err != nil {
		t.Fatalf("n11: %v", err)
	}
	if response.PduSessionID != 7 {
		t.Fatalf("response = %+v", response)
	}
}

func TestHTTPAPIWithoutClient(t *testing.T) {
	svc, err := NewService(&Config{Profile: &nrf.NFProfile{NFInstanceID: "sigma-5g-test", NFType: "SMF"}}, nil, nil, nil)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	server := httptest.NewServer(svc.Handler())
	defer server.Close()

	resp, err := http.Get(server.URL + "/profile")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("profile status = %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	body := bytes.NewReader([]byte(`{"target_nf_type":"SMF"}`))
	resp, err = http.Post(server.URL+"/discover", "application/json", body)
	if err != nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("discover status = %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
}
