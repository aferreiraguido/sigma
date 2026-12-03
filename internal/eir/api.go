package eir

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/org/sigma/internal/httpx"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
)

// Handler returns the EIR REST API mux.
//
//	GET/POST       /equipment
//	GET/PUT/DELETE /equipment/{imei}
//	POST           /equipment/check
//	POST           /equipment/bulk
//	GET            /equipment/export?format=csv|json
//	GET            /stats
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/stats", s.handleStats)
	mux.HandleFunc("/equipment", s.handleEquipment)
	mux.HandleFunc("/equipment/check", s.handleCheck)
	mux.HandleFunc("/equipment/bulk", s.handleBulk)
	mux.HandleFunc("/equipment/export", s.handleExport)
	mux.HandleFunc("/equipment/", s.handleItem)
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
	httpx.WriteJSON(w, http.StatusOK, map[string]interface{}{"equipment": count})
}

func (s *Service) handleEquipment(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items, err := s.List(r.Context())
		if err != nil {
			writeError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, items)
	case http.MethodPost:
		var item storage.Equipment
		if err := httpx.Decode(r, &item); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.Create(r.Context(), &item); err != nil {
			writeError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, item)
	default:
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) handleItem(w http.ResponseWriter, r *http.Request) {
	segments := httpx.PathSegments(strings.TrimPrefix(r.URL.Path, "/equipment"))
	if len(segments) == 0 {
		s.handleEquipment(w, r)
		return
	}
	imei := segments[0]
	switch r.Method {
	case http.MethodGet:
		item, err := s.Get(r.Context(), imei)
		if err != nil {
			writeError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, item)
	case http.MethodPut:
		var item storage.Equipment
		if err := httpx.Decode(r, &item); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if item.IMEI == "" {
			item.IMEI = imei
		}
		if item.IMEI != imei {
			httpx.WriteError(w, http.StatusBadRequest, "imei in body does not match path")
			return
		}
		if err := s.Update(r.Context(), &item); err != nil {
			writeError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, item)
	case http.MethodDelete:
		if err := s.Delete(r.Context(), imei); err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Service) handleCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req proto.EquipmentCheckRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.Check(r.Context(), req.IMEI)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (s *Service) handleBulk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "csv") || strings.Contains(contentType, "plain") {
		var items []*storage.Equipment
		body, err := readLimited(r)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		items, err = ParseCSV(body)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		httpx.WriteJSON(w, http.StatusOK, s.Bulk(r.Context(), items))
		return
	}

	var raw json.RawMessage
	if err := httpx.DecodeLoose(r, &raw); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	var items []*storage.Equipment
	if err := json.Unmarshal(raw, &items); err != nil {
		var wrapper struct {
			Equipment []*storage.Equipment `json:"equipment"`
		}
		if err := json.Unmarshal(raw, &wrapper); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "expected an equipment array or {\"equipment\":[]}")
			return
		}
		items = wrapper.Equipment
	}
	if len(items) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "no equipment supplied")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s.Bulk(r.Context(), items))
}

func (s *Service) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if r.URL.Query().Get("format") == "csv" {
		data, err := s.ExportCSV(r.Context())
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="eir-equipment.csv"`)
		_, _ = w.Write(data)
		return
	}
	items, err := s.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items)
}

func readLimited(r *http.Request) ([]byte, error) {
	defer r.Body.Close()
	return io.ReadAll(io.LimitReader(r.Body, httpx.MaxBodyBytes))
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
