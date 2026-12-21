package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
)

// BowtiePolicy mirrors the policy engine's rule document. A policy grants or
// denies a source (described by a predicate) access to a destination resource
// group.
type BowtiePolicy struct {
	ID     string             `json:"id"`
	Source BowtiePolicySource `json:"source"`
	Dest   string             `json:"dest"`
	Action string             `json:"action"`
	// Order is a pointer so that an unset order is omitted from the request,
	// letting the Controller assign the next position. Sending an explicit
	// zero pins the policy to the top of the list.
	Order  *int64 `json:"order,omitempty"`
	Status string `json:"status,omitempty"`
	// IncludeOnlySites limits the policy to these sites; an empty list means
	// every site. The Controller replaces the whole policy on every write, so
	// leaving this out of an update widens the policy to every site. It is nil
	// when the Controller does not report the field.
	IncludeOnlySites []string `json:"include_only_sites"`
}

// MarshalJSON leaves out an unset site list, because the Controller rejects
// null and an empty list is a value of its own.
func (p BowtiePolicy) MarshalJSON() ([]byte, error) {
	type fields BowtiePolicy
	payload := struct {
		fields
		IncludeOnlySites *[]string `json:"include_only_sites,omitempty"`
	}{fields: fields(p)}
	if p.IncludeOnlySites != nil {
		payload.IncludeOnlySites = &p.IncludeOnlySites
	}
	return json.Marshal(payload)
}

// BowtiePolicySource pairs a stable identifier with the predicate that decides
// whether traffic matches the rule.
type BowtiePolicySource struct {
	ID        string          `json:"id"`
	Predicate BowtiePredicate `json:"predicate"`
}

// BowtiePredicate is the Go representation of the server's SourcePredicate enum.
//
// On the wire the predicate is either a bare string ("Always",
// "AuthenticatedUser") or a single-key object tagging the variant
// ({"User": "<uuid>"}, {"And": [<source>, ...]}, ...). Exactly one field is
// populated for a valid predicate; the And/Or/Nor variants nest further
// sources, so the type is recursive and supports arbitrary depth.
type BowtiePredicate struct {
	Always            bool
	AuthenticatedUser bool
	User              string
	Device            string
	InUserGroup       string
	InDeviceGroup     string
	Cidr              string
	And               []BowtiePolicySource
	Or                []BowtiePolicySource
	Nor               []BowtiePolicySource
	// Unsupported names a variant this provider does not know. Policies arrive
	// in one document with resources and resource groups, so failing to parse
	// one here would break every read of all three.
	Unsupported string
}

const (
	predicateAlways            = "Always"
	predicateAuthenticatedUser = "AuthenticatedUser"
	predicateUser              = "User"
	predicateDevice            = "Device"
	predicateInUserGroup       = "InUserGroup"
	predicateInDeviceGroup     = "InDeviceGroup"
	predicateCidr              = "Cidr"
	predicateAnd               = "And"
	predicateOr                = "Or"
	predicateNor               = "Nor"
)

func (p BowtiePredicate) MarshalJSON() ([]byte, error) {
	switch {
	case p.Always:
		return json.Marshal(predicateAlways)
	case p.AuthenticatedUser:
		return json.Marshal(predicateAuthenticatedUser)
	case p.User != "":
		return json.Marshal(map[string]string{predicateUser: p.User})
	case p.Device != "":
		return json.Marshal(map[string]string{predicateDevice: p.Device})
	case p.InUserGroup != "":
		return json.Marshal(map[string]string{predicateInUserGroup: p.InUserGroup})
	case p.InDeviceGroup != "":
		return json.Marshal(map[string]string{predicateInDeviceGroup: p.InDeviceGroup})
	case p.Cidr != "":
		return json.Marshal(map[string]string{predicateCidr: p.Cidr})
	case p.And != nil:
		return json.Marshal(map[string][]BowtiePolicySource{predicateAnd: p.And})
	case p.Or != nil:
		return json.Marshal(map[string][]BowtiePolicySource{predicateOr: p.Or})
	case p.Nor != nil:
		return json.Marshal(map[string][]BowtiePolicySource{predicateNor: p.Nor})
	case p.Unsupported != "":
		return nil, fmt.Errorf("policy source predicate %q is not supported", p.Unsupported)
	default:
		return nil, fmt.Errorf("policy source predicate has no variant set")
	}
}

func (p *BowtiePredicate) UnmarshalJSON(data []byte) error {
	// The string variants (Always, AuthenticatedUser) arrive as bare strings.
	var tag string
	if err := json.Unmarshal(data, &tag); err == nil {
		switch tag {
		case predicateAlways:
			p.Always = true
		case predicateAuthenticatedUser:
			p.AuthenticatedUser = true
		default:
			p.Unsupported = tag
		}
		return nil
	}

	// Every remaining variant is a single-key object.
	var tagged map[string]json.RawMessage
	if err := json.Unmarshal(data, &tagged); err != nil {
		return fmt.Errorf("predicate is neither a known string nor an object: %w", err)
	}
	if len(tagged) != 1 {
		return fmt.Errorf("expected exactly one predicate variant, found %d", len(tagged))
	}

	for variant, raw := range tagged {
		switch variant {
		case predicateUser:
			return json.Unmarshal(raw, &p.User)
		case predicateDevice:
			return json.Unmarshal(raw, &p.Device)
		case predicateInUserGroup:
			return json.Unmarshal(raw, &p.InUserGroup)
		case predicateInDeviceGroup:
			return json.Unmarshal(raw, &p.InDeviceGroup)
		case predicateCidr:
			return json.Unmarshal(raw, &p.Cidr)
		case predicateAnd:
			return json.Unmarshal(raw, &p.And)
		case predicateOr:
			return json.Unmarshal(raw, &p.Or)
		case predicateNor:
			return json.Unmarshal(raw, &p.Nor)
		default:
			p.Unsupported = variant
		}
	}

	return nil
}

// CreatePolicy writes a new policy. Without an explicit order the policy goes
// after every existing one.
func (c *Client) CreatePolicy(policy BowtiePolicy) (BowtiePolicy, error) {
	if policy.Order != nil {
		return c.UpsertPolicy(policy)
	}

	c.policyOrder.Lock()
	defer c.policyOrder.Unlock()

	existing, err := c.GetPoliciesAndResources()
	if err != nil {
		return BowtiePolicy{}, err
	}

	next := int64(0)
	for _, other := range existing.Policies {
		if other.Order != nil && *other.Order >= next {
			next = *other.Order + 1
		}
	}
	if next > math.MaxUint32 {
		return BowtiePolicy{}, fmt.Errorf("no order is left after the last policy; set order explicitly")
	}
	policy.Order = &next

	return c.UpsertPolicy(policy)
}

// UpsertPolicy creates or replaces a policy. The server assigns an order when
// one is not supplied, so the persisted policy is returned to the caller.
func (c *Client) UpsertPolicy(policy BowtiePolicy) (BowtiePolicy, error) {
	body, err := json.Marshal(policy)
	if err != nil {
		return BowtiePolicy{}, err
	}

	req, err := http.NewRequest(http.MethodPost, c.getHostURL("/policy/upsert_policy"), bytes.NewBuffer(body))
	if err != nil {
		return BowtiePolicy{}, err
	}

	responseBody, err := c.doRequest(req)
	if err != nil {
		return BowtiePolicy{}, err
	}

	var saved BowtiePolicy
	if err := json.Unmarshal(responseBody, &saved); err != nil {
		return BowtiePolicy{}, err
	}

	return saved, nil
}
