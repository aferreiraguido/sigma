package json

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// Codec provides JSON encoding/decoding for 5G SBA (TS 29.571)
type Codec struct {
	// Custom marshalers for specific types
	customMarshalers   map[reflect.Type]func(interface{}) ([]byte, error)
	customUnmarshalers map[reflect.Type]func([]byte, interface{}) error
}

// NewCodec creates a new JSON codec
func NewCodec() *Codec {
	return &Codec{
		customMarshalers:   make(map[reflect.Type]func(interface{}) ([]byte, error)),
		customUnmarshalers: make(map[reflect.Type]func([]byte, interface{}) error),
	}
}

// RegisterMarshaler registers a custom marshaler for a type
func (c *Codec) RegisterMarshaler(t reflect.Type, fn func(interface{}) ([]byte, error)) {
	c.customMarshalers[t] = fn
}

// RegisterUnmarshaler registers a custom unmarshaler for a type
func (c *Codec) RegisterUnmarshaler(t reflect.Type, fn func([]byte, interface{}) error) {
	c.customUnmarshalers[t] = fn
}

// Marshal encodes a value to JSON
func (c *Codec) Marshal(v interface{}) ([]byte, error) {
	// Check for custom marshaler
	t := reflect.TypeOf(v)
	if t != nil {
		if fn, ok := c.customMarshalers[t]; ok {
			return fn(v)
		}
		// Check pointer type
		if t.Kind() == reflect.Ptr {
			if fn, ok := c.customMarshalers[t.Elem()]; ok {
				return fn(v)
			}
		}
	}

	return json.Marshal(v)
}

// Unmarshal decodes JSON to a value
func (c *Codec) Unmarshal(data []byte, v interface{}) error {
	// Check for custom unmarshaler
	t := reflect.TypeOf(v)
	if t != nil && t.Kind() == reflect.Ptr {
		elemType := t.Elem()
		if fn, ok := c.customUnmarshalers[elemType]; ok {
			return fn(data, v)
		}
	}

	return json.Unmarshal(data, v)
}

// MustMarshal marshals or panics
func (c *Codec) MustMarshal(v interface{}) []byte {
	data, err := c.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("json marshal: %v", err))
	}
	return data
}

// MustUnmarshal unmarshals or panics
func (c *Codec) MustUnmarshal(data []byte, v interface{}) {
	if err := c.Unmarshal(data, v); err != nil {
		panic(fmt.Sprintf("json unmarshal: %v", err))
	}
}

// Common 3GPP TS 29.571 Data Types

// Duration represents 3GPP duration (ISO 8601)
type Duration string

// DateTime represents 3GPP date-time (ISO 8601)
type DateTime time.Time

// MarshalJSON implements json.Marshaler
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(d))
}

// UnmarshalJSON implements json.Unmarshaler
func (d *Duration) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	*d = Duration(s)
	return nil
}

// MarshalJSON implements json.Marshaler
func (dt DateTime) MarshalJSON() ([]byte, error) {
	t := time.Time(dt)
	return json.Marshal(t.Format(time.RFC3339))
}

// UnmarshalJSON implements json.Unmarshaler
func (dt *DateTime) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return err
	}
	*dt = DateTime(t)
	return nil
}

// SupportedFeatures represents 3GPP supported features bitmask
type SupportedFeatures string

// MarshalJSON implements json.Marshaler
func (sf SupportedFeatures) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(sf))
}

// UnmarshalJSON implements json.Unmarshaler
func (sf *SupportedFeatures) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	*sf = SupportedFeatures(s)
	return nil
}

// PlmnID represents PLMN Identity (MCC+MNC)
type PlmnID struct {
	MCC string `json:"mcc"`
	MNC string `json:"mnc"`
}

// Validate checks if PLMN ID is valid
func (p *PlmnID) Validate() error {
	if len(p.MCC) != 3 {
		return fmt.Errorf("MCC must be 3 digits")
	}
	if len(p.MNC) < 2 || len(p.MNC) > 3 {
		return fmt.Errorf("MNC must be 2 or 3 digits")
	}
	return nil
}

// String returns PLMN ID as string
func (p *PlmnID) String() string {
	return p.MCC + p.MNC
}

// Snssai represents Single Network Slice Selection Assistance Information
type Snssai struct {
	SST int    `json:"sst"`
	SD  string `json:"sd,omitempty"`
}

// Validate checks if SNSSAI is valid
func (s *Snssai) Validate() error {
	if s.SST < 0 || s.SST > 255 {
		return fmt.Errorf("SST must be 0-255")
	}
	if s.SD != "" {
		if len(s.SD) != 6 {
			return fmt.Errorf("SD must be 6 hex characters")
		}
		for _, c := range s.SD {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return fmt.Errorf("SD must be hex characters")
			}
		}
	}
	return nil
}

// String returns SNSSAI as string
func (s *Snssai) String() string {
	if s.SD != "" {
		return fmt.Sprintf("%d-%s", s.SST, s.SD)
	}
	return fmt.Sprintf("%d", s.SST)
}

