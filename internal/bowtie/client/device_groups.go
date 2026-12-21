package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

// BowtieDeviceGroup is the device-side analog of a user group. It is referenced
// by policy sources via the InDeviceGroup predicate.
type BowtieDeviceGroup struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// deviceGroupUpsert is the request body for /device_group/upsert. Fields left
// out are preserved server-side; an explicit null clears them. We always send
// name and description so the resource fully owns those fields.
type deviceGroupUpsert struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

func (c *Client) GetDeviceGroups() (map[string]BowtieDeviceGroup, error) {
	groups := map[string]BowtieDeviceGroup{}
	if err := c.getListJSON(&groups, "/device_group/", "/device_group"); err != nil {
		return nil, err
	}
	return groups, nil
}

type deviceGroupMembers struct {
	GroupID string   `json:"group_id"`
	Devices []string `json:"device_id"`
}

// deviceGroupBatch bounds one membership request. The Controller commits each
// device separately, so a large group would outlast the client's timeout.
const deviceGroupBatch = 25

// ListDevicesInGroup returns the IDs of a group's members. The Controller does
// not drop deleted devices from groups, so some may no longer exist.
func (c *Client) ListDevicesInGroup(groupID string) ([]string, error) {
	var group struct {
		Devices []string `json:"devices"`
	}
	if err := c.getListJSON(&group, fmt.Sprintf("/device_group/%s/list", groupID)); err != nil {
		return nil, err
	}
	return group.Devices, nil
}

func (c *Client) AddDevicesToGroup(groupID string, devices []string) error {
	return c.changeDeviceGroup("/device_group/adddevices", groupID, devices)
}

func (c *Client) RemoveDevicesFromGroup(groupID string, devices []string) error {
	return c.changeDeviceGroup("/device_group/removedevices", groupID, devices)
}

func (c *Client) changeDeviceGroup(path, groupID string, devices []string) error {
	for start := 0; start < len(devices); start += deviceGroupBatch {
		end := start + deviceGroupBatch
		if end > len(devices) {
			end = len(devices)
		}
		if err := c.postJSON(path, deviceGroupMembers{GroupID: groupID, Devices: devices[start:end]}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) UpsertDeviceGroup(id, name string, description *string) error {
	payload, err := json.Marshal(deviceGroupUpsert{
		ID:          id,
		Name:        name,
		Description: description,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, c.getHostURL("/device_group/upsert"), bytes.NewBuffer(payload))
	if err != nil {
		return err
	}

	_, err = c.doRequest(req)
	return err
}

func (c *Client) DeleteDeviceGroup(id string) error {
	return c.delete(fmt.Sprintf("/device_group/%s", id))
}
