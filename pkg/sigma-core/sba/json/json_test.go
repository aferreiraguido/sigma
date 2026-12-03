package json

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDurationAndDateTime(t *testing.T) {
	data, err := json.Marshal(struct {
		D Duration `json:"d"`
		T DateTime `json:"t"`
	}{
		D: Duration("PT30S"),
		T: DateTime(time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), "PT30S") || !strings.Contains(string(data), "2026-11-29T10:00:00Z") {
		t.Fatalf("unexpected JSON: %s", data)
	}

	var decoded struct {
		D Duration `json:"d"`
		T DateTime `json:"t"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.D != "PT30S" {
		t.Fatalf("duration mismatch: %q", decoded.D)
	}
}

func TestPlmnSnssaiValidation(t *testing.T) {
	p := PLMNID{MCC: "001", MNC: "01"}
	if err := p.Validate(); err != nil {
		t.Fatalf("valid PLMN rejected: %v", err)
	}
	if p.String() != "00101" {
		t.Fatalf("unexpected PLMN string: %s", p.String())
	}
	if err := (&PLMNID{MCC: "1", MNC: "01"}).Validate(); err == nil {
		t.Fatal("expected invalid MCC")
	}

	s := SNssai{SST: 1, SD: "010203"}
	if err := s.Validate(); err != nil {
		t.Fatalf("valid SNSSAI rejected: %v", err)
	}
	if s.String() != "1-010203" {
		t.Fatalf("unexpected SNSSAI string: %s", s.String())
	}
	if err := (&SNssai{SST: 1, SD: "xyz"}).Validate(); err == nil {
		t.Fatal("expected invalid SD")
	}
}

func TestProblemDetails(t *testing.T) {
	p := NewProblemDetails(404, "Not Found", "user does not exist")
	if p.Error() != "user does not exist" {
		t.Fatalf("unexpected error string: %s", p.Error())
	}
	if CauseUserUnknown == "" {
		t.Fatal("cause constant must not be empty")
	}
}

func TestApplyJSONPatchObject(t *testing.T) {
	doc := []byte(`{"supi":"00101","dnn":"internet","qos":{"5qi":9}}`)
	patch := JsonPatch{
		{Op: "replace", Path: "/dnn", Value: "ims"},
		{Op: "add", Path: "/qos/arp", Value: map[string]interface{}{"priorityLevel": 5}},
		{Op: "remove", Path: "/supi"},
		{Op: "test", Path: "/qos/5qi", Value: float64(9)},
	}
	out, err := ApplyJSONPatch(doc, patch)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if result["dnn"] != "ims" {
		t.Fatalf("replace failed: %v", result)
	}
	if _, ok := result["supi"]; ok {
		t.Fatalf("remove failed: %v", result)
	}
	qos, _ := result["qos"].(map[string]interface{})
	if qos == nil || qos["arp"] == nil {
		t.Fatalf("add failed: %v", result)
	}
}

func TestApplyJSONPatchArrays(t *testing.T) {
	doc := []byte(`{"snssais":[{"sst":1},{"sst":2}]}`)
	patch := JsonPatch{
		{Op: "add", Path: "/snssais/1", Value: map[string]interface{}{"sst": 3}},
		{Op: "remove", Path: "/snssais/0"},
		{Op: "add", Path: "/snssais/-", Value: map[string]interface{}{"sst": 4}},
	}
	out, err := ApplyJSONPatch(doc, patch)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	var result struct {
		Snssais []struct {
			SST int `json:"sst"`
		} `json:"snssais"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(result.Snssais) != 3 {
		t.Fatalf("unexpected array length: %d", len(result.Snssais))
	}
	if result.Snssais[0].SST != 3 || result.Snssais[2].SST != 4 {
		t.Fatalf("unexpected array content: %+v", result.Snssais)
	}
}

func TestApplyJSONPatchMoveCopyEscaping(t *testing.T) {
	doc := []byte(`{"a/b":{"x":1},"target":{}}`)
	patch := JsonPatch{
		{Op: "copy", From: "/a~1b/x", Path: "/target/y"},
		{Op: "move", From: "/a~1b/x", Path: "/target/z"},
	}
	out, err := ApplyJSONPatch(doc, patch)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	target := result["target"].(map[string]interface{})
	if target["y"] != float64(1) || target["z"] != float64(1) {
		t.Fatalf("move/copy failed: %v", target)
	}
}

func TestJsonPatchApplyStruct(t *testing.T) {
	type profile struct {
		Dnn    string `json:"dnn"`
		FiveQI int    `json:"5qi"`
	}
	p := profile{Dnn: "internet", FiveQI: 9}
	patch := JsonPatch{{Op: "replace", Path: "/dnn", Value: "ims"}}
	if err := patch.Apply(&p); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if p.Dnn != "ims" {
		t.Fatalf("unexpected dnn: %s", p.Dnn)
	}
}

func TestInvalidPatch(t *testing.T) {
	if _, err := ApplyJSONPatch([]byte(`{}`), JsonPatch{{Op: "bogus", Path: "/x"}}); err == nil {
		t.Fatal("expected unknown operation error")
	}
	if _, err := ApplyJSONPatch([]byte(`{}`), JsonPatch{{Op: "remove", Path: "/missing"}}); err == nil {
		t.Fatal("expected missing path error")
	}
}
