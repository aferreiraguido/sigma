package n16

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
	"github.com/org/sigma/pkg/sigma-core/sba/sbi"
)

func testClient(t *testing.T, handler http.Handler) *sbi.SBIClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client, err := sbi.NewSBIClient(&sbi.SBIConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("new SBI client: %v", err)
	}
	return client
}

func TestGetSubscriptionData(t *testing.T) {
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/am-data"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"gpsis": []string{"msisdn-1"}})
		case strings.HasSuffix(r.URL.Path, "/smf-select-data"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"dnn": "internet"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	udm := NewNudmClient(client)
	data, err := udm.GetSubscriptionData(context.Background(), "imsi-1", []sbaJSON.DataSetName{sbaJSON.DataSetAM, sbaJSON.DataSetSMFSel})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if data.AmData == nil || data.SmfSelectionData == nil {
		t.Fatalf("missing data sets: %+v", data)
	}
	if len(data.Raw) != 2 {
		t.Fatalf("unexpected raw map: %+v", data.Raw)
	}
	if _, err := udm.GetSubscriptionData(context.Background(), "imsi-1", []sbaJSON.DataSetName{"BOGUS"}); err == nil {
		t.Fatal("expected unsupported data set error")
	}
}

func TestSubscribeAndUnsubscribe(t *testing.T) {
	var deleted bool
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			_ = json.NewEncoder(w).Encode(SubscriptionResponse{SubscriptionID: "sub-1"})
		case http.MethodDelete:
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	udm := NewNudmClient(client)
	resp, err := udm.SubscribeToNotifications(context.Background(), "imsi-1", &SubscriptionRequest{
		DataType:        sbaJSON.DataSetAM,
		NotificationURI: "https://sigma.example.com/notify",
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if resp.SubscriptionID != "sub-1" {
		t.Fatalf("unexpected subscription: %+v", resp)
	}
	if err := udm.Unsubscribe(context.Background(), "imsi-1", "sub-1"); err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}
	if !deleted {
		t.Fatal("subscription was not deleted")
	}
}

func TestGenerateAuthData(t *testing.T) {
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/generate-auth-data") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(GenerateAuthDataResponse{
			AuthType:             "5G_AKA",
			AuthenticationVector: &AuthenticationVector{AvType: "5G_HE_AKA", RAND: "rand", AUTN: "autn"},
		})
	}))
	ueau := NewUEAUClient(client)
	resp, err := ueau.GenerateAuthData(context.Background(), "imsi-1", &GenerateAuthDataRequest{
		AuthenticationInfo: &AuthenticationInfo{AuthenticationMethod: "5G_AKA", ServingNetworkName: "5G:mnc001.mcc001.3gppnetwork.org"},
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if resp.AuthenticationVector == nil || resp.AuthenticationVector.RAND != "rand" {
		t.Fatalf("unexpected auth data: %+v", resp)
	}
}
