package ghru

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Detect file type based on the remainder of the filename passed to it.
// This only returns supported formats
func detectFileType(remainder string) (string, error) {
	remainder = strings.ToLower(remainder)

	if strings.HasSuffix(remainder, ".tar.gz") || strings.HasSuffix(remainder, ".tgz") {
		return "tar.gz", nil
	}
	if strings.HasSuffix(remainder, ".tar.bz2") {
		return "tar.bz2", nil
	}
	if strings.HasSuffix(remainder, ".zip") {
		return "zip", nil
	}

	return "", fmt.Errorf("unsupported file type: %s", remainder)
}

// Size ceilings for untrusted data. They default to GitHub's 2 GiB release asset limit
// and are variables so tests can lower them.
var (
	// maxDownloadSize is the most bytes that will be downloaded for a release asset
	maxDownloadSize int64 = 2 << 30
	// maxExtractedSize is the most bytes that will be written when extracting an archive
	maxExtractedSize int64 = 2 << 30
)

// downloadLimit returns the download limit for a release asset. The size declared by
// the release is used when it is lower than the ceiling.
func downloadLimit(declaredSize int64) int64 {
	if declaredSize > 0 && declaredSize < maxDownloadSize {
		return declaredSize
	}

	return maxDownloadSize
}

// DownloadToFile downloads a URL to a file, failing if the body exceeds maxSize bytes
func downloadToFile(downloadURL, fileName string, maxSize int64) error {
	// Get the data
	client := &http.Client{
		Timeout: 30 * time.Second,
		// Never follow a redirect to a non-https URL
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return validateDownloadURL(req.URL.String())
		},
	}
	resp, err := client.Get(downloadURL)
	if err != nil {
		return fmt.Errorf("failed to download file from %s: %w", downloadURL, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("failed to download file: received status code %d", resp.StatusCode)
	}

	if resp.ContentLength > maxSize {
		return fmt.Errorf("failed to download file: size %d exceeds limit of %d bytes", resp.ContentLength, maxSize)
	}

	// Create the file
	out, err := os.Create(filepath.Clean(fileName))
	if err != nil {
		return fmt.Errorf("failed to create file %s: %w", fileName, err)
	}

	// Write the body to file, reading one byte past the limit to detect an oversized body
	n, err := io.Copy(out, io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		_ = out.Close()
		return err
	}

	// Close explicitly, a failure here can mean the data was not fully written
	if err := out.Close(); err != nil {
		return err
	}

	if n > maxSize {
		return fmt.Errorf("failed to download file: size exceeds limit of %d bytes", maxSize)
	}

	return nil
}

// validateDownloadURL ensures a download URL is an absolute https URL
func validateDownloadURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}

	if u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("download URL must be an absolute https URL: %s", rawURL)
	}

	return nil
}

// renameFile is os.Rename, replaceable in tests to simulate failures
var renameFile = os.Rename

