// SPDX-License-Identifier: GPL-3.0-or-later

package dhcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/dhcp/kea"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/rbac"
)

// ReservationView is a reservation in API responses.
type ReservationView struct {
	// ID identifies the reservation: subnet and identifier.
	ID string `json:"id"`
	// Version changes with every change of the reservation (optimistic
	// locking).
	Version        string   `json:"version"`
	SubnetID       uint32   `json:"subnetId"`
	Subnet         string   `json:"subnet"`
	IdentifierType string   `json:"identifierType"`
	Identifier     string   `json:"identifier"`
	IPAddresses    []string `json:"ipAddresses"`
	Prefixes       []string `json:"prefixes,omitempty"`
	Hostname       string   `json:"hostname,omitempty"`
	ClientClasses  []string `json:"clientClasses,omitempty"`
	// Options is the number of option values; dcdash shows but does not edit them.
	Options int `json:"options,omitempty"`
	// NextServer and BootFileName are the boot fields of a DHCPv4 reservation (task 29.4):
	// Kea's next-server and boot-file-name, e.g. for PXE.
	NextServer   string `json:"nextServer,omitempty"`
	BootFileName string `json:"bootFileName,omitempty"`
	// BootFileOption is the value of option 67 (boot-file-name) of a DHCPv4 reservation
	// (task 30.1): UEFI HTTP boot takes the boot URL from it, the Debian installer doesn't.
	BootFileOption string `json:"bootFileOption,omitempty"`
	// Source is "config" (configuration file, read-only) or "database".
	Source   string `json:"source"`
	ReadOnly bool   `json:"readOnly"`
	// NetBox is the result of the write-back to NetBox after a change;
	// missing if changes aren't written to NetBox.
	NetBox *netbox.Result `json:"netbox,omitempty"`
}

// ReservationList is the response of GET .../reservations.
type ReservationList struct {
	Reservations []ReservationView `json:"reservations"`
}

// ReservationRequest is the body of POST and PUT .../reservations. For PUT,
// subnet and identifier come from the ID and must not change.
type ReservationRequest struct {
	SubnetID       uint32   `json:"subnetId"`
	IdentifierType string   `json:"identifierType"`
	Identifier     string   `json:"identifier"`
	IPAddresses    []string `json:"ipAddresses"`
	Prefixes       []string `json:"prefixes,omitempty"`
	Hostname       string   `json:"hostname,omitempty"`
	Version        string   `json:"version,omitempty"`
	// NextServer and BootFileName set the boot fields of a DHCPv4 reservation (task 29.4);
	// missing keeps them, empty removes them.
	NextServer   *string `json:"nextServer,omitempty"`
	BootFileName *string `json:"bootFileName,omitempty"`
	// BootFileOption sets option 67 (boot-file-name, always sent) of a DHCPv4 reservation
	// (task 30.1); missing keeps it, empty removes it.
	BootFileOption *string `json:"bootFileOption,omitempty"`
	// Projects of the reserved addresses in NetBox (task 12.8.3); missing
	// keeps them.
	Projects *[]string `json:"projects,omitempty"`
}

// reservationID encodes subnet and identifier.
func reservationID(subnetID uint32, typ, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(subnetID), 10) + "|" + typ + "|" + id))
}

func parseReservationID(s string) (subnetID uint32, typ, id string, err error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return 0, "", "", errors.New("invalid reservation ID")
	}
	parts := strings.SplitN(string(b), "|", 3)
	if len(parts) != 3 {
		return 0, "", "", errors.New("invalid reservation ID")
	}
	n, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return 0, "", "", errors.New("invalid reservation ID")
	}
	return uint32(n), parts[1], parts[2], nil
}

// reservationVersion is a hash of the reservation as Kea returns it.
func reservationVersion(res kea.Reservation) string {
	b, _ := json.Marshal(res)
	sum := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(sum[:12])
}

