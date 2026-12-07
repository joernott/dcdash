// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Backups of guests (tasks 20.4–20.8): vzdump, the backup volumes on the storages,
// restoring them, and file-restore for backups on a Proxmox Backup Server.

// BackupVolume is a backup in GET .../storage/{storage}/content?content=backup.
type BackupVolume struct {
	VolID        string  `json:"volid"`
	CTime        int64   `json:"ctime"`
	Size         int64   `json:"size"`
	Format       string  `json:"format"`
	Notes        string  `json:"notes"`
	Protected    flexInt `json:"protected"`
	VMID         flexInt `json:"vmid"`
	Subtype      string  `json:"subtype"`
	Verification *struct {
		State string `json:"state"`
	} `json:"verification"`
}

// backupVolumePattern is the volume ID of a backup: "<storage>:backup/<name>".
var backupVolumePattern = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9._-]*):backup/[^\x00-\x1f\x7f]+$`)

// BackupStorageOf returns the storage of a backup volume ID, or "" if it is none.
func BackupStorageOf(volid string) string {
	m := backupVolumePattern.FindStringSubmatch(volid)
	if m == nil || strings.Contains(volid, "..") {
		return ""
	}
	return m[1]
}

// BackupStorages returns the active storages of a node that hold backups, limited to
// the configured backup storages if there are any.
func (c *Cluster) BackupStorages(ctx context.Context, node string) ([]NodeStorage, error) {
	all, err := c.NodeStorages(ctx, node, "backup")
	if err != nil {
		return nil, err
	}
	out := make([]NodeStorage, 0, len(all))
	for _, s := range all {
		if s.Active != 0 && (len(c.backupStorages) == 0 || slices.Contains(c.backupStorages, s.Storage)) {
			out = append(out, s)
		}
	}
	return out, nil
}

// Backups returns the backups of a guest on a storage.
func (c *Cluster) Backups(ctx context.Context, node, storage string, vmid int) ([]BackupVolume, error) {
	if !nodeNamePattern.MatchString(node) || !storageIDPattern.MatchString(storage) || vmid <= 0 {
		return nil, fmt.Errorf("proxmox: invalid storage %s/%s", node, storage)
	}
	var v []BackupVolume
	form := url.Values{"content": {"backup"}, "vmid": {strconv.Itoa(vmid)}}
	if err := c.do(ctx, http.MethodGet, "/nodes/"+node+"/storage/"+storage+"/content", form, &v); err != nil {
		return nil, err
	}
	// Older Proxmox versions ignore vmid for some storage types.
	return slices.DeleteFunc(v, func(b BackupVolume) bool { return int(b.VMID) != vmid }), nil
}

// BackupModes are the vzdump modes.
var BackupModes = []string{"snapshot", "suspend", "stop"}

// BackupOptions are the options of a backup.
type BackupOptions struct {
	Storage   string
	Mode      string
	Notes     string
	Protected bool
	// Compress is set for storages other than a Proxmox Backup Server.
	Compress bool
}

// CreateBackup starts a backup of a guest (vzdump). It never prunes older backups.
func (c *Cluster) CreateBackup(ctx context.Context, node string, vmid int, o BackupOptions) (string, error) {
	if !nodeNamePattern.MatchString(node) || !storageIDPattern.MatchString(o.Storage) || vmid <= 0 || !slices.Contains(BackupModes, o.Mode) {
		return "", fmt.Errorf("proxmox: invalid backup of %s/%d on %q", node, vmid, o.Storage)
	}
	form := url.Values{"vmid": {strconv.Itoa(vmid)}, "storage": {o.Storage}, "mode": {o.Mode}, "remove": {"0"}}
	if o.Notes != "" {
		form.Set("notes-template", o.Notes)
	}
	if o.Protected {
		form.Set("protected", "1")
	}
	if o.Compress {
		form.Set("compress", "zstd")
	}
	return c.postTask(ctx, http.MethodPost, "/nodes/"+node+"/vzdump", form)
}

func backupContentPath(node, volid string) (string, error) {
	storage := BackupStorageOf(volid)
	if !nodeNamePattern.MatchString(node) || storage == "" {
		return "", fmt.Errorf("proxmox: invalid backup %q", volid)
	}
	return "/nodes/" + node + "/storage/" + storage, nil
}

// DeleteBackup deletes a backup volume. It returns the task ID, or "" if Proxmox
// deleted it synchronously.
func (c *Cluster) DeleteBackup(ctx context.Context, node, volid string) (string, error) {
	p, err := backupContentPath(node, volid)
	if err != nil {
		return "", err
	}
	var upid optString
	err = c.do(ctx, http.MethodDelete, p+"/content/"+url.PathEscape(volid), nil, &upid)
	return string(upid), err
}

// RestoreOptions describe a restore.
type RestoreOptions struct {
	// Replace overwrites the guest VMID (it must be stopped).
	Replace bool
	// Storage is the target storage of the disks; "" keeps those of the backup.
	Storage string
	// Pool adds a new guest to a pool.
	Pool string
	// Name renames a new guest (the host name of a container).
	Name  string
	Start bool
}

// RestoreBackup restores a backup as guest vmid of type typ on node.
func (c *Cluster) RestoreBackup(ctx context.Context, node, typ string, vmid int, volid string, o RestoreOptions) (string, error) {
	if BackupStorageOf(volid) == "" || vmid <= 0 || (o.Storage != "" && !storageIDPattern.MatchString(o.Storage)) {
		return "", fmt.Errorf("proxmox: invalid restore of %q", volid)
	}
	form := url.Values{"vmid": {strconv.Itoa(vmid)}}
	if typ == TypeLXC {
		form.Set("ostemplate", volid)
		form.Set("restore", "1")
	} else {
		form.Set("archive", volid)
	}
	if o.Replace {
		form.Set("force", "1")
	} else {
		// New MAC addresses, so that the copy does not clash with the original.
		form.Set("unique", "1")
	}
	if o.Storage != "" {
		form.Set("storage", o.Storage)
	}
	if o.Pool != "" {
		form.Set("pool", o.Pool)
	}
	if o.Name != "" {
		form.Set(map[string]string{TypeQEMU: "name", TypeLXC: "hostname"}[typ], o.Name)
	}
	if o.Start {
		form.Set("start", "1")
	}
	return c.CreateGuest(ctx, node, typ, form)
}

// FileEntry is an entry of a backup's content (file-restore/list).
type FileEntry struct {
	// Filepath is the base64 encoded path, as Proxmox expects it back.
	Filepath string `json:"filepath"`
	Text     string `json:"text"`
	// Type: d directory, f file, l symlink, v virtual (archive, partition), h hardlink, ...
	Type  string  `json:"type"`
	Leaf  flexInt `json:"leaf"`
	Size  int64   `json:"size"`
	MTime int64   `json:"mtime"`
}

// fileRestoreTimeout limits listing a backup's content: the first call starts a
// restore VM for VM backups.
const fileRestoreTimeout = 3 * time.Minute

// DecodeBackupPath decodes a file-restore path to an absolute path; ok is false if it
// is invalid. Proxmox encodes the archives of the root with a leading "/" and the
// entries below them without.
func DecodeBackupPath(filepath string) (string, bool) {
	if filepath == "" || filepath == "/" {
		return "/", true
	}
	b, err := base64.StdEncoding.DecodeString(filepath)
	if err != nil || len(b) == 0 || strings.ContainsRune(string(b), 0) {
		return "", false
	}
	p := "/" + strings.TrimPrefix(string(b), "/")
	if slices.Contains(strings.Split(p, "/"), "..") {
		return "", false
	}
	return path.Clean(p), true
}

// EncodeBackupPath encodes a path for file-restore.
func EncodeBackupPath(p string) string {
	if p == "/" {
		return "/"
	}
	return base64.StdEncoding.EncodeToString([]byte(p))
}

// BackupFiles lists a directory in a backup on a Proxmox Backup Server; filepath is
// "/" or a base64 encoded path from an earlier listing.
func (c *Cluster) BackupFiles(ctx context.Context, node, volid, filepath string) ([]FileEntry, error) {
	p, err := backupContentPath(node, volid)
	if err != nil {
		return nil, err
	}
	if _, ok := DecodeBackupPath(filepath); !ok {
		return nil, fmt.Errorf("proxmox: invalid path in backup")
	}
	ctx, cancel := longRequest(ctx, fileRestoreTimeout)
	defer cancel()
	var v []FileEntry
	err = c.do(ctx, http.MethodGet, p+"/file-restore/list", url.Values{"volume": {volid}, "filepath": {filepath}}, &v)
	return v, err
}

// maxErrorBody limits the error message read from a failed download.
const maxErrorBody = 64 << 10

// BackupDownload opens a file of a backup on a Proxmox Backup Server. tar downloads a
// directory as tar.zst (otherwise Proxmox sends a zip). The caller closes the reader;
// ctx limits the download.
func (c *Cluster) BackupDownload(ctx context.Context, node, volid, filepath string, tar bool) (io.ReadCloser, error) {
	p, err := backupContentPath(node, volid)
	if err != nil {
		return nil, err
	}
	if f, ok := DecodeBackupPath(filepath); !ok || f == "/" {
		return nil, fmt.Errorf("proxmox: invalid path in backup")
	}
	form := url.Values{"volume": {volid}, "filepath": {filepath}}
	if tar {
		form.Set("tar", "1")
	}
	return c.stream(ctx, p+"/file-restore/download?"+form.Encode())
}

// stream sends a GET request and returns the body of a successful response, trying
// the endpoints like do.
func (c *Cluster) stream(ctx context.Context, pathAndQuery string) (io.ReadCloser, error) {
	n := len(c.endpoints)
	start := int(c.active.Load())
	var errs []error
	for i := range n {
		ep := c.endpoints[(start+i)%n]
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.base+"/api2/json"+pathAndQuery, nil) // #nosec G704 -- endpoint URL from the configuration
		if err != nil {
			return nil, err
		}
		c.tokenAuth(req.Header)
		res, err := ep.long.Do(req) // #nosec G704 -- endpoint URL from the configuration
		if err == nil && res.StatusCode != http.StatusOK {
			data, _ := io.ReadAll(io.LimitReader(res.Body, maxErrorBody))
			_ = res.Body.Close()
			err = responseError(res, data)
		}
		if err == nil {
			return res.Body, nil
		}
		if !failover(err) || ctx.Err() != nil {
			return nil, err
		}
		c.log.Warn().Err(err).Str("endpoint", ep.base).Msg("endpoint unavailable")
		errs = append(errs, err)
	}
	return nil, fmt.Errorf("%w: %w", ErrUnavailable, errors.Join(errs...))
}
