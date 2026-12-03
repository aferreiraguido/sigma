// Package firewall implements the SIGMA unified signaling firewall: a
// protocol-normalized inspection context, a priority rule engine, token-bucket
// rate limiting, statistical anomaly detection, cross-protocol correlation and
// quarantine with a honeypot backend.
package firewall

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
)

// SCCPAddress is a normalized SCCP called/calling party.
type SCCPAddress struct {
	GlobalTitle     string `json:"global_title,omitempty"`
	PointCode       uint32 `json:"point_code,omitempty"`
	SSN             uint8  `json:"ssn,omitempty"`
	GTFormat        uint8  `json:"gt_format,omitempty"`
	NatureOfAddress uint8  `json:"nature_of_address,omitempty"`
	NumberingPlan   uint8  `json:"numbering_plan,omitempty"`
}

// InspectionContext is the protocol-independent view of a signaling message.
type InspectionContext struct {
	Timestamp     time.Time `json:"timestamp"`
	Protocol      string    `json:"protocol"`
	SourceIP      string    `json:"source_ip,omitempty"`
	DestinationIP string    `json:"destination_ip,omitempty"`

	// SS7 / SIGTRAN
	CallingParty SCCPAddress `json:"calling_party"`
	CalledParty  SCCPAddress `json:"called_party"`
	OPC          uint32      `json:"opc,omitempty"`
	DPC          uint32      `json:"dpc,omitempty"`
	TCAPType     uint8       `json:"tcap_type,omitempty"`
	MAPOpCode    int         `json:"map_op_code,omitempty"`
	MAPVersion   int         `json:"map_version,omitempty"`
	IMSI         string      `json:"imsi,omitempty"`
	MSISDN       string      `json:"msisdn,omitempty"`
	IMEI         string      `json:"imei,omitempty"`
	TMSI         string      `json:"tmsi,omitempty"`

	// Diameter
	DiameterAppID    uint32 `json:"diameter_app_id,omitempty"`
	DiameterCmdCode  uint32 `json:"diameter_cmd_code,omitempty"`
	SessionID        string `json:"session_id,omitempty"`
	OriginHost       string `json:"origin_host,omitempty"`
	OriginRealm      string `json:"origin_realm,omitempty"`
	DestinationHost  string `json:"destination_host,omitempty"`
	DestinationRealm string `json:"destination_realm,omitempty"`
	Username         string `json:"username,omitempty"`

	// 5G SBA
	SBAMethod    string `json:"sba_method,omitempty"`
	SBAPath      string `json:"sba_path,omitempty"`
	SBAQuery     string `json:"sba_query,omitempty"`
	SUPI         string `json:"supi,omitempty"`
	GPSI         string `json:"gpsi,omitempty"`
	PEI          string `json:"pei,omitempty"`
	NFInstanceID string `json:"nf_instance_id,omitempty"`
	NFType       string `json:"nf_type,omitempty"`

	// Raw and derived
	RawPayload json.RawMessage   `json:"raw_payload,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	RiskScore  int               `json:"risk_score,omitempty"`
	Tags       []string          `json:"tags,omitempty"`
}

// SS7Message is the input to SS7 normalization.
type SS7Message struct {
	CallingParty SCCPAddress
	CalledParty  SCCPAddress
	OPC          uint32
	DPC          uint32
	TCAPType     uint8
	MAPOpCode    int
	MAPVersion   int
	IMSI         string
	MSISDN       string
	IMEI         string
	TMSI         string
	SourceIP     string
	DestIP       string
	RawData      []byte
}

// Normalizer converts protocol messages to InspectionContext values.
type Normalizer struct{}

// NewNormalizer creates a normalizer.
func NewNormalizer() *Normalizer { return &Normalizer{} }

// NormalizeSS7 normalizes an SS7/MAP message.
func (n *Normalizer) NormalizeSS7(msg *SS7Message) *InspectionContext {
	if msg == nil {
		return &InspectionContext{Protocol: "ss7", Timestamp: time.Now().UTC()}
	}
	return &InspectionContext{
		Protocol:      "ss7",
		Timestamp:     time.Now().UTC(),
		SourceIP:      msg.SourceIP,
		DestinationIP: msg.DestIP,
		CallingParty:  msg.CallingParty,
		CalledParty:   msg.CalledParty,
		OPC:           msg.OPC,
		DPC:           msg.DPC,
		TCAPType:      msg.TCAPType,
		MAPOpCode:     msg.MAPOpCode,
		MAPVersion:    msg.MAPVersion,
		IMSI:          msg.IMSI,
		MSISDN:        msg.MSISDN,
		IMEI:          msg.IMEI,
		TMSI:          msg.TMSI,
		RawPayload:    append(json.RawMessage(nil), msg.RawData...),
	}
}

// NormalizeDiameter normalizes a Diameter message by extracting the relevant
// AVPs.
func (n *Normalizer) NormalizeDiameter(msg *base.Message) *InspectionContext {
	ctx := &InspectionContext{Protocol: "diameter", Timestamp: time.Now().UTC()}
	if msg == nil {
		return ctx
	}
	ctx.DiameterAppID = msg.ApplicationID
	ctx.DiameterCmdCode = msg.CommandCode
	for _, a := range msg.AVPs {
		switch a.Code {
		case 263: // Session-Id
			ctx.SessionID = avpString(a)
		case 264: // Origin-Host
			ctx.OriginHost = avpString(a)
		case 296: // Origin-Realm
			ctx.OriginRealm = avpString(a)
		case 293: // Destination-Host
			ctx.DestinationHost = avpString(a)
		case 283: // Destination-Realm
			ctx.DestinationRealm = avpString(a)
		case 1: // User-Name
			ctx.Username = avpString(a)
		}
	}
	ctx.IMSI = extractIdentity(msg.AVPs, 1, "imsi-")
	ctx.MSISDN = extractIdentity(msg.AVPs, 701, "")
	ctx.IMSI = strings.TrimPrefix(ctx.IMSI, "imsi-")
	if ctx.IMSI == "" || ctx.MSISDN == "" {
		for _, a := range msg.AVPs {
			if a.Code != 443 { // Subscription-Id (grouped)
				continue
			}
			typeAVP := a.FindAVP(450)
			dataAVP := a.FindAVP(444)
			if dataAVP == nil {
				continue
			}
			subType := uint32(0)
			if typeAVP != nil {
				if v, err := typeAVP.GetUnsigned32(); err == nil {
					subType = v
				}
			}
			switch subType {
			case 0: // E.164
				if ctx.MSISDN == "" {
					ctx.MSISDN = dataAVP.GetString()
				}
			case 1: // IMSI
				if ctx.IMSI == "" {
					ctx.IMSI = dataAVP.GetString()
				}
			}
		}
	}
	if ctx.IMSI == "" {
		ctx.IMSI = strings.TrimPrefix(ctx.Username, "imsi-")
	}
	return ctx
}

// NormalizeSBA normalizes an HTTP/2 Service Based Interface request.
func (n *Normalizer) NormalizeSBA(req *http.Request, body []byte) *InspectionContext {
	ctx := &InspectionContext{
		Protocol:   "sba",
		Timestamp:  time.Now().UTC(),
		RawPayload: append(json.RawMessage(nil), body...),
		Headers:    make(map[string]string),
	}
	if req == nil {
		return ctx
	}
	ctx.SBAMethod = req.Method
	if req.URL != nil {
		ctx.SBAPath = req.URL.Path
		ctx.SBAQuery = req.URL.RawQuery
	}
	if host, _, err := net.SplitHostPort(req.RemoteAddr); err == nil {
		ctx.SourceIP = host
	} else {
		ctx.SourceIP = req.RemoteAddr
	}
	for key, values := range req.Header {
		if len(values) > 0 {
			ctx.Headers[key] = values[0]
		}
	}
	ctx.NFInstanceID = req.Header.Get("X-NF-Instance-ID")
	ctx.NFType = req.Header.Get("X-NF-Type")
	path := ctx.SBAPath
	for _, segment := range strings.Split(path, "/") {
		switch {
		case strings.HasPrefix(segment, "imsi-"):
			ctx.SUPI = segment
			ctx.IMSI = strings.TrimPrefix(segment, "imsi-")
		case strings.HasPrefix(segment, "msisdn-"):
			ctx.MSISDN = strings.TrimPrefix(segment, "msisdn-")
			ctx.GPSI = segment
		case strings.HasPrefix(segment, "pei-"):
			ctx.PEI = segment
			ctx.IMEI = strings.TrimPrefix(segment, "pei-")
		case strings.HasPrefix(segment, "supi-"):
			ctx.SUPI = segment
		}
	}
	return ctx
}

func avpString(a *avp.AVP) string {
	if a == nil {
		return ""
	}
	return a.GetString()
}

// extractIdentity looks for an AVP whose string value starts with prefix.
func extractIdentity(avps []*avp.AVP, code uint32, prefix string) string {
	for _, a := range avps {
		if a.Code != code {
			continue
		}
		if v := a.GetString(); v != "" {
			if prefix == "" || strings.HasPrefix(v, prefix) {
				return v
			}
		}
	}
	return ""
}

// Field returns a normalized field value by name. Nested names use dots, e.g.
// "CallingParty.GlobalTitle".
func (c *InspectionContext) Field(name string) (interface{}, bool) {
	if c == nil {
		return nil, false
	}
	switch name {
	case "Timestamp":
		return c.Timestamp, true
	case "Protocol":
		return c.Protocol, true
	case "SourceIP":
		return c.SourceIP, true
	case "DestinationIP":
		return c.DestinationIP, true
	case "CallingParty.GlobalTitle", "CallingPartyGT":
		return c.CallingParty.GlobalTitle, true
	case "CallingParty.PointCode":
		return c.CallingParty.PointCode, true
	case "CallingParty.SSN":
		return c.CallingParty.SSN, true
	case "CalledParty.GlobalTitle", "CalledPartyGT":
		return c.CalledParty.GlobalTitle, true
	case "CalledParty.PointCode":
		return c.CalledParty.PointCode, true
	case "CalledParty.SSN":
		return c.CalledParty.SSN, true
	case "OPC":
		return c.OPC, true
	case "DPC":
		return c.DPC, true
	case "TCAPType":
		return c.TCAPType, true
	case "MAPOpCode":
		return c.MAPOpCode, true
	case "MAPVersion":
		return c.MAPVersion, true
	case "IMSI":
		return c.IMSI, true
	case "MSISDN":
		return c.MSISDN, true
	case "IMEI":
		return c.IMEI, true
	case "TMSI":
		return c.TMSI, true
	case "DiameterAppID":
		return c.DiameterAppID, true
	case "DiameterCmdCode":
		return c.DiameterCmdCode, true
	case "SessionID":
		return c.SessionID, true
	case "OriginHost":
		return c.OriginHost, true
	case "OriginRealm":
		return c.OriginRealm, true
	case "DestinationHost":
		return c.DestinationHost, true
	case "DestinationRealm":
		return c.DestinationRealm, true
	case "Username", "UserIdentity":
		return c.Username, true
	case "SBAMethod":
		return c.SBAMethod, true
	case "SBAPath":
		return c.SBAPath, true
	case "SBAQuery":
		return c.SBAQuery, true
	case "SUPI":
		return c.SUPI, true
	case "GPSI":
		return c.GPSI, true
	case "PEI":
		return c.PEI, true
	case "NFInstanceID":
		return c.NFInstanceID, true
	case "NFType":
		return c.NFType, true
	case "RiskScore":
		return c.RiskScore, true
	case "Authorization":
		if c.Headers == nil {
			return "", true
		}
		return c.Headers["Authorization"], true
	}
	if strings.HasPrefix(name, "Header.") {
		key := strings.TrimPrefix(name, "Header.")
		if c.Headers == nil {
			return "", true
		}
		return c.Headers[key], true
	}
	return nil, false
}

// StringField returns a field as a string.
func (c *InspectionContext) StringField(name string) string {
	v, ok := c.Field(name)
	if !ok {
		return ""
	}
	return asString(v)
}

func asString(v interface{}) string {
	switch value := v.(type) {
	case nil:
		return ""
	case string:
		return value
	case []byte:
		return string(value)
	case int:
		return strconv.Itoa(value)
	case int8:
		return strconv.FormatInt(int64(value), 10)
	case int16:
		return strconv.FormatInt(int64(value), 10)
	case int32:
		return strconv.FormatInt(int64(value), 10)
	case int64:
		return strconv.FormatInt(value, 10)
	case uint:
		return strconv.FormatUint(uint64(value), 10)
	case uint8:
		return strconv.FormatUint(uint64(value), 10)
	case uint16:
		return strconv.FormatUint(uint64(value), 10)
	case uint32:
		return strconv.FormatUint(uint64(value), 10)
	case uint64:
		return strconv.FormatUint(value, 10)
	case float32:
		return strconv.FormatFloat(float64(value), 'f', -1, 64)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	default:
		return ""
	}
}

func asFloat(v interface{}) (float64, bool) {
	switch value := v.(type) {
	case int:
		return float64(value), true
	case int8:
		return float64(value), true
	case int16:
		return float64(value), true
	case int32:
		return float64(value), true
	case int64:
		return float64(value), true
	case uint:
		return float64(value), true
	case uint8:
		return float64(value), true
	case uint16:
		return float64(value), true
	case uint32:
		return float64(value), true
	case uint64:
		return float64(value), true
	case float32:
		return float64(value), true
	case float64:
		return value, true
	case string:
		f, err := strconv.ParseFloat(value, 64)
		return f, err == nil
	case json.Number:
		f, err := value.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
