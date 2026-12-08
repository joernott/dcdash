// SPDX-License-Identifier: GPL-3.0-or-later

package switches

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/switches/aoscx"
)

// The dependency tree of the switches (task 21.6). Switches are linked by their LLDP
// neighbors that are other known switches. The other devices are leaves below the port where
// the switch learned their MAC address; ports to known switches have no leaves, because the
// devices behind them are leaves of those switches.

// Topology is the response of GET /api/v1/switches/topology.
type Topology struct {
	// Root is the switch with the most links to other switches (the first one on a tie).
	Root     string           `json:"root"`
	Switches []TopologySwitch `json:"switches"`
	Links    []TopologyLink   `json:"links"`
	// NetBox: the names of the devices were looked up in NetBox; NetBoxError says why that
	// failed.
	NetBox      bool   `json:"netbox"`
	NetBoxError string `json:"netboxError,omitempty"`
}

// TopologySwitch is a switch of the tree: Status is "ok" or "unavailable" (Error says why).
type TopologySwitch struct {
	Name     string         `json:"name"`
	Hostname string         `json:"hostname,omitempty"`
	Status   string         `json:"status"`
	Error    string         `json:"error,omitempty"`
	Ports    []TopologyPort `json:"ports"`
}

// TopologyLink is a link between two switches. The ports are LAGs if the link is one; a port
// is "" if not known (the neighbor sends no port, or it is a port of a LAG that is unknown).
type TopologyLink struct {
	A     string `json:"a"`
	APort string `json:"aPort"`
	B     string `json:"b"`
	BPort string `json:"bPort"`
}

// TopologyPort is a port with devices that aren't known switches. Neighbors are its LLDP
// neighbors, for example a switch that dcdash doesn't manage.
type TopologyPort struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Neighbors   []aoscx.Neighbor `json:"neighbors"`
	Devices     []TopologyDevice `json:"devices"`
}

// TopologyDevice is a leaf: a MAC address learned on a port, or an LLDP neighbor.
type TopologyDevice struct {
	// MAC is "" for an LLDP neighbor whose chassis ID isn't a MAC address.
	MAC   string `json:"mac"`
	VLANs []int  `json:"vlans"`
	// IPs come from the ARP tables of the switches, the LLDP management address and NetBox.
	IPs []string `json:"ips"`
	// LLDPName is the system name the device sends by LLDP.
	LLDPName string `json:"lldpName,omitempty"`
	// NetBox is the object the MAC address is assigned to in NetBox.
	NetBox *netbox.MACOwner `json:"netbox,omitempty"`
}

// topoData is what the tree needs of a switch.
type topoData struct {
	name  string
	inv   aoscx.Inventory
	ports []aoscx.Port
	macs  []aoscx.MACEntry
	arp   []aoscx.ARPEntry
	err   error
}

func (s *Service) handleTopology(w http.ResponseWriter, r *http.Request) {
	subj := auth.SubjectFromContext(r.Context())
	if subj == nil {
		httpx.WriteError(w, http.StatusUnauthorized, "not_authenticated", "not logged in")
		return
	}
	var names []string
	for _, n := range s.order {
		if subj.Permissions.AllowsAny(Module, n, rbac.ActionRead) {
			names = append(names, n)
		}
	}
	data := s.topoData(r.Context(), names)
	canPort := func(sw, port string) bool {
		return subj.Can(rbac.P(Module, sw, PortResource(port), rbac.ActionRead))
	}
	out := s.buildTopology(data, canPort)
	if s.nb != nil && subj.Can(rbac.P(netbox.Module, s.nb.Name(), netbox.ResourceIPAM, rbac.ActionRead)) {
		s.topologyNames(r.Context(), &out)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// topoData reads the switches in parallel.
func (s *Service) topoData(ctx context.Context, names []string) []topoData {
	out := make([]topoData, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x := s.switches[n]
			d := topoData{name: n}
			defer func() { out[i] = d }()
			if d.inv, d.err = s.inventory(ctx, x, false); d.err != nil {
				return
			}
			if d.ports, d.err = x.backend.Ports(ctx); d.err != nil {
				return
			}
			if d.macs, d.err = x.backend.MACs(ctx); d.err != nil {
				return
			}
			// The ARP table only adds addresses: the tree works without it.
			var err error
			if d.arp, err = x.backend.ARP(ctx); err != nil {
				s.log.Warn().Err(err).Str("switch", n).Msg("ARP table not available")
			}
		}()
	}
	wg.Wait()
	return out
}

// shortName is a host name without domain, in lower case.
func shortName(n string) string {
	n, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(n)), ".")
	return n
}

