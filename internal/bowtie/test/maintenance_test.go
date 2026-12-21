package test

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/provider"
	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/utils"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// These tests change an object the way an administrator would in the Control
// Plane, then edit something else about it with Terraform, and expect the
// administrator's change to survive.

func editElsewhere(t *testing.T, edit func(c *client.Client) error) func() {
	return func() {
		t.Helper()
		c, err := utils.NewEnvClient()
		if err != nil {
			t.Fatal(err)
		}
		if err := edit(c); err != nil {
			t.Fatal(err)
		}
	}
}

func checkLive(read func(c *client.Client) (any, error), want any) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, err := utils.NewEnvClient()
		if err != nil {
			return err
		}
		got, err := read(c)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("Controller has %v, want %v", got, want)
		}
		return nil
	}
}

// remember stores the value of one attribute for use in later steps.
func remember(name, attribute string, into *string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(name, attribute, func(value string) error {
		*into = value
		return nil
	})
}

func applies(config string, checks ...resource.TestCheckFunc) resource.TestStep {
	return resource.TestStep{
		Config: provider.ProviderConfig + config,
		Check:  resource.ComposeAggregateTestCheckFunc(checks...),
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
	}
}

func after(edit func(), step resource.TestStep) resource.TestStep {
	step.PreConfig = edit
	return step
}