// Guami represents Globally Unique AMF Identifier
type Guami struct {
	PlmnID PlmnID `json:"plmnId"`
	AMFID  string `json:"amfId"`
}

// Validate checks if GUAMI is valid
func (g *Guami) Validate() error {
	if err := g.PlmnID.Validate(); err != nil {
		return fmt.Errorf("plmnId: %w", err)
	}
	if len(g.AMFID) != 6 {
		return fmt.Errorf("amfId must be 6 hex characters")
	}
	return nil
}

// Tai represents Tracking Area Identity
type Tai struct {
	PlmnID PlmnID `json:"plmnId"`
	TAC    string `json:"tac"`
}

// Validate checks if TAI is valid
func (t *Tai) Validate() error {
	if err := t.PlmnID.Validate(); err != nil {
		return fmt.Errorf("plmnId: %w", err)
	}
	if len(t.TAC) != 4 && len(t.TAC) != 6 {
		return fmt.Errorf("tac must be 4 or 6 hex characters")
	}
	return nil
}

// Ecgi represents E-UTRAN Cell Global Identity
type Ecgi struct {
	PlmnID      PlmnID `json:"plmnId"`
	EutraCellID string `json:"eutraCellId"`
}

// NrCellIdentity represents NR Cell Identity
type NrCellIdentity string

// Ncgi represents NR Cell Global Identity
type Ncgi struct {
	PlmnID   PlmnID         `json:"plmnId"`
	NRCellID NrCellIdentity `json:"nrCellId"`
}

// UeId represents UE Identity (SUPI/GPSI/PEI)
type UeId struct {
	SUPI string `json:"supi,omitempty"`
	GPSI string `json:"gpsi,omitempty"`
	PEI  string `json:"pei,omitempty"`
}

// Validate checks if at least one ID is present
func (u *UeId) Validate() error {
	if u.SUPI == "" && u.GPSI == "" && u.PEI == "" {
		return fmt.Errorf("at least one of SUPI, GPSI, or PEI must be present")
	}
	return nil
}

// ProblemDetails represents RFC 7807 Problem Details for HTTP APIs
type ProblemDetails struct {
	Type          string                 `json:"type,omitempty"`
	Title         string                 `json:"title,omitempty"`
	Status        int                    `json:"status,omitempty"`
	Detail        string                 `json:"detail,omitempty"`
	Instance      string                 `json:"instance,omitempty"`
	Cause         string                 `json:"cause,omitempty"`
	InvalidParams []InvalidParam         `json:"invalidParams,omitempty"`
	Extra         map[string]interface{} `json:"-"`
}

// InvalidParam represents an invalid parameter in ProblemDetails
type InvalidParam struct {
	Param  string      `json:"param"`
	Reason string      `json:"reason"`
	Value  interface{} `json:"value,omitempty"`
}

// Error implements error interface
func (p *ProblemDetails) Error() string {
	if p.Detail != "" {
		return p.Detail
	}
	return fmt.Sprintf("%s: %s", p.Title, p.Type)
}

// NewProblemDetails creates a new ProblemDetails
func NewProblemDetails(status int, title, detail string) *ProblemDetails {
	return &ProblemDetails{
		Status: status,
		Title:  title,
		Detail: detail,
	}
}

// Common 3GPP Error Causes
const (
	CauseUserUnknown           = "USER_UNKNOWN"
	CauseUserNotFound          = "USER_NOT_FOUND"
	CauseInvalidSupi           = "INVALID_SUPI"
	CauseInvalidGpsi           = "INVALID_GPSI"
	CauseInvalidPduSessionId   = "INVALID_PDU_SESSION_ID"
	CausePduSessionNotFound    = "PDU_SESSION_NOT_FOUND"
	CauseServiceNotAuthorized  = "SERVICE_NOT_AUTHORIZED"
	CauseInsufficientResources = "INSUFFICIENT_RESOURCES"
	CauseServiceUnavailable    = "SERVICE_UNAVAILABLE"
	CauseNfCongestion          = "NF_CONGESTION"
	CauseUnspecified           = "UNSPECIFIED"
)

// JsonPatchOperation represents a JSON Patch operation (RFC 6902)
type JsonPatchOperation struct {
	Op    string      `json:"op"`
	Path  string      `json:"path"`
	Value interface{} `json:"value,omitempty"`
	From  string      `json:"from,omitempty"`
}

// JsonPatch represents a JSON Patch document
type JsonPatch []JsonPatchOperation

// Apply applies the patch to a target object
func (p JsonPatch) Apply(target interface{}) error {
	data, err := json.Marshal(target)
	if err != nil {
		return fmt.Errorf("marshal target: %w", err)
	}
	patched, err := ApplyJSONPatch(data, p)
	if err != nil {
		return err
	}
	return json.Unmarshal(patched, target)
}

func applyOperation(target map[string]interface{}, op JsonPatchOperation) error {
	switch op.Op {
	case "add":
		return addPath(target, op.Path, op.Value)
	case "remove":
		return removePath(target, op.Path)
	case "replace":
		return replacePath(target, op.Path, op.Value)
	case "move":
		return movePath(target, op.From, op.Path)
	case "copy":
		return copyPath(target, op.From, op.Path)
	case "test":
		return testPath(target, op.Path, op.Value)
	default:
		return fmt.Errorf("unknown operation: %s", op.Op)
	}
}

