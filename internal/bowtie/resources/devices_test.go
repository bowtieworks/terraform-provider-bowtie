package resources_test

import (
	"fmt"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/provider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func run(t *testing.T, f *fakeController, destroyed func() error, steps ...resource.TestStep) {
	t.Helper()
	for i := range steps {
		steps[i].Config = f.config(steps[i].Config)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: provider.TestAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if destroyed == nil {
				return nil
			}
			return destroyed()
		},
		Steps: steps,
	})
}

func expect(what string, got func() any, want any) resource.TestCheckFunc {
	return func(*terraform.State) error { return equal(what, got(), want) }
}

func equal(what string, got, want any) error {
	if !reflect.DeepEqual(got, want) {
		return fmt.Errorf("%s = %v, want %v", what, got, want)
	}
	return nil
}

func TestAccDeviceApproval(t *testing.T) {
	f := newFakeController(t)
	f.addDevice("laptop", "pending")
	f.addController("c1")
	approval := func(device, extra string) string {
		return fmt.Sprintf("resource \"bowtie_device_approval\" \"d\" {\n device_id = %q\n %s\n}\n", device, extra)
	}
	state := func() any { return f.deviceState("laptop") }

	run(t, f, func() error { return equal("state after destroy", state(), "rejected") },
		resource.TestStep{
			Config:      approval("missing", ""),
			ExpectError: regexp.MustCompile("Device not found"),
		},
		resource.TestStep{
			Config:      approval("device-c1", ""),
			ExpectError: regexp.MustCompile("Device belongs to a Controller"),
		},
		resource.TestStep{
			Config:      approval("laptop", fmt.Sprintf("public_key_fingerprint = %q", fingerprint("another key"))),
			ExpectError: regexp.MustCompile("Device holds another key"),
		},
		resource.TestStep{
			PreConfig: func() {
				if len(f.decisions) != 0 {
					t.Fatalf("refused approvals reached the Controller: %v", f.decisions)
				}
			},
			Config: approval("laptop", fmt.Sprintf("public_key_fingerprint = %q", fingerprint("key-laptop"))),
			Check:  expect("state", state, "accepted"),
		},
		resource.TestStep{
			// Someone rejects the device elsewhere; the next apply accepts it again.
			PreConfig: func() { f.addDevice("laptop", "rejected") },
			Config:    approval("laptop", ""),
			Check:     expect("state", state, "accepted"),
		},
		resource.TestStep{
			Config: approval("laptop", `state = "rejected"`),
			Check:  expect("state", state, "rejected"),
		},
		resource.TestStep{
			Config:        approval("laptop", `state = "rejected"`),
			ResourceName:  "bowtie_device_approval.d",
			ImportState:   true,
			ImportStateId: "device-c1",
			ExpectError:   regexp.MustCompile("Device belongs to a Controller"),
		},
		resource.TestStep{
			Config:            approval("laptop", `state = "rejected"`),
			ResourceName:      "bowtie_device_approval.d",
			ImportState:       true,
			ImportStateId:     "laptop",
			ImportStateVerify: true,
		},
		resource.TestStep{
			Config: approval("laptop", ""),
			Check:  expect("state", state, "accepted"),
		},
	)
}

