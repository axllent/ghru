package ghru

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// createZipArchive writes a zip file containing the given name->content entries.
func createZipArchive(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUnzip(t *testing.T) {
	t.Run("extracts flat file", func(t *testing.T) {
		zipPath := createZipArchive(t, map[string]string{
			"hello.txt": "hello world",
		})
		dest := t.TempDir()

		filenames, err := unzip(zipPath, dest)
		if err != nil {
			t.Fatalf("unzip failed: %v", err)
		}
		if len(filenames) != 1 {
			t.Errorf("got %d filenames, want 1", len(filenames))
		}

		got, err := os.ReadFile(filepath.Join(dest, "hello.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "hello world" {
			t.Errorf("file content = %q, want %q", string(got), "hello world")
		}
	})

	t.Run("extracts file in subdirectory", func(t *testing.T) {
		zipPath := createZipArchive(t, map[string]string{
			"subdir/nested.txt": "nested content",
		})
		dest := t.TempDir()

		if _, err := unzip(zipPath, dest); err != nil {
			t.Fatalf("unzip failed: %v", err)
		}

		got, err := os.ReadFile(filepath.Join(dest, "subdir", "nested.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "nested content" {
			t.Errorf("nested file content = %q, want %q", string(got), "nested content")
		}
	})

	t.Run("extracts multiple files", func(t *testing.T) {
		zipPath := createZipArchive(t, map[string]string{
			"a.txt": "aaa",
			"b.txt": "bbb",
		})
		dest := t.TempDir()

		filenames, err := unzip(zipPath, dest)
		if err != nil {
			t.Fatalf("unzip failed: %v", err)
		}
		if len(filenames) != 2 {
			t.Errorf("got %d filenames, want 2", len(filenames))
		}
	})

	t.Run("rejects ZipSlip path traversal", func(t *testing.T) {
		zipPath := createZipArchive(t, map[string]string{
			"../../evil.txt": "malicious",
		})
		dest := t.TempDir()

		_, err := unzip(zipPath, dest)
		if err == nil {
			t.Fatal("expected error for ZipSlip path traversal, got nil")
		}
	})
}

func TestUnzipRootEntry(t *testing.T) {
	tests := []struct {
		name    string
		first   string
		want    string
		wantErr bool
	}{
		{name: "dot-slash root directory entry", first: "./", want: "app"},
		{name: "named directory entry (control)", first: "pkg/", want: "app"},
		{name: "parent directory entry is rejected", first: "../", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmp := t.TempDir()
			archive := filepath.Join(tmp, "test.zip")
			f, err := os.Create(archive)
			if err != nil {
				t.Fatal(err)
			}
			zw := zip.NewWriter(f)
			if _, err := zw.Create(tt.first); err != nil {
				t.Fatal(err)
			}
			w, err := zw.Create("app")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte("bin"))
			_ = zw.Close()
			_ = f.Close()

			dest := filepath.Join(tmp, "out")
			_, err = unzip(archive, dest)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(dest, tt.want))
			if err != nil || string(got) != "bin" {
				t.Errorf("expected extracted file with %q, got %q (err %v)", "bin", got, err)
			}
		})
	}
}

func TestUnzipSizeLimit(t *testing.T) {
	orig := maxExtractedSize
	defer func() { maxExtractedSize = orig }()
	maxExtractedSize = 1000

	tests := []struct {
		name    string
		files   map[string]string
		wantErr bool
	}{
		{name: "single file exactly at limit (control)", files: map[string]string{"a": strings.Repeat("x", 1000)}},
		{name: "single file over limit", files: map[string]string{"a": strings.Repeat("x", 1001)}, wantErr: true},
		{name: "many small files exactly at limit (control)", files: map[string]string{"a": strings.Repeat("x", 500), "b": strings.Repeat("x", 500)}},
		{name: "many small files over limit in total", files: map[string]string{"a": strings.Repeat("x", 500), "b": strings.Repeat("x", 501)}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := unzip(createZipArchive(t, tt.files), filepath.Join(t.TempDir(), "out"))
			if tt.wantErr && (err == nil || !strings.Contains(err.Error(), "extraction limit")) {
				t.Fatalf("expected an extraction limit error, got %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// openFilesFor returns the open file descriptors of this process that point at path.
func openFilesFor(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("/proc/self/fd is not available")
	}
	var open []string
	for _, e := range entries {
		if target, err := os.Readlink(filepath.Join("/proc/self/fd", e.Name())); err == nil && target == path {
			open = append(open, e.Name())
		}
	}
	return open
}

func TestUnzipClosesOutputFileWhenEntryCannotBeOpened(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "test.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	// An unsupported compression method makes f.Open() fail after the output file is created
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "app", Method: 99})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("data"))
	_ = zw.Close()
	_ = f.Close()

	dest := t.TempDir()
	_, err = unzip(archive, dest)
	if err == nil {
		t.Fatal("expected an error for an unsupported compression method")
	}

	if open := openFilesFor(t, filepath.Join(dest, "app")); len(open) > 0 {
		t.Errorf("output file descriptor leaked: %v", open)
	}
}
