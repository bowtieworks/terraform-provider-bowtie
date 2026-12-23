package client

import (
	"fmt"
)

// UpsertDNS creates or updates a DNS configuration. A nil IncludeOnlySites
// keeps the sites the Controller already has.
func (c *Client) UpsertDNS(dns DNS) (*DNS, error) {
	var saved DNS
	if err := c.postJSON("/organization/dns/upsert", dns, &saved); err != nil {
		return nil, err
	}
	return &saved, nil
}

func (c *Client) DeleteDNS(id string) error {
	return c.delete(fmt.Sprintf("/organization/dns/%s", id))
}

func (c *Client) GetDNS() (map[string]DNS, error) {
	org, err := c.GetOrganization()
	if err != nil {
		return nil, err
	}

	return org.DNS, nil
}