func TestAccDeviceGroupMembership(t *testing.T) {
	f := newFakeController(t)
	for _, id := range []string{"a", "b", "c", "gone"} {
		f.addDevice(id, "accepted")
	}
	f.groups["g"] = map[string]bool{"a": true}
	membership := func(devices string) string {
		return fmt.Sprintf("resource \"bowtie_device_group_membership\" \"m\" {\n group_id = \"g\"\n devices = [%s]\n}\n", devices)
	}
	members := func() any { return f.members("g") }
	change := func(apply func()) func() {
		return func() {
			f.Lock()
			defer f.Unlock()
			apply()
		}
	}

	run(t, f, func() error { return equal("members after destroy", members(), "gone") },
		resource.TestStep{
			Config:      membership(`"b"`),
			ExpectError: regexp.MustCompile("Device group already has other devices"),
		},
		resource.TestStep{
			PreConfig: func() {
				if got := members(); got != "a" {
					t.Fatalf("a refused create changed the group: %v", got)
				}
			},
			Config: membership(`"b", "a"`),
			Check:  expect("members", members, "a,b"),
		},
		resource.TestStep{
			PreConfig: change(func() { f.groups["g"]["c"] = true }),
			Config:    membership(`"b", "a"`),
			Check:     expect("members", members, "a,b"),
		},
		resource.TestStep{
			Config: membership(`"b", "c", "gone"`),
			Check:  expect("members", members, "b,c,gone"),
		},
		resource.TestStep{
			// The group still lists a device that no longer exists.
			PreConfig: change(func() { delete(f.devices, "gone") }),
			Config:    membership(`"b", "c"`),
			Check:     expect("members", members, "b,c,gone"),
		},
		resource.TestStep{
			Config:            membership(`"b", "c"`),
			ResourceName:      "bowtie_device_group_membership.m",
			ImportState:       true,
			ImportStateId:     "g",
			ImportStateVerify: true,
		},
		resource.TestStep{
			PreConfig:   change(func() { delete(f.groups, "g") }),
			Config:      membership(`"b", "c"`),
			ExpectError: regexp.MustCompile("Failed to read device group"),
		},
		resource.TestStep{
			PreConfig: change(func() { f.groups["g"] = map[string]bool{"gone": true} }),
			Config:    membership(`"b"`),
			Check:     expect("members", members, "b,gone"),
		},
	)
}

func approveController(id, extra string) string {
	return fmt.Sprintf("resource \"bowtie_controller_approval\" \"c\" {\n public_key_fingerprint = %q\n %s\n}\n", fingerprint("key-device-"+id), extra)
}

func TestAccControllerApprovalWaitsForTheController(t *testing.T) {
	f := newFakeController(t)
	f.addController("c1")
	f.ask("intruder")
	states := func() any {
		return []any{f.deviceState("device-c2"), f.deviceState("device-intruder")}
	}

	run(t, f, func() error { return equal("states after destroy", states(), []any{"accepted", nil}) },
		resource.TestStep{
			Config:      approveController("c2", `wait_for = "100ms"`),
			ExpectError: regexp.MustCompile("No Controller asked to join with this key"),
		},
		resource.TestStep{
			PreConfig: func() {
				if len(f.decisions) != 0 {
					t.Fatalf("decided on a Controller with another key: %v", f.decisions)
				}
				time.AfterFunc(2*time.Second, func() { f.ask("c2") })
			},
			Config: approveController("c2", `wait_for = "1m"`),
			Check: resource.ComposeAggregateTestCheckFunc(
				expect("states", states, []any{"accepted", nil}),
				resource.TestCheckResourceAttr("bowtie_controller_approval.c", "controller_id", "c2"),
				resource.TestCheckResourceAttr("bowtie_controller_approval.c", "device_id", "device-c2"),
				resource.TestCheckResourceAttr("bowtie_controller_approval.c", "public_address", "c2.example.com"),
				resource.TestCheckNoResourceAttr("bowtie_controller_approval.c", "site_id"),
			),
		},
		resource.TestStep{
			PreConfig: func() {
				f.Lock()
				defer f.Unlock()
				f.controllers["c2"]["site_id"] = "site"
			},
			Config: approveController("c2", `wait_for = "1m"`),
			Check:  resource.TestCheckResourceAttr("bowtie_controller_approval.c", "site_id", "site"),
		},
	)
}

func TestAccControllerApprovalAdoptsAndRemoves(t *testing.T) {
	f := newFakeController(t)
	f.addController("c1")
	setState := func(state string) func() {
		return func() {
			f.Lock()
			defer f.Unlock()
			f.devices["device-c1"]["state"] = state
			f.decisions = nil
		}
	}
	decisions := func() any {
		f.Lock()
		defer f.Unlock()
		return append([]string{}, f.decisions...)
	}

	run(t, f, func() error {
		if err := equal("decisions", decisions(), []string{"device-c1 rejected"}); err != nil {
			return err
		}
		return equal("Controllers left", len(f.controllers), 0)
	},
		resource.TestStep{
			PreConfig:   setState("rejected"),
			Config:      approveController("c1", `wait_for = "0s"`),
			ExpectError: regexp.MustCompile("is\\s+rejected"),
		},
		resource.TestStep{
			PreConfig: setState("accepted"),
			Config:    approveController("c1", `wait_for = "0s"`),
			Check:     expect("decisions", decisions, []string{}),
		},
		resource.TestStep{
			Config: approveController("c1", `remove_on_destroy = true`),
			Check:  expect("decisions", decisions, []string{}),
		},
	)
}

