// Package n11 implements the N11 reference point: Nsmf_PDUSession (TS 29.502)
// and Namf_Communication (TS 29.518).
package n11

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
	"github.com/org/sigma/pkg/sigma-core/sba/sbi"
)

// N11Client is a client for Nsmf_PDUSession.
type N11Client struct {
	*sbi.SBIClient
}

// NewN11Client creates an N11 client from a generic SBI client.
func NewN11Client(client *sbi.SBIClient) *N11Client { return &N11Client{SBIClient: client} }

// CreatePDUSessionRequest is the body of a Create SM Context request.
type CreatePDUSessionRequest struct {
	Supi               string                `json:"supi"`
	PduSessionID       int                   `json:"pduSessionId"`
	Dnn                string                `json:"dnn"`
	SNssai             *sbaJSON.SNssai       `json:"snssai,omitempty"`
	ServingNfIdentity  string                `json:"servingNfIdentity,omitempty"`
	AnType             sbaJSON.AccessType    `json:"anType,omitempty"`
	RatType            sbaJSON.RatType       `json:"ratType,omitempty"`
	UeLocation         *sbaJSON.UserLocation `json:"ueLocation,omitempty"`
	UeTimeZone         string                `json:"ueTimeZone,omitempty"`
	RequestedQos       *sbaJSON.RequestedQos `json:"requestedQos,omitempty"`
	AlwaysOnRequested  bool                  `json:"alwaysOnRequested,omitempty"`
	SmContextStatusURI string                `json:"smContextStatusUri,omitempty"`
}

// CreatePDUSessionResponse is the body of a Create SM Context response.
type CreatePDUSessionResponse struct {
	PduSessionID   int                      `json:"pduSessionId"`
	N1SmInfoFromUe *sbaJSON.RefToBinaryData `json:"n1SmInfoFromUe,omitempty"`
	N1SmInfoToUe   *sbaJSON.RefToBinaryData `json:"n1SmInfoToUe,omitempty"`
	PduSessionType sbaJSON.PduSessionType   `json:"pduSessionType,omitempty"`
	SscMode        sbaJSON.SscMode          `json:"sscMode,omitempty"`
	AuthorizedQos  *sbaJSON.AuthorizedQos   `json:"authorizedQos,omitempty"`
	UpSecurity     *sbaJSON.UpSecurity      `json:"upSecurity,omitempty"`
	Cause          string                   `json:"cause,omitempty"`
}

// UpdatePDUSessionRequest is the body of an Update SM Context request.
type UpdatePDUSessionRequest struct {
	N1SmInfoFromUe *sbaJSON.RefToBinaryData `json:"n1SmInfoFromUe,omitempty"`
	N1SmInfoToUe   *sbaJSON.RefToBinaryData `json:"n1SmInfoToUe,omitempty"`
	RequestedQos   *sbaJSON.RequestedQos    `json:"requestedQos,omitempty"`
	UeLocation     *sbaJSON.UserLocation    `json:"ueLocation,omitempty"`
	Cause          string                   `json:"cause,omitempty"`
}

// UpdatePDUSessionResponse is the body of an Update SM Context response.
type UpdatePDUSessionResponse struct {
	AuthorizedQos *sbaJSON.AuthorizedQos `json:"authorizedQos,omitempty"`
	Cause         string                 `json:"cause,omitempty"`
}

// ReleasePDUSessionRequest is the body of a Release SM Context request.
type ReleasePDUSessionRequest struct {
	Cause string `json:"cause,omitempty"`
}

// ReleasePDUSessionResponse is the body of a Release SM Context response.
type ReleasePDUSessionResponse struct {
	Cause string `json:"cause,omitempty"`
}

// StatusSubscribeRequest subscribes to SM context status changes.
type StatusSubscribeRequest struct {
	StatusInfo sbaJSON.RefToBinaryData `json:"statusInfo"`
}

// StatusSubscribeResponse acknowledges a status subscription.
type StatusSubscribeResponse struct {
	StatusURI string `json:"statusUri,omitempty"`
}

