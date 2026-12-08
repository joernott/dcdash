// SPDX-License-Identifier: GPL-3.0-or-later

package switches_test

import (
	"reflect"
	"testing"

	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/netbox/nbfake"
	"github.com/joernott/dcdash/internal/switches"
	"github.com/joernott/dcdash/internal/switches/aoscx/cxfake"
)

// newTopologyEnv creates sw1 (core) linked to sw2 (by its system MAC) and sw3 (by its host
// name), and sw4, which rejects dcdash's password. sw1 1/1/3 leads to a switch that dcdash
// doesn't know, 1/1/4 to a printer; sw2 1/1/2 to a VM host, 1/1/5 to a phone that sends no
// MAC address by LLDP.
func newTopologyEnv(t *testing.T) *apiEnv {
	t.Helper()
	core, acc1, acc2, other := cxfake.New("dcdash", "pw"), cxfake.New("dcdash", "pw"), cxfake.New("dcdash", "pw"), cxfake.New("dcdash", "pw")
	core.Hostname, core.SystemMAC = "core", "88:25:10:00:00:01"
	core.Neighbors = map[string][]cxfake.Neighbor{
		"1/1/1": {{ChassisID: "88:25:10:00:00:02", PortID: "1/1/9", Capabilities: "Bridge"}},
		"1/1/2": {{ChassisID: "aa:bb:cc:00:00:03", PortID: "1/1/10", Name: "ACC2.example.org", Capabilities: "Bridge"}},
		"1/1/3": {{ChassisID: "d4:e0:53:00:00:99", PortID: "1/1/29", Name: "foreign-sw", MgmtIP: "192.0.2.99", Capabilities: "Bridge, Router"}},
	}
	core.MACs = []cxfake.MAC{
		{VLAN: 10, MAC: "bc:24:11:00:00:01", Port: "1/1/1", From: "dynamic"},
		{VLAN: 20, MAC: "00:11:22:33:44:55", Port: "1/1/3", From: "dynamic"},
		{VLAN: 10, MAC: "00:11:22:33:44:66", Port: "1/1/4", From: "dynamic"},
	}
	core.ARP = []cxfake.ARP{{IP: "192.0.2.10", MAC: "bc:24:11:00:00:01", Interface: "vlan10", Port: "1/1/1"}}
	acc1.Hostname, acc1.SystemMAC = "acc1", "88:25:10:00:00:02"
	acc1.Neighbors = map[string][]cxfake.Neighbor{
		"1/1/9": {{ChassisID: "88:25:10:00:00:01", PortID: "1/1/1", Name: "core", Capabilities: "Bridge"}},
		"1/1/5": {{ChassisID: "phone-1", PortID: "port 1", Name: "ip-phone", MgmtIP: "192.0.2.50", Capabilities: "Telephone"}},
	}
	acc1.MACs = []cxfake.MAC{
		{VLAN: 10, MAC: "bc:24:11:00:00:01", Port: "1/1/2", From: "dynamic"},
		{VLAN: 20, MAC: "bc:24:11:00:00:01", Port: "1/1/2", From: "dynamic"},
		{VLAN: 1, MAC: "88:25:10:00:00:01", Port: "1/1/9", From: "dynamic"},
	}
	acc1.ARP = nil
	acc2.Hostname, acc2.SystemMAC = "acc2", "88:25:10:00:00:03"
	acc2.Neighbors, acc2.MACs, acc2.ARP = nil, nil, nil
	e := &apiEnv{sw1: core, sw2: acc1}
	e.start(t, config.Switches{fakeSwitch(t, "sw1", "pw", core), fakeSwitch(t, "sw2", "pw", acc1),
		fakeSwitch(t, "sw3", "pw", acc2), fakeSwitch(t, "sw4", "wrong", other)}, true)
	vm := e.nb.Seed(nbfake.VMs, nbfake.Object{"name": "app1"})
	ifc := e.nb.Seed(nbfake.Interfaces, nbfake.Object{"name": "eth0", "virtual_machine": vm})
	e.nb.Seed(nbfake.MACs, nbfake.Object{"mac_address": "BC:24:11:00:00:01", "assigned_object_type": "virtualization.vminterface",
		"assigned_object_id": ifc})
	e.nb.Seed(nbfake.IPs, nbfake.Object{"address": "192.0.2.11/24", "assigned_object_type": "virtualization.vminterface",
		"assigned_object_id": ifc})
	dev := e.nb.Seed(nbfake.Devices, nbfake.Object{"name": "printer"})
	dif := e.nb.Seed(nbfake.DevIfaces, nbfake.Object{"name": "eth0", "device": dev})
	e.nb.Seed(nbfake.MACs, nbfake.Object{"mac_address": "00:11:22:33:44:66", "assigned_object_type": "dcim.interface",
		"assigned_object_id": dif})
	e.nb.Seed(nbfake.IPs, nbfake.Object{"address": "192.0.2.66/24", "assigned_object_type": "dcim.interface",
		"assigned_object_id": dif})
	// An unassigned MAC address has no owner.
	e.nb.Seed(nbfake.MACs, nbfake.Object{"mac_address": "00:11:22:33:44:55"})
	return e
}

// devices returns the devices of a switch by port.
func devices(sw switches.TopologySwitch) map[string][]switches.TopologyDevice {
	out := map[string][]switches.TopologyDevice{}
	for _, p := range sw.Ports {
		out[p.Name] = p.Devices
	}
	return out
}

