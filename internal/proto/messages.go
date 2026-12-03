// Package proto contains the shared event envelope and payload types used on
// the SIGMA internal NATS bus.
package proto

import (
	"encoding/json"
	"time"
)

// Envelope is the common wrapper for every internal event.
type Envelope struct {
	ID            string          `json:"id"`
	Type          string          `json:"type"`
	Source        string          `json:"source"`
	Timestamp     time.Time       `json:"timestamp"`
	CorrelationID string          `json:"correlation_id,omitempty"`
	ReplyTo       string          `json:"reply_to,omitempty"`
	Payload       json.RawMessage `json:"payload,omitempty"`
}

// NewEnvelope builds an envelope with the current timestamp.
func NewEnvelope(eventType, source string, payload interface{}) (*Envelope, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &Envelope{
		Type:      eventType,
		Source:    source,
		Timestamp: time.Now().UTC(),
		Payload:   raw,
	}, nil
}

// Decode unmarshals the payload into out.
func (e *Envelope) Decode(out interface{}) error {
	if len(e.Payload) == 0 {
		return nil
	}
	return json.Unmarshal(e.Payload, out)
}

// NATS subjects used by SIGMA nodes.
const (
	SubjectUSSDsBegin   = "sigma.ussd.begin"
	SubjectUSSDContinue = "sigma.ussd.continue"
	SubjectUSSDEnd      = "sigma.ussd.end"
	SubjectSGWContinue  = "sigma.sgw.continue"
	SubjectSGWEnd       = "sigma.sgw.end"

	SubjectSMSCSubmit    = "sigma.smsc.submit"
	SubjectSMSCDeliver   = "sigma.smsc.deliver"
	SubjectSMSCSRISM     = "sigma.smsc.sri_sm"
	SubjectSMSCMTFSM     = "sigma.smsc.mt_fsm"
	SubjectSMSCReport    = "sigma.smsc.report"
	SubjectSMSCMOForward = "sigma.smsc.mo_forward"

	SubjectHLRSRISM      = "sigma.hlr.sri_sm"
	SubjectHLRSendAuth   = "sigma.hlr.send_auth_info"
	SubjectHLRUpdateLoc  = "sigma.hlr.update_location"
	SubjectHLRInsertData = "sigma.hlr.insert_subscriber_data"
	SubjectHLRCancelLoc  = "sigma.hlr.cancel_location"

	SubjectEIRCheckIMEI = "sigma.eir.check_imei"

	SubjectMMSCSubmit   = "sigma.mmsc.submit"
	SubjectMMSCDeliver  = "sigma.mmsc.deliver"
	SubjectMMSCFallback = "sigma.mmsc.fallback.sms"

	SubjectCDR = "sigma.cdr"

	SubjectDiameterGxCCR = "sigma.diameter.gx.ccr"
	SubjectDiameterGyCCR = "sigma.diameter.gy.ccr"
	SubjectDiameterCx    = "sigma.diameter.cx.request"
	SubjectDiameterSh    = "sigma.diameter.sh.request"
	SubjectDiameterSwm   = "sigma.diameter.swm.request"

	SubjectFiveGEvents = "sigma.5g.events"
)

