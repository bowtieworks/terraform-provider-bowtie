package client

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
)

type DevicePayload struct {
	Devices map[string]Device `json:"devices"`
}

type Device struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	IPV6            string `json:"ipv6"`
	PublicKey       string `json:"public_key"`
	Serial          string `json:"serial"`
	State           string `json:"state"`
	ControllerID    string `json:"controller_id"`
	OwnedByOrg      string `json:"owned_by_org"`
	AssignedToUser  string `json:"assigned_to_user"`
	DeviceType      string `json:"device_type"`
	DeviceOS        string `json:"device_os"`
	LastSeen        string `json:"last_seen"`
	LastSeenVersion string `json:"last_seen_version"`
}

// IsController reports whether this is a Controller's own device rather than a
// client's.
func (d Device) IsController() bool {
	return d.ControllerID != "" || d.DeviceOS == "bowtie_controller"
}

// KeyFingerprint is the fingerprint Bowtie shows for the device's key: the
// SHA-256 of the key's base64 text, in hex.
func (d Device) KeyFingerprint() string {
	if d.PublicKey == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(d.PublicKey))
	return hex.EncodeToString(sum[:])
}

type deviceState struct {
	ID          string `json:"id"`
	State       string `json:"state"`
	Fingerprint string `json:"public_key_fingerprint,omitempty"`
}

type devicesState struct {
	Devices []deviceState `json:"devices"`
}

// SetDeviceState accepts or rejects a device, or a Controller's request to
// join. The fingerprint, when given, must be that of the key being decided on.
func (c *Client) SetDeviceState(id, state, fingerprint string) error {
	var changed devicesState
	err := c.postJSON("/device/state", devicesState{
		Devices: []deviceState{{ID: id, State: state, Fingerprint: fingerprint}},
	}, &changed)
	if err != nil {
		return err
	}
	// The Controller leaves out devices it does not know instead of failing.
	for _, device := range changed.Devices {
		if device.ID == id {
			return nil
		}
	}
	return fmt.Errorf("device %w: %s", ErrNotFound, id)
}

// ControllerEnrollment is a Controller waiting to join through the Controller
// that answered.
type ControllerEnrollment struct {
	ControllerID  string `json:"controller_id"`
	DeviceID      string `json:"device_id"`
	SiteID        string `json:"site_id"`
	PublicAddress string `json:"public_address"`
	Fingerprint   string `json:"public_key_fingerprint"`
}

// ListControllerEnrollments returns the Controllers waiting to join. Only the
// Controller they contacted knows about them, and only an Owner may ask.
func (c *Client) ListControllerEnrollments() ([]ControllerEnrollment, error) {
	var waiting struct {
		Enrollments []ControllerEnrollment `json:"enrollments"`
	}
	if err := c.getListJSON(&waiting, "/organization/controller/enrollment"); err != nil {
		return nil, err
	}
	return waiting.Enrollments, nil
}

func (c *Client) DeleteDevice(id string) error {
	return c.delete(fmt.Sprintf("/device/%s", id))
}

func (c *Client) ListDevices() (map[string]Device, error) {
	req, err := http.NewRequest(http.MethodGet, c.getHostURL("/device"), nil)
	if err != nil {
		return nil, err
	}

	body, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}

	var devices DevicePayload = DevicePayload{}
	err = json.Unmarshal(body, &devices)

	return devices.Devices, err
}
