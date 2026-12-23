package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

func (c *Client) ListSites() ([]Site, error) {
	org, err := c.GetOrganization()
	if err != nil {
		return nil, err
	}

	return org.Sites, nil
}

func (c *Client) GetSites() ([]Site, error) {
	org, err := c.GetOrganization()
	if err != nil {
		return nil, err
	}

	return org.Sites, nil
}

func FindSite(siteID string, sites []Site) (*Site, error) {
	for _, site := range sites {
		if site.ID == siteID {
			return &site, nil
		}
	}

	return nil, fmt.Errorf("site %w: %s", ErrNotFound, siteID)
}

type SiteUpsertPayload struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *Client) CreateSite(id string, name string) error {
	err := c.UpsertSite(id, name)
	if err != nil {
		return err
	}

	return nil
}

func (c *Client) UpsertSite(id, name string) error {
	payload := SiteUpsertPayload{
		ID:   id,
		Name: name,
	}

	requestPayload, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, c.getHostURL("/site"), strings.NewReader(string(requestPayload)))
	if err != nil {
		return err
	}

	_, err = c.doRequest(req)
	if err != nil {
		return err
	}

	return nil
}

// SiteRange is a site range as the admin API reports it. Unlike the ranges in
// the organization document, which the Controller filters down to those that
// apply to the caller's own device, this one is always readable by an admin.
//
// Fields an older Controller does not report are nil.
type SiteRange struct {
	ID                    string               `json:"id"`
	Name                  string               `json:"name"`
	Description           string               `json:"description"`
	Range                 string               `json:"range"`
	RangeType             string               `json:"range_type"`
	IsV4                  bool                 `json:"is_v4"`
	IsV6                  bool                 `json:"is_v6"`
	Weight                int64                `json:"weight"`
	Metric                int64                `json:"metric"`
	AllowNAT64            *bool                `json:"allow_nat64"`
	NextHop               *string              `json:"next_hop"`
	IncludeOnlySites      []string             `json:"include_only_sites"`
	ApplyStrategy         *BowtieApplyStrategy `json:"apply_strategy"`
	MatchOnlyDeviceOS     *string              `json:"match_only_device_os"`
	MatchOnlyDeviceType   *string              `json:"match_only_device_type"`
	MatchOnlyOwnership    *string              `json:"match_only_ownership"`
	MatchOnlyDeviceGroups []string             `json:"match_only_device_groups"`
	MatchOnlyUserGroups   []string             `json:"match_only_user_groups"`
}

func (c *Client) DeleteSite(siteID string) error {
	return c.delete(fmt.Sprintf("/site/%s", siteID))
}

// GetSiteRange reads one range of a site, whichever devices it applies to.
func (c *Client) GetSiteRange(siteID, id string) (*SiteRange, error) {
	var out SiteRange
	if err := c.getListJSON(&out, fmt.Sprintf("/site/%s/range/%s", siteID, id)); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpsertSiteRange creates or updates a site range from the given fields. The
// Controller keeps the current value of next_hop, allow_nat64, and
// include_only_sites when they are left out, but resets apply_strategy and
// every match_only field to "applies to everyone", so an update must always
// send those.
func (c *Client) UpsertSiteRange(siteID string, fields map[string]any) (*SiteRange, error) {
	var out SiteRange
	if err := c.postJSON(fmt.Sprintf("/site/%s/range", siteID), fields, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteSiteRange(siteID, id string) error {
	return c.delete(fmt.Sprintf("/site/%s/range/%s", siteID, id))
}

func (c *Client) FindSiteRange(site *Site, id string) (*RoutableRange, error) {
	// return which range type it is
	for _, info := range site.RoutableRangesV4 {
		if info.ID == id {
			info.ISV4 = true
			return &info, nil
		}
	}

	for _, info := range site.RouteRangesV6 {
		if info.ID == id {
			info.ISV6 = true
			return &info, nil
		}
	}

	return nil, fmt.Errorf("routable range %w in site: range: %s", ErrNotFound, id)
}
