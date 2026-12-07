package computepackage

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	fastly "github.com/fastly/go-fastly/v19/fastly"

	"github.com/fastly/terraform-provider-fastly-beta/internal/datasources/packagehash"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestValidateInput(t *testing.T) {
	tests := []struct {
		name        string
		packages    []Model
		expectError bool
	}{
		{
			name:        "empty packages",
			packages:    []Model{},
			expectError: false,
		},
		{
			name: "multiple packages",
			packages: []Model{
				{Filename: types.StringValue("pkg1.tar.gz")},
				{Filename: types.StringValue("pkg2.tar.gz")},
			},
			expectError: true,
		},
		{
			name: "both content and filename set",
			packages: []Model{{
				Content:  types.StringValue("content"),
				Filename: types.StringValue("file.tar.gz"),
			}},
			expectError: true,
		},
		{
			name: "neither content nor filename set",
			packages: []Model{{
				Content:  types.StringNull(),
				Filename: types.StringNull(),
			}},
			expectError: true,
		},
		{
			name: "valid filename",
			packages: []Model{{
				Filename: types.StringValue("package.tar.gz"),
			}},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			packages := tt.packages
			err := ValidateInput(packages)

			if tt.expectError {
				if err == nil {
					t.Error("expected error but got none")
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
			}
		})
	}
}