// CreatePDUSession creates an SM context (POST /sm-contexts).
func (c *N11Client) CreatePDUSession(ctx context.Context, req *CreatePDUSessionRequest) (*CreatePDUSessionResponse, error) {
	var out CreatePDUSessionResponse
	if err := c.PostJSON(ctx, "/nsmf-pdusession/v1/sm-contexts", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdatePDUSession modifies an SM context.
func (c *N11Client) UpdatePDUSession(ctx context.Context, pduSessionID int, req *UpdatePDUSessionRequest) (*UpdatePDUSessionResponse, error) {
	var out UpdatePDUSessionResponse
	path := fmt.Sprintf("/nsmf-pdusession/v1/sm-contexts/%d/modify", pduSessionID)
	if err := c.PostJSON(ctx, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReleasePDUSession releases an SM context.
func (c *N11Client) ReleasePDUSession(ctx context.Context, pduSessionID int, req *ReleasePDUSessionRequest) (*ReleasePDUSessionResponse, error) {
	var out ReleasePDUSessionResponse
	path := fmt.Sprintf("/nsmf-pdusession/v1/sm-contexts/%d/release", pduSessionID)
	if err := c.PostJSON(ctx, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PDUSessionStatusSubscribe subscribes to SM context status notifications.
func (c *N11Client) PDUSessionStatusSubscribe(ctx context.Context, pduSessionID int, req *StatusSubscribeRequest) (*StatusSubscribeResponse, error) {
	var out StatusSubscribeResponse
	path := fmt.Sprintf("/nsmf-pdusession/v1/sm-contexts/%d/status-notify", pduSessionID)
	if err := c.PostJSON(ctx, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// NamfClient is a client for Namf_Communication.
type NamfClient struct {
	*sbi.SBIClient
}

// NewNamfClient creates a Namf client from a generic SBI client.
func NewNamfClient(client *sbi.SBIClient) *NamfClient { return &NamfClient{SBIClient: client} }

// N2MessageTransferRequest transfers N1/N2 information to the AMF.
type N2MessageTransferRequest struct {
	N1MessageContainer *N1MessageContainer `json:"n1MessageContainer,omitempty"`
	N2InfoContainer    *N2InfoContainer    `json:"n2InfoContainer,omitempty"`
	PduSessionID       int                 `json:"pduSessionId,omitempty"`
	SkipInd            bool                `json:"skipInd,omitempty"`
	LastMsgIndication  bool                `json:"lastMsgIndication,omitempty"`
}

// N1MessageContainer carries an N1 message.
type N1MessageContainer struct {
	N1MessageClass   string                  `json:"n1MessageClass"`
	N1MessageContent sbaJSON.RefToBinaryData `json:"n1MessageContent"`
}

// N2InfoContainer carries N2 information.
type N2InfoContainer struct {
	N2InformationClass string           `json:"n2InformationClass"`
	N2SmInfo           *N2SmInformation `json:"n2SmInfo,omitempty"`
}

// N2SmInformation carries SM N2 information.
type N2SmInformation struct {
	PduSessionID  int                      `json:"pduSessionId"`
	N2InfoContent *sbaJSON.RefToBinaryData `json:"n2InfoContent,omitempty"`
}

// N2MessageTransferResponse acknowledges an N1/N2 transfer.
type N2MessageTransferResponse struct {
	Cause string `json:"cause,omitempty"`
}

// N1N2MessageTransferRequest is the body of an N1/N2 message transfer.
type N1N2MessageTransferRequest struct {
	JsonData                *N2MessageTransferRequest `json:"jsonData,omitempty"`
	BinaryDataN1Message     []byte                    `json:"binaryDataN1Message,omitempty"`
	BinaryDataN2Information []byte                    `json:"binaryDataN2Information,omitempty"`
}

// N1N2MessageTransferResponse acknowledges an N1/N2 transfer.
type N1N2MessageTransferResponse struct {
	Cause string `json:"cause,omitempty"`
}

// UEContextCreateRequest creates a UE context in the AMF.
type UEContextCreateRequest struct {
	Supi         string                `json:"supi,omitempty"`
	Suci         string                `json:"suci,omitempty"`
	PduSessionID int                   `json:"pduSessionId,omitempty"`
	Dnn          string                `json:"dnn,omitempty"`
	SNssai       *sbaJSON.SNssai       `json:"snssai,omitempty"`
	AnType       sbaJSON.AccessType    `json:"anType,omitempty"`
	RatType      sbaJSON.RatType       `json:"ratType,omitempty"`
	UeLocation   *sbaJSON.UserLocation `json:"ueLocation,omitempty"`
}

// UEContextCreateResponse is the created UE context.
type UEContextCreateResponse struct {
	UeContextID string `json:"ueContextId"`
}

// UEContextReleaseRequest releases a UE context.
type UEContextReleaseRequest struct {
	Cause string `json:"cause,omitempty"`
}

// NonUeN2MessageTransfer transfers non-UE-specific N2 information.
func (c *NamfClient) NonUeN2MessageTransfer(ctx context.Context, req *N2MessageTransferRequest) (*N2MessageTransferResponse, error) {
	var out N2MessageTransferResponse
	if err := c.PostJSON(ctx, "/namf-comm/v1/non-ue-n2-messages/transfer", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// N1N2MessageTransfer transfers an N1/N2 message for a UE context.
func (c *NamfClient) N1N2MessageTransfer(ctx context.Context, ueContextID string, req *N1N2MessageTransferRequest) (*N1N2MessageTransferResponse, error) {
	var out N1N2MessageTransferResponse
	path := "/namf-comm/v1/ue-contexts/" + url.PathEscape(ueContextID) + "/n1-n2-messages"
	if err := c.PostJSON(ctx, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UEContextCreate creates a UE context.
func (c *NamfClient) UEContextCreate(ctx context.Context, req *UEContextCreateRequest) (*UEContextCreateResponse, error) {
	var out UEContextCreateResponse
	if err := c.PostJSON(ctx, "/namf-comm/v1/ue-contexts", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UEContextRelease releases a UE context.
func (c *NamfClient) UEContextRelease(ctx context.Context, ueContextID string, req *UEContextReleaseRequest) error {
	path := "/namf-comm/v1/ue-contexts/" + url.PathEscape(ueContextID)
	return c.Request(ctx, http.MethodDelete, path, nil, req, nil)
}
