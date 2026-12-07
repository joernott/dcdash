// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/httpx"
)

// Archives of files and directories of a backup (task 20.8).

// ArchiveFormats are the formats of GET .../backups/archive.
var ArchiveFormats = []string{"tar", "tar.gz", "tar.xz", "zip"}

// maxArchivePaths limits the entries selected for one archive.
const maxArchivePaths = 500

// archiveEntry is one entry for an archive writer. Body is read for regular files.
type archiveEntry struct {
	hdr  *tar.Header
	body io.Reader
}

// archiveWriter writes the entries of an archive.
type archiveWriter interface {
	add(e archiveEntry) error
	Close() error
}

// tarArchive writes a tar file, optionally compressed.
type tarArchive struct {
	tw   *tar.Writer
	comp io.WriteCloser // nil without compression
}

func (a *tarArchive) add(e archiveEntry) error {
	if err := a.tw.WriteHeader(e.hdr); err != nil {
		return err
	}
	if e.hdr.Typeflag == tar.TypeReg && e.hdr.Size > 0 {
		if _, err := copyExactly(a.tw, e.body, e.hdr.Size); err != nil {
			return err
		}
	}
	return nil
}

func (a *tarArchive) Close() error {
	err := a.tw.Close()
	if a.comp != nil {
		err = errors.Join(err, a.comp.Close())
	}
	return err
}

// zipArchive writes a zip file. Hard links and special files are left out.
type zipArchive struct{ zw *zip.Writer }

func (a *zipArchive) add(e archiveEntry) error {
	h := e.hdr
	fh := &zip.FileHeader{Name: h.Name, Modified: h.ModTime, Method: zip.Deflate}
	switch h.Typeflag {
	case tar.TypeDir:
		fh.Name = strings.TrimSuffix(h.Name, "/") + "/"
		fh.Method = zip.Store
		fh.SetMode(fs.ModeDir | fs.FileMode(h.Mode&0o777)) // #nosec G115 -- permission bits only
		_, err := a.zw.CreateHeader(fh)
		return err
	case tar.TypeSymlink:
		fh.Method = zip.Store
		fh.SetMode(fs.ModeSymlink | 0o777)
		w, err := a.zw.CreateHeader(fh)
		if err == nil {
			_, err = io.WriteString(w, h.Linkname)
		}
		return err
	case tar.TypeReg:
		fh.SetMode(fs.FileMode(h.Mode & 0o777)) // #nosec G115 -- permission bits only
		fh.UncompressedSize64 = uint64(h.Size)  // #nosec G115 -- sizes are not negative
		w, err := a.zw.CreateHeader(fh)
		if err != nil {
			return err
		}
		_, err = copyExactly(w, e.body, h.Size)
		return err
	}
	return nil
}

func (a *zipArchive) Close() error { return a.zw.Close() }

// archiveTypes are the content types of the archive formats.
var archiveTypes = map[string]string{"tar": "application/x-tar", "tar.gz": "application/gzip",
	"tar.xz": "application/x-xz", "zip": "application/zip"}

// newArchive returns a writer of the format.
func newArchive(w io.Writer, format string) (archiveWriter, error) {
	switch format {
	case "tar":
		return &tarArchive{tw: tar.NewWriter(w)}, nil
	case "tar.gz":
		gz := gzip.NewWriter(w)
		return &tarArchive{tw: tar.NewWriter(gz), comp: gz}, nil
	case "tar.xz":
		xw, err := xz.NewWriter(w)
		if err != nil {
			return nil, err
		}
		return &tarArchive{tw: tar.NewWriter(xw), comp: xw}, nil
	case "zip":
		return &zipArchive{zw: zip.NewWriter(w)}, nil
	}
	return nil, fmt.Errorf("unknown archive format %q", format)
}

// errShort means that a file had fewer bytes than announced.
var errShort = errors.New("file shorter than its size")

// copyExactly copies n bytes and fails if src has fewer.
func copyExactly(dst io.Writer, src io.Reader, n int64) (int64, error) {
	c, err := io.CopyN(dst, src, n)
	if errors.Is(err, io.EOF) {
		err = errShort
	}
	return c, err
}

// safeName cleans an entry name of an archive: relative, without "..". ok is false for
// names that must be left out.
func safeName(name string) (string, bool) {
	if slices.Contains(strings.Split(name, "/"), "..") {
		return "", false
	}
	n := path.Clean("/" + strings.TrimPrefix(name, "./"))
	n = strings.TrimPrefix(n, "/")
	if n == "" || n == "." || slices.Contains(strings.Split(n, "/"), "..") || strings.ContainsRune(n, 0) {
		return "", false
	}
	return n, true
}

// commonDir returns the deepest directory that contains all paths.
func commonDir(paths []string) string {
	dir := path.Dir(paths[0])
	for _, p := range paths[1:] {
		for dir != "/" && !strings.HasPrefix(p, dir+"/") {
			dir = path.Dir(dir)
		}
	}
	return dir
}

// archiveSource is a selected entry of a backup.
type archiveSource struct {
	entry FileEntry
	path  string // decoded
	name  string // name in the archive
}