func TestEqual(t *testing.T) {
	tests := []struct {
		name     string
		a        []Model
		b        []Model
		expected bool
	}{
		{
			name:     "both empty",
			a:        []Model{},
			b:        []Model{},
			expected: true,
		},
		{
			name: "imported state (hash only) against an unreadable configured filename is a change",
			a:    []Model{{Filename: types.StringValue("missing.tar.gz")}},
			b:    []Model{{SourceCodeHash: types.StringValue("abc")}},

			expected: false,
		},
		{
			name: "imported state with a different configured hash is a change",
			a:    []Model{{Filename: types.StringValue("pkg.tar.gz"), SourceCodeHash: types.StringValue("new")}},
			b:    []Model{{SourceCodeHash: types.StringValue("old")}},

			expected: false,
		},
		{
			name:     "filename against a source-less state with no hash is a change",
			a:        []Model{{Filename: types.StringValue("pkg.tar.gz")}},
			b:        []Model{{}},
			expected: false,
		},
		{
			name:     "filename against a source-less state with an unknown hash is a change",
			a:        []Model{{Filename: types.StringValue("pkg.tar.gz")}},
			b:        []Model{{SourceCodeHash: types.StringUnknown()}},
			expected: false,
		},
		{
			name:     "different lengths",
			a:        []Model{{}},
			b:        []Model{},
			expected: false,
		},
		{
			name: "same content",
			a: []Model{{
				Content: types.StringValue("content1"),
			}},
			b: []Model{{
				Content: types.StringValue("content1"),
			}},
			expected: true,
		},
		{
			name: "same filename",
			a: []Model{{
				Filename: types.StringValue("package.tar.gz"),
			}},
			b: []Model{{
				Filename: types.StringValue("package.tar.gz"),
			}},
			expected: true,
		},
		{
			name: "different content",
			a: []Model{{
				Content: types.StringValue("content1"),
			}},
			b: []Model{{
				Content: types.StringValue("content2"),
			}},
			expected: false,
		},
		{
			name: "different filename",
			a: []Model{{
				Filename: types.StringValue("package1.tar.gz"),
			}},
			b: []Model{{
				Filename: types.StringValue("package2.tar.gz"),
			}},
			expected: false,
		},
		{
			name: "same content and filename, no source_code_hash set",
			a: []Model{{
				Content:        types.StringValue("content1"),
				Filename:       types.StringValue("package.tar.gz"),
				SourceCodeHash: types.StringNull(),
			}},
			b: []Model{{
				Content:        types.StringValue("content1"),
				Filename:       types.StringValue("package.tar.gz"),
				SourceCodeHash: types.StringNull(),
			}},
			expected: true,
		},
		{
			name: "same content and filename, different source_code_hash when set",
			a: []Model{{
				Content:        types.StringValue("content1"),
				Filename:       types.StringValue("package.tar.gz"),
				SourceCodeHash: types.StringValue("hash1"),
			}},
			b: []Model{{
				Content:        types.StringValue("content1"),
				Filename:       types.StringValue("package.tar.gz"),
				SourceCodeHash: types.StringValue("hash2"),
			}},
			expected: false, // Should detect difference when hash is explicitly set
		},
		{
			name: "same content and filename, same source_code_hash when set",
			a: []Model{{
				Content:        types.StringValue("content1"),
				Filename:       types.StringValue("package.tar.gz"),
				SourceCodeHash: types.StringValue("hash1"),
			}},
			b: []Model{{
				Content:        types.StringValue("content1"),
				Filename:       types.StringValue("package.tar.gz"),
				SourceCodeHash: types.StringValue("hash1"),
			}},
			expected: true,
		},
		{
			name: "same content and filename, one has hash set and one doesn't",
			a: []Model{{
				Content:        types.StringValue("content1"),
				Filename:       types.StringValue("package.tar.gz"),
				SourceCodeHash: types.StringValue("hash1"),
			}},
			b: []Model{{
				Content:        types.StringValue("content1"),
				Filename:       types.StringValue("package.tar.gz"),
				SourceCodeHash: types.StringNull(),
			}},
			expected: true, // Should ignore hash when only one side has it (API-populated)
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Equal(tt.a, tt.b)
			if result != tt.expected {
				t.Errorf("Equal() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestStringValuesEqual(t *testing.T) {
	tests := []struct {
		name     string
		a        types.String
		b        types.String
		expected bool
	}{
		{
			name:     "both null",
			a:        types.StringNull(),
			b:        types.StringNull(),
			expected: true,
		},
		{
			name:     "both unknown",
			a:        types.StringUnknown(),
			b:        types.StringUnknown(),
			expected: true,
		},
		{
			name:     "same values",
			a:        types.StringValue("test"),
			b:        types.StringValue("test"),
			expected: true,
		},
		{
			name:     "different values",
			a:        types.StringValue("test1"),
			b:        types.StringValue("test2"),
			expected: false,
		},
		{
			name:     "one null one value",
			a:        types.StringNull(),
			b:        types.StringValue("test"),
			expected: false,
		},
		{
			name:     "one unknown one value",
			a:        types.StringUnknown(),
			b:        types.StringValue("test"),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := stringValuesEqual(tt.a, tt.b)
			if result != tt.expected {
				t.Errorf("stringValuesEqual() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestReadForVersionForceRefreshFetchesHashForEmptyState(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"SID123","metadata":{"files_hash":"abc123"}}`))
	}))
	defer server.Close()

	client, err := fastly.NewClientForEndpoint("test-token", server.URL)
	if err != nil {
		t.Fatalf("NewClientForEndpoint() error = %v", err)
	}

	got, err := ReadForVersion(context.Background(), client, "SID123", 1, nil, false)
	if err != nil {
		t.Fatalf("ReadForVersion(no refresh) error = %v", err)
	}
	if len(got) != 0 || calls.Load() != 0 {
		t.Fatalf("without a refresh, empty state must stay empty with no API call; got %v after %d calls", got, calls.Load())
	}

	got, err = ReadForVersion(context.Background(), client, "SID123", 1, nil, true)
	if err != nil {
		t.Fatalf("ReadForVersion(refresh) error = %v", err)
	}
	if len(got) != 1 || got[0].SourceCodeHash.ValueString() != "abc123" {
		t.Fatalf("refresh did not populate source_code_hash from the API: %v", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("refresh made %d API calls, want 1", calls.Load())
	}
}

func TestMergeUnchanged(t *testing.T) {
	imported := []Model{{SourceCodeHash: types.StringValue("abc")}}
	plan := []Model{{Filename: types.StringValue("pkg.tar.gz"), SourceCodeHash: types.StringUnknown()}}

	got := MergeUnchanged(imported, plan)
	if got[0].Filename.ValueString() != "pkg.tar.gz" || got[0].SourceCodeHash.ValueString() != "abc" {
		t.Fatalf("imported state should take the planned filename and keep its hash, got %+v", got[0])
	}

	configured := []Model{{Filename: types.StringValue("old.tar.gz"), SourceCodeHash: types.StringValue("abc")}}
	if got := MergeUnchanged(configured, plan); got[0].Filename.ValueString() != "old.tar.gz" {
		t.Fatalf("state with a local source must be returned unchanged, got %+v", got[0])
	}
}

func writeArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEqualVerifiesConfiguredArchiveAgainstImportedHash(t *testing.T) {
	deployed := writeArchive(t, map[string]string{"main.wasm": "v1"})
	other := writeArchive(t, map[string]string{"main.wasm": "v2"})

	write := func(b []byte) string {
		p := filepath.Join(t.TempDir(), "pkg.tar.gz")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	deployedPath, otherPath := write(deployed), write(other)

	hash, err := packagehash.HashFile(deployedPath)
	if err != nil {
		t.Fatal(err)
	}
	imported := []Model{{SourceCodeHash: types.StringValue(hash)}}

	tests := []struct {
		name       string
		configured Model
		expected   bool
	}{
		{"matching filename, hash omitted", Model{Filename: types.StringValue(deployedPath)}, true},
		{"different filename, hash omitted", Model{Filename: types.StringValue(otherPath)}, false},
		{"matching content, hash omitted", Model{Content: types.StringValue(base64.StdEncoding.EncodeToString(deployed))}, true},
		{"different content, hash omitted", Model{Content: types.StringValue(base64.StdEncoding.EncodeToString(other))}, false},
		{"matching filename, unknown hash", Model{Filename: types.StringValue(deployedPath), SourceCodeHash: types.StringUnknown()}, true},
		{"different filename, unknown hash", Model{Filename: types.StringValue(otherPath), SourceCodeHash: types.StringUnknown()}, false},
		{"explicit matching hash is trusted", Model{Filename: types.StringValue(otherPath), SourceCodeHash: types.StringValue(hash)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Equal([]Model{tt.configured}, imported); got != tt.expected {
				t.Errorf("Equal(configured, imported) = %v, want %v", got, tt.expected)
			}
			if got := Equal(imported, []Model{tt.configured}); got != tt.expected {
				t.Errorf("Equal(imported, configured) = %v, want %v", got, tt.expected)
			}
		})
	}
}