func TestTopology(t *testing.T) {
	e := newTopologyEnv(t)
	var top switches.Topology
	if st := e.get(t, "reader", "/api/v1/switches/topology", &top); st != 200 {
		t.Fatalf("status %d", st)
	}
	if top.Root != "sw1" || !top.NetBox || top.NetBoxError != "" || len(top.Switches) != 4 {
		t.Fatalf("topology: %+v", top)
	}
	wantLinks := []switches.TopologyLink{{A: "sw1", APort: "1/1/1", B: "sw2", BPort: "1/1/9"},
		{A: "sw1", APort: "1/1/2", B: "sw3", BPort: "1/1/10"}}
	if !reflect.DeepEqual(top.Links, wantLinks) {
		t.Errorf("links: %+v", top.Links)
	}
	sw1, sw2, sw3, sw4 := top.Switches[0], top.Switches[1], top.Switches[2], top.Switches[3]
	if sw1.Name != "sw1" || sw1.Hostname != "core" || sw1.Status != "ok" {
		t.Errorf("sw1: %+v", sw1)
	}
	if sw4.Name != "sw4" || sw4.Status != "unavailable" || sw4.Error == "" || len(sw4.Ports) != 0 {
		t.Errorf("sw4: %+v", sw4)
	}
	if len(sw3.Ports) != 0 {
		t.Errorf("sw3: %+v", sw3)
	}
	// sw1: no leaves on the ports to sw2 and sw3; the unknown switch and the devices behind it.
	d1 := devices(sw1)
	if len(d1) != 2 || len(sw1.Ports[0].Neighbors) != 1 || sw1.Ports[0].Neighbors[0].SystemName != "foreign-sw" {
		t.Fatalf("sw1 ports: %+v", sw1.Ports)
	}
	if p := d1["1/1/3"]; len(p) != 2 || p[0].MAC != "00:11:22:33:44:55" || p[0].NetBox != nil ||
		!reflect.DeepEqual(p[0].VLANs, []int{20}) ||
		p[1].MAC != "d4:e0:53:00:00:99" || p[1].LLDPName != "foreign-sw" || !reflect.DeepEqual(p[1].IPs, []string{"192.0.2.99"}) {
		t.Errorf("sw1 1/1/3: %+v", p)
	}
	if p := d1["1/1/4"]; len(p) != 1 || p[0].NetBox == nil || p[0].NetBox.Name != "printer" || p[0].NetBox.VM ||
		p[0].NetBox.Interface != "eth0" || !reflect.DeepEqual(p[0].IPs, []string{"192.0.2.66"}) {
		t.Errorf("sw1 1/1/4: %+v", p)
	}
	// sw2: one leaf for both VLANs, addresses from the ARP table of sw1 and from NetBox.
	d2 := devices(sw2)
	if p := d2["1/1/2"]; len(p) != 1 || !reflect.DeepEqual(p[0].VLANs, []int{10, 20}) ||
		!reflect.DeepEqual(p[0].IPs, []string{"192.0.2.10", "192.0.2.11"}) || p[0].NetBox == nil ||
		p[0].NetBox.Name != "app1" || !p[0].NetBox.VM {
		t.Errorf("sw2 1/1/2: %+v", p)
	}
	if p := d2["1/1/5"]; len(p) != 1 || p[0].MAC != "" || p[0].LLDPName != "ip-phone" ||
		!reflect.DeepEqual(p[0].IPs, []string{"192.0.2.50"}) {
		t.Errorf("sw2 1/1/5: %+v", p)
	}
	if _, ok := d2["1/1/9"]; ok {
		t.Errorf("sw2 uplink has leaves: %+v", d2)
	}
}

func TestTopologyPermissions(t *testing.T) {
	e := newTopologyEnv(t)
	// Without NetBox permission: no names.
	var top switches.Topology
	if st := e.get(t, "admin", "/api/v1/switches/topology", &top); st != 200 || top.NetBox || len(top.Switches) != 4 {
		t.Fatalf("admin: %d %+v", st, top)
	}
	// No addresses: an empty list, not null.
	if p := devices(top.Switches[0])["1/1/4"]; len(p) != 1 || p[0].NetBox != nil || p[0].IPs == nil || len(p[0].IPs) != 0 {
		t.Errorf("admin 1/1/4: %+v", p)
	}
	// Only sw1: sw2 and sw3 are unknown, so their ports show the devices behind them.
	top = switches.Topology{}
	if st := e.get(t, "viewer", "/api/v1/switches/topology", &top); st != 200 || len(top.Switches) != 1 ||
		len(top.Links) != 0 || top.Root != "sw1" {
		t.Fatalf("viewer: %d %+v", st, top)
	}
	if p := devices(top.Switches[0])["1/1/1"]; len(p) != 2 || p[0].MAC != "88:25:10:00:00:02" || p[1].MAC != "bc:24:11:00:00:01" {
		t.Errorf("viewer 1/1/1: %+v", p)
	}
	// Only some ports of sw1: the others have no leaves.
	top = switches.Topology{}
	if st := e.get(t, "ports", "/api/v1/switches/topology", &top); st != 200 || len(top.Switches) != 2 {
		t.Fatalf("ports: %d %+v", st, top)
	}
	if d := devices(top.Switches[0]); len(d) != 1 || len(d["1/1/3"]) != 2 {
		t.Errorf("ports sw1: %+v", d)
	}
	if st := e.get(t, "other", "/api/v1/switches/topology", &top); st != 200 || len(top.Switches) != 0 || top.Root != "" {
		t.Errorf("other: %d %+v", st, top)
	}
	if st := e.get(t, "nobody", "/api/v1/switches/topology", nil); st != 401 {
		t.Errorf("anonymous: %d", st)
	}
}
