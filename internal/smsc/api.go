package smsc

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/org/sigma/internal/httpx"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
)

// Handler returns the SMSC REST API mux.
//
//	POST /submit
//	GET  /messages?limit=100
//	GET  /messages/{id}
//	POST /messages/{id}/report
//	GET  /stats
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/stats", s.handleStats)
	mux.HandleFunc("/submit", s.handleSubmit)
	mux.HandleFunc("/messages", s.handleMessages)
	mux.HandleFunc("/messages/", s.handleMessage)
	return mux
}

func (s *Service) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	count, err := s.Count(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]interface{}{"messages": count})
}

func (s *Service) handleSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req proto.SMSSubmit
	if err := httpx.Decode(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	response, err := s.Submit(r.Context(), &req)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, storage.ErrInvalid) {
			status = http.StatusBadRequest
		}
		if response == nil {
			httpx.WriteError(w, status, err.Error())
			return
		}
		httpx.WriteJSON(w, status, response)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, response)
}

func (s *Service) handleMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 100
	}
	records, err := s.List(r.Context(), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, records)
}

func (s *Service) handleMessage(w http.ResponseWriter, r *http.Request) {
	segments := httpx.PathSegments(strings.TrimPrefix(r.URL.Path, "/messages"))
	if len(segments) == 0 {
		s.handleMessages(w, r)
		return
	}
	messageID := segments[0]
	if len(segments) == 1 {
		if r.Method != http.MethodGet {
			httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		record, err := s.Get(r.Context(), messageID)
		if err != nil {
			writeError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, record)
		return
	}
	if segments[1] != "report" || r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	var report proto.SMSDeliveryReport
	if err := httpx.Decode(r, &report); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	report.MessageID = messageID
	if err := s.DeliveryReport(r.Context(), &report); err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message_id": messageID, "status": report.Status})
}

func writeError(w http.ResponseWriter, err error) {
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
