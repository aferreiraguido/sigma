// Package n26 implements the N26 reference point: Npcf_PolicyAuthorization
// (TS 29.513) and Nnssf_NSSelection (TS 29.531).
package n26

import (
	"context"
	"fmt"
	"net/url"

	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
	"github.com/org/sigma/pkg/sigma-core/sba/sbi"
)

// NpcfClient is a client for Npcf_PolicyAuthorization.
type NpcfClient struct {
	*sbi.SBIClient
}

// NewNpcfClient creates a PCF policy authorization client.
func NewNpcfClient(client *sbi.SBIClient) *NpcfClient { return &NpcfClient{SBIClient: client} }

// AppSessionCreateRequest creates an application session.
type AppSessionCreateRequest struct {
	Supi              string                 `json:"supi,omitempty"`
	Gpsi              string                 `json:"gpsi,omitempty"`
	PduSessionID      int                    `json:"pduSessionId,omitempty"`
	Dnn               string                 `json:"dnn,omitempty"`
	SNssai            *sbaJSON.SNssai        `json:"snssai,omitempty"`
	ServingNetwork    *sbaJSON.PLMNID        `json:"servingNetwork,omitempty"`
	UeLocation        *sbaJSON.UserLocation  `json:"ueLocation,omitempty"`
	UeTimeZone        string                 `json:"ueTimeZone,omitempty"`
	RequestedQos      *sbaJSON.RequestedQos  `json:"requestedQos,omitempty"`
	SubscriptionID    string                 `json:"subscriptionId,omitempty"`
	NotificationURI   string                 `json:"notificationUri,omitempty"`
	AppSessionContext map[string]interface{} `json:"appSessionContext,omitempty"`
}

// AppSessionCreateResponse is the created application session.
type AppSessionCreateResponse struct {
	AppSessionID  string                 `json:"appSessionId"`
	AuthorizedQos *sbaJSON.AuthorizedQos `json:"authorizedQos,omitempty"`
	ServAuthInfo  string                 `json:"servAuthInfo,omitempty"`
}

// AppSessionUpdateRequest updates an application session.
type AppSessionUpdateRequest struct {
	RequestedQos     *sbaJSON.RequestedQos `json:"requestedQos,omitempty"`
	UeLocation       *sbaJSON.UserLocation `json:"ueLocation,omitempty"`
	TerminationCause string                `json:"terminationCause,omitempty"`
}

// AppSessionUpdateResponse acknowledges an update.
type AppSessionUpdateResponse struct {
	AuthorizedQos *sbaJSON.AuthorizedQos `json:"authorizedQos,omitempty"`
}

// CreateAppSession creates an application session.
func (c *NpcfClient) CreateAppSession(ctx context.Context, req *AppSessionCreateRequest) (*AppSessionCreateResponse, error) {
	var out AppSessionCreateResponse
	if err := c.PostJSON(ctx, "/npcf-policyauthorization/v1/app-sessions", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateAppSession updates an application session.
func (c *NpcfClient) UpdateAppSession(ctx context.Context, appSessionID string, req *AppSessionUpdateRequest) (*AppSessionUpdateResponse, error) {
	var out AppSessionUpdateResponse
	path := "/npcf-policyauthorization/v1/app-sessions/" + url.PathEscape(appSessionID)
	if err := c.PatchJSON(ctx, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteAppSession deletes an application session.
func (c *NpcfClient) DeleteAppSession(ctx context.Context, appSessionID string) error {
	path := "/npcf-policyauthorization/v1/app-sessions/" + url.PathEscape(appSessionID)
	return c.DeleteJSON(ctx, path)
}

// NnssfClient is a client for Nnssf_NSSelection.
type NnssfClient struct {
	*sbi.SBIClient
}

// NewNnssfClient creates a network slice selection client.
func NewNnssfClient(client *sbi.SBIClient) *NnssfClient { return &NnssfClient{SBIClient: client} }

// SliceSelectionRequest requests slice information for a UE.
type SliceSelectionRequest struct {
	SliceInfoForRegistration *SliceInfoForRegistration `json:"sliceInfoForRegistration,omitempty"`
	SliceInfoForPduSession   *SliceInfoForPduSession   `json:"sliceInfoForPduSession,omitempty"`
}

// SliceInfoForRegistration describes the registration context.
type SliceInfoForRegistration struct {
	SubscribedNssai           []sbaJSON.SNssai `json:"subscribedNssai,omitempty"`
	AllowedNssaiCurrentAccess []sbaJSON.SNssai `json:"allowedNssaiCurrentAccess,omitempty"`
	RequestedNssai            []sbaJSON.SNssai `json:"requestedNssai,omitempty"`
	DefaultConfiguredNssai    []sbaJSON.SNssai `json:"defaultConfiguredNssai,omitempty"`
}

// SliceInfoForPduSession describes the PDU session slice context.
type SliceInfoForPduSession struct {
	SNssai            *sbaJSON.SNssai `json:"snssai,omitempty"`
	RoamingIndication string          `json:"roamingIndication,omitempty"`
	HomePlmnID        *sbaJSON.PLMNID `json:"homePlmnId,omitempty"`
}

// SliceSelectionResponse contains the selected slice information.
type SliceSelectionResponse struct {
	AllowedNssai     []sbaJSON.SNssai       `json:"allowedNssai,omitempty"`
	ConfiguredNssai  []sbaJSON.SNssai       `json:"configuredNssai,omitempty"`
	TargetAmfSet     string                 `json:"targetAmfSet,omitempty"`
	TargetAmfProfile map[string]interface{} `json:"targetAmfProfile,omitempty"`
	NsiInformation   *NsiInformation        `json:"nsiInformation,omitempty"`
}

// NsiInformation identifies a network slice instance.
type NsiInformation struct {
	NsiID string `json:"nsiId"`
	NrfID string `json:"nrfId,omitempty"`
}

// SelectNetworkSlice requests slice information (GET with query).
func (c *NnssfClient) SelectNetworkSlice(ctx context.Context, query map[string]string) (*SliceSelectionResponse, error) {
	var out SliceSelectionResponse
	if err := c.GetJSON(ctx, "/nnssf-nsselection/v2/network-slice-information", query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SelectNetworkSlicePost requests slice information (POST with a body).
func (c *NnssfClient) SelectNetworkSlicePost(ctx context.Context, req *SliceSelectionRequest) (*SliceSelectionResponse, error) {
	var out SliceSelectionResponse
	if err := c.PostJSON(ctx, "/nnssf-nsselection/v2/network-slice-information", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Validate checks mandatory fields of an app session request.
func (r *AppSessionCreateRequest) Validate() error {
	if r.Supi == "" && r.Gpsi == "" {
		return fmt.Errorf("n26: supi or gpsi is required")
	}
	return nil
}
