package mmsc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/org/sigma/internal/proto"
)

type fakeSender struct {
	to    []string
	texts []string
	err   error
}

func (f *fakeSender) SendSMS(_ context.Context, to, text string) error {
	f.to = append(f.to, to)
	f.texts = append(f.texts, text)
	return f.err
}

func newTestService(t *testing.T) (*Service, *MemoryMediaStore) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.MaxMessageSize = 16
	cfg.PreviewBaseURL = "https://mms.example.com/preview/"
	store := NewMemoryMediaStore()
	return NewService(cfg, store, &fakeSender{}, nil, nil), store
}

func TestSubmitStoresMedia(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	response, err := svc.Submit(ctx, &proto.MMSSubmit{
		From: "15550001", To: []string{"+1 555 0002"}, Subject: "photo",
		ContentType: "image/jpeg", Content: []byte("payload"),
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if response.Status != "stored" || response.PreviewURL != "https://mms.example.com/preview/"+response.MessageID {
		t.Fatalf("response = %+v", response)
	}
	data, contentType, err := svc.Media(ctx, response.MessageID)
	if err != nil || string(data) != "payload" || contentType != "image/jpeg" {
		t.Fatalf("media = %q %q err=%v", data, contentType, err)
	}
	message, err := svc.Get(response.MessageID)
	if err != nil || message.Subject != "photo" || message.To[0] != "15550002" {
		t.Fatalf("message = %+v err=%v", message, err)
	}
}

func TestFallbackToSMS(t *testing.T) {
	ctx := context.Background()
	cfg := DefaultConfig()
	cfg.MaxMessageSize = 4
	cfg.PreviewBaseURL = "https://mms.example.com/preview/"
	sender := &fakeSender{}
	svc := NewService(cfg, NewMemoryMediaStore(), sender, nil, nil)

	response, err := svc.Submit(ctx, &proto.MMSSubmit{
		From: "15550001", To: []string{"15550002", "15550003"}, Subject: "big",
		ContentType: "image/jpeg", Content: []byte("way too large"),
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if response.Status != "fallback" || response.Error != "" {
		t.Fatalf("response = %+v", response)
	}
	if len(sender.to) != 2 || !strings.Contains(sender.texts[0], response.PreviewURL) {
		t.Fatalf("sms = %+v %+v", sender.to, sender.texts)
	}
}

func TestUnsupportedWithoutFallback(t *testing.T) {
	cfg := DefaultConfig()
	cfg.FallbackEnabled = false
	svc := NewService(cfg, NewMemoryMediaStore(), nil, nil, nil)
	if _, err := svc.Submit(context.Background(), &proto.MMSSubmit{
		From: "15550001", To: []string{"15550002"}, ContentType: "application/x-executable",
	}); err != ErrUnsupported {
		t.Fatalf("err = %v", err)
	}
}

func TestMM1HTTPAndMultipart(t *testing.T) {
	svc, _ := newTestService(t)
	server := httptest.NewServer(svc.Handler())
	defer server.Close()

	body, _ := json.Marshal(&proto.MMSSubmit{
		From: "15550001", To: []string{"15550002"}, ContentType: "image/png", Content: []byte("png-bytes"),
	})
	resp, err := http.Post(server.URL+"/mm1/submit", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var submitted proto.MMSResponse
	if err := json.NewDecoder(resp.Body).Decode(&submitted); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()

	resp, err = http.Get(server.URL + "/mm1/messages/" + submitted.MessageID + "/media")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("media status = %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("from", "15550001")
	_ = writer.WriteField("to", "15550002,15550003")
	_ = writer.WriteField("subject", "multipart")
	_ = writer.WriteField("content_type", "image/jpeg")
	part, _ := writer.CreateFormFile("content", "image.jpg")
	_, _ = part.Write([]byte("jpeg"))
	_ = writer.Close()
	resp, err = http.Post(server.URL+"/mm1/submit", writer.FormDataContentType(), &buf)
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("multipart status = %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
}

func TestMM7SOAP(t *testing.T) {
	cfg := DefaultConfig()
	cfg.VASPID = "vasp"
	cfg.VASPPassword = "secret"
	svc := NewService(cfg, NewMemoryMediaStore(), &fakeSender{}, nil, nil)
	server := httptest.NewServer(svc.Handler())
	defer server.Close()

	soap := `<?xml version="1.0"?><soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><SubmitReq xmlns="http://www.3gpp.org/ftp/Specs/archive/23_series/23.140/schema/REL-6-MM7-1-4"><MessageID>mm7-1</MessageID><Sender>15550001</Sender><Recipients><Recipient>15550002</Recipient></Recipients><Subject>soap</Subject><ContentType>image/jpeg</ContentType><Content>` +
		base64.StdEncoding.EncodeToString([]byte("soap-data")) + `</Content></SubmitReq></soap:Body></soap:Envelope>`

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/mm7/submit", strings.NewReader(soap))
	req.Header.Set("Content-Type", "text/xml")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("unauthenticated: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	req, _ = http.NewRequest(http.MethodPost, server.URL+"/mm7/submit", strings.NewReader(soap))
	req.Header.Set("Content-Type", "text/xml")
	req.SetBasicAuth("vasp", "secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var response bytes.Buffer
	_, _ = response.ReadFrom(resp.Body)
	if !strings.Contains(response.String(), "mm7-1") || !strings.Contains(response.String(), "Retrieved") {
		t.Fatalf("response = %s", response.String())
	}
	if data, _, err := svc.Media(context.Background(), "mm7-1"); err != nil || string(data) != "soap-data" {
		t.Fatalf("stored media = %q err=%v", data, err)
	}
}
