package generator_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Max252t/SpecStore/internal/generator"
	"github.com/Max252t/SpecStore/internal/openapi"
)

func TestGoClientArchive(t *testing.T) {
	raw, err := os.ReadFile("testdata/contract.yaml")
	if err != nil {
		t.Fatal(err)
	}
	normalized, details, err := openapi.Normalize(t.Context(), raw)
	if err != nil || len(details) != 0 {
		t.Fatalf("invalid fixture: %v, %v", details, err)
	}
	doc, err := openapi.Load(t.Context(), normalized)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := generator.GoClient(t.Context(), "petstore", doc)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		again, err := generator.GoClient(t.Context(), "petstore", doc)
		if err != nil || !bytes.Equal(archive, again) {
			t.Fatalf("generation must be byte-for-byte deterministic: %v", err)
		}
	}

	zipped, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zipped.File) != 2 || zipped.File[0].Name != "go.mod" || zipped.File[1].Name != "client.go" {
		t.Fatalf("unexpected archive entries: %+v", zipped.File)
	}
	dir := t.TempDir()
	for _, file := range zipped.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		if err := errors.Join(err, reader.Close()); err != nil {
			t.Fatal(err)
		}
		if file.Name == "client.go" && strings.Contains(string(data), "func (c *Client) PatchPet(") {
			t.Fatal("generated PATCH operation outside the Go MVP")
		}
		if err := os.WriteFile(filepath.Join(dir, file.Name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	exercise, err := os.ReadFile("testdata/client_test.go.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "client_test.go"), exercise, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off")
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated client failed to compile or run: %v\n%s", err, data)
	}
}
