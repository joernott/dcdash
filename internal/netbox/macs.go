// SPDX-License-Identifier: GPL-3.0-or-later

package netbox

import (
	"context"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// MAC address owners for the dependency tree of the switches (task 21.6).

// macChunk is the number of MAC addresses or interfaces per NetBox request: they are sent as
// repeated query parameters, so the URL stays short enough.
const macChunk = 50

// Interface types of assigned objects.
const (
	typeDeviceInterface = "dcim.interface"
	typeVMInterface     = "virtualization.vminterface"
)

// MACOwner is the NetBox object a MAC address is assigned to.
type MACOwner struct {
	// Name is the device or virtual machine, Interface its interface.
	Name      string `json:"name"`
	Interface string `json:"interface,omitempty"`
	// VM: Name is a virtual machine, otherwise a device.
	VM bool `json:"vm"`
	// IPs are the addresses assigned to the interface, without prefix length.
	IPs []string `json:"ips"`
}

// MACOwners returns the owners of the given MAC addresses (lower case, with colons) by MAC
// address. MAC addresses that NetBox doesn't know, or that aren't assigned, are missing.
func (s *Service) MACOwners(ctx context.Context, macs []string) (map[string]MACOwner, error) {
	out := map[string]MACOwner{}
	// Assigned interfaces by "<type>:<id>", for the addresses.
	byIfc := map[string][]string{}
	for chunk := range slices.Chunk(macs, macChunk) {
		l, err := s.client.MACAddresses(ctx, url.Values{"mac_address": chunk})
		if err != nil {
			return nil, err
		}
		for _, m := range l {
			o := m.AssignedObject
			if o == nil || m.AssignedObjectID == nil {
				continue
			}
			owner := MACOwner{Interface: o.Name, IPs: []string{}}
			switch {
			case m.AssignedObjectType == typeVMInterface && o.VirtualMachine != nil:
				owner.Name, owner.VM = o.VirtualMachine.Name, true
			case m.AssignedObjectType == typeDeviceInterface && o.Device != nil:
				owner.Name = o.Device.Name
			default:
				continue
			}
			mac := strings.ToLower(m.MACAddress)
			out[mac] = owner
			key := m.AssignedObjectType + ":" + strconv.FormatInt(*m.AssignedObjectID, 10)
			byIfc[key] = append(byIfc[key], mac)
		}
	}
	if err := s.ownerAddresses(ctx, out, byIfc); err != nil {
		return nil, err
	}
	return out, nil
}

// ownerAddresses adds the IP addresses of the assigned interfaces to the owners.
func (s *Service) ownerAddresses(ctx context.Context, owners map[string]MACOwner, byIfc map[string][]string) error {
	for typ, filter := range map[string]string{typeDeviceInterface: "interface_id", typeVMInterface: "vminterface_id"} {
		var ids []string
		for key := range byIfc {
			if t, id, _ := strings.Cut(key, ":"); t == typ {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		for chunk := range slices.Chunk(ids, macChunk) {
			l, err := s.client.IPAddresses(ctx, url.Values{filter: chunk})
			if err != nil {
				return err
			}
			for _, ip := range l {
				if ip.AssignedObjectType != typ || ip.AssignedObjectID == nil {
					continue
				}
				addr, _, _ := strings.Cut(ip.Address, "/")
				for _, mac := range byIfc[typ+":"+strconv.FormatInt(*ip.AssignedObjectID, 10)] {
					o := owners[mac]
					o.IPs = append(o.IPs, addr)
					owners[mac] = o
				}
			}
		}
	}
	for mac, o := range owners {
		sort.Strings(o.IPs)
		owners[mac] = o
	}
	return nil
}
