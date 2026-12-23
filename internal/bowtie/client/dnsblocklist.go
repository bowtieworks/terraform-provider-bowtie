package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

func (c *Client) UpsertDNSBlockList(id string, name string, upstream string, override_to_allow string, is_allowlist bool) error {
	var payload DNSBlockList = DNSBlockList{
		ID:              id,
		Name:            name,
		Upstream:        upstream,
		OverrideToAllow: override_to_allow,
		IsAllowlist:     is_allowlist,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, c.getHostURL("/dns_block_list"), bytes.NewBuffer(body))
	if err != nil {
		return err
	}

	_, err = c.doRequest(req)
	return err
}

func (c *Client) DeleteDNSBlockList(id string) error {
	return c.delete(fmt.Sprintf("/dns_block_list/%s", id))
}

func (c *Client) GetDNSBlockLists() (map[string]DNSBlockList, error) {
	req, err := http.NewRequest(http.MethodGet, c.getHostURL("/dns_block_list"), nil)
	if err != nil {
		return nil, err
	}

	responseBody, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}

	var dnsblocklists map[string]DNSBlockList = map[string]DNSBlockList{}
	err = json.Unmarshal(responseBody, &dnsblocklists)
	return dnsblocklists, err
}