func TestAccControllerDNSSettings(t *testing.T) {
	f := newFakeController(t)
	f.addController("c1")
	controller := func(settings string) string {
		return fmt.Sprintf("import {\n to = bowtie_controller.c\n id = \"c1\"\n}\nresource \"bowtie_controller\" \"c\" {\n %s\n}\n", settings)
	}
	setting := func(name string) func() any {
		return func() any {
			f.Lock()
			defer f.Unlock()
			return f.controllers["c1"][name]
		}
	}

	run(t, f, nil,
		resource.TestStep{
			Config: controller("persistent_keepalive = 30"),
			Check: resource.ComposeAggregateTestCheckFunc(
				expect("keepalive", setting("persistent_keepalive"), float64(30)),
				expect("choice", setting("dns_upstream_choice_strategy"), "fixed"),
				expect("fallback", setting("dns_fallback_servers"), []any{"192.0.2.53"}),
				expect("future setting", setting("a_future_setting"), "kept"),
			),
		},
		resource.TestStep{
			Config: controller("dns_fallback_servers = []\n dns_listen_all = true\n dns_upstream_choice_strategy = \"adaptive\""),
			Check: resource.ComposeAggregateTestCheckFunc(
				expect("choice", setting("dns_upstream_choice_strategy"), "adaptive"),
				expect("fallback", setting("dns_fallback_servers"), []any{}),
				expect("listen all", setting("dns_listen_all"), true),
				expect("future setting", setting("a_future_setting"), "kept"),
			),
		},
	)
}

func TestAccLookups(t *testing.T) {
	f := newFakeController(t)
	f.addDevice("a", "accepted")
	f.addDevice("b", "pending")
	f.addController("c1")

	run(t, f, nil,
		resource.TestStep{
			Config:      "data \"bowtie_site\" \"s\" {\n name = \"B\"\n}\n",
			ExpectError: regexp.MustCompile(`2 sites have the name "B"`),
		},
		resource.TestStep{
			Config:      "data \"bowtie_site\" \"s\" {\n name = \"missing\"\n}\n",
			ExpectError: regexp.MustCompile(`no site has the name "missing"`),
		},
		resource.TestStep{
			Config:      "data \"bowtie_device\" \"d\" {\n name = \"name-a\"\n id = \"a\"\n}\n",
			ExpectError: regexp.MustCompile("Invalid Attribute Combination"),
		},
		resource.TestStep{
			Config: `
data "bowtie_site" "a" { name = "A" }
data "bowtie_controller" "c" { public_address = "c1.example.com" }
data "bowtie_device" "name" { name = "name-a" }
data "bowtie_device" "serial" { serial = "serial-b" }
data "bowtie_devices" "clients" {}
data "bowtie_devices" "pending" { state = "pending" }
data "bowtie_devices" "all" { include_controllers = true }
data "bowtie_devices" "none" { device_os = "windows" }
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.bowtie_site.a", "id", "site-a"),
				resource.TestCheckResourceAttr("data.bowtie_controller.c", "id", "c1"),
				resource.TestCheckResourceAttr("data.bowtie_controller.c", "device_id", "device-c1"),
				resource.TestCheckResourceAttr("data.bowtie_device.name", "id", "a"),
				resource.TestCheckResourceAttr("data.bowtie_device.serial", "id", "b"),
				resource.TestCheckResourceAttr("data.bowtie_devices.clients", "ids.#", "2"),
				resource.TestCheckResourceAttr("data.bowtie_devices.pending", "ids.#", "1"),
				resource.TestCheckResourceAttr("data.bowtie_devices.pending", "devices.0.id", "b"),
				resource.TestCheckResourceAttr("data.bowtie_devices.all", "ids.#", "3"),
				resource.TestCheckResourceAttr("data.bowtie_devices.none", "ids.#", "0"),
			),
		},
	)
}
