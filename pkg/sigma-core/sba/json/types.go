package json

// Type aliases using the spelling from 3GPP TS 29.571. Go vet prefers the
// existing mixed-case names, but the aliases keep the code close to the spec.
type (
	PLMNID = PlmnID
	SNssai = Snssai
)

// AccessType is the access network type (TS 29.571).
type AccessType string

const (
	AccessType3GPP    AccessType = "3GPP_ACCESS"
	AccessTypeNon3GPP AccessType = "NON_3GPP_ACCESS"
)

// RatType is the radio access technology type (TS 29.571).
type RatType string

const (
	RatTypeNR      RatType = "NR"
	RatTypeEUTRA   RatType = "EUTRA"
	RatTypeWLAN    RatType = "WLAN"
	RatTypeVIRTUAL RatType = "VIRTUAL"
	RatTypeLTE_M   RatType = "LTE-M"
	RatTypeNB_IOT  RatType = "NB-IOT"
)

// PduSessionType is the PDU session type (TS 29.571).
type PduSessionType string

const (
	PduSessionTypeIPv4         PduSessionType = "IPV4"
	PduSessionTypeIPv6         PduSessionType = "IPV6"
	PduSessionTypeIPv4v6       PduSessionType = "IPV4V6"
	PduSessionTypeUnstructured PduSessionType = "UNSTRUCTURED"
	PduSessionTypeEthernet     PduSessionType = "ETHERNET"
)

// SscMode is the session and service continuity mode.
type SscMode string

const (
	SscMode1 SscMode = "SSC_MODE_1"
	SscMode2 SscMode = "SSC_MODE_2"
	SscMode3 SscMode = "SSC_MODE_3"
)

// Arp is the Allocation and Retention Priority (TS 29.571).
type Arp struct {
	PriorityLevel int    `json:"priorityLevel"`
	PreemptCap    string `json:"preemptCap,omitempty"`
	PreemptVuln   string `json:"preemptVuln,omitempty"`
}

// RequestedQos describes the QoS requested by a consumer.
type RequestedQos struct {
	FiveQI        int      `json:"5qi,omitempty"`
	Arp           *Arp     `json:"arp,omitempty"`
	PriorityLevel int      `json:"priorityLevel,omitempty"`
	BitRates      *BitRate `json:"bitRates,omitempty"`
}

// AuthorizedQos describes the QoS authorized by the network.
type AuthorizedQos struct {
	FiveQI   int      `json:"5qi,omitempty"`
	Arp      *Arp     `json:"arp,omitempty"`
	BitRates *BitRate `json:"bitRates,omitempty"`
}

// BitRate carries an uplink/downlink bit rate pair (TS 29.571).
type BitRate struct {
	Uplink   string `json:"uplink,omitempty"`
	Downlink string `json:"downlink,omitempty"`
}

// RefToBinaryData points at binary data carried outside the JSON body.
type RefToBinaryData struct {
	ContentID string `json:"contentId"`
}

// UpSecurity describes user plane security.
type UpSecurity struct {
	UpIntegrity       string `json:"upIntegrity"`
	UpConfidentiality string `json:"upConfidentiality"`
}

// UserLocation is the polymorphic UE location container.
type UserLocation struct {
	EutraLocation *EutraLocation `json:"eutraLocation,omitempty"`
	NrLocation    *NrLocation    `json:"nrLocation,omitempty"`
	N3gaLocation  *N3gaLocation  `json:"n3gaLocation,omitempty"`
}

// EutraLocation is an E-UTRAN location.
type EutraLocation struct {
	Tai                      Tai       `json:"tai"`
	Ecgi                     Ecgi      `json:"ecgi"`
	AgeOfLocationInformation int       `json:"ageOfLocationInformation,omitempty"`
	UeLocationTimestamp      *DateTime `json:"ueLocationTimestamp,omitempty"`
}

// NrLocation is an NR location.
type NrLocation struct {
	Tai                      Tai       `json:"tai"`
	Ncgi                     Ncgi      `json:"ncgi"`
	IgnoreNcgi               bool      `json:"ignoreNcgi,omitempty"`
	AgeOfLocationInformation int       `json:"ageOfLocationInformation,omitempty"`
	UeLocationTimestamp      *DateTime `json:"ueLocationTimestamp,omitempty"`
}

