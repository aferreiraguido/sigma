// Package n16 implements the N16 reference point: Nudm_SDM (TS 29.503) and
// Nudm_UEAU (TS 29.504).
package n16

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	sbaJSON "github.com/org/sigma/pkg/sigma-core/sba/json"
	"github.com/org/sigma/pkg/sigma-core/sba/sbi"
)

// NudmClient is a client for Nudm_SDM.
type NudmClient struct {
	*sbi.SBIClient
}

// NewNudmClient creates an SDM client.
func NewNudmClient(client *sbi.SBIClient) *NudmClient { return &NudmClient{SBIClient: client} }

// SubscriptionDataSets holds the subscription data sets returned by the UDM.
type SubscriptionDataSets struct {
	AmData           map[string]interface{} `json:"amData,omitempty"`
	SmfSelectionData map[string]interface{} `json:"smfSelectionData,omitempty"`
	SmData           map[string]interface{} `json:"smData,omitempty"`
	SmsData          map[string]interface{} `json:"smsData,omitempty"`
	SmsMngData       map[string]interface{} `json:"smsMngData,omitempty"`
	TraceData        map[string]interface{} `json:"traceData,omitempty"`
	UeSliceMbr       map[string]interface{} `json:"ueSliceMbr,omitempty"`
	Raw              map[string]interface{} `json:"-"`
}

// SubscriptionRequest subscribes to SDM notifications.
type SubscriptionRequest struct {
	DataType          sbaJSON.DataSetName `json:"dataType"`
	NotificationURI   string              `json:"notificationUri"`
	ExpiryTime        *sbaJSON.DateTime   `json:"expiryTime,omitempty"`
	SupportedFeatures string              `json:"supportedFeatures,omitempty"`
}

// SubscriptionResponse is the result of an SDM subscription.
type SubscriptionResponse struct {
	SubscriptionID string `json:"subscriptionId"`
}

var dataSetPaths = map[sbaJSON.DataSetName]string{
	sbaJSON.DataSetAM:         "am-data",
	sbaJSON.DataSetSMFSel:     "smf-select-data",
	sbaJSON.DataSetUESliceMbr: "ue-slice-mbr",
	sbaJSON.DataSetSMSMng:     "sms-mng-data",
	sbaJSON.DataSetSMS:        "sms-data",
	sbaJSON.DataSetSM:         "sm-data",
	sbaJSON.DataSetTrace:      "trace-data",
}

// GetSubscriptionData queries one or more subscription data sets. When several
// data sets are requested the UDM is queried once per data set and the results
// are merged.
func (c *NudmClient) GetSubscriptionData(ctx context.Context, supi string, dataSets []sbaJSON.DataSetName) (*SubscriptionDataSets, error) {
	if supi == "" {
		return nil, fmt.Errorf("n16: empty SUPI")
	}
	if len(dataSets) == 0 {
		dataSets = []sbaJSON.DataSetName{sbaJSON.DataSetAM}
	}
	result := &SubscriptionDataSets{Raw: make(map[string]interface{})}
	for _, ds := range dataSets {
		segment, ok := dataSetPaths[ds]
		if !ok {
			return nil, fmt.Errorf("n16: unsupported data set %q", ds)
		}
		var raw map[string]interface{}
		path := fmt.Sprintf("/nudm-sdm/v2/%s/%s", url.PathEscape(supi), segment)
		if err := c.GetJSON(ctx, path, nil, &raw); err != nil {
			return nil, err
		}
		result.Raw[string(ds)] = raw
		switch ds {
		case sbaJSON.DataSetAM:
			result.AmData = raw
		case sbaJSON.DataSetSMFSel:
			result.SmfSelectionData = raw
		case sbaJSON.DataSetSM:
			result.SmData = raw
		case sbaJSON.DataSetSMS:
			result.SmsData = raw
		case sbaJSON.DataSetSMSMng:
			result.SmsMngData = raw
		case sbaJSON.DataSetTrace:
			result.TraceData = raw
		case sbaJSON.DataSetUESliceMbr:
			result.UeSliceMbr = raw
		}
	}
	return result, nil
}

