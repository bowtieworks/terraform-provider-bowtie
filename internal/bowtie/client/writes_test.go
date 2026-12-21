package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"sync"
	"testing"
)

// capture answers every request with reply and records the last JSON body.
func capture(t *testing.T, reply string) (*Client, *map[string]any) {
	t.Helper()
	body := map[string]any{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(ts.Close)
	return newTestClient(t, ts), &body
}

func TestGroupMembershipSendsEmailsAsEmails(t *testing.T) {
	c, body := capture(t, `{}`)
	if err := c.SetGroupMembership("g", []string{"id-1", "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	want := []any{map[string]any{"id": "id-1"}, map[string]any{"email": "a@example.com"}}
	if !reflect.DeepEqual((*body)["users"], want) {
		t.Errorf("users = %v, want %v", (*body)["users"], want)
	}
}

func TestControllerUpdateKeepsEveryField(t *testing.T) {
	const reported = `{
		"id": "c", "site_id": "s", "public_address": "a", "wireguard_port": 1, "public_key": "k",
		"https_endpoint": "h", "persistent_keepalive": 25, "version_strategy": {"type": "manual"},
		"wireguard_strategy": {"type": "static"}, "can_use_idp": true,
		"dns_upstream_choice_strategy": "fixed", "dns_fallback_servers": ["192.0.2.1"],
		"dns_additional_addresses": [], "dns_listen_all": false,
		"a_future_setting": {"nested": [1, 2]}
	}`
	c, body := capture(t, reported)
	settings, err := c.GetController("c")
	if err != nil {
		t.Fatal(err)
	}
	settings.PersistentKeepalive = 30
	if _, err := c.UpdateController(settings); err != nil {
		t.Fatal(err)
	}

	want := map[string]any{}
	if err := json.Unmarshal([]byte(reported), &want); err != nil {
		t.Fatal(err)
	}
	want["persistent_keepalive"] = float64(30)
	for name, value := range want {
		if !reflect.DeepEqual((*body)[name], value) {
			t.Errorf("%s = %v, want %v", name, (*body)[name], value)
		}
	}
}

func TestControllerUpdateOmitsUnreportedDNSSettings(t *testing.T) {
	c, body := capture(t, `{"id": "c"}`)
	settings, err := c.GetController("c")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateController(settings); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dns_upstream_choice_strategy", "dns_fallback_servers", "dns_additional_addresses", "dns_listen_all"} {
		if _, sent := (*body)[name]; sent {
			t.Errorf("%s was sent to a Controller that does not report it", name)
		}
	}
}

func TestDNSSiteListKeepsOrClears(t *testing.T) {
	c, body := capture(t, `{}`)
	if _, err := c.UpsertDNS(DNS{ID: "d"}); err != nil {
		t.Fatal(err)
	}
	if got := (*body)["include_only_sites"]; got != nil {
		t.Errorf("a nil site list must be null, so that the Controller keeps its own, got %v", got)
	}
	if _, err := c.UpsertDNS(DNS{ID: "d", IncludeOnlySites: []string{}}); err != nil {
		t.Fatal(err)
	}
	if got := (*body)["include_only_sites"]; got == nil {
		t.Errorf("an empty site list must be sent to clear the limit, got %v", got)
	}
}

func TestSetDeviceStateReportsUnknownDevices(t *testing.T) {
	c, body := capture(t, `{"devices": []}`)
	if err := c.SetDeviceState("d", "accepted", "f"); !IsNotFound(err) {
		t.Errorf("expected not found, got %v", err)
	}
	want := map[string]any{"devices": []any{map[string]any{"id": "d", "state": "accepted", "public_key_fingerprint": "f"}}}
	if !reflect.DeepEqual(*body, want) {
		t.Errorf("sent %v, want %v", *body, want)
	}
}

func TestDeviceGroupChangesAreBatched(t *testing.T) {
	var sizes []int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var change deviceGroupMembers
		_ = json.NewDecoder(r.Body).Decode(&change)
		sizes = append(sizes, len(change.Devices))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()
	c := newTestClient(t, ts)

	devices := make([]string, deviceGroupBatch*2+1)
	if err := c.AddDevicesToGroup("g", devices); err != nil {
		t.Fatal(err)
	}
	if want := []int{deviceGroupBatch, deviceGroupBatch, 1}; !reflect.DeepEqual(sizes, want) {
		t.Errorf("batches = %v, want %v", sizes, want)
	}

	sizes = nil
	if err := c.RemoveDevicesFromGroup("g", nil); err != nil || sizes != nil {
		t.Errorf("no change must send no request: %v %v", sizes, err)
	}
}

func TestParallelPolicyCreatesGetDistinctOrders(t *testing.T) {
	var mu sync.Mutex
	four := int64(4)
	policies := map[string]BowtiePolicy{"existing": {
		ID: "existing", Order: &four, Source: BowtiePolicySource{Predicate: BowtiePredicate{Always: true}},
	}}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"policies": policies})
			return
		}
		var policy BowtiePolicy
		if err := json.NewDecoder(r.Body).Decode(&policy); err != nil {
			t.Error(err)
		}
		policies[policy.ID] = policy
		_ = json.NewEncoder(w).Encode(policy)
	}))
	defer ts.Close()
	c := newTestClient(t, ts)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := c.CreatePolicy(BowtiePolicy{
				ID: fmt.Sprint(i), Source: BowtiePolicySource{Predicate: BowtiePredicate{Always: true}},
			})
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()

	orders := []int{}
	for _, policy := range policies {
		orders = append(orders, int(*policy.Order))
	}
	sort.Ints(orders)
	for i, order := range orders {
		if order != 4+i {
			t.Fatalf("orders = %v, want 4 to 24 without repeats", orders)
		}
	}
}
