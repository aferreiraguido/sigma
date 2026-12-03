// Package n20 implements the N20 reference point: Nudr_DataRepository
// (TS 29.504).
package n20

import (
	"context"
	"net/url"

	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
	"github.com/org/sigma/pkg/sigma-core/sba/sbi"
)

// NudrClient is a client for the UDR data repository.
type NudrClient struct {
	*sbi.SBIClient
}

// NewNudrClient creates a Nudr client.
func NewNudrClient(client *sbi.SBIClient) *NudrClient { return &NudrClient{SBIClient: client} }

// SubscriptionData is the UDR subscription data document.
type SubscriptionData struct {
	Supi             string                 `json:"supi,omitempty"`
	GPSI             string                 `json:"gpsi,omitempty"`
	AmData           map[string]interface{} `json:"am-data,omitempty"`
	SmfSelectionData map[string]interface{} `json:"smf-select-data,omitempty"`
	SmData           map[string]interface{} `json:"sm-data,omitempty"`
	SmsData          map[string]interface{} `json:"sms-data,omitempty"`
	SmsMngData       map[string]interface{} `json:"sms-mng-data,omitempty"`
	TraceData        map[string]interface{} `json:"trace-data,omitempty"`
	UeSliceMbr       map[string]interface{} `json:"ue-slice-mbr,omitempty"`
}

// PolicyData is the UDR policy data document.
type PolicyData struct {
	Supi           string                 `json:"supi,omitempty"`
	PolicyDataSubs map[string]interface{} `json:"policyDataSubs,omitempty"`
	SmPolicyData   map[string]interface{} `json:"smPolicyData,omitempty"`
	UePolicySet    map[string]interface{} `json:"uePolicySet,omitempty"`
}

// AppData is the UDR application data document.
type AppData struct {
	ApplicationID string                 `json:"applicationId,omitempty"`
	AppData       map[string]interface{} `json:"appData,omitempty"`
}

func subscriptionPath(ueID string) string {
	return "/nudr-dr/v2/subscription-data/" + url.PathEscape(ueID)
}

func policyPath(ueID string) string {
	return "/nudr-dr/v2/policy-data/" + url.PathEscape(ueID)
}

func applicationPath(ueID, appID string) string {
	return "/nudr-dr/v2/application-data/" + url.PathEscape(ueID) + "/app/" + url.PathEscape(appID)
}

// CreateSubscriptionData creates or replaces subscription data (PUT).
func (c *NudrClient) CreateSubscriptionData(ctx context.Context, ueID string, data *SubscriptionData) error {
	return c.PutJSON(ctx, subscriptionPath(ueID), data, nil)
}

// GetSubscriptionData retrieves subscription data.
func (c *NudrClient) GetSubscriptionData(ctx context.Context, ueID string) (*SubscriptionData, error) {
	var out SubscriptionData
	if err := c.GetJSON(ctx, subscriptionPath(ueID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSubscriptionData applies an RFC 6902 JSON Patch to subscription data.
func (c *NudrClient) UpdateSubscriptionData(ctx context.Context, ueID string, patch sbaJSON.JsonPatch) error {
	return c.PatchJSON(ctx, subscriptionPath(ueID), patch, nil)
}

// DeleteSubscriptionData removes subscription data.
func (c *NudrClient) DeleteSubscriptionData(ctx context.Context, ueID string) error {
	return c.DeleteJSON(ctx, subscriptionPath(ueID))
}

// CreatePolicyData creates or replaces policy data.
func (c *NudrClient) CreatePolicyData(ctx context.Context, ueID string, data *PolicyData) error {
	return c.PutJSON(ctx, policyPath(ueID), data, nil)
}

// GetPolicyData retrieves policy data.
func (c *NudrClient) GetPolicyData(ctx context.Context, ueID string) (*PolicyData, error) {
	var out PolicyData
	if err := c.GetJSON(ctx, policyPath(ueID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdatePolicyData applies a JSON Patch to policy data.
func (c *NudrClient) UpdatePolicyData(ctx context.Context, ueID string, patch sbaJSON.JsonPatch) error {
	return c.PatchJSON(ctx, policyPath(ueID), patch, nil)
}

// DeletePolicyData removes policy data.
func (c *NudrClient) DeletePolicyData(ctx context.Context, ueID string) error {
	return c.DeleteJSON(ctx, policyPath(ueID))
}

// CreateApplicationData creates or replaces application data.
func (c *NudrClient) CreateApplicationData(ctx context.Context, ueID, appID string, data *AppData) error {
	return c.PutJSON(ctx, applicationPath(ueID, appID), data, nil)
}

// GetApplicationData retrieves application data.
func (c *NudrClient) GetApplicationData(ctx context.Context, ueID, appID string) (*AppData, error) {
	var out AppData
	if err := c.GetJSON(ctx, applicationPath(ueID, appID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteApplicationData removes application data.
func (c *NudrClient) DeleteApplicationData(ctx context.Context, ueID, appID string) error {
	return c.DeleteJSON(ctx, applicationPath(ueID, appID))
}