func addPath(target map[string]interface{}, path string, value interface{}) error {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	current := target

	for i, part := range parts[:len(parts)-1] {
		if next, ok := current[part]; ok {
			if m, ok := next.(map[string]interface{}); ok {
				current = m
			} else {
				return fmt.Errorf("path %s is not an object", strings.Join(parts[:i+1], "/"))
			}
		} else {
			m := make(map[string]interface{})
			current[part] = m
			current = m
		}
	}

	last := parts[len(parts)-1]
	current[last] = value
	return nil
}

func removePath(target map[string]interface{}, path string) error {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	current := target

	for i, part := range parts[:len(parts)-1] {
		if next, ok := current[part]; ok {
			if m, ok := next.(map[string]interface{}); ok {
				current = m
			} else {
				return fmt.Errorf("path %s is not an object", strings.Join(parts[:i+1], "/"))
			}
		} else {
			return fmt.Errorf("path not found: %s", strings.Join(parts[:i+1], "/"))
		}
	}

	last := parts[len(parts)-1]
	delete(current, last)
	return nil
}

func replacePath(target map[string]interface{}, path string, value interface{}) error {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	current := target

	for i, part := range parts[:len(parts)-1] {
		if next, ok := current[part]; ok {
			if m, ok := next.(map[string]interface{}); ok {
				current = m
			} else {
				return fmt.Errorf("path %s is not an object", strings.Join(parts[:i+1], "/"))
			}
		} else {
			return fmt.Errorf("path not found: %s", strings.Join(parts[:i+1], "/"))
		}
	}

	last := parts[len(parts)-1]
	if _, ok := current[last]; !ok {
		return fmt.Errorf("path not found: %s", path)
	}
	current[last] = value
	return nil
}

func movePath(target map[string]interface{}, from, path string) error {
	// Get value from source
	fromParts := strings.Split(strings.TrimPrefix(from, "/"), "/")
	current := target
	for _, part := range fromParts[:len(fromParts)-1] {
		if next, ok := current[part]; ok {
			if m, ok := next.(map[string]interface{}); ok {
				current = m
			} else {
				return fmt.Errorf("from path %s is not an object", from)
			}
		} else {
			return fmt.Errorf("from path not found: %s", from)
		}
	}
	fromLast := fromParts[len(fromParts)-1]
	value, ok := current[fromLast]
	if !ok {
		return fmt.Errorf("from path not found: %s", from)
	}

	// Remove from source
	delete(current, fromLast)

	// Add to destination
	return addPath(target, path, value)
}

func copyPath(target map[string]interface{}, from, path string) error {
	// Get value from source
	fromParts := strings.Split(strings.TrimPrefix(from, "/"), "/")
	current := target
	for _, part := range fromParts[:len(fromParts)-1] {
		if next, ok := current[part]; ok {
			if m, ok := next.(map[string]interface{}); ok {
				current = m
			} else {
				return fmt.Errorf("from path %s is not an object", from)
			}
		} else {
			return fmt.Errorf("from path not found: %s", from)
		}
	}
	fromLast := fromParts[len(fromParts)-1]
	value, ok := current[fromLast]
	if !ok {
		return fmt.Errorf("from path not found: %s", from)
	}

	// Add to destination (deep copy)
	return addPath(target, path, deepCopy(value))
}

func testPath(target map[string]interface{}, path string, value interface{}) error {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	current := target

	for i, part := range parts[:len(parts)-1] {
		if next, ok := current[part]; ok {
			if m, ok := next.(map[string]interface{}); ok {
				current = m
			} else {
				return fmt.Errorf("path %s is not an object", strings.Join(parts[:i+1], "/"))
			}
		} else {
			return fmt.Errorf("path not found: %s", path)
		}
	}

	last := parts[len(parts)-1]
	actual, ok := current[last]
	if !ok {
		return fmt.Errorf("path not found: %s", path)
	}

	if !reflect.DeepEqual(actual, value) {
		return fmt.Errorf("value mismatch at %s: expected %v, got %v", path, value, actual)
	}

	return nil
}

func deepCopy(v interface{}) interface{} {
	data, _ := json.Marshal(v)
	var result interface{}
	json.Unmarshal(data, &result)
	return result
}

// Register3GPPTypes registers common 3GPP type marshalers
func Register3GPPTypes(c *Codec) {
	c.RegisterMarshaler(reflect.TypeOf(Duration("")), func(v interface{}) ([]byte, error) {
		return json.Marshal(string(v.(Duration)))
	})
	c.RegisterMarshaler(reflect.TypeOf(DateTime(time.Time{})), func(v interface{}) ([]byte, error) {
		return json.Marshal(time.Time(v.(DateTime)).Format(time.RFC3339))
	})
	c.RegisterMarshaler(reflect.TypeOf(SupportedFeatures("")), func(v interface{}) ([]byte, error) {
		return json.Marshal(string(v.(SupportedFeatures)))
	})
}