// ReplaceFile replaces one file with another.
// Running files cannot be overwritten, so it has to be moved
// and the new binary saved to the original path. This requires
// read & write permissions to both the original file and directory.
// Note, on Windows it is not possible to delete a running program,
// so the old exe is renamed and moved to os.TempDir()
func replaceFile(dst, src string) error {
	// Open the source file for reading
	source, err := os.Open(filepath.Clean(src))
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()

	// Destination directory eg: /usr/local/bin
	dstDir := filepath.Dir(dst)
	// Binary filename
	binaryFilename := filepath.Base(dst)
	// Old binary tmp name
	dstOld := fmt.Sprintf("%s.old", binaryFilename)
	// New binary tmp name
	dstNew := fmt.Sprintf("%s.new", binaryFilename)
	// Absolute path of new tmp file
	newTmpAbs := filepath.Join(dstDir, dstNew)
	// Absolute path of old tmp file
	oldTmpAbs := filepath.Join(dstDir, dstOld)

	srcPerms := os.FileMode(0o755) // Default to 755 if we can't get the permissions of the source file
	// Get src permissions, ignore errors
	fi, err := os.Stat(dst)
	if err == nil {
		srcPerms = fi.Mode().Perm()
	}

	// Remove any stale <binary>.new left behind by a previous failed update,
	// otherwise its contents or permissions could leak into the new binary.
	if err := os.Remove(filepath.Clean(newTmpAbs)); err != nil && !os.IsNotExist(err) {
		return err
	}

	// Create the new file, failing if something recreated it in the meantime
	tmpNew, err := os.OpenFile(filepath.Clean(newTmpAbs), os.O_CREATE|os.O_EXCL|os.O_RDWR, srcPerms) // #nosec
	if err != nil {
		return err
	}
	tmpNewClosed := false
	defer func() {
		if !tmpNewClosed {
			_ = tmpNew.Close()
		}
	}()

	// Copy new binary to <binary>.new
	if _, err := io.Copy(tmpNew, source); err != nil {
		return err
	}

	// Close immediately else Windows has a fit
	if err := tmpNew.Close(); err != nil {
		return err
	}
	tmpNewClosed = true

	if err := source.Close(); err != nil {
		return err
	}

	// Rename the current executable to <binary>.old
	if err := renameFile(dst, oldTmpAbs); err != nil {
		_ = os.Remove(newTmpAbs)
		return err
	}

	// Rename the <binary>.new to current executable
	if err := renameFile(newTmpAbs, dst); err != nil {
		// Restore the original executable so the path is never left empty
		if rollbackErr := renameFile(oldTmpAbs, dst); rollbackErr != nil {
			return fmt.Errorf("%w (rollback also failed, original binary remains at %s: %v)", err, oldTmpAbs, rollbackErr)
		}
		_ = os.Remove(newTmpAbs)
		return err
	}

	// The new binary is now in place, so cleanup failures below must not fail the update.
	// Delete the old binary
	if runtime.GOOS == "windows" {
		// A running program cannot be deleted on Windows, so move it to os.TempDir()
		delFile := filepath.Join(os.TempDir(), filepath.Base(oldTmpAbs))
		_ = renameFile(oldTmpAbs, delFile)
	} else {
		_ = os.Remove(oldTmpAbs)
	}

	// Remove the src file
	_ = os.Remove(src)

	return nil
}

// GetTempDir will create & return a temporary directory
func getTempDir() (string, error) {
	randBytes := make([]byte, 6)
	if _, err := rand.Read(randBytes); err != nil {
		return "", err
	}
	dir := filepath.Join(os.TempDir(), "updater-"+hex.EncodeToString(randBytes))

	err := mkDirIfNotExists(dir)

	return dir, err
}

// MkDirIfNotExists will create a directory if it doesn't exist
func mkDirIfNotExists(path string) error {
	if !isDir(path) {
		return os.MkdirAll(path, os.ModePerm) // #nosec
	}

	return nil
}

// IsDir returns if a path is a directory
func isDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil || os.IsNotExist(err) || !info.IsDir() {
		return false
	}

	return true
}

// Sha256Checksum returns the sha256 checksum of a file
func sha256Checksum(s string) (string, error) {
	f, err := os.Open(filepath.Clean(s))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}

	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// verifyDigest checks the file against a release digest in the "algorithm:hash" format.
// An empty digest is not verified (older releases do not provide one), but a digest
// using an unsupported algorithm is an error rather than silently skipped.
func verifyDigest(filePath, digest string) error {
	if digest == "" {
		return nil
	}

	expectedHash, ok := strings.CutPrefix(digest, "sha256:")
	if !ok {
		return fmt.Errorf("unsupported digest algorithm: %s", digest)
	}

	hash, err := sha256Checksum(filePath)
	if err != nil {
		return fmt.Errorf("failed to calculate sha256 checksum: %w", err)
	}

	if hash != expectedHash {
		return fmt.Errorf("sha256 checksum mismatch: expected %s, got %s", expectedHash, hash)
	}

	return nil
}