// N3gaLocation is a non-3GPP access location.
type N3gaLocation struct {
	N3gppTai     *Tai   `json:"n3gppTai,omitempty"`
	N3gaIpv4Addr string `json:"n3gaIpv4Addr,omitempty"`
	N3gaIpv6Addr string `json:"n3gaIpv6Addr,omitempty"`
	PortNumber   int    `json:"portNumber,omitempty"`
}

// DataSetName is a Nudm_SDM subscription data set (TS 29.503).
type DataSetName string

const (
	DataSetAM         DataSetName = "AM"
	DataSetSMFSel     DataSetName = "SMF_SEL"
	DataSetUESliceMbr DataSetName = "UE_SLICE_MBR"
	DataSetSMSMng     DataSetName = "SMS_MNG"
	DataSetSMS        DataSetName = "SMS"
	DataSetSM         DataSetName = "SM"
	DataSetTrace      DataSetName = "TRACE"
)

// SharedDataID identifies shared subscription data.
type SharedDataID string

// SharedData is the response of a shared data query.
type SharedData struct {
	SharedDataID      SharedDataID `json:"sharedDataId"`
	SharedAmData      interface{}  `json:"sharedAmData,omitempty"`
	SharedSmsSubsData interface{}  `json:"sharedSmsSubsData,omitempty"`
	SharedSmsMngData  interface{}  `json:"sharedSmsMngData,omitempty"`
}

// NfType is a 5G network function type.
type NfType string

const (
	NfTypeAMF  NfType = "AMF"
	NfTypeSMF  NfType = "SMF"
	NfTypeUPF  NfType = "UPF"
	NfTypePCF  NfType = "PCF"
	NfTypeUDM  NfType = "UDM"
	NfTypeUDR  NfType = "UDR"
	NfTypeAUSF NfType = "AUSF"
	NfTypeNRF  NfType = "NRF"
	NfTypeNSSF NfType = "NSSF"
	NfTypeNEF  NfType = "NEF"
	NfTypeAF   NfType = "AF"
	NfTypeEIR  NfType = "EIR"
)

// NfStatus is the registration status of a network function.
type NfStatus string

const (
	NfStatusRegistered     NfStatus = "REGISTERED"
	NfStatusSuspended      NfStatus = "SUSPENDED"
	NfStatusUndiscoverable NfStatus = "UNDISCOVERABLE"
)

// ServiceStatus is the status of an NF service instance.
type ServiceStatus string

const (
	ServiceStatusRegistered     ServiceStatus = "REGISTERED"
	ServiceStatusSuspended      ServiceStatus = "SUSPENDED"
	ServiceStatusUndiscoverable ServiceStatus = "UNDISCOVERABLE"
)

// NfServiceVersion describes a supported API version.
type NfServiceVersion struct {
	APIVersionInURI string `json:"apiVersionInUri"`
	APIFullVersion  string `json:"apiFullVersion"`
}

// IpEndPoint is an NF service endpoint.
type IpEndPoint struct {
	Ipv4Address string `json:"ipv4Address,omitempty"`
	Ipv6Address string `json:"ipv6Address,omitempty"`
	Transport   string `json:"transport,omitempty"`
	Port        int    `json:"port,omitempty"`
}

// NfService is an NF service instance as registered in the NRF.
type NfService struct {
	ServiceInstanceID string             `json:"serviceInstanceId"`
	ServiceName       string             `json:"serviceName"`
	Versions          []NfServiceVersion `json:"versions"`
	Scheme            string             `json:"scheme"`
	NFServiceStatus   ServiceStatus      `json:"nfServiceStatus"`
	FQDN              string             `json:"fqdn,omitempty"`
	IPEndPoints       []IpEndPoint       `json:"ipEndPoints,omitempty"`
	APIPrefix         string             `json:"apiPrefix,omitempty"`
}

// Uri is a URI string.
type Uri string

// Supi is a Subscription Permanent Identifier.
type Supi string

// Gpsi is a Generic Public Subscription Identifier.
type Gpsi string
