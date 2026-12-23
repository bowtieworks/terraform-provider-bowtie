package resources_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bowtieworks/terraform-provider-bowtie/internal/bowtie/client"
)

type object = map[string]any

// fakeController serves the parts of the API that need devices or a second
// Controller, which the acceptance test container has none of.
type fakeController struct {
	sync.Mutex
	*httptest.Server
	t           *testing.T
	devices     map[string]object
	groups      map[string]map[string]bool
	controllers map[string]object
	waiting     map[string]object
	// decisions lists every state change that was requested, in order.
	decisions []string
}

func newFakeController(t *testing.T) *fakeController {
	t.Helper()
	f := &fakeController{
		t:           t,
		devices:     map[string]object{},
		groups:      map[string]map[string]bool{},
		controllers: map[string]object{},
		waiting:     map[string]object{},
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeController) config(body string) string {
	return fmt.Sprintf("provider \"bowtie\" {\n host = %q\n username = \"owner@example.com\"\n password = \"unused\"\n}\n%s", f.URL, body)
}

func (f *fakeController) addDevice(id, state string) {
	f.Lock()
	defer f.Unlock()
	f.devices[id] = object{"id": id, "name": "name-" + id, "serial": "serial-" + id, "public_key": "key-" + id, "state": state, "device_os": "linux", "device_type": "server"}
}

func (f *fakeController) addController(id string) {
	f.Lock()
	defer f.Unlock()
	f.join(id, "device-"+id)
}

func (f *fakeController) join(id, device string) {
	f.devices[device] = object{"id": device, "public_key": "key-" + device, "state": "accepted", "device_os": "bowtie_controller", "controller_id": id}
	f.controllers[id] = object{
		"id": id, "site_id": "site", "public_address": id + ".example.com", "https_endpoint": "https://" + id + ".example.com",
		"wireguard_port": 443, "persistent_keepalive": 25, "public_key": "key-" + device, "device_id": device,
		"version_strategy": object{"type": "manual"}, "wireguard_strategy": object{"type": "static"},
		"dns_upstream_choice_strategy": "fixed", "dns_fallback_servers": []any{"192.0.2.53"}, "dns_additional_addresses": []any{}, "dns_listen_all": false,
		"a_future_setting": "kept",
	}
}

func (f *fakeController) ask(id string) {
	f.Lock()
	defer f.Unlock()
	device := "device-" + id
	f.waiting[device] = object{"controller_id": id, "device_id": device, "site_id": "site", "public_address": id + ".example.com", "public_key_fingerprint": fingerprint("key-" + device)}
}

func (f *fakeController) deviceState(id string) any {
	f.Lock()
	defer f.Unlock()
	return f.devices[id]["state"]
}

func (f *fakeController) members(group string) string {
	f.Lock()
	defer f.Unlock()
	return strings.Join(f.memberList(group), ",")
}

func (f *fakeController) memberList(group string) []string {
	members := []string{}
	for id := range f.groups[group] {
		members = append(members, id)
	}
	sort.Strings(members)
	return members
}

func fingerprint(key string) string {
	return client.Device{PublicKey: key}.KeyFingerprint()
}

func (f *fakeController) serve(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()

	reply := func(status int, body any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	path := strings.TrimPrefix(r.URL.Path, "/-net/api/v0")
	last := path[strings.LastIndex(path, "/")+1:]

	switch {
	case path == "/user/login":
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "test", Path: "/", Expires: time.Now().Add(time.Hour)})
		reply(http.StatusOK, object{})
	case path == "/organization":
		reply(http.StatusOK, object{"id": "org", "sites": []object{{"id": "site-a", "name": "A"}, {"id": "site-b", "name": "B"}, {"id": "site-c", "name": "B"}}})
	case path == "/device":
		reply(http.StatusOK, object{"devices": f.devices})
	case path == "/device/state":
		f.changeState(r, reply)
	case path == "/device_group/adddevices", path == "/device_group/removedevices":
		var change struct {
			Group   string   `json:"group_id"`
			Devices []string `json:"device_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&change)
		for _, id := range change.Devices {
			if _, exists := f.devices[id]; !exists || f.groups[change.Group] == nil {
				reply(http.StatusNotFound, object{})
				return
			}
			if strings.HasSuffix(path, "/adddevices") {
				f.groups[change.Group][id] = true
			} else {
				delete(f.groups[change.Group], id)
			}
		}
		reply(http.StatusOK, object{})
	case strings.HasPrefix(path, "/device_group/") && last == "list":
		group := strings.Split(path, "/")[2]
		if f.groups[group] == nil {
			reply(http.StatusNotFound, object{})
			return
		}
		reply(http.StatusOK, object{"devices": f.memberList(group)})
	case path == "/organization/controller/enrollment":
		waiting := []object{}
		for _, request := range f.waiting {
			waiting = append(waiting, request)
		}
		reply(http.StatusOK, object{"enrollments": waiting})
	case path == "/organization/controller" && r.Method == http.MethodGet:
		all := []object{}
		for _, controller := range f.controllers {
			all = append(all, controller)
		}
		reply(http.StatusOK, object{"controllers": all})
	case path == "/organization/controller":
		posted := object{}
		_ = json.NewDecoder(r.Body).Decode(&posted)
		controller := f.controllers[fmt.Sprint(posted["id"])]
		for _, resets := range []string{"dns_upstream_choice_strategy", "dns_fallback_servers", "dns_additional_addresses", "dns_listen_all", "a_future_setting"} {
			delete(controller, resets)
		}
		for name, value := range posted {
			controller[name] = value
		}
		reply(http.StatusOK, controller)
	case strings.HasPrefix(path, "/organization/controller/"):
		controller, exists := f.controllers[last]
		if !exists {
			reply(http.StatusNotFound, object{})
			return
		}
		if r.Method == http.MethodDelete {
			delete(f.controllers, last)
			delete(f.devices, fmt.Sprint(controller["device_id"]))
		}
		reply(http.StatusOK, controller)
	default:
		f.t.Errorf("unexpected request: %s %s", r.Method, path)
		reply(http.StatusNotImplemented, object{})
	}
}

func (f *fakeController) changeState(r *http.Request, reply func(int, any)) {
	var change struct {
		Devices []struct {
			ID          string `json:"id"`
			State       string `json:"state"`
			Fingerprint string `json:"public_key_fingerprint"`
		} `json:"devices"`
	}
	_ = json.NewDecoder(r.Body).Decode(&change)
	changed := []object{}
	for _, wanted := range change.Devices {
		f.decisions = append(f.decisions, wanted.ID+" "+wanted.State)
		if request, waiting := f.waiting[wanted.ID]; waiting {
			if wanted.Fingerprint != request["public_key_fingerprint"] {
				reply(http.StatusUnprocessableEntity, object{})
				return
			}
			delete(f.waiting, wanted.ID)
			if wanted.State == "accepted" {
				id := fmt.Sprint(request["controller_id"])
				f.join(id, wanted.ID)
				f.controllers[id]["site_id"] = "00000000-0000-0000-0000-000000000000"
			}
		} else if device, exists := f.devices[wanted.ID]; exists {
			device["state"] = wanted.State
		} else {
			continue
		}
		changed = append(changed, object{"id": wanted.ID, "state": wanted.State})
	}
	reply(http.StatusOK, object{"devices": changed})
}