// switchMatcher finds the known switch an LLDP neighbor is.
type switchMatcher struct {
	byMAC, byName, byHost map[string]string
}

func (s *Service) matcher(data []topoData) switchMatcher {
	m := switchMatcher{byMAC: map[string]string{}, byName: map[string]string{}, byHost: map[string]string{}}
	for _, d := range data {
		if d.inv.SystemMAC != "" {
			m.byMAC[d.inv.SystemMAC] = d.name
		}
		m.byName[shortName(d.name)] = d.name
		if d.inv.Hostname != "" {
			m.byName[shortName(d.inv.Hostname)] = d.name
		}
		if u, err := url.Parse(s.switches[d.name].url); err == nil && u.Hostname() != "" {
			m.byHost[strings.ToLower(u.Hostname())] = d.name
		}
	}
	return m
}

// match returns the known switch the neighbor is, "" if none.
func (m switchMatcher) match(n aoscx.Neighbor) string {
	if sw := m.byMAC[strings.ToLower(n.ChassisID)]; sw != "" {
		return sw
	}
	if n.SystemName != "" {
		if sw := m.byName[shortName(n.SystemName)]; sw != "" {
			return sw
		}
	}
	if n.MgmtAddress != "" {
		return m.byHost[strings.ToLower(n.MgmtAddress)]
	}
	return ""
}

// lagOf maps the ports of a switch to their LAG, or to themselves.
func lagOf(ports []aoscx.Port) map[string]string {
	out := map[string]string{}
	for _, p := range ports {
		out[p.Name] = p.Name
		if p.LAG != "" {
			out[p.Name] = p.LAG
		}
	}
	return out
}

// buildTopology builds the tree from the data of the switches. canPort says whether the
// user may read a port; the devices of other ports are left out.
func (s *Service) buildTopology(data []topoData, canPort func(sw, port string) bool) Topology {
	out := Topology{Switches: []TopologySwitch{}, Links: []TopologyLink{}}
	m := s.matcher(data)
	lags := map[string]map[string]string{}
	for _, d := range data {
		lags[d.name] = lagOf(d.ports)
	}
	// IP addresses by MAC address, from all ARP tables.
	ips := map[string][]string{}
	for _, d := range data {
		for _, a := range d.arp {
			ips[a.MAC] = append(ips[a.MAC], a.IP)
		}
	}
	linkSeen := map[TopologyLink]bool{}
	for _, d := range data {
		ts := TopologySwitch{Name: d.name, Hostname: d.inv.Hostname, Status: "ok", Ports: []TopologyPort{}}
		if d.err != nil {
			ts.Status, ts.Error = "unavailable", errorText(d.err)
			out.Switches = append(out.Switches, ts)
			continue
		}
		// Ports (LAGs for their members) to known switches, and the other ports by name.
		toSwitch := map[string]bool{}
		ports := map[string]*TopologyPort{}
		port := func(name string) *TopologyPort {
			if ports[name] == nil {
				ports[name] = &TopologyPort{Name: name, Neighbors: []aoscx.Neighbor{}, Devices: []TopologyDevice{}}
			}
			return ports[name]
		}
		for _, p := range d.ports {
			pn := lags[d.name][p.Name]
			for _, n := range p.Neighbors {
				peer := m.match(n)
				if peer == "" || peer == d.name {
					if canPort(d.name, pn) {
						port(pn).Neighbors = append(port(pn).Neighbors, n)
					}
					continue
				}
				toSwitch[pn] = true
				peerPort := n.PortID
				if l, ok := lags[peer][peerPort]; ok {
					peerPort = l
				} else if len(lags[peer]) > 0 {
					// The neighbor sends something that isn't a port name (a MAC address).
					peerPort = ""
				}
				l := TopologyLink{A: d.name, APort: pn, B: peer, BPort: peerPort}
				if d.name > peer {
					l = TopologyLink{A: peer, APort: peerPort, B: d.name, BPort: pn}
				}
				if !linkSeen[l] {
					linkSeen[l] = true
					out.Links = append(out.Links, l)
				}
			}
		}
		descr := map[string]string{}
		for _, p := range d.ports {
			descr[p.Name] = p.Description
		}
		// Devices by port and MAC address.
		devs := map[string]map[string]*TopologyDevice{}
		dev := func(port, mac string) *TopologyDevice {
			if devs[port] == nil {
				devs[port] = map[string]*TopologyDevice{}
			}
			if devs[port][mac] == nil {
				devs[port][mac] = &TopologyDevice{MAC: mac, VLANs: []int{}, IPs: append([]string{}, ips[mac]...)}
			}
			return devs[port][mac]
		}
		for _, e := range d.macs {
			pn := e.Port
			if l, ok := lags[d.name][pn]; ok {
				pn = l
			}
			if toSwitch[pn] || !canPort(d.name, pn) {
				continue
			}
			port(pn)
			x := dev(pn, e.MAC)
			if !slices.Contains(x.VLANs, e.VLAN) {
				x.VLANs = append(x.VLANs, e.VLAN)
			}
		}
		// LLDP neighbors are devices too: the one with their MAC address, or their own.
		for pn, p := range ports {
			for _, n := range p.Neighbors {
				var x *TopologyDevice
				if mac := strings.ToLower(n.ChassisID); isMAC(mac) {
					x = dev(pn, mac)
				} else {
					// One leaf per neighbor without a MAC address.
					x = dev(pn, "lldp:"+n.ChassisID+","+n.PortID)
					x.MAC = ""
				}
				x.LLDPName = n.SystemName
				if n.MgmtAddress != "" && !slices.Contains(x.IPs, n.MgmtAddress) {
					x.IPs = append(x.IPs, n.MgmtAddress)
				}
			}
		}
		for pn, p := range ports {
			p.Description = descr[pn]
			for _, x := range devs[pn] {
				sort.Ints(x.VLANs)
				x.IPs = sortIPs(x.IPs)
				p.Devices = append(p.Devices, *x)
			}
			sort.Slice(p.Devices, func(i, j int) bool { return p.Devices[i].MAC < p.Devices[j].MAC })
			ts.Ports = append(ts.Ports, *p)
		}
		sort.Slice(ts.Ports, func(i, j int) bool { return aoscx.LessPort(ts.Ports[i].Name, ts.Ports[j].Name) })
		out.Switches = append(out.Switches, ts)
	}
	sort.Slice(out.Links, func(i, j int) bool {
		a, b := out.Links[i], out.Links[j]
		if a.A != b.A {
			return a.A < b.A
		}
		if a.B != b.B {
			return a.B < b.B
		}
		return aoscx.LessPort(a.APort, b.APort)
	})
	out.Root = root(out)
	return out
}

