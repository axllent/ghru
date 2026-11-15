package ghru

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// createTarGzArchive writes a .tar.gz file containing the given name->content entries.
func createTarGzArchive(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)

	for name, content := range files {
		hdr := &tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     0644,
			Size:     int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTarExtract(t *testing.T) {
	t.Run("extracts flat file from tar.gz", func(t *testing.T) {
		tarPath := createTarGzArchive(t, map[string]string{
			"hello.txt": "hello tar",
		})
		dest := t.TempDir()

		if err := tarExtract(tarPath, dest); err != nil {
			t.Fatalf("tarExtract failed: %v", err)
		}

		got, err := os.ReadFile(filepath.Join(dest, "hello.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "hello tar" {
			t.Errorf("file content = %q, want %q", string(got), "hello tar")
		}
	})

	t.Run("extracts file in subdirectory from tar.gz", func(t *testing.T) {
		tarPath := createTarGzArchive(t, map[string]string{
			"subdir/nested.txt": "nested tar content",
		})
		dest := t.TempDir()

		if err := tarExtract(tarPath, dest); err != nil {
			t.Fatalf("tarExtract failed: %v", err)
		}

		got, err := os.ReadFile(filepath.Join(dest, "subdir", "nested.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "nested tar content" {
			t.Errorf("nested file content = %q, want %q", string(got), "nested tar content")
		}
	})

	t.Run("extracts multiple files from tar.gz", func(t *testing.T) {
		tarPath := createTarGzArchive(t, map[string]string{
			"a.txt": "aaa",
			"b.txt": "bbb",
		})
		dest := t.TempDir()

		if err := tarExtract(tarPath, dest); err != nil {
			t.Fatalf("tarExtract failed: %v", err)
		}

		for _, name := range []string{"a.txt", "b.txt"} {
			if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
				t.Errorf("expected %s to exist: %v", name, err)
			}
		}
	})

	t.Run("rejects TarSlip path traversal", func(t *testing.T) {
		tarPath := createTarGzArchive(t, map[string]string{
			"../../evil.txt": "malicious",
		})
		dest := t.TempDir()

		if err := tarExtract(tarPath, dest); err == nil {
			t.Fatal("expected error for TarSlip path traversal, got nil")
		}
	})
}

func TestTarExtractRootEntry(t *testing.T) {
	tests := []struct {
		name    string
		entries []tar.Header
		wantErr bool
	}{
		{
			name: "dot-slash root directory entry",
			entries: []tar.Header{
				{Name: "./", Typeflag: tar.TypeDir, Mode: 0755},
				{Name: "./app", Typeflag: tar.TypeReg, Mode: 0755},
			},
		},
		{
			name: "dot root directory entry",
			entries: []tar.Header{
				{Name: ".", Typeflag: tar.TypeDir, Mode: 0755},
				{Name: "app", Typeflag: tar.TypeReg, Mode: 0755},
			},
		},
		{
			name: "named directory entry (control)",
			entries: []tar.Header{
				{Name: "pkg/", Typeflag: tar.TypeDir, Mode: 0755},
				{Name: "pkg/app", Typeflag: tar.TypeReg, Mode: 0755},
			},
		},
		{
			name: "regular file resolving to the destination is rejected",
			entries: []tar.Header{
				{Name: ".", Typeflag: tar.TypeReg, Mode: 0644},
			},
			wantErr: true,
		},
		{
			name: "parent directory entry is rejected",
			entries: []tar.Header{
				{Name: "../", Typeflag: tar.TypeDir, Mode: 0755},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmp := t.TempDir()
			archive := filepath.Join(tmp, "test.tar.gz")
			f, err := os.Create(archive)
			if err != nil {
				t.Fatal(err)
			}
			gw := gzip.NewWriter(f)
			tw := tar.NewWriter(gw)
			for _, h := range tt.entries {
				h := h
				if h.Typeflag == tar.TypeReg {
					h.Size = 3
				}
				if err := tw.WriteHeader(&h); err != nil {
					t.Fatal(err)
				}
				if h.Typeflag == tar.TypeReg {
					if _, err := tw.Write([]byte("bin")); err != nil {
						t.Fatal(err)
					}
				}
			}
			_ = tw.Close()
			_ = gw.Close()
			_ = f.Close()

			dest := filepath.Join(tmp, "out")
			err = tarExtract(archive, dest)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			want := filepath.Join(dest, "app")
			if strings.HasPrefix(tt.name, "named") {
				want = filepath.Join(dest, "pkg", "app")
			}
			got, err := os.ReadFile(want)
			if err != nil {
				t.Fatalf("expected extracted file: %v", err)
			}
			if string(got) != "bin" {
				t.Errorf("expected %q, got %q", "bin", got)
			}
		})
	}
}

func TestTarExtractSizeLimit(t *testing.T) {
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
			err := tarExtract(createTarGzArchive(t, tt.files), filepath.Join(t.TempDir(), "out"))
			if tt.wantErr && (err == nil || !strings.Contains(err.Error(), "extraction limit")) {
				t.Fatalf("expected an extraction limit error, got %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestTarExtractChmodFailure(t *testing.T) {
	orig := chmodFile
	defer func() { chmodFile = orig }()

	tests := []struct {
		name    string
		chmod   func(string, os.FileMode) error
		wantErr bool
	}{
		{name: "chmod succeeds (control)", chmod: orig},
		{name: "chmod fails", chmod: func(string, os.FileMode) error { return fmt.Errorf("injected chmod failure") }, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chmodFile = tt.chmod
			err := tarExtract(createTarGzArchive(t, map[string]string{"app": "bin"}), filepath.Join(t.TempDir(), "out"))
			if tt.wantErr && (err == nil || !strings.Contains(err.Error(), "injected chmod failure")) {
				t.Fatalf("expected the chmod error, got %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