// GetSharedData queries shared subscription data.
func (c *NudmClient) GetSharedData(ctx context.Context, sharedDataIDs []sbaJSON.SharedDataID) (*sbaJSON.SharedData, error) {
	if len(sharedDataIDs) == 0 {
		return nil, fmt.Errorf("n16: no shared data ids")
	}
	ids := make([]string, len(sharedDataIDs))
	for i, id := range sharedDataIDs {
		ids[i] = string(id)
	}
	var out sbaJSON.SharedData
	query := map[string]string{"shared-data-ids": strings.Join(ids, ",")}
	if err := c.GetJSON(ctx, "/nudm-sdm/v2/shared-data", query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SubscribeToNotifications subscribes to SDM data changes.
func (c *NudmClient) SubscribeToNotifications(ctx context.Context, supi string, req *SubscriptionRequest) (*SubscriptionResponse, error) {
	var out SubscriptionResponse
	path := fmt.Sprintf("/nudm-sdm/v2/%s/sdm-subscriptions", url.PathEscape(supi))
	if err := c.PostJSON(ctx, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Unsubscribe removes an SDM subscription.
func (c *NudmClient) Unsubscribe(ctx context.Context, supi, subscriptionID string) error {
	path := fmt.Sprintf("/nudm-sdm/v2/%s/sdm-subscriptions/%s", url.PathEscape(supi), url.PathEscape(subscriptionID))
	return c.DeleteJSON(ctx, path)
}

// UEAUClient is a client for Nudm_UEAU.
type UEAUClient struct {
	*sbi.SBIClient
}

// NewUEAUClient creates a UE authentication client.
func NewUEAUClient(client *sbi.SBIClient) *UEAUClient { return &UEAUClient{SBIClient: client} }

// AuthenticationInfo carries the authentication method and resync data.
type AuthenticationInfo struct {
	AuthenticationMethod  string                 `json:"authenticationMethod"`
	SUCI                  string                 `json:"suci,omitempty"`
	ServingNetworkName    string                 `json:"servingNetworkName"`
	ResynchronizationInfo *ResynchronizationInfo `json:"resynchronizationInfo,omitempty"`
}

// ResynchronizationInfo carries RAND/AUTS for AKA resynchronisation.
type ResynchronizationInfo struct {
	RAND string `json:"rand"`
	AUTS string `json:"auts"`
}

// GenerateAuthDataRequest asks the UDM for authentication data.
type GenerateAuthDataRequest struct {
	AuthenticationInfo *AuthenticationInfo `json:"authenticationInfo"`
}

// GenerateAuthDataResponse contains the generated authentication vector.
type GenerateAuthDataResponse struct {
	AuthType             string                `json:"authType"`
	AuthenticationVector *AuthenticationVector `json:"authenticationVector,omitempty"`
	Supi                 string                `json:"supi,omitempty"`
	Kseaf                string                `json:"kseaf,omitempty"`
}

// AuthenticationVector is a 5G authentication vector.
type AuthenticationVector struct {
	AvType   string `json:"avType"`
	RAND     string `json:"rand"`
	XRESStar string `json:"xresStar,omitempty"`
	AUTN     string `json:"autn"`
	Kausf    string `json:"kausf,omitempty"`
}

// ConfirmAuthRequest confirms a successful authentication.
type ConfirmAuthRequest struct {
	AuthType              string                 `json:"authType"`
	Success               bool                   `json:"success"`
	ResynchronizationInfo *ResynchronizationInfo `json:"resynchronizationInfo,omitempty"`
	Supi                  string                 `json:"supi,omitempty"`
}

// GenerateAuthData requests authentication data from the UDM.
func (c *UEAUClient) GenerateAuthData(ctx context.Context, supi string, req *GenerateAuthDataRequest) (*GenerateAuthDataResponse, error) {
	var out GenerateAuthDataResponse
	path := fmt.Sprintf("/nudm-ueau/v1/%s/security-information/generate-auth-data", url.PathEscape(supi))
	if err := c.PostJSON(ctx, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ConfirmAuth confirms the result of an authentication procedure.
func (c *UEAUClient) ConfirmAuth(ctx context.Context, supi string, req *ConfirmAuthRequest) error {
	path := fmt.Sprintf("/nudm-ueau/v1/%s/security-information/confirm", url.PathEscape(supi))
	return c.Request(ctx, http.MethodPost, path, nil, req, nil)
}