func (q request) reservationView(res kea.Reservation) ReservationView {
	typ, id := res.Identifier()
	ips := res.IPAddresses
	if res.IPAddress != "" && res.IPAddress != "0.0.0.0" {
		ips = append([]string{res.IPAddress}, ips...)
	}
	if ips == nil {
		ips = []string{}
	}
	return ReservationView{
		ID: reservationID(res.SubnetID, typ, id), Version: reservationVersion(res),
		SubnetID: res.SubnetID, Subnet: subnetName(q.subnets, res.SubnetID),
		IdentifierType: typ, Identifier: id, IPAddresses: ips, Prefixes: res.Prefixes, Hostname: res.Hostname,
		ClientClasses: res.ClientClasses, Options: len(res.Options), Source: res.Source,
		NextServer: bootServer(res.NextServer), BootFileName: res.BootFileName, BootFileOption: bootFileOption(res.Options),
		ReadOnly: res.Source != kea.SourceDatabase || !q.info.Capabilities.ReservationWrite || !q.can(res.SubnetID, rbac.ActionWrite),
	}
}

func (s *Service) handleReservations(w http.ResponseWriter, r *http.Request) {
	q, ok := s.server(w, r, rbac.ActionRead)
	if !ok {
		return
	}
	if !q.info.Capabilities.Reservations {
		unsupported(w, "the DHCP server does not offer reservations (host_cmds hook)")
		return
	}
	subnet := int64(-1)
	if v := r.URL.Query().Get("subnet"); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid subnet ID")
			return
		}
		if !q.check(w, r, uint32(n), rbac.ActionRead) {
			return
		}
		subnet = int64(n)
	}
	list, err := q.srv.backend.Reservations(r.Context(), subnet)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := ReservationList{Reservations: []ReservationView{}}
	for _, res := range list {
		if q.can(res.SubnetID, rbac.ActionRead) {
			out.Reservations = append(out.Reservations, q.reservationView(res))
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

var (
	hexBytes = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2})*$`)
	hostname = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
)

// normalizeHex accepts hex bytes separated by ':' or '-', or not separated,
// and returns lower-case colon-separated hex.
func normalizeHex(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", ":")
	if !strings.Contains(s, ":") && len(s)%2 == 0 {
		if _, err := hex.DecodeString(s); err == nil {
			var parts []string
			for i := 0; i < len(s); i += 2 {
				parts = append(parts, s[i:i+2])
			}
			s = strings.Join(parts, ":")
		}
	}
	return s, hexBytes.MatchString(s)
}

// validationError is a 400 with a message for the user.
type validationError struct{ msg string }

func (e *validationError) Error() string { return e.msg }

func invalid(format string, args ...any) error { return &validationError{fmt.Sprintf(format, args...)} }

// reservation checks a request and builds the Kea reservation.
func (q request) reservation(req ReservationRequest) (kea.Reservation, error) {
	family := q.srv.backend.Family()
	res := kea.Reservation{SubnetID: req.SubnetID}
	prefix, known := resource(q.subnets, req.SubnetID)
	if !known {
		return res, invalid("unknown subnet %d", req.SubnetID)
	}
	var pfx netip.Prefix
	if req.SubnetID != 0 {
		p, err := netip.ParsePrefix(prefix)
		if err != nil {
			return res, invalid("subnet %d has no valid prefix", req.SubnetID)
		}
		pfx = p
	}

	id, ok := normalizeHex(req.Identifier)
	switch {
	case !ok:
		return res, invalid("the identifier must be hex bytes, e.g. aa:bb:cc:dd:ee:ff")
	case req.IdentifierType == "hw-address":
		mac, err := hwAddr(id)
		if err != nil {
			return res, err
		}
		res.HWAddress = mac
	case req.IdentifierType == "client-id" && family == "v4":
		res.ClientID = id
	case req.IdentifierType == "duid" && family == "v6":
		res.DUID = id
	default:
		return res, invalid("identifier type %q is not supported for DHCP%s", req.IdentifierType, strings.TrimPrefix(family, "v"))
	}

	for _, s := range req.IPAddresses {
		ip, err := netip.ParseAddr(strings.TrimSpace(s))
		switch {
		case err != nil:
			return res, invalid("%q is not an IP address", s)
		case family == "v4" && !ip.Is4(), family == "v6" && (!ip.Is6() || ip.Is4In6()):
			return res, invalid("%s is not an IPv%s address", s, strings.TrimPrefix(family, "v"))
		case pfx.IsValid() && !pfx.Contains(ip):
			return res, invalid("%s is not in subnet %s", ip, prefix)
		}
		if family == "v4" {
			res.IPAddress = ip.String()
		} else {
			res.IPAddresses = append(res.IPAddresses, ip.String())
		}
	}
	if family == "v4" && len(req.IPAddresses) > 1 {
		return res, invalid("a DHCPv4 reservation has at most one address")
	}
	for _, s := range req.Prefixes {
		p, err := netip.ParsePrefix(strings.TrimSpace(s))
		if family != "v6" || err != nil || !p.Addr().Is6() || p.Masked() != p {
			return res, invalid("%q is not an IPv6 prefix", s)
		}
		res.Prefixes = append(res.Prefixes, p.String())
	}
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Hostname), "."))
	if h != "" && (len(h) > 253 || !hostname.MatchString(h)) {
		return res, invalid("%q is not a valid host name", req.Hostname)
	}
	res.Hostname = h
	if res.IPAddress == "" && len(res.IPAddresses) == 0 && len(res.Prefixes) == 0 && h == "" {
		return res, invalid("give an address, a prefix or a host name")
	}
	if err := setBootFields(&res, family, req.NextServer, req.BootFileName); err != nil {
		return res, err
	}
	if req.BootFileOption != nil {
		f, err := checkBootFile(family, *req.BootFileOption, maxBootFileOption, "boot file option")
		if err != nil {
			return res, err
		}
		if f != "" {
			res.Options = []kea.Option{bootFileOptionData(f)}
		}
	}
	return res, nil
}

// maxBootFileOption is the most an option value can hold.
const maxBootFileOption = 255

// checkBootFile checks a boot file name or URL of at most maxLen characters.
func checkBootFile(family, value string, maxLen int, what string) (string, error) {
	f := strings.TrimSpace(value)
	if f == "" {
		return "", nil
	}
	if family != "v4" {
		return "", invalid("the %s exists only in DHCPv4", what)
	}
	if len(f) > maxLen {
		return "", invalid("the %s has more than %d characters", what, maxLen)
	}
	for _, c := range f {
		if c <= ' ' || c > '~' {
			return "", invalid("the %s may only contain printable ASCII characters without spaces", what)
		}
	}
	return f, nil
}

// isBootFileOption reports whether o is option 67 of DHCPv4.
func isBootFileOption(o kea.Option) bool {
	return (o.Code == 67 || o.Name == "boot-file-name") && (o.Space == "" || o.Space == "dhcp4")
}

// bootFileOption returns the value of option 67 in opts, or "".
func bootFileOption(opts []kea.Option) string {
	for _, o := range opts {
		if isBootFileOption(o) {
			return o.Data
		}
	}
	return ""
}

// bootFileOptionData is option 67 with value f. It is always sent: UEFI firmware asks for
// it, but sending it unasked doesn't hurt, and the Debian installer ignores it.
func bootFileOptionData(f string) kea.Option {
	always := true
	return kea.Option{Name: "boot-file-name", Code: 67, Space: "dhcp4", Data: f, AlwaysSend: &always}
}

// withBootFileOption returns opts with option 67 replaced by the one in set (none if set
// has none), keeping all other options.
func withBootFileOption(opts, set []kea.Option) []kea.Option {
	out := make([]kea.Option, 0, len(opts)+1)
	for _, o := range opts {
		if !isBootFileOption(o) {
			out = append(out, o)
		}
	}
	out = append(out, set...)
	if len(out) == 0 {
		return nil
	}
	return out
}

// maxBootFileName is the size of the file field of a DHCPv4 message.
const maxBootFileName = 128

// setBootFields checks and sets the boot fields of a reservation (task 29.4); nil leaves a
// field as it is, empty removes it.
func setBootFields(res *kea.Reservation, family string, nextServer, bootFileName *string) error {
	if family != "v4" && (nextServer != nil && *nextServer != "" || bootFileName != nil && *bootFileName != "") {
		return invalid("next server and boot file name exist only in DHCPv4")
	}
	if nextServer != nil {
		s := strings.TrimSpace(*nextServer)
		if s != "" {
			ip, err := netip.ParseAddr(s)
			if err != nil || !ip.Is4() || ip.IsUnspecified() {
				return invalid("the next server %q is not an IPv4 address", *nextServer)
			}
			s = ip.String()
		}
		res.NextServer = s
	}
	if bootFileName != nil {
		f, err := checkBootFile(family, *bootFileName, maxBootFileName, "boot file name")
		if err != nil {
			return err
		}
		res.BootFileName = f
	}
	return nil
}

// bootServer returns a next server Kea reports, without its default 0.0.0.0.
func bootServer(s string) string {
	if s == "0.0.0.0" {
		return ""
	}
	return s
}

func hwAddr(s string) (string, error) {
	mac, err := net.ParseMAC(s)
	if err != nil || len(mac) != 6 {
		return "", invalid("%q is not a MAC address", s)
	}
	return mac.String(), nil
}

// writeTarget returns the server that stores reservation changes: the
// requested server, or another server of its HA group if it cannot (the
// partners of an HA pair share the host database).
func (s *Service) writeTarget(ctx context.Context, q request) (Backend, error) {
	if q.info.Capabilities.ReservationWrite {
		return q.srv.backend, nil
	}
	for _, p := range s.partners(q.name) {
		if info, _, err := s.state(ctx, p, false); err == nil && info.Capabilities.ReservationWrite {
			return p.backend, nil
		}
	}
	return nil, errNoHostDatabase
}

var errNoHostDatabase = errors.New("no host database")

func reservationDetails(res kea.Reservation) map[string]any {
	typ, id := res.Identifier()
	d := map[string]any{"subnetId": res.SubnetID, "identifierType": typ, "identifier": id}
	if res.IPAddress != "" {
		d["ipAddress"] = res.IPAddress
	}
	if len(res.IPAddresses) > 0 {
		d["ipAddresses"] = res.IPAddresses
	}
	if len(res.Prefixes) > 0 {
		d["prefixes"] = res.Prefixes
	}
	if res.Hostname != "" {
		d["hostname"] = res.Hostname
	}
	if s := bootServer(res.NextServer); s != "" {
		d["nextServer"] = s
	}
	if res.BootFileName != "" {
		d["bootFileName"] = res.BootFileName
	}
	if f := bootFileOption(res.Options); f != "" {
		d["bootFileOption"] = f
	}
	return d
}

// writeChangeError writes the response for a failed reservation change.
func writeChangeError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *validationError
	switch {
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_reservation", ve.msg)
	case errors.Is(err, errNoHostDatabase):
		httpx.WriteError(w, http.StatusConflict, "unsupported", "reservations can only be changed on servers with a host database")
	default:
		writeError(w, r, err)
	}
}

func (s *Service) handleCreateReservation(w http.ResponseWriter, r *http.Request) {
	q, ok := s.server(w, r, rbac.ActionWrite)
	if !ok {
		return
	}
	var req ReservationRequest
	if !decode(w, r, &req) {
		return
	}
	if !q.check(w, r, req.SubnetID, rbac.ActionWrite) {
		return
	}
	res, err := q.reservation(req)
	if err != nil {
		writeChangeError(w, r, err)
		return
	}
	if !s.netbox.CheckAddressProjects(w, r, req.IPAddresses, req.Projects) {
		return
	}
	b, nb, err := s.createReservation(r.Context(), netbox.Base(r), q, res, req.Projects)
	if err != nil {
		writeChangeError(w, r, err)
		return
	}
	s.respondReservation(w, r, q, b, res, http.StatusCreated, nb)
}

// Audit actions of reservation changes.
const (
	AuditReservationCreate = "dhcp.reservation.create"
	AuditReservationDelete = "dhcp.reservation.delete"
)

// createReservation adds a checked reservation on the server that stores reservations,
// writes the audit entry with the actor of base and updates NetBox. It is shared by the
// API, the creation of guests and the workflow actions.
func (s *Service) createReservation(ctx context.Context, base audit.Entry, q request, res kea.Reservation, projects *[]string) (Backend, *netbox.Result, error) {
	tgt := target(q.name, subnetName(q.subnets, res.SubnetID))
	details := reservationDetails(res)
	b, err := s.writeTarget(ctx, q)
	if err == nil {
		details["server"] = b.Name()
		err = b.AddReservation(ctx, res)
		if isDuplicate(err) && s.storedAnyway(ctx, b, res) {
			s.log.Warn().Err(err).Str("server", b.Name()).Msg("kea reported a duplicate, but stored the reservation")
			details["duplicateReported"] = true
			err = nil
		}
	}
	if err != nil {
		details["error"] = err.Error()
		s.audit.RecordFor(ctx, base, AuditReservationCreate, tgt, audit.ResultFailure, details)
		return nil, nil, err
	}
	s.audit.RecordFor(ctx, base, AuditReservationCreate, tgt, audit.ResultSuccess, details)
	nr := nbReservation(q.name, res)
	nr.Projects = projects
	return b, s.netbox.SyncReservation(ctx, netboxBase(base), tgt, nr, nil), nil
}

// deleteReservation deletes a stored reservation of b, writes the audit entry with the
// actor of base and updates NetBox.
func (s *Service) deleteReservation(ctx context.Context, base audit.Entry, q request, b Backend, cur kea.Reservation) (*netbox.Result, error) {
	typ, id := cur.Identifier()
	tgt := target(q.name, subnetName(q.subnets, cur.SubnetID))
	details := reservationDetails(cur)
	details["server"] = b.Name()
	if _, err := b.DeleteReservation(ctx, cur.SubnetID, typ, id); err != nil {
		details["error"] = err.Error()
		s.audit.RecordFor(ctx, base, AuditReservationDelete, tgt, audit.ResultFailure, details)
		return nil, err
	}
	s.audit.RecordFor(ctx, base, AuditReservationDelete, tgt, audit.ResultSuccess, details)
	return s.netbox.DeleteReservation(ctx, netboxBase(base), tgt, nbReservation(q.name, cur)), nil
}

// netboxBase is base for the NetBox write-back, which sets its own action.
func netboxBase(base audit.Entry) audit.Entry {
	base.Time, base.Action = time.Time{}, ""
	return base
}

// respondReservation answers with the stored reservation as Kea returns it.
func (s *Service) respondReservation(w http.ResponseWriter, r *http.Request, q request, b Backend, res kea.Reservation, status int, nb *netbox.Result) {
	typ, id := res.Identifier()
	stored, found, err := b.Reservation(r.Context(), res.SubnetID, typ, id, kea.SourceDatabase)
	if err != nil || !found {
		stored = res
		stored.Source = kea.SourceDatabase
	}
	v := q.reservationView(stored)
	v.NetBox = nb
	httpx.WriteJSON(w, status, v)
}

// current returns the stored reservation of the ID in the request, checked
// for the action and the expected version.
func (s *Service) current(w http.ResponseWriter, r *http.Request, q request, version string) (Backend, kea.Reservation, bool) {
	subnetID, typ, id, err := parseReservationID(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return nil, kea.Reservation{}, false
	}
	if !q.check(w, r, subnetID, rbac.ActionWrite) {
		return nil, kea.Reservation{}, false
	}
	b, err := s.writeTarget(r.Context(), q)
	if err != nil {
		writeChangeError(w, r, err)
		return nil, kea.Reservation{}, false
	}
	res, found, err := b.Reservation(r.Context(), subnetID, typ, id, kea.SourceDatabase)
	switch {
	case err != nil:
		writeError(w, r, err)
		return nil, kea.Reservation{}, false
	case !found:
		if _, inConfig, _ := b.Reservation(r.Context(), subnetID, typ, id, kea.SourceConfig); inConfig {
			httpx.WriteError(w, http.StatusConflict, "read_only", "the reservation is in the configuration file and cannot be changed here")
		} else {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "reservation not found")
		}
		return nil, kea.Reservation{}, false
	case version == "":
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "version required")
		return nil, kea.Reservation{}, false
	case reservationVersion(res) != version:
		httpx.WriteError(w, http.StatusConflict, "conflict", "changed in the meantime, reload and try again")
		return nil, kea.Reservation{}, false
	}
	return b, res, true
}

func (s *Service) handleUpdateReservation(w http.ResponseWriter, r *http.Request) {
	q, ok := s.server(w, r, rbac.ActionWrite)
	if !ok {
		return
	}
	var req ReservationRequest
	if !decode(w, r, &req) {
		return
	}
	b, cur, ok := s.current(w, r, q, req.Version)
	if !ok {
		return
	}
	typ, id := cur.Identifier()
	if nid, _ := normalizeHex(req.Identifier); req.SubnetID != cur.SubnetID || req.IdentifierType != typ || nid != id {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_reservation", "subnet and identifier cannot be changed; delete the reservation and add a new one")
		return
	}
	res, err := q.reservation(req)
	if err != nil {
		writeChangeError(w, r, err)
		return
	}
	// Keep what dcdash does not edit; of the options, dcdash edits only option 67.
	res.ClientClasses, res.ServerHostname = cur.ClientClasses, cur.ServerHostname
	if req.BootFileOption != nil {
		res.Options = withBootFileOption(cur.Options, res.Options)
	} else {
		res.Options = cur.Options
	}
	if req.NextServer == nil {
		res.NextServer = cur.NextServer
	}
	if req.BootFileName == nil {
		res.BootFileName = cur.BootFileName
	}
	if !s.netbox.CheckAddressProjects(w, r, req.IPAddresses, req.Projects) {
		return
	}
	tgt := target(q.name, subnetName(q.subnets, res.SubnetID))
	details := reservationDetails(res)
	details["server"] = b.Name()
	details["previous"] = reservationDetails(cur)
	if err := b.UpdateReservation(r.Context(), res); err != nil {
		details["error"] = err.Error()
		s.audit.RecordRequest(r, "dhcp.reservation.update", tgt, audit.ResultFailure, details)
		writeChangeError(w, r, err)
		return
	}
	s.audit.RecordRequest(r, "dhcp.reservation.update", tgt, audit.ResultSuccess, details)
	prev := nbReservation(q.name, cur)
	nr := nbReservation(q.name, res)
	nr.Projects = req.Projects
	nb := s.netbox.SyncReservation(r.Context(), netbox.Base(r), tgt, nr, &prev)
	s.respondReservation(w, r, q, b, res, http.StatusOK, nb)
}

func (s *Service) handleDeleteReservation(w http.ResponseWriter, r *http.Request) {
	q, ok := s.server(w, r, rbac.ActionWrite)
	if !ok {
		return
	}
	b, cur, ok := s.current(w, r, q, r.URL.Query().Get("version"))
	if !ok {
		return
	}
	nb, err := s.deleteReservation(r.Context(), netbox.Base(r), q, b, cur)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if nb != nil {
		httpx.WriteJSON(w, http.StatusOK, DeleteResult{NetBox: nb})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// isDuplicate reports whether Kea rejected a reservation as a duplicate. Some Kea versions
// report this for new reservations that they store nevertheless.
func isDuplicate(err error) bool {
	var ke *kea.Error
	return errors.As(err, &ke) && strings.Contains(strings.ToLower(ke.Text), "duplicate")
}

// storedAnyway waits a moment and reports whether the host database now holds res: the same
// identifier with the same addresses and host name.
func (s *Service) storedAnyway(ctx context.Context, b Backend, res kea.Reservation) bool {
	select {
	case <-time.After(s.duplicateWait):
	case <-ctx.Done():
		return false
	}
	typ, id := res.Identifier()
	got, found, err := b.Reservation(ctx, res.SubnetID, typ, id, kea.SourceDatabase)
	if err != nil || !found {
		return false
	}
	return sameAddrs(got.IPAddress, res.IPAddress) && sameAddrList(got.IPAddresses, res.IPAddresses) &&
		sameAddrList(got.Prefixes, res.Prefixes) && strings.EqualFold(got.Hostname, res.Hostname)
}

// sameAddrs compares two addresses or prefixes; "" and Kea's default "0.0.0.0" are no address.
func sameAddrs(a, b string) bool {
	norm := func(s string) string {
		if s == "0.0.0.0" {
			return ""
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			return p.Masked().String()
		}
		if ip, err := netip.ParseAddr(s); err == nil {
			return ip.String()
		}
		return s
	}
	return norm(a) == norm(b)
}

// sameAddrList compares two lists of addresses or prefixes, ignoring the order.
func sameAddrList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	used := make([]bool, len(b))
	for _, x := range a {
		match := false
		for i, y := range b {
			if !used[i] && sameAddrs(x, y) {
				used[i], match = true, true
				break
			}
		}
		if !match {
			return false
		}
	}
	return true
}
