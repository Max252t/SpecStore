package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/Max252t/SpecStore/internal/repository"
	"github.com/Max252t/SpecStore/internal/service"
	"github.com/Max252t/SpecStore/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/mod/semver"
)

func TestRegistryPostgres(t *testing.T) {
	databaseURL, ok := os.LookupEnv("SPECSTORE_TEST_DATABASE_URL")
	if !ok {
		t.Skip("SPECSTORE_TEST_DATABASE_URL points to a PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	t.Cleanup(db.Close)
	if err := db.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(databaseURL); err != nil {
		t.Fatal(err)
	}
	t.Run("PostgreSQL SemVer ordering", func(t *testing.T) {
		checkSemverOrder(t, db)
	})

	name := "petstore-" + strings.ToLower(rand.Text())
	registry := service.NewRegistry(repository.NewPostgres(db))
	key, err := registry.CreateKey(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	keySum := sha256.Sum256([]byte(key))
	keyHash := hex.EncodeToString(keySum[:])
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.Exec(cleanup, "DELETE FROM services WHERE name = $1", name); err != nil {
			t.Error(err)
		}
		if _, err := db.Exec(cleanup, "DELETE FROM api_keys WHERE key_hash = $1", keyHash); err != nil {
			t.Error(err)
		}
	})
	router := New(slog.New(slog.NewTextHandler(io.Discard, nil)), db.Ping, registry)
	send := func(method, path, key, contentType string, body io.Reader, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, path, body)
		req.Header.Set("Content-Type", contentType)
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, want, response.Body)
		}
		return response
	}
	expectText := func(response *httptest.ResponseRecorder, text string) {
		t.Helper()
		if !strings.Contains(response.Body.String(), text) {
			t.Fatalf("response does not contain %q: %s", text, response.Body)
		}
	}

	servicePath := "/services/" + name
	docsPath := "/docs/" + name + "/1.10.0"
	specPath := servicePath + "/versions/1.10.0"
	payload := `{"name":"` + name + `","owner_team":"catalog","description":"Pets & more"}`
	send("POST", "/services", "", "application/json", strings.NewReader(payload), 401)
	send("POST", "/services", "wrong", "application/json", strings.NewReader(payload), 401)
	send("POST", "/services", key, "application/json", strings.NewReader(payload), 201)
	send("POST", "/services", key, "application/json", strings.NewReader(payload), 409)
	send("PATCH", servicePath, "", "application/json", strings.NewReader(`{"description":"Updated"}`), 401)
	expectText(send("PATCH", servicePath, key, "application/json", strings.NewReader(`{"description":"<b>Updated</b>"}`), 200), `"owner_team":"catalog"`)
	expectText(send("GET", "/services?limit=100&offset=0", "", "", nil, 200), name)
	send("GET", "/services?limit=0", "", "", nil, 400)
	expectText(send("GET", servicePath, "", "", nil, 200), `"versions":[]`)

	yamlSpec, err := os.ReadFile("../../examples/petstore.yaml")
	if err != nil {
		t.Fatal(err)
	}
	upload := func(key, version string, raw []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", "schema")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := form.WriteField("version", version); err != nil {
			t.Fatal(err)
		}
		if err := form.WriteField("changelog", "Initial contract"); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		return send("POST", servicePath+"/versions", key, form.FormDataContentType(), &body, want)
	}

	upload("", "1.10.0", yamlSpec, 401)
	expectText(upload(key, "1.10", yamlSpec, 400), "semantic version")
	expectText(upload(key, "1.10.0", []byte("openapi: ["), 400), `"details":[`)
	upload(key, "1.10.0", bytes.Repeat([]byte(" "), service.MaxFileBytes+1), 413)
	first := upload(key, "1.10.0", yamlSpec, 201)
	var metadata domain.Version
	if err := json.Unmarshal(first.Body.Bytes(), &metadata); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(yamlSpec)
	if metadata.ContentHash != hex.EncodeToString(sum[:]) || metadata.CreatedBy == "" ||
		metadata.CreatedAt.IsZero() || metadata.Changelog != "Initial contract" {
		t.Fatalf("invalid version audit metadata: %+v", metadata)
	}
	normalized := send("GET", specPath+"/spec.json", "", "", nil, 200).Body.Bytes()
	if !json.Valid(normalized) || !bytes.Contains(normalized, []byte(`#/components/schemas/Pet`)) {
		t.Fatalf("normalized spec lost its internal reference: %s", normalized)
	}
	olderSpec := bytes.Replace(normalized, []byte(`"/pets"`), []byte(`"/animals"`), 1)
	upload(key, "1.9.0", olderSpec, 201)
	upload(key, "1.10.0", normalized, 409)
	original := send("GET", specPath, "", "", nil, 200)
	if !bytes.Equal(original.Body.Bytes(), yamlSpec) || original.Header().Get("Content-Type") != "application/yaml" {
		t.Fatal("the raw specification was changed or served with the wrong media type")
	}
	rawJSON := send("GET", servicePath+"/versions/1.9.0", "", "", nil, 200)
	if rawJSON.Header().Get("Content-Type") != "application/json" || !bytes.Equal(rawJSON.Body.Bytes(), olderSpec) {
		t.Fatal("the raw JSON specification was changed or served with the wrong media type")
	}
	var versions []domain.Version
	response := send("GET", servicePath+"/versions", "", "", nil, 200)
	if err := json.Unmarshal(response.Body.Bytes(), &versions); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0].Version != "1.10.0" || versions[1].Version != "1.9.0" {
		t.Fatalf("unexpected version order: %+v", versions)
	}
	page := send("GET", servicePath+"/versions?limit=1&offset=1", "", "", nil, 200)
	if err := json.Unmarshal(page.Body.Bytes(), &versions); err != nil || len(versions) != 1 || versions[0].Version != "1.9.0" {
		t.Fatalf("unexpected version page: %+v, %v", versions, err)
	}
	var card domain.ServiceCard
	cardPage := send("GET", servicePath+"?limit=1", "", "", nil, 200)
	if err := json.Unmarshal(cardPage.Body.Bytes(), &card); err != nil || len(card.Versions) != 1 || card.Versions[0].Version != "1.10.0" {
		t.Fatalf("unexpected card page: %+v, %v", card, err)
	}
	expectText(send("GET", servicePath+"/versions?limit=1&offset=9", "", "", nil, 200), "[]")
	send("GET", servicePath+"/versions?limit=0", "", "", nil, 400)
	send("GET", servicePath+"?offset=-1", "", "", nil, 400)

	diffPath := servicePath + "/diff"
	comparison := diffPath + "?from=1.9.0&to=1.10.0"
	var diffResult domain.DiffResult
	if err := json.Unmarshal(send("GET", comparison, "", "", nil, 200).Body.Bytes(), &diffResult); err != nil {
		t.Fatal(err)
	}
	if diffResult.Service != name || diffResult.From != "1.9.0" || diffResult.To != "1.10.0" ||
		diffResult.Summary != (domain.DiffSummary{Breaking: 1, NonBreaking: 1}) || len(diffResult.Changes) != 2 {
		t.Fatalf("unexpected version diff: %+v", diffResult)
	}
	if change := diffResult.Changes[0]; change.Location != "/paths/~1animals" ||
		change.Kind != "path_removed" || change.Classification != domain.Breaking {
		t.Fatalf("expected a breaking removal of /animals, got %+v", change)
	}
	markdown := send("GET", comparison+"&format=markdown", "", "", nil, 200)
	if markdown.Header().Get("Content-Type") != "text/markdown; charset=utf-8" {
		t.Fatalf("incorrect Markdown content type: %s", markdown.Header().Get("Content-Type"))
	}
	expectText(markdown, "Breaking: 1")
	expectText(markdown, "path removed")
	expectText(send("GET", diffPath+"?from=1.9.0&to=1.9.0", "", "", nil, 200), `"changes":[]`)
	send("GET", diffPath+"?from=1.9.0", "", "", nil, 400)
	send("GET", comparison+"&format=xml", "", "", nil, 400)
	send("GET", diffPath+"?from=1.8.0&to=1.10.0", "", "", nil, 404)

	generatePath := specPath + "/generate"
	const goLanguage = `{"language":"go"}`
	send("POST", generatePath, "", "application/json", strings.NewReader(goLanguage), 401)
	expectText(send("POST", generatePath, key, "application/json", strings.NewReader(`{"language":"typescript"}`), 400), "unsupported_language")
	send("POST", servicePath+"/versions/1.8.0/generate", key, "application/json", strings.NewReader(goLanguage), 404)
	generated := send("POST", generatePath, key, "application/json", strings.NewReader(goLanguage), 200)
	if generated.Header().Get("Content-Type") != "application/zip" ||
		!strings.Contains(generated.Header().Get("Content-Disposition"), name+"-1.10.0-go-client.zip") {
		t.Fatalf("unexpected ZIP headers: %v", generated.Header())
	}
	repeated := send("POST", generatePath, key, "application/json", strings.NewReader(goLanguage), 200)
	if !bytes.Equal(generated.Body.Bytes(), repeated.Body.Bytes()) {
		t.Fatal("regenerating the same version changed the ZIP bytes")
	}

	portal := send("GET", "/docs", "", "", nil, 200)
	expectText(portal, docsPath)
	expectText(portal, "&lt;b&gt;Updated&lt;/b&gt;")
	redoc := send("GET", docsPath, "", "", nil, 200)
	expectText(redoc, `spec-url="`+specPath+`/spec.json"`)
	expectText(redoc, "redoc.standalone.js")

	send("DELETE", servicePath, "", "", nil, 401)
	send("DELETE", servicePath, key, "", nil, 204)
	send("GET", servicePath, "", "", nil, 404)
	send("GET", specPath, "", "", nil, 404)
	send("GET", docsPath, "", "", nil, 404)
	send("GET", comparison, "", "", nil, 404)
	send("POST", generatePath, key, "application/json", strings.NewReader(goLanguage), 404)
	upload(key, "1.11.0", yamlSpec, 404)
	if strings.Contains(send("GET", "/docs", "", "", nil, 200).Body.String(), name) {
		t.Fatal("deleted service is still listed in the documentation portal")
	}
	var savedVersions int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM spec_versions v JOIN services s ON s.id = v.service_id WHERE s.name = $1", name).Scan(&savedVersions); err != nil || savedVersions != 2 {
		t.Fatalf("soft delete did not preserve the two versions: count=%d, error=%v", savedVersions, err)
	}
	if _, err := db.Exec(ctx, "UPDATE api_keys SET is_active = false WHERE key_hash = $1", keyHash); err != nil {
		t.Fatal(err)
	}
	send("POST", "/services", key, "application/json", strings.NewReader(payload), 401)
	buildDownloadedClient(t, generated.Body.Bytes())
}

