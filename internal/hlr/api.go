package hlr

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/org/sigma/internal/httpx"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
)

// Handler returns the HLR REST API mux.
//
//	GET/POST      /subscribers
//	GET/PUT/DELETE /subscribers/{imsi}
//	GET           /subscribers/{imsi}/location
//	GET           /subscribers/{imsi}/services
//	POST          /subscribers/{imsi}/auth
//	POST          /subscribers/bulk
//	GET           /stats
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/stats", s.handleStats)
	mux.HandleFunc("/subscribers", s.handleSubscribers)
	mux.HandleFunc("/subscribers/bulk", s.handleBulk)
	mux.HandleFunc("/subscribers/", s.handleSubscriber)
	return mux
}

func (s *Service) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	count, err := s.Count(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"subscribers": count,
	})
}

func (s *Service) handleSubscribers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		subs, err := s.List(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, subs)
	case http.MethodPost:
		var sub proto.Subscriber
		if err := httpx.Decode(r, &sub); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.Create(r.Context(), &sub); err != nil {
			writeStoreError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, sub)
	default:
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) handleSubscriber(w http.ResponseWriter, r *http.Request) {
	segments := httpx.PathSegments(strings.TrimPrefix(r.URL.Path, "/subscribers"))
	if len(segments) == 0 {
		s.handleSubscribers(w, r)
		return
	}
	imsi := segments[0]
	if len(segments) == 1 {
		switch r.Method {
		case http.MethodGet:
			sub, err := s.Get(r.Context(), imsi)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, sub)
		case http.MethodPut:
			var sub proto.Subscriber
			if err := httpx.Decode(r, &sub); err != nil {
				httpx.WriteError(w, http.StatusBadRequest, err.Error())
				return
			}
			if sub.IMSI == "" {
				sub.IMSI = imsi
			}
			if sub.IMSI != imsi {
				httpx.WriteError(w, http.StatusBadRequest, "imsi in body does not match path")
				return
			}
			if err := s.Update(r.Context(), &sub); err != nil {
				writeStoreError(w, err)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, sub)
		case http.MethodDelete:
			if err := s.Delete(r.Context(), imsi); err != nil {
				writeStoreError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	switch segments[1] {
	case "location":
		if r.Method != http.MethodGet {
			httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		info, err := s.Location(r.Context(), imsi)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, info)
	case "services":
		if r.Method != http.MethodGet {
			httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		sub, err := s.Get(r.Context(), imsi)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"imsi":                   sub.IMSI,
			"service_profile":        sub.ServiceProfile,
			"teleservices":           sub.TeleserviceList,
			"bearer_services":        sub.BearerServiceList,
			"supplementary_services": sub.SSList,
			"odb_data":               sub.ODBData,
			"roaming_allowed":        sub.RoamingAllowed,
			"roaming_restricted":     sub.RoamingRestricted,
		})
	case "auth":
		if r.Method != http.MethodPost {
			httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		req := struct {
			Count      int    `json:"count"`
			VectorType string `json:"vector_type"`
		}{Count: 1, VectorType: "EUTRAN"}
		if r.Body != nil && r.ContentLength != 0 {
			if err := httpx.DecodeLoose(r, &req); err != nil {
				httpx.WriteError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		vectors, err := s.Vectors(r.Context(), imsi, req.Count, req.VectorType)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, proto.AuthInfoResponse{IMSI: imsi, Vectors: vectors})
	default:
		httpx.WriteError(w, http.StatusNotFound, "not found")
	}
}

func (s *Service) handleBulk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var raw json.RawMessage
	if err := httpx.DecodeLoose(r, &raw); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	var subscribers []*proto.Subscriber
	if err := json.Unmarshal(raw, &subscribers); err != nil {
		var wrapper struct {
			Subscribers []*proto.Subscriber `json:"subscribers"`
		}
		if err := json.Unmarshal(raw, &wrapper); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "expected a subscriber array or {\"subscribers\":[]}")
			return
		}
		subscribers = wrapper.Subscribers
	}
	if len(subscribers) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "no subscribers supplied")
		return
	}
	if len(subscribers) > 10000 {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "bulk limit is 10000 records")
		return
	}
	result := s.Bulk(r.Context(), subscribers)
	status := http.StatusOK
	if result.Failed > 0 && result.Created == 0 && result.Updated == 0 {
		status = http.StatusBadRequest
	}
	httpx.WriteJSON(w, status, result)
}

// ParseCount parses a positive count query parameter.
func ParseCount(value string, def int) int {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not found")
	case errors.Is(err, storage.ErrConflict):
		httpx.WriteError(w, http.StatusConflict, "already exists")
	case errors.Is(err, storage.ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, "invalid record")
	case errors.Is(err, storage.ErrUnavailable):
		httpx.WriteError(w, http.StatusServiceUnavailable, err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}
