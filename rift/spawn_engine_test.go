package rift_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/achird-labs/rift-go/rift"
)

// TestSpawnWithAPIKeyAuthenticates runs against a real engine binary. It pins the admin key end to
// end: the flag Spawn passes must start the engine, and the header Connect sends must be the one
// the engine checks.
func TestSpawnWithAPIKeyAuthenticates(t *testing.T) {
	if os.Getenv(rift.EnvBinary) == "" {
		t.Skip("set RIFT_BINARY to run against a real engine")
	}
	ctx := t.Context()

	eng, err := rift.Spawn(ctx, rift.SpawnOptions{APIKey: "s3cret"})
	if err != nil {
		t.Fatalf("Spawn with an API key: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close() })

	if _, err := eng.Config(ctx); err != nil {
		t.Fatalf("Config with the key: %v", err)
	}

	for name, key := range map[string]string{"no key": "", "wrong key": "nope"} {
		t.Run(name, func(t *testing.T) {
			other, err := rift.Connect(eng.AdminURL(), rift.RemoteOptions{APIKey: key})
			if err != nil {
				t.Fatalf("Connect: %v", err)
			}
			t.Cleanup(func() { _ = other.Close() })

			_, err = other.Config(ctx)
			var ee *rift.EngineError
			if !errors.As(err, &ee) || ee.Code != 401 {
				t.Errorf("Config = %v, want an EngineError with code 401", err)
			}
		})
	}
}

// TestSpawnWithScriptsDirAdmitsALookupUnderIt pins SpawnOptions.ScriptsDir end to end. From engine
// 0.23.0 an admin-API imposter's lookup reads CSV files only under --scripts-dir and is refused
// with a 400 without one (rift#1617); the flag Spawn passes must be the one that admits it.
func TestSpawnWithScriptsDirAdmitsALookupUnderIt(t *testing.T) {
	if os.Getenv(rift.EnvBinary) == "" {
		t.Skip("set RIFT_BINARY to run against a real engine")
	}
	ctx := t.Context()

	dir := t.TempDir()
	csv := filepath.Join(dir, "products.csv")
	if err := os.WriteFile(csv, []byte("id,name\n7,widget\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	eng, err := rift.Spawn(ctx, rift.SpawnOptions{ScriptsDir: dir})
	if err != nil {
		t.Fatalf("Spawn with a scripts dir: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close() })

	doc := fmt.Sprintf(`{"protocol":"http","stubs":[{"responses":[{
		"is":{"statusCode":200,"body":"${row}[name]"},
		"_behaviors":{"lookup":{
			"key":{"from":{"query":"id"},"using":{"method":"regex","selector":".*"}},
			"fromDataSource":{"csv":{"path":%q,"keyColumn":"id"}},
			"into":"${row}"}}}]}]}`, csv)
	imp, err := rift.ImposterFromJSON([]byte(doc))
	if err != nil {
		t.Fatalf("parse imposter: %v", err)
	}
	port, err := eng.CreateImposter(ctx, imp)
	if err != nil {
		t.Fatalf("create an imposter whose lookup reads under ScriptsDir: %v", err)
	}

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/?id=7", port)) //nolint:noctx // test
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "widget" {
		t.Errorf("lookup body = %q, want %q", body, "widget")
	}
}