func maintain(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: provider.TestAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

const maintenanceSite = `
resource "bowtie_site" "s" { name = "maintenance" }
`

const maintenanceTarget = maintenanceSite + `
resource "bowtie_resource" "r" {
  name     = "maintenance"
  protocol = "all"
  location = { cidr = "10.9.0.0/16" }
  ports    = { range = [0, 65535] }
}
resource "bowtie_resource_group" "g" {
  name      = "maintenance"
  resources = [bowtie_resource.r.id]
  inherited = []
}
`

func TestAccPolicyKeepsSiteLimit(t *testing.T) {
	policy := func(settings string) string {
		return maintenanceTarget + fmt.Sprintf(`
resource "bowtie_policy" "p" {
  source = { authenticated_user = true }
  dest   = bowtie_resource_group.g.id
  %s
}
`, settings)
	}
	var id, site string
	sites := func(c *client.Client) (any, error) {
		policy, err := c.GetPolicy(id)
		if err != nil {
			return nil, err
		}
		return len(policy.IncludeOnlySites), nil
	}

	maintain(t,
		applies(policy(`action = "Accept"`), remember("bowtie_policy.p", "id", &id), remember("bowtie_site.s", "id", &site)),
		after(editElsewhere(t, func(c *client.Client) error {
			policy, err := c.GetPolicy(id)
			if err != nil {
				return err
			}
			policy.IncludeOnlySites = []string{site}
			_, err = c.UpsertPolicy(policy)
			return err
		}), applies(policy(`action = "Reject"`), checkLive(sites, 1))),
		applies(policy("action = \"Reject\"\n include_only_sites = []"), checkLive(sites, 0)),
		applies(policy("action = \"Reject\"\n include_only_sites = [bowtie_site.s.id]"), checkLive(sites, 1)),
	)
}

func TestAccPoliciesGetDistinctOrders(t *testing.T) {
	// Named one by one because the testing framework cannot read for_each.
	policies := func(from, to int) string {
		config := maintenanceTarget
		for i := from; i < to; i++ {
			config += fmt.Sprintf(`
resource "bowtie_policy" "p%d" {
  source = { always = true }
  dest   = bowtie_resource_group.g.id
  action = "Accept"
  status = "Disabled"
}
`, i)
		}
		return config
	}
	shared := func(c *client.Client) (any, error) {
		all, err := c.GetPoliciesAndResources()
		if err != nil {
			return nil, err
		}
		orders := map[int64]bool{}
		for _, policy := range all.Policies {
			orders[*policy.Order] = true
		}
		return len(all.Policies) - len(orders), nil
	}

	maintain(t,
		applies(policies(0, 12), checkLive(shared, 0)),
		applies(policies(4, 12)),
		applies(policies(4, 24), checkLive(shared, 0)),
	)
}

func TestAccSiteRangeKeepsLimits(t *testing.T) {
	ranges := func(settings string) string {
		return maintenanceSite + fmt.Sprintf(`
resource "bowtie_device_group" "d" { name = "maintenance" }
resource "bowtie_site_range" "r" {
  site_id    = bowtie_site.s.id
  ipv4_range = "10.77.0.0/16"
  %s
}
`, settings)
	}
	var id, site, group string
	limits := func(c *client.Client) (any, error) {
		r, err := c.GetSiteRange(site, id)
		if err != nil {
			return nil, err
		}
		device := ""
		if r.MatchOnlyDeviceOS != nil {
			device = *r.MatchOnlyDeviceOS
		}
		return []any{r.Name, len(r.MatchOnlyDeviceGroups), device}, nil
	}

	maintain(t,
		applies(ranges(`name = "a"`),
			remember("bowtie_site_range.r", "id", &id),
			remember("bowtie_site.s", "id", &site),
			remember("bowtie_device_group.d", "id", &group)),
		after(editElsewhere(t, func(c *client.Client) error {
			_, err := c.UpsertSiteRange(site, map[string]any{
				"id": id, "range": "10.77.0.0/16", "match_only_device_groups": []string{group}, "match_only_device_os": "linux",
			})
			return err
		}), applies(ranges(`name = "b"`), checkLive(limits, []any{"b", 1, "linux"}))),
		applies(ranges("name = \"b\"\n match_only_device_groups = []"), checkLive(limits, []any{"b", 0, "linux"})),
	)
}

func TestAccSiteRangeIPv6Edit(t *testing.T) {
	ranges := func(name string) string {
		return maintenanceSite + fmt.Sprintf(`
resource "bowtie_site_range" "r" {
  site_id    = bowtie_site.s.id
  name       = %q
  ipv6_range = "fd12:0:0:1::/64"
}
`, name)
	}
	maintain(t,
		applies(ranges("a")),
		applies(ranges("b"), resource.TestCheckResourceAttr("bowtie_site_range.r", "ipv6_range", "fd12:0:0:1::/64")),
	)
}

func TestAccUserMaintenance(t *testing.T) {
	user := func(settings string) string {
		return fmt.Sprintf(`
resource "bowtie_user" "u" {
  email = "maintenance@example.com"
  %s
}
resource "bowtie_group" "g" { name = "maintenance" }
resource "bowtie_group_membership" "m" {
  group_id = bowtie_group.g.id
  users    = [bowtie_user.u.email]
}
`, settings)
	}
	var id, group string
	limit := func(c *client.Client) (any, error) {
		user, err := c.GetUser(id)
		if err != nil || user.DeviceLimit == nil {
			return nil, err
		}
		return *user.DeviceLimit, nil
	}

	maintain(t,
		applies(user(`name = "a"`), remember("bowtie_user.u", "id", &id), checkLive(limit, nil)),
		after(editElsewhere(t, func(c *client.Client) error {
			three := int64(3)
			_, err := c.UpsertUser(id, "a", "maintenance@example.com", "User", false, false, false, false, true, &three)
			return err
		}), applies(user(`name = "b"`), checkLive(limit, int64(3)))),
		applies(user("name = \"b\"\n device_limit = -1"), checkLive(limit, nil), remember("bowtie_group.g", "id", &group)),
		// The user is still active, so destroying it at the end of the test
		// checks that an active user can be removed.
		after(editElsewhere(t, func(c *client.Client) error {
			if err := c.DisableUser(context.Background(), id); err != nil {
				return err
			}
			if err := c.DeleteUser(context.Background(), id); err != nil {
				return err
			}
			return c.DeleteGroup(group)
		}), applies(user(`name = "b"`))),
	)
}

func TestAccDNSMaintenance(t *testing.T) {
	dns := func(settings string) string {
		return fmt.Sprintf(`
resource "bowtie_dns" "d" {
  servers = [{ addr = "192.0.2.1" }]
  %s
}
`, settings)
	}
	var id string
	strategies := func(c *client.Client) (any, error) {
		all, err := c.GetDNS()
		if err != nil {
			return nil, err
		}
		return []string{all[id].StrategyDNS64, all[id].StrategyResolver}, nil
	}

	maintain(t,
		applies(dns(`name = "a.example"`), remember("bowtie_dns.d", "id", &id), checkLive(strategies, []string{"preferred", "overlay"})),
		after(editElsewhere(t, func(c *client.Client) error {
			all, err := c.GetDNS()
			if err != nil {
				return err
			}
			dns := all[id]
			dns.StrategyDNS64, dns.StrategyResolver = "fallback", "exclusive"
			_, err = c.UpsertDNS(dns)
			return err
		}), applies(dns(`name = "b.example"`), checkLive(strategies, []string{"fallback", "exclusive"}))),
		applies(dns("name = \"b.example\"\n is_dns64 = false"), checkLive(strategies, []string{"never", "exclusive"})),
		applies(dns("name = \"b.example\"\n strategy_resolver = \"drop\""), checkLive(strategies, []string{"preferred", "drop"}),
			resource.TestCheckResourceAttr("bowtie_dns.d", "is_drop_all", "true")),
	)
}

func TestAccResourceLocationFromVariables(t *testing.T) {
	const config = `
variable "address" { default = "10.1.1.1" }
variable "location" {
  type    = object({ ip = optional(string), cidr = optional(string), dns = optional(string), collection = optional(string) })
  default = { cidr = "10.2.0.0/16" }
}
resource "bowtie_resource" "value" {
  name     = "maintenance"
  protocol = "all"
  location = { ip = var.address }
  ports    = { range = [0, 65535] }
}
resource "bowtie_resource" "whole" {
  name     = "maintenance"
  protocol = "all"
  location = var.location
  ports    = { range = [0, 65535] }
}
`
	maintain(t, applies(config,
		resource.TestCheckResourceAttr("bowtie_resource.value", "location.ip", "10.1.1.1"),
		resource.TestCheckResourceAttr("bowtie_resource.whole", "location.cidr", "10.2.0.0/16"),
	))
}

func TestAccSiteLookup(t *testing.T) {
	maintain(t, applies(`
resource "bowtie_site" "s" { name = "maintenance lookup" }
data "bowtie_site" "s" {
  name       = "maintenance lookup"
  depends_on = [bowtie_site.s]
}
data "bowtie_devices" "all" {}
`, resource.TestCheckResourceAttrPair("data.bowtie_site.s", "id", "bowtie_site.s", "id")))
}
