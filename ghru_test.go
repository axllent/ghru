package ghru

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestValidConfig(t *testing.T) {
	tests := []struct {
		name    string
		config  Config
		wantErr string
	}{
		{
			name:    "empty repo",
			config:  Config{ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
			wantErr: "repo must be set",
		},
		{
			name:    "repo without slash",
			config:  Config{Repo: "noslash", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
			wantErr: "repo must be in the format 'owner/repo'",
		},
		{
			name:    "repo with leading slash",
			config:  Config{Repo: "/owner/repo", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
			wantErr: "repo must be in the format 'owner/repo'",
		},
		{
			name:    "empty archive name",
			config:  Config{Repo: "owner/repo", BinaryName: "app", CurrentVersion: "1.0.0"},
			wantErr: "archive name must be set",
		},
		{
			name:    "empty binary name",
			config:  Config{Repo: "owner/repo", ArchiveName: "app", CurrentVersion: "1.0.0"},
			wantErr: "binary name must be set",
		},
		{
			name:    "empty current version",
			config:  Config{Repo: "owner/repo", ArchiveName: "app", BinaryName: "app"},
			wantErr: "current version must be set",
		},
		{
			name:   "valid config",
			config: Config{Repo: "owner/repo", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
		},
		{
			name:   "valid config with dashes and dots in repo",
			config: Config{Repo: "my-org/my.repo-v2", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
		},
		{
			name:   "valid config with single character owner and repo",
			config: Config{Repo: "a/b", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
		},
		{
			name:   "valid config with single character repo",
			config: Config{Repo: "owner/r", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
		},
		{
			name:    "empty repo name after slash",
			config:  Config{Repo: "owner/", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
			wantErr: "repo must be in the format 'owner/repo'",
		},
		{
			name:    "repo name starting with a dot",
			config:  Config{Repo: "owner/.repo", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
			wantErr: "repo must be in the format 'owner/repo'",
		},
		{
			name:    "owner starting with a dash",
			config:  Config{Repo: "-a/b", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
			wantErr: "repo must be in the format 'owner/repo'",
		},
		{
			name:    "parent traversal in repo",
			config:  Config{Repo: "a/../b", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0"},
			wantErr: "repo must be in the format 'owner/repo'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.validConfig()
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("expected error %q, got %q", tt.wantErr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func makeReleasesHandler(tag string, prerelease bool) http.HandlerFunc {
	os := runtime.GOOS
	arch := runtime.GOARCH
	assetName := fmt.Sprintf("app-%s-%s.tar.gz", os, arch)
	return func(w http.ResponseWriter, _ *http.Request) {
		resp := []map[string]any{
			{
				"tag_name":   tag,
				"prerelease": prerelease,
				"body":       "release notes",
				"assets": []map[string]any{
					{
						"name":                 assetName,
						"browser_download_url": "http://example.com/" + assetName,
						"size":                 1024,
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func TestLatestVersionComparison(t *testing.T) {
	tests := []struct {
		name               string
		releaseTag         string
		currentVersion     string
		prerelease         bool
		allowPre           bool
		canUpgrade         bool
		expectedReleaseTag string
		wantErr            string
	}{
		{
			name:               "newer release available",
			releaseTag:         "v2.0.0",
			currentVersion:     "1.0.0",
			canUpgrade:         true,
			expectedReleaseTag: "v2.0.0",
		},
		{
			name:               "same version (prefixed)",
			releaseTag:         "v1.0.0",
			currentVersion:     "1.0.0",
			canUpgrade:         false,
			expectedReleaseTag: "v1.0.0",
		},
		{
			name:               "same version (exact)",
			releaseTag:         "v1.0.1",
			currentVersion:     "v1.0.1",
			canUpgrade:         false,
			expectedReleaseTag: "v1.0.1",
		},
		{
			name:               "older release only",
			releaseTag:         "v0.9.0",
			currentVersion:     "1.0.0",
			canUpgrade:         false,
			expectedReleaseTag: "v0.9.0",
		},
		{
			name:               "release tag without v prefix",
			releaseTag:         "2.0.0",
			currentVersion:     "1.0.0",
			canUpgrade:         true,
			expectedReleaseTag: "2.0.0",
		},
		{
			name:               "current version with v prefix",
			releaseTag:         "v2.0.0",
			currentVersion:     "v1.0.0",
			canUpgrade:         true,
			expectedReleaseTag: "v2.0.0",
		},
		{
			name:               "patch version bump",
			releaseTag:         "1.0.1",
			currentVersion:     "1.0.0",
			canUpgrade:         true,
			expectedReleaseTag: "1.0.1",
		},
		{
			name:               "pre-release alpha to beta",
			releaseTag:         "v1.0.1-beta",
			currentVersion:     "v1.0.1-alpha",
			prerelease:         true,
			allowPre:           true,
			canUpgrade:         true,
			expectedReleaseTag: "v1.0.1-beta",
		},
		{
			name:               "pre-release beta to alpha",
			releaseTag:         "v1.0.1-alpha",
			currentVersion:     "v1.0.1-beta",
			prerelease:         true,
			allowPre:           true,
			canUpgrade:         false,
			expectedReleaseTag: "v1.0.1-alpha",
		},
		{
			name:           "pre-release skipped when not allowed",
			releaseTag:     "v2.0.0-beta.1",
			currentVersion: "1.0.0",
			prerelease:     true,
			allowPre:       false,
			canUpgrade:     false,
			wantErr:        "no releases found",
		},
		{
			name:               "pre-release included when allowed",
			releaseTag:         "v2.0.0-beta.1",
			currentVersion:     "1.0.0",
			prerelease:         true,
			allowPre:           true,
			canUpgrade:         true,
			expectedReleaseTag: "v2.0.0-beta.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(makeReleasesHandler(tt.releaseTag, tt.prerelease))
			defer srv.Close()

			cfg := Config{
				Repo:             "owner/repo",
				ArchiveName:      "app-{{.OS}}-{{.Arch}}",
				BinaryName:       "app",
				CurrentVersion:   tt.currentVersion,
				AllowPreReleases: tt.allowPre,
				apiBaseURL:       srv.URL,
			}

			latest, err := cfg.Latest()
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tt.wantErr)
				}
				if err.Error() != tt.wantErr {
					t.Errorf("expected error %q, got %q", tt.wantErr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tt.expectedReleaseTag != "" {
				if latest.Tag != tt.expectedReleaseTag {
					t.Errorf("expected latest release tag %q, got %q", tt.expectedReleaseTag, latest.Tag)
				}
			}

			if tt.canUpgrade && !latest.IsNewerThan(tt.currentVersion) {
				t.Errorf("expected to be able to upgrade from %s to %s, but IsNewer returned false", tt.currentVersion, latest.Tag)
			} else if !tt.canUpgrade && latest.IsNewerThan(tt.currentVersion) {
				t.Errorf("expected not to be able to upgrade from %s to %s, but IsNewer returned true", tt.currentVersion, latest.Tag)
			}
		})
	}
}

func TestLatestRejectsAssetNamesWithPathComponents(t *testing.T) {
	tests := []struct {
		name      string
		assetName string
		wantErr   string
	}{
		{name: "plain filename (control)", assetName: "app-linux-amd64.tar.gz"},
		{name: "parent traversal", assetName: "app-linux-amd64/../../../escaped.tar.gz", wantErr: "no releases found"},
		{name: "subdirectory", assetName: "app-linux-amd64/sub.tar.gz", wantErr: "no releases found"},
		{name: "backslash traversal", assetName: `app-linux-amd64\..\escaped.tar.gz`, wantErr: "no releases found"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode([]map[string]any{{
					"tag_name": "v2.0.0",
					"assets": []map[string]any{{
						"name":                 tt.assetName,
						"browser_download_url": "http://example.invalid/download",
					}},
				}})
			}))
			defer srv.Close()

			cfg := Config{
				Repo:           "owner/repo",
				ArchiveName:    "app-linux-amd64",
				BinaryName:     "app",
				CurrentVersion: "1.0.0",
				apiBaseURL:     srv.URL,
			}

			latest, err := cfg.Latest()
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if latest.Name != tt.assetName {
				t.Errorf("expected asset %q, got %q", tt.assetName, latest.Name)
			}
		})
	}
}

func TestIsNewerThanDoesNotModifyRelease(t *testing.T) {
	tests := []struct {
		name      string
		tag       string
		version   string
		wantNewer bool
	}{
		{name: "tag without v prefix", tag: "1.2.3", version: "1.0.0", wantNewer: true},
		{name: "tag with v prefix (control)", tag: "v1.2.3", version: "1.0.0", wantNewer: true},
		{name: "tag without v prefix, not newer", tag: "1.0.0", version: "v1.0.0", wantNewer: false},
		{name: "invalid tag", tag: "latest", version: "1.0.0", wantNewer: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Release{Tag: tt.tag}
			if got := r.IsNewerThan(tt.version); got != tt.wantNewer {
				t.Errorf("IsNewerThan(%q) = %v, want %v", tt.version, got, tt.wantNewer)
			}
			if r.Tag != tt.tag {
				t.Errorf("IsNewerThan modified Tag: got %q, want %q", r.Tag, tt.tag)
			}
		})
	}
}

func TestLatestRequestsLargePageSize(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		makeReleasesHandler("v2.0.0", false)(w, r)
	}))
	defer srv.Close()

	cfg := Config{Repo: "owner/repo", ArchiveName: "app-{{.OS}}-{{.Arch}}", BinaryName: "app", CurrentVersion: "1.0.0", apiBaseURL: srv.URL}
	if _, err := cfg.Latest(); err != nil {
		t.Fatal(err)
	}
	if gotQuery != "per_page=100" {
		t.Errorf("expected query %q, got %q", "per_page=100", gotQuery)
	}
}

func TestLatestStatusErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		want   string
	}{
		{name: "not found", status: http.StatusNotFound, want: "failed to fetch releases: received status code 404"},
		{name: "server error", status: http.StatusInternalServerError, want: "failed to fetch releases: received status code 500"},
		{name: "forbidden suggests rate limit", status: http.StatusForbidden, want: "rate limit"},
		{name: "too many requests suggests rate limit", status: http.StatusTooManyRequests, want: "rate limit"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()

			cfg := Config{Repo: "owner/repo", ArchiveName: "app", BinaryName: "app", CurrentVersion: "1.0.0", apiBaseURL: srv.URL}
			_, err := cfg.Latest()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
			if strings.Contains(err.Error(), "download file") {
				t.Errorf("error should not mention downloading a file: %v", err)
			}
		})
	}
}

func TestLatestInvalidArchiveTemplate(t *testing.T) {
	// The template must be rejected even when no release is available to render it
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()

	cfg := Config{Repo: "owner/repo", ArchiveName: "app-{{.OS", BinaryName: "app", CurrentVersion: "1.0.0", apiBaseURL: srv.URL}
	if _, err := cfg.Latest(); err == nil || !strings.Contains(err.Error(), "failed to parse archive template") {
		t.Fatalf("expected a template error, got %v", err)
	}
}
