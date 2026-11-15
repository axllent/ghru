package ghru

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDetectFileType(t *testing.T) {
	tests := []struct {
		remainder string
		want      string
		wantErr   bool
	}{
		{".tar.gz", "tar.gz", false},
		{".tgz", "tar.gz", false},
		{".tar.bz2", "tar.bz2", false},
		{".zip", "zip", false},
		{"-linux-amd64.tar.gz", "tar.gz", false},
		{"-windows-amd64.zip", "zip", false},
		{".exe", "", true},
		{".tar", "", true},
		{"", "", true},
		{".gz", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.remainder, func(t *testing.T) {
			got, err := detectFileType(tt.remainder)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error, got nil (result %q)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSha256Checksum(t *testing.T) {
	const content = "hello sha256"

	dir := t.TempDir()
	path := filepath.Join(dir, "input.txt")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	h := sha256.New()
	h.Write([]byte(content))
	expected := fmt.Sprintf("%x", h.Sum(nil))

	got, err := sha256Checksum(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != expected {
		t.Errorf("checksum = %q, want %q", got, expected)
	}

	t.Run("nonexistent file returns error", func(t *testing.T) {
		_, err := sha256Checksum(filepath.Join(dir, "does_not_exist.txt"))
		if err == nil {
			t.Fatal("expected error for nonexistent file, got nil")
		}
	})
}

func TestIsDir(t *testing.T) {
	dir := t.TempDir()

	t.Run("existing directory returns true", func(t *testing.T) {
		if !isDir(dir) {
			t.Errorf("isDir(%q) = false, want true", dir)
		}
	})

	t.Run("nonexistent path returns false", func(t *testing.T) {
		if isDir(filepath.Join(dir, "no_such_dir")) {
			t.Error("isDir(nonexistent) = true, want false")
		}
	})

	t.Run("file path returns false", func(t *testing.T) {
		path := filepath.Join(dir, "file.txt")
		if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
		if isDir(path) {
			t.Errorf("isDir(file) = true, want false")
		}
	})
}

func TestMkDirIfNotExists(t *testing.T) {
	t.Run("creates directory when absent", func(t *testing.T) {
		newDir := filepath.Join(t.TempDir(), "newsubdir")
		if err := mkDirIfNotExists(newDir); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !isDir(newDir) {
			t.Error("directory was not created")
		}
	})

	t.Run("no-op when directory already exists", func(t *testing.T) {
		if err := mkDirIfNotExists(t.TempDir()); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestDownloadToFile(t *testing.T) {
	t.Run("downloads content successfully", func(t *testing.T) {
		const body = "binary content data"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, body)
		}))
		defer srv.Close()

		out := filepath.Join(t.TempDir(), "out.bin")
		if err := downloadToFile(srv.URL, out, maxDownloadSize); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != body {
			t.Errorf("content = %q, want %q", string(got), body)
		}
	})

	t.Run("returns error on 404", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		if err := downloadToFile(srv.URL, filepath.Join(t.TempDir(), "out.bin"), maxDownloadSize); err == nil {
			t.Fatal("expected error for 404 response, got nil")
		}
	})

	t.Run("returns error on 500", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		if err := downloadToFile(srv.URL, filepath.Join(t.TempDir(), "out.bin"), maxDownloadSize); err == nil {
			t.Fatal("expected error for 500 response, got nil")
		}
	})
}

func TestReplaceFile(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "binary")
	src := filepath.Join(dir, "newsrc")

	if err := os.WriteFile(dst, []byte("old content"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("new content"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := replaceFile(dst, src); err != nil {
		t.Fatalf("replaceFile failed: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("failed to read dst after replace: %v", err)
	}
	if string(got) != "new content" {
		t.Errorf("dst content = %q, want %q", string(got), "new content")
	}

	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Error("src file should have been removed by replaceFile")
	}

	if _, err := os.Stat(dst + ".old"); !os.IsNotExist(err) {
		t.Error(".old temp file should have been removed by replaceFile")
	}
}

func TestReplaceFileStaleNewFile(t *testing.T) {
	tests := []struct {
		name  string
		stale string // contents of a leftover <binary>.new, empty for none
	}{
		{name: "no stale file (control)"},
		{name: "stale file longer than new binary", stale: "STALE-LEFTOVER-FROM-A-FAILED-RUN"},
		{name: "stale file shorter than new binary", stale: "x"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			dst := filepath.Join(dir, "app")
			src := filepath.Join(dir, "src")

			if err := os.WriteFile(dst, []byte("OLD"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(src, []byte("NEW-BINARY"), 0o755); err != nil {
				t.Fatal(err)
			}
			if tt.stale != "" {
				if err := os.WriteFile(dst+".new", []byte(tt.stale), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			if err := replaceFile(dst, src); err != nil {
				t.Fatalf("replaceFile failed: %v", err)
			}

			got, err := os.ReadFile(dst)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != "NEW-BINARY" {
				t.Errorf("expected %q, got %q", "NEW-BINARY", got)
			}

			// Windows does not report an executable permission bit
			if runtime.GOOS != "windows" {
				fi, err := os.Stat(dst)
				if err != nil {
					t.Fatal(err)
				}
				if fi.Mode().Perm()&0o100 == 0 {
					t.Errorf("expected replaced binary to be executable, got %v", fi.Mode())
				}
			}

			if _, err := os.Stat(dst + ".new"); !os.IsNotExist(err) {
				t.Error(".new temp file should not remain")
			}
		})
	}
}

func TestReplaceFileRollsBackOnFailure(t *testing.T) {
	tests := []struct {
		name       string
		failOnCall int // 1-based rename call to fail, 0 for none
		wantErr    bool
		wantDst    string
	}{
		{name: "no failure (control)", wantDst: "NEW"},
		{name: "first rename fails", failOnCall: 1, wantErr: true, wantDst: "OLD"},
		{name: "second rename fails, original restored", failOnCall: 2, wantErr: true, wantDst: "OLD"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			dst := filepath.Join(dir, "app")
			src := filepath.Join(dir, "src")
			if err := os.WriteFile(dst, []byte("OLD"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(src, []byte("NEW"), 0o755); err != nil {
				t.Fatal(err)
			}

			orig := renameFile
			defer func() { renameFile = orig }()
			calls := 0
			renameFile = func(oldpath, newpath string) error {
				calls++
				if calls == tt.failOnCall {
					return fmt.Errorf("injected rename failure")
				}
				return orig(oldpath, newpath)
			}

			err := replaceFile(dst, src)
			if tt.wantErr && err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			got, readErr := os.ReadFile(dst)
			if readErr != nil {
				t.Fatalf("binary missing from its path: %v", readErr)
			}
			if string(got) != tt.wantDst {
				t.Errorf("expected %q at dst, got %q", tt.wantDst, got)
			}

			for _, leftover := range []string{dst + ".new", dst + ".old"} {
				if _, err := os.Stat(leftover); !os.IsNotExist(err) {
					t.Errorf("%s should not remain", filepath.Base(leftover))
				}
			}
		})
	}
}

func TestVerifyDigest(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := fmt.Sprintf("%x", sha256.Sum256([]byte("hello")))

	tests := []struct {
		name    string
		file    string
		digest  string
		wantErr string
	}{
		{name: "matching sha256 (control)", file: file, digest: "sha256:" + good},
		{name: "no digest provided", file: file, digest: ""},
		{name: "sha256 mismatch", file: file, digest: "sha256:" + fmt.Sprintf("%x", sha256.Sum256([]byte("other"))), wantErr: "sha256 checksum mismatch"},
		{name: "unsupported algorithm", file: file, digest: "sha512:abcdef", wantErr: "unsupported digest algorithm: sha512:abcdef"},
		{name: "digest without algorithm", file: file, digest: good, wantErr: "unsupported digest algorithm"},
		{name: "uppercase algorithm", file: file, digest: "SHA256:" + good, wantErr: "unsupported digest algorithm"},
		{name: "missing file", file: file + ".missing", digest: "sha256:" + good, wantErr: "failed to calculate sha256 checksum"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := verifyDigest(tt.file, tt.digest)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestDownloadToFileSizeLimit(t *testing.T) {
	body := strings.Repeat("x", 1000)

	tests := []struct {
		name    string
		limit   int64
		chunked bool // omit Content-Length so only the body read can detect the overflow
		wantErr bool
	}{
		{name: "body exactly at limit (control)", limit: 1000},
		{name: "body exactly at limit, chunked (control)", limit: 1000, chunked: true},
		{name: "body over limit", limit: 999, wantErr: true},
		{name: "body over limit, chunked", limit: 999, chunked: true, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.chunked {
					_, _ = w.Write([]byte(body[:500]))
					w.(http.Flusher).Flush()
					_, _ = w.Write([]byte(body[500:]))
					return
				}
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()

			err := downloadToFile(srv.URL, filepath.Join(t.TempDir(), "out.bin"), tt.limit)
			if tt.wantErr && (err == nil || !strings.Contains(err.Error(), "exceeds limit")) {
				t.Fatalf("expected a limit error, got %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestDownloadLimit(t *testing.T) {
	tests := []struct {
		name     string
		declared int64
		want     int64
	}{
		{name: "declared size below ceiling", declared: 1234, want: 1234},
		{name: "no declared size", declared: 0, want: maxDownloadSize},
		{name: "negative declared size", declared: -1, want: maxDownloadSize},
		{name: "declared size above ceiling", declared: maxDownloadSize + 1, want: maxDownloadSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := downloadLimit(tt.declared); got != tt.want {
				t.Errorf("downloadLimit(%d) = %d, want %d", tt.declared, got, tt.want)
			}
		})
	}
}

func TestValidateDownloadURL(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{name: "https URL (control)", url: "https://github.com/owner/repo/releases/download/v1/app.tar.gz"},
		{name: "http URL", url: "http://github.com/owner/repo/app.tar.gz", wantErr: true},
		{name: "file URL", url: "file:///etc/passwd", wantErr: true},
		{name: "empty URL", url: "", wantErr: true},
		{name: "scheme-relative URL", url: "//github.com/app.tar.gz", wantErr: true},
		{name: "https without host", url: "https:///app.tar.gz", wantErr: true},
		{name: "uppercase scheme is normalised", url: "HTTPS://github.com/app.tar.gz"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDownloadURL(tt.url)
			if tt.wantErr && err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestDownloadToFileRejectsInsecureRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	out := filepath.Join(t.TempDir(), "out.bin")
	err := downloadToFile(redirector.URL, out, maxDownloadSize)
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("expected the http redirect to be rejected, got %v", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Error("no file should be created when the redirect is rejected")
	}
}

func TestReplaceFileCleanupFailureIsNotAnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory permission bits do not prevent deletion on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("permission checks do not apply to root")
	}

	dstDir := t.TempDir()
	srcDir := t.TempDir()
	dst := filepath.Join(dstDir, "app")
	src := filepath.Join(srcDir, "src")
	if err := os.WriteFile(dst, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("NEW"), 0o755); err != nil {
		t.Fatal(err)
	}

	// A read-only source directory means the final os.Remove(src) fails
	if err := os.Chmod(srcDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(srcDir, 0o755) }()

	if err := replaceFile(dst, src); err != nil {
		t.Fatalf("a cleanup failure after a successful swap must not be reported: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "NEW" {
		t.Errorf("expected the new binary in place, got %q (err %v)", got, err)
	}
}

func TestReplaceFileRollbackAlsoFails(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "app")
	src := filepath.Join(dir, "src")
	if err := os.WriteFile(dst, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("NEW"), 0o755); err != nil {
		t.Fatal(err)
	}

	orig := renameFile
	defer func() { renameFile = orig }()
	calls := 0
	renameFile = func(oldpath, newpath string) error {
		calls++
		if calls >= 2 { // the swap and the rollback both fail
			return fmt.Errorf("injected rename failure %d", calls)
		}
		return orig(oldpath, newpath)
	}

	err := replaceFile(dst, src)
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	for _, want := range []string{"injected rename failure 2", "rollback also failed", dst + ".old", "injected rename failure 3"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected error to contain %q, got %v", want, err)
		}
	}

	// The original binary must be recoverable from the path named in the error
	got, readErr := os.ReadFile(dst + ".old")
	if readErr != nil || string(got) != "OLD" {
		t.Errorf("expected the original binary at .old, got %q (err %v)", got, readErr)
	}
}

func TestDownloadToFileWriteFailure(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("/dev/full is not available")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	defer srv.Close()

	// Writes to /dev/full fail with ENOSPC, which must be reported
	if err := downloadToFile(srv.URL, "/dev/full", maxDownloadSize); err == nil {
		t.Fatal("expected a write error, got nil")
	}
}
