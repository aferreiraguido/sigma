package nrf

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestClient(t *testing.T, handler http.Handler) (*NRFClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	client, err := NewNRFClient(&NRFConfig{NRFURL: srv.URL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	return client, srv
}

func TestRegisterAndDeregister(t *testing.T) {
	var registered bool
	client, srv := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			registered = r.URL.Path == "/nnrf-nfm/v1/nf-instances/nf-1"
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			registered = false
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	profile := &NFProfile{NFInstanceID: "nf-1", NFType: "SMF", NFStatus: "REGISTERED"}
	if err := client.RegisterNF(context.Background(), profile); err != nil {
		t.Fatalf("register: %v", err)
	}
	if !registered {
		t.Fatal("profile was not registered")
	}
	if err := client.DeregisterNF(context.Background(), "nf-1"); err != nil {
		t.Fatalf("deregister: %v", err)
	}
	if registered {
		t.Fatal("profile was not deregistered")
	}
}

func TestDiscoveryParamsQuery(t *testing.T) {
	params := &DiscoveryParams{
		TargetNFType:      "AMF",
		RequestNFType:     "SMF",
		ServiceNames:      []string{"namf-comm", "namf-evts"},
		SNssais:           []SNssai{{SST: 1, SD: "010203"}},
		PreferredLocality: "dc1",
		PreferredAPIVersions: map[string]string{
			"namf-comm": "v1",
		},
		PLMNID:   &PlmnID{MCC: "001", MNC: "01"},
		NsiList:  []string{"nsi-1"},
		NFStatus: "REGISTERED",
		Limit:    10,
	}
	q := params.Query()
	if q.Get("target-nf-type") != "AMF" || q.Get("request-nf-type") != "SMF" {
		t.Fatalf("unexpected query: %v", q)
	}
	if q.Get("service-names") != "namf-comm,namf-evts" {
		t.Fatalf("unexpected service names: %s", q.Get("service-names"))
	}
	if q.Get("snssai") != "1-010203" {
		t.Fatalf("unexpected snssai: %s", q.Get("snssai"))
	}
	if q.Get("plmn-id") != "00101" {
		t.Fatalf("unexpected plmn: %s", q.Get("plmn-id"))
	}
}

func TestDiscoverAndGetService(t *testing.T) {
	client, srv := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/nnrf-disc/v1/nf-instances" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		resp := NFDiscoveryResponse{NFInstances: []*NFProfile{{
			NFInstanceID: "amf-1",
			NFType:       "AMF",
			NFStatus:     "REGISTERED",
			FQDN:         "amf.example.com",
			NFServiceList: []NFService{{
				ServiceInstanceID: "svc-1",
				ServiceName:       "namf-comm",
				Scheme:            "https",
				NFServiceStatus:   "REGISTERED",
				IPEndPoints:       []IPEndPoint{{IPv4Address: "10.0.0.1", Port: 8080}},
				APIPrefix:         "/namf-comm/v1",
			}},
		}}}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	instances, err := client.DiscoverNFWithParams(context.Background(), &DiscoveryParams{TargetNFType: "AMF"})
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("unexpected instances: %d", len(instances))
	}
	svc, profile, err := client.GetNFService(context.Background(), "AMF", "namf-comm")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}
	serviceURL, err := BuildServiceURL(profile, svc)
	if err != nil {
		t.Fatalf("build URL: %v", err)
	}
	if serviceURL != "https://10.0.0.1:8080/namf-comm/v1" {
		t.Fatalf("unexpected service URL: %s", serviceURL)
	}
}

func TestCreateSubscription(t *testing.T) {
	client, srv := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/nnrf-nfm/v1/subscriptions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(SubscriptionResponse{SubscriptionID: "sub-1"})
	}))
	defer srv.Close()

	resp, err := client.CreateSubscription(context.Background(), &Subscription{
		NFType:          "AMF",
		NotificationURI: "https://sigma.example.com/notify",
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if resp.SubscriptionID != "sub-1" {
		t.Fatalf("unexpected subscription id: %s", resp.SubscriptionID)
	}
}

func TestProfileValidation(t *testing.T) {
	if err := (&NFProfile{}).Validate(); err == nil {
		t.Fatal("expected missing fields error")
	}
	if err := (&NFProfile{NFInstanceID: "nf", NFType: "SMF"}).Validate(); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}
