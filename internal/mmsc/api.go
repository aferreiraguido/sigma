package mmsc

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/org/sigma/internal/httpx"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
)

// Handler returns the MMSC HTTP mux (MM1 + MM7).
//
//	POST /mm1/submit
//	GET  /mm1/messages/{id}
//	GET  /mm1/messages/{id}/media
//	POST /mm7/submit
//	GET  /stats
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/stats", s.handleStats)
	mux.HandleFunc("/mm1/submit", s.handleMM1Submit)
	mux.HandleFunc("/mm1/messages/", s.handleMM1Message)
	mux.HandleFunc("/mm7/submit", s.handleMM7Submit)
	return mux
}

func (s *Service) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"max_message_size": s.cfg.MaxMessageSize,
		"fallback_enabled": s.cfg.FallbackEnabled,
	})
}

func (s *Service) handleMM1Submit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	req, err := s.decodeMM1(r)
	if err != nil {
		writeMMError(w, err)
		return
	}
	response, err := s.Submit(r.Context(), req)
	if err != nil {
		if response != nil {
			httpx.WriteJSON(w, statusForError(err), response)
			return
		}
		writeMMError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, response)
}

func (s *Service) decodeMM1(r *http.Request) (*proto.MMSSubmit, error) {
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		return s.decodeMultipart(r)
	}
	var req proto.MMSSubmit
	if err := httpx.Decode(r, &req); err != nil {
		return nil, err
	}
	return &req, nil
}

func (s *Service) decodeMultipart(r *http.Request) (*proto.MMSSubmit, error) {
	maxBytes := int64(s.cfg.MaxMessageSize)*10 + 1<<20
	r.Body = http.MaxBytesReader(nil, r.Body, maxBytes)
	if err := r.ParseMultipartForm(maxBytes); err != nil {
		return nil, err
	}
	req := &proto.MMSSubmit{
		From:        r.FormValue("from"),
		Subject:     r.FormValue("subject"),
		ContentType: r.FormValue("content_type"),
	}
	for _, value := range r.MultipartForm.Value["to"] {
		for _, part := range strings.Split(value, ",") {
			if part = strings.TrimSpace(part); part != "" {
				req.To = append(req.To, part)
			}
		}
	}
	if file, header, err := r.FormFile("content"); err == nil {
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, int64(s.cfg.MaxMessageSize)*10))
		if err != nil {
			return nil, err
		}
		req.Content = data
		if req.ContentType == "" && header != nil {
			req.ContentType = header.Header.Get("Content-Type")
		}
	} else if raw := r.FormValue("content"); raw != "" {
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, errors.New("mmsc: content must be a file or base64")
		}
		req.Content = data
	}
	return req, nil
}

func (s *Service) handleMM1Message(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	segments := httpx.PathSegments(strings.TrimPrefix(r.URL.Path, "/mm1/messages"))
	if len(segments) == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	messageID := segments[0]
	if len(segments) == 1 {
		message, err := s.Get(messageID)
		if err != nil {
			writeMMError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, message)
		return
	}
	if segments[1] != "media" {
		httpx.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	data, contentType, err := s.Media(r.Context(), messageID)
	if err != nil {
		writeMMError(w, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, messageID, time.Time{}, bytes.NewReader(data))
}

func statusForError(err error) int {
	switch {
	case errors.Is(err, ErrTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, ErrUnsupported):
		return http.StatusUnsupportedMediaType
	case errors.Is(err, storage.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, storage.ErrNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

func writeMMError(w http.ResponseWriter, err error) {
	httpx.WriteError(w, statusForError(err), err.Error())
}