// USSDRequest is the payload sent to a USSD backend webhook or operator.
type USSDRequest struct {
	SessionID  string            `json:"session_id"`
	Event      string            `json:"event"`
	USSDString string            `json:"ussd_string"`
	DCS        int               `json:"dcs"`
	MSISDN     string            `json:"msisdn,omitempty"`
	IMSI       string            `json:"imsi,omitempty"`
	IMEI       string            `json:"imei,omitempty"`
	Timestamp  time.Time         `json:"timestamp"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

// USSDResponse is the response returned by a USSD backend.
type USSDResponse struct {
	USSDString      string            `json:"ussd_string"`
	DCS             int               `json:"dcs"`
	Action          string            `json:"action"` // continue | end
	SessionMetadata map[string]string `json:"session_metadata,omitempty"`
}

// SMSSubmit is a submit request originating from OMEGA or a VAS application.
type SMSSubmit struct {
	MessageID          string    `json:"message_id"`
	Source             string    `json:"source"`
	Destination        string    `json:"destination"`
	Text               string    `json:"text,omitempty"`
	DataCoding         int       `json:"data_coding"`
	ValidityPeriod     int       `json:"validity_period,omitempty"`
	RegisteredDelivery int       `json:"registered_delivery,omitempty"`
	IMSI               string    `json:"imsi,omitempty"`
	MSCGT              string    `json:"msc_gt,omitempty"`
	ReceivedAt         time.Time `json:"received_at,omitempty"`
}

// SMSSubmitResponse is returned by the SMSC after accepting a submission.
type SMSSubmitResponse struct {
	MessageID string `json:"message_id"`
	Status    string `json:"status"`
	IMSI      string `json:"imsi,omitempty"`
	MSCGT     string `json:"msc_gt,omitempty"`
	Error     string `json:"error,omitempty"`
}

// MTForwardSM is the payload sent to the SS7 gateway for an MT-ForwardSM.
type MTForwardSM struct {
	MessageID          string `json:"message_id"`
	IMSI               string `json:"imsi,omitempty"`
	MSISDN             string `json:"msisdn"`
	MSCGT              string `json:"msc_gt,omitempty"`
	Source             string `json:"source"`
	Destination        string `json:"destination"`
	Text               string `json:"text,omitempty"`
	DataCoding         int    `json:"data_coding"`
	TPDU               []byte `json:"tpdu,omitempty"`
	RegisteredDelivery int    `json:"registered_delivery,omitempty"`
	Network            string `json:"network,omitempty"`
}

// SMSDeliveryReport reports the outcome of an SMS delivery.
type SMSDeliveryReport struct {
	MessageID string    `json:"message_id"`
	MSISDN    string    `json:"msisdn"`
	IMSI      string    `json:"imsi,omitempty"`
	Status    string    `json:"status"`
	ErrorCode string    `json:"error_code,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// SRISMRequest is a MAP Send-Routing-Info-for-SM request over NATS.
type SRISMRequest struct {
	MSISDN      string `json:"msisdn"`
	RequesterGT string `json:"requester_gt,omitempty"`
}

// SRISMResponse carries the routing information returned by the HLR.
type SRISMResponse struct {
	IMSI      string `json:"imsi,omitempty"`
	MSCGT     string `json:"msc_gt,omitempty"`
	Network   string `json:"network,omitempty"`
	ErrorCode int    `json:"error_code,omitempty"`
	Error     string `json:"error,omitempty"`
}

// AuthVector is a technology-neutral authentication vector.
type AuthVector struct {
	Type  string `json:"type"` // EUTRAN, UTRAN, GERAN
	RAND  []byte `json:"rand"`
	XRES  []byte `json:"xres,omitempty"`
	SRES  []byte `json:"sres,omitempty"`
	AUTN  []byte `json:"autn,omitempty"`
	KASME []byte `json:"kasme,omitempty"`
	CK    []byte `json:"ck,omitempty"`
	IK    []byte `json:"ik,omitempty"`
	Kc    []byte `json:"kc,omitempty"`
}

// AuthInfoRequest asks the HLR for authentication vectors.
type AuthInfoRequest struct {
	IMSI       string `json:"imsi"`
	Count      int    `json:"count"`
	VectorType string `json:"vector_type"` // EUTRAN, UTRAN, GERAN
}

// AuthInfoResponse returns authentication vectors.
type AuthInfoResponse struct {
	IMSI    string       `json:"imsi,omitempty"`
	Vectors []AuthVector `json:"vectors,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// Subscriber is the shared HLR subscriber representation.
type Subscriber struct {
	IMSI               string     `json:"imsi"`
	MSISDN             string     `json:"msisdn"`
	ICCID              string     `json:"iccid,omitempty"`
	Status             string     `json:"status"`
	ServiceProfile     string     `json:"service_profile,omitempty"`
	CurrentVLRGT       string     `json:"current_vlr_gt,omitempty"`
	CurrentMSCGT       string     `json:"current_msc_gt,omitempty"`
	LocationAreaID     string     `json:"location_area_id,omitempty"`
	CellID             string     `json:"cell_id,omitempty"`
	LastLocationUpdate *time.Time `json:"last_location_update,omitempty"`
	RoamingAllowed     bool       `json:"roaming_allowed"`
	RoamingRestricted  bool       `json:"roaming_restricted"`
	TeleserviceList    []string   `json:"teleservice_list,omitempty"`
	BearerServiceList  []string   `json:"bearer_service_list,omitempty"`
	SSList             []string   `json:"ss_list,omitempty"`
	ODBData            string     `json:"odb_data,omitempty"`
}

// LocationInfo is the HLR location response.
type LocationInfo struct {
	IMSI           string    `json:"imsi"`
	MSISDN         string    `json:"msisdn"`
	VLRGT          string    `json:"vlr_gt,omitempty"`
	MSCGT          string    `json:"msc_gt,omitempty"`
	LocationAreaID string    `json:"location_area_id,omitempty"`
	CellID         string    `json:"cell_id,omitempty"`
	UpdatedAt      time.Time `json:"updated_at,omitempty"`
}

// UpdateLocationRequest is a MAP UpdateLocation notification.
type UpdateLocationRequest struct {
	IMSI           string `json:"imsi"`
	VLRGT          string `json:"vlr_gt,omitempty"`
	MSCGT          string `json:"msc_gt,omitempty"`
	LocationAreaID string `json:"location_area_id,omitempty"`
	CellID         string `json:"cell_id,omitempty"`
}

// EquipmentCheckRequest asks the EIR for an IMEI status.
type EquipmentCheckRequest struct {
	IMEI   string `json:"imei"`
	IMEISV string `json:"imeisv,omitempty"`
}

// EquipmentCheckResponse returns the equipment status.
type EquipmentCheckResponse struct {
	IMEI         string `json:"imei"`
	Status       string `json:"status"` // white, grey, black
	StatusValue  int    `json:"status_value"`
	TAC          string `json:"tac,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	DeviceType   string `json:"device_type,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

// MMSSubmit is an MM1/MM7 submission.
type MMSSubmit struct {
	MessageID   string   `json:"message_id"`
	From        string   `json:"from"`
	To          []string `json:"to"`
	Subject     string   `json:"subject,omitempty"`
	ContentType string   `json:"content_type"`
	Content     []byte   `json:"content"`
	ExpiryHours int      `json:"expiry_hours,omitempty"`
}

// MMSResponse is the result of an MMS submission.
type MMSResponse struct {
	MessageID  string `json:"message_id"`
	Status     string `json:"status"`
	PreviewURL string `json:"preview_url,omitempty"`
	Error      string `json:"error,omitempty"`
}

// CDR is the unified call detail record.
type CDR struct {
	ID           string            `json:"id"`
	Type         string            `json:"type"` // sms, ussd, mms, diameter, sba
	Timestamp    time.Time         `json:"timestamp"`
	SubscriberID string            `json:"subscriber_id,omitempty"`
	IMSI         string            `json:"imsi,omitempty"`
	MSISDN       string            `json:"msisdn,omitempty"`
	IMEI         string            `json:"imei,omitempty"`
	Network      string            `json:"network,omitempty"`
	Operation    string            `json:"operation,omitempty"`
	Result       string            `json:"result,omitempty"`
	DurationMs   int64             `json:"duration_ms,omitempty"`
	BytesIn      int64             `json:"bytes_in,omitempty"`
	BytesOut     int64             `json:"bytes_out,omitempty"`
	ChargingID   string            `json:"charging_id,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}
