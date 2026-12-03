package sigma5g

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/org/sigma/internal/httpx"
	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
	"github.com/org/sigma/pkg/sigma-core/sba/n11"
	"github.com/org/sigma/pkg/sigma-core/sba/n16"
	"github.com/org/sigma/pkg/sigma-core/sba/n26"
	"github.com/org/sigma/pkg/sigma-core/sba/nrf"
)

// Handler returns the 5G gateway REST API mux.
//
//	GET  /profile
//	GET  /status
//	POST /discover
//	POST /n11/pdu-sessions
//	DELETE /n11/pdu-sessions/{id}
//	GET  /n16/subscription-data/{supi}?data_sets=...
//	POST /n16/auth-vectors/{supi}
//	GET  /n20/subscription-data/{ueid}
//	POST /n26/app-sessions
//	POST /n26/slice-selection
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/stats", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, s.Status())
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, s.Status())
	})
	mux.HandleFunc("/profile", s.handleProfile)
	mux.HandleFunc("/discover", s.handleDiscover)
	mux.HandleFunc("/n11/pdu-sessions", s.handlePDUSessions)
	mux.HandleFunc("/n11/pdu-sessions/", s.handlePDUSession)
	mux.HandleFunc("/n16/subscription-data/", s.handleN16Subscription)
	mux.HandleFunc("/n16/auth-vectors/", s.handleN16Auth)
	mux.HandleFunc("/n20/subscription-data/", s.handleN20Subscription)
	mux.HandleFunc("/n26/app-sessions", s.handleN26AppSession)
	mux.HandleFunc("/n26/slice-selection", s.handleN26SliceSelection)
	return mux
}

func (s *Service) handleProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	profile := s.Profile()
	if profile == nil {
		httpx.WriteError(w, http.StatusNotFound, "no NF profile configured")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, profile)
}

type discoveryRequest struct {
	TargetNFType         string            `json:"target_nf_type"`
	RequestNFType        string            `json:"request_nf_type"`
	ServiceNames         []string          `json:"service_names"`
	SNssais              []nrf.SNssai      `json:"snssais"`
	PreferredLocality    string            `json:"preferred_locality"`
	PreferredAPIVersions map[string]string `json:"preferred_api_versions"`
	Limit                int               `json:"limit"`
}

func (s *Service) handleDiscover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req discoveryRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	instances, err := s.Discover(r.Context(), &nrf.DiscoveryParams{
		TargetNFType:         req.TargetNFType,
		RequestNFType:        req.RequestNFType,
		ServiceNames:         req.ServiceNames,
		SNssais:              req.SNssais,
		PreferredLocality:    req.PreferredLocality,
		PreferredAPIVersions: req.PreferredAPIVersions,
		Limit:                req.Limit,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]interface{}{"nf_instances": instances, "count": len(instances)})
}

func (s *Service) handlePDUSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req n11.CreatePDUSessionRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	response, err := s.CreatePDUSession(r.Context(), &req)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, response)
}

func (s *Service) handlePDUSession(w http.ResponseWriter, r *http.Request) {
	segments := httpx.PathSegments(strings.TrimPrefix(r.URL.Path, "/n11/pdu-sessions"))
	if len(segments) == 0 || r.Method != http.MethodDelete {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id, err := strconv.Atoi(segments[0])
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid pdu session id")
		return
	}
	var req n11.ReleasePDUSessionRequest
	if r.ContentLength != 0 {
		if err := httpx.DecodeLoose(r, &req); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	response, err := s.ReleasePDUSession(r.Context(), id, &req)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

func (s *Service) handleN16Subscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	segments := httpx.PathSegments(strings.TrimPrefix(r.URL.Path, "/n16/subscription-data"))
	if len(segments) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "supi is required")
		return
	}
	var dataSets []sbaJSON.DataSetName
	if raw := r.URL.Query().Get("data_sets"); raw != "" {
		for _, item := range strings.Split(raw, ",") {
			if item = strings.TrimSpace(item); item != "" {
				dataSets = append(dataSets, sbaJSON.DataSetName(item))
			}
		}
	}
	data, err := s.GetSubscriptionData(r.Context(), segments[0], dataSets)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, data)
}

func (s *Service) handleN16Auth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	segments := httpx.PathSegments(strings.TrimPrefix(r.URL.Path, "/n16/auth-vectors"))
	if len(segments) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "supi is required")
		return
	}
	var req n16.GenerateAuthDataRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := s.GenerateAuthData(r.Context(), segments[0], &req)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, data)
}

func (s *Service) handleN20Subscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	segments := httpx.PathSegments(strings.TrimPrefix(r.URL.Path, "/n20/subscription-data"))
	if len(segments) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "ueid is required")
		return
	}
	data, err := s.GetUDRSubscriptionData(r.Context(), segments[0])
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, data)
}

func (s *Service) handleN26AppSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req n26.AppSessionCreateRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	response, err := s.CreateAppSession(r.Context(), &req)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, response)
}

func (s *Service) handleN26SliceSelection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req n26.SliceSelectionRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	response, err := s.SelectSlice(r.Context(), &req)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

func writeError(w http.ResponseWriter, err error) {
	message := err.Error()
	if strings.Contains(message, "not configured") {
		httpx.WriteError(w, http.StatusServiceUnavailable, message)
		return
	}
	httpx.WriteError(w, http.StatusBadGateway, message)
}