func checkSemverOrder(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	want := []string{
		"1.0.0", "1.9.0", "1.10.0", "1.10.0+build.2", "1.10.0+build.10", "1.10.0-rc.2",
		"1.10.0-rc.10", "1.10.0-rc.1.a", "1.10.0-rc.1", "1.10.0-z", "1.10.0-Z", "1.10.0-1",
		"1.10.0-x", "1.10.0-x-y", "1.10.0-x.y", "2000000000000000000000.1.1",
		"1000000000000000000000.40.1", "2.0.0-01", "invalid",
	}
	slices.SortFunc(want, func(a, b string) int {
		if order := semver.Compare("v"+b, "v"+a); order != 0 {
			return order
		}
		return strings.Compare(b, a)
	})
	input := slices.Clone(want)
	slices.Reverse(input)
	rows, err := db.Query(t.Context(), `SELECT version FROM unnest($1::text[]) AS versions(version)
		ORDER BY specstore_semver_key(version) COLLATE "C" DESC, version COLLATE "C" DESC`, input)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("PostgreSQL order %v did not match SemVer %v: %v", got, want, err)
	}
}

func buildDownloadedClient(t *testing.T, data []byte) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 2 || archive.File[0].Name != "go.mod" || archive.File[1].Name != "client.go" {
		t.Fatalf("unexpected generated ZIP layout: %v", archive.File)
	}
	dir := t.TempDir()
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		if err := errors.Join(err, reader.Close()); err != nil {
			t.Fatal(err)
		}
		if file.Name == "client.go" && !bytes.Contains(content, []byte("func (c *Client) ListPets(")) {
			t.Fatal("downloaded client is missing the Petstore GET operation")
		}
		if err := os.WriteFile(filepath.Join(dir, file.Name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("downloaded Go client failed to build: %v\n%s", err, output)
	}
}