// root returns the switch with the most links to other switches, the first one on a tie.
func root(t Topology) string {
	degree := map[string]int{}
	for _, l := range t.Links {
		degree[l.A]++
		degree[l.B]++
	}
	best := ""
	for _, sw := range t.Switches {
		if best == "" || degree[sw.Name] > degree[best] {
			best = sw.Name
		}
	}
	return best
}

// isMAC reports whether s is a MAC address like 00:11:22:33:44:55.
func isMAC(s string) bool {
	_, err := net.ParseMAC(s)
	return err == nil && len(s) == len("00:11:22:33:44:55") && strings.Count(s, ":") == 5
}

// sortIPs sorts addresses (IPv4 before IPv6, numerically) and removes duplicates.
func sortIPs(ips []string) []string {
	slices.SortFunc(ips, func(a, b string) int {
		pa, ea := netip.ParseAddr(a)
		pb, eb := netip.ParseAddr(b)
		if ea != nil || eb != nil {
			return strings.Compare(a, b)
		}
		return pa.Compare(pb)
	})
	return slices.Compact(ips)
}

// topologyNames adds the NetBox owners of the MAC addresses and their addresses.
func (s *Service) topologyNames(ctx context.Context, t *Topology) {
	var macs []string
	for _, sw := range t.Switches {
		for _, p := range sw.Ports {
			for _, d := range p.Devices {
				if d.MAC != "" {
					macs = append(macs, d.MAC)
				}
			}
		}
	}
	sort.Strings(macs)
	macs = slices.Compact(macs)
	owners, err := s.nb.MACOwners(ctx, macs)
	if err != nil {
		s.log.Warn().Err(err).Msg("NetBox names of the switch tree not available")
		t.NetBoxError = strings.TrimPrefix(err.Error(), "NetBox: ")
		return
	}
	t.NetBox = true
	for i := range t.Switches {
		for j := range t.Switches[i].Ports {
			devs := t.Switches[i].Ports[j].Devices
			for k := range devs {
				o, ok := owners[devs[k].MAC]
				if !ok {
					continue
				}
				devs[k].NetBox = &o
				devs[k].IPs = append(devs[k].IPs, o.IPs...)
				devs[k].IPs = sortIPs(devs[k].IPs)
			}
		}
	}
}
