package mmsc

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/xml"
	"io"
	"net/http"
	"strings"

	"github.com/org/sigma/internal/httpx"
	"github.com/org/sigma/internal/proto"
)

type mm7Envelope struct {
	XMLName xml.Name `xml:"Envelope"`
	Body    mm7Body  `xml:"Body"`
}

type mm7Body struct {
	Submit mm7Submit `xml:"SubmitReq"`
}

type mm7Submit struct {
	MessageID   string        `xml:"MessageID"`
	Sender      string        `xml:"Sender"`
	Recipients  mm7Recipients `xml:"Recipients"`
	Subject     string        `xml:"Subject"`
	ContentType string        `xml:"ContentType"`
	Content     string        `xml:"Content"`
}

type mm7Recipients struct {
	Recipient []string `xml:"Recipient"`
}

func (s *Service) handleMM7Submit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.authorizeVASP(r) {
		w.Header().Set("WWW-Authenticate", `Basic realm="sigma-mmsc"`)
		httpx.WriteError(w, http.StatusUnauthorized, "invalid VASP credentials")
		return
	}
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(s.cfg.MaxMessageSize)*10+1<<20))
	if err != nil {
		writeSOAPResponse(w, http.StatusBadRequest, "", "Rejected", err.Error())
		return
	}
	var envelope mm7Envelope
	if err := xml.Unmarshal(body, &envelope); err != nil {
		writeSOAPResponse(w, http.StatusBadRequest, "", "Rejected", "invalid SOAP envelope: "+err.Error())
		return
	}
	submit := envelope.Body.Submit
	req := &proto.MMSSubmit{
		MessageID:   submit.MessageID,
		From:        submit.Sender,
		To:          submit.Recipients.Recipient,
		Subject:     submit.Subject,
		ContentType: submit.ContentType,
	}
	if strings.TrimSpace(submit.Content) != "" {
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(submit.Content))
		if err != nil {
			writeSOAPResponse(w, http.StatusBadRequest, "", "Rejected", "content must be base64")
			return
		}
		req.Content = data
	}
	response, err := s.Submit(r.Context(), req)
	if err != nil && response == nil {
		writeSOAPResponse(w, statusForError(err), "", "Rejected", err.Error())
		return
	}
	status := "Retrieved"
	statusText := "submitted"
	if response != nil {
		if response.Status == "rejected" {
			status = "Rejected"
		}
		statusText = response.Status
		if response.Error != "" {
			statusText = response.Error
		}
	}
	writeSOAPResponse(w, http.StatusOK, response.MessageID, status, statusText)
}

func (s *Service) authorizeVASP(r *http.Request) bool {
	if s.cfg.VASPID == "" && s.cfg.VASPPassword == "" {
		return true
	}
	username, password, ok := r.BasicAuth()
	if !ok {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(username), []byte(s.cfg.VASPID)) == 1 &&
		subtle.ConstantTimeCompare([]byte(password), []byte(s.cfg.VASPPassword)) == 1
}

func writeSOAPResponse(w http.ResponseWriter, statusCode int, messageID, status, statusText string) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.WriteHeader(statusCode)
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/">`)
	b.WriteString(`<soap:Body><SubmitRsp xmlns="http://www.3gpp.org/ftp/Specs/archive/23_series/23.140/schema/REL-6-MM7-1-4">`)
	b.WriteString("<MessageID>" + escapeXML(messageID) + "</MessageID>")
	b.WriteString("<Status>" + escapeXML(status) + "</Status>")
	b.WriteString("<StatusText>" + escapeXML(statusText) + "</StatusText>")
	b.WriteString("</SubmitRsp></soap:Body></soap:Envelope>")
	_, _ = w.Write([]byte(b.String()))
}

func escapeXML(value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}