// writeSource adds a selected file or directory to the archive.
func (s *Service) writeSource(r *http.Request, c *Cluster, node, volid string, src archiveSource, a archiveWriter) error {
	ctx := r.Context()
	e := src.entry
	mtime := time.Unix(e.MTime, 0)
	switch e.Type {
	case "f":
		body, err := c.BackupDownload(ctx, node, volid, e.Filepath, false)
		if err != nil {
			return err
		}
		defer func() { _ = body.Close() }()
		return a.add(archiveEntry{hdr: &tar.Header{Typeflag: tar.TypeReg, Name: src.name, Size: e.Size, Mode: 0o644, ModTime: mtime}, body: body})
	case "d", "v":
		body, err := c.BackupDownload(ctx, node, volid, e.Filepath, true)
		if err != nil {
			return err
		}
		defer func() { _ = body.Close() }()
		zr, err := zstd.NewReader(body)
		if err != nil {
			return err
		}
		defer zr.Close()
		return copyTree(tar.NewReader(zr), path.Dir(src.name), a)
	}
	return nil
}

// copyTree copies the entries of a directory download (tar) into the archive, below
// dir. Entries with unsafe names and special files are left out.
func copyTree(tr *tar.Reader, dir string, a archiveWriter) error {
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		// The names of the download are checked before they are joined to dir.
		rel, ok := safeName(h.Name)
		if !ok {
			continue
		}
		name, ok := safeName(path.Join(dir, rel))
		if !ok {
			continue
		}
		out := &tar.Header{Typeflag: h.Typeflag, Name: name, Mode: h.Mode & 0o7777, ModTime: h.ModTime, Size: h.Size,
			Uname: h.Uname, Gname: h.Gname, Uid: h.Uid, Gid: h.Gid}
		switch h.Typeflag {
		case tar.TypeDir:
			out.Size = 0
		case tar.TypeSymlink:
			out.Linkname, out.Size = h.Linkname, 0
		case tar.TypeLink:
			target, ok := safeName(h.Linkname)
			if ok {
				target, ok = safeName(path.Join(dir, target))
			}
			if !ok {
				continue
			}
			out.Linkname, out.Size = target, 0
		case tar.TypeReg:
		default:
			continue
		}
		if err := a.add(archiveEntry{hdr: out, body: tr}); err != nil {
			return err
		}
	}
}

func (s *Service) handleBackupArchive(w http.ResponseWriter, r *http.Request) {
	c, res, b, ok := s.browsableBackup(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	format := q.Get("format")
	if !slices.Contains(ArchiveFormats, format) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "format: tar, tar.gz, tar.xz or zip")
		return
	}
	encoded := slices.Compact(slices.Sorted(slices.Values(q["path"])))
	if len(encoded) == 0 || len(encoded) > maxArchivePaths {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "path: 1 to "+strconv.Itoa(maxArchivePaths)+" entries")
		return
	}
	ctx := r.Context()
	srcs := make([]archiveSource, 0, len(encoded))
	paths := make([]string, 0, len(encoded))
	for _, p := range encoded {
		e, dec, err := lookupFile(ctx, c, res.Node, b.Volume, p)
		switch {
		case errors.Is(err, errInvalidPath):
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid path")
			return
		case err != nil:
			upstreamError(w, r, err)
			return
		case e.Type != "f" && e.Type != "d" && e.Type != "v":
			httpx.WriteError(w, http.StatusBadRequest, "not_a_file", "only files and directories can be downloaded: "+dec)
			return
		}
		srcs = append(srcs, archiveSource{entry: e, path: dec})
		paths = append(paths, dec)
	}
	base := commonDir(paths)
	for i := range srcs {
		name, ok := safeName(strings.TrimPrefix(srcs[i].path, base))
		if !ok {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid path")
			return
		}
		srcs[i].name = name
	}
	// A child of a selected directory is in its download already.
	srcs = slices.DeleteFunc(srcs, func(x archiveSource) bool {
		return slices.ContainsFunc(paths, func(p string) bool { return p != x.path && strings.HasPrefix(x.path, p+"/") })
	})
	target := backupTarget(c, res.Type, res.VMID)
	s.audit.RecordRequest(r, "proxmox.backup.download", target, audit.ResultSuccess,
		map[string]any{"node": res.Node, "volume": b.Volume, "paths": paths, "format": format})
	name := fmt.Sprintf("%s-%d-%s.%s", res.Type, res.VMID, b.Time.Format("2006-01-02T15-04-05Z"), format)
	h := w.Header()
	h.Set("Content-Type", archiveTypes[format])
	h.Set("Content-Disposition", contentDisposition(name))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	// Some compressors (xz) write their header right away, so the archive is created
	// after the response headers.
	a, err := newArchive(w, format)
	if err != nil {
		s.log.Warn().Err(err).Str("format", format).Msg("backup archive not created")
		panic(http.ErrAbortHandler)
	}
	for _, src := range srcs {
		if err := s.writeSource(r, c, res.Node, b.Volume, src, a); err != nil {
			// The response has started: abort it, so that the download fails instead of
			// ending with a truncated archive.
			s.log.Warn().Err(err).Str("volume", b.Volume).Str("path", src.path).Msg("backup archive aborted")
			panic(http.ErrAbortHandler)
		}
	}
	if err := a.Close(); err != nil {
		s.log.Warn().Err(err).Str("volume", b.Volume).Msg("backup archive aborted")
		panic(http.ErrAbortHandler)
	}
}
