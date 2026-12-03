package firewall

import "time"

// LogEntry is the structured firewall log record.
type LogEntry struct {
	Timestamp     time.Time `json:"timestamp"`
	RuleID        string    `json:"rule_id,omitempty"`
	RuleName      string    `json:"rule_name,omitempty"`
	Action        string    `json:"action"`
	Protocol      string    `json:"protocol"`
	SourceIP      string    `json:"source_ip,omitempty"`
	DestinationIP string    `json:"destination_ip,omitempty"`
	RiskScore     int       `json:"risk_score"`
	AnomalyScore  int       `json:"anomaly_score"`
	RateLimited   bool      `json:"rate_limited,omitempty"`
	RateLimitKey  string    `json:"rate_limit_key,omitempty"`
	Tags          []string  `json:"tags,omitempty"`
	CorrelatedIDs []string  `json:"correlated_ids,omitempty"`
	Quarantined   bool      `json:"quarantined,omitempty"`

	SS7      *SS7LogData      `json:"ss7,omitempty"`
	Diameter *DiameterLogData `json:"diameter,omitempty"`
	SBA      *SBALogData      `json:"sba,omitempty"`
}

// SS7LogData holds SS7-specific log fields.
type SS7LogData struct {
	OPC       uint32 `json:"opc"`
	DPC       uint32 `json:"dpc"`
	CallingGT string `json:"calling_gt,omitempty"`
	CalledGT  string `json:"called_gt,omitempty"`
	MAPOpCode int    `json:"map_op_code"`
	TCAPType  string `json:"tcap_type,omitempty"`
	IMSI      string `json:"imsi,omitempty"`
	MSISDN    string `json:"msisdn,omitempty"`
}

// DiameterLogData holds Diameter-specific log fields.
type DiameterLogData struct {
	AppID       uint32 `json:"app_id"`
	CmdCode     uint32 `json:"cmd_code"`
	SessionID   string `json:"session_id,omitempty"`
	OriginHost  string `json:"origin_host,omitempty"`
	OriginRealm string `json:"origin_realm,omitempty"`
	ResultCode  uint32 `json:"result_code,omitempty"`
}

// SBALogData holds SBA-specific log fields.
type SBALogData struct {
	Method       string `json:"method,omitempty"`
	Path         string `json:"path,omitempty"`
	NFInstanceID string `json:"nf_instance_id,omitempty"`
	NFType       string `json:"nf_type,omitempty"`
	StatusCode   int    `json:"status_code,omitempty"`
	SUPI         string `json:"supi,omitempty"`
}

// NewLogEntry builds a structured entry from an evaluation.
func NewLogEntry(ic *InspectionContext, result *RuleResult) *LogEntry {
	if result == nil {
		result = &RuleResult{Action: ActionAllow}
	}
	entry := &LogEntry{
		Timestamp:     time.Now().UTC(),
		Action:        string(result.Action),
		RiskScore:     ic.RiskScore,
		AnomalyScore:  result.AnomalyScore,
		RateLimited:   result.RateLimited,
		RateLimitKey:  result.RateLimitKey,
		Tags:          append(append([]string(nil), result.Tags...), result.CorrelationTags...),
		CorrelatedIDs: append([]string(nil), result.CorrelatedIDs...),
		Quarantined:   result.Quarantined,
	}
	if result.Rule != nil {
		entry.RuleID = result.Rule.ID
		entry.RuleName = result.Rule.Name
	}
	if ic == nil {
		return entry
	}
	entry.Protocol = ic.Protocol
	entry.SourceIP = ic.SourceIP
	entry.DestinationIP = ic.DestinationIP
	switch ic.Protocol {
	case "ss7":
		entry.SS7 = &SS7LogData{
			OPC: ic.OPC, DPC: ic.DPC,
			CallingGT: ic.CallingParty.GlobalTitle, CalledGT: ic.CalledParty.GlobalTitle,
			MAPOpCode: ic.MAPOpCode, TCAPType: tcapName(ic.TCAPType),
			IMSI: ic.IMSI, MSISDN: ic.MSISDN,
		}
	case "diameter":
		entry.Diameter = &DiameterLogData{
			AppID: ic.DiameterAppID, CmdCode: ic.DiameterCmdCode,
			SessionID: ic.SessionID, OriginHost: ic.OriginHost, OriginRealm: ic.OriginRealm,
		}
	case "sba":
		entry.SBA = &SBALogData{
			Method: ic.SBAMethod, Path: ic.SBAPath,
			NFInstanceID: ic.NFInstanceID, NFType: ic.NFType, SUPI: ic.SUPI,
		}
	}
	return entry
}

func tcapName(t uint8) string {
	switch t {
	case 1:
		return "begin"
	case 2:
		return "continue"
	case 3:
		return "end"
	case 4:
		return "abort"
	default:
		return ""
	}
}
