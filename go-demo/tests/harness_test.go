package tests

import (
	"testing"
	"time"

	"go.laravel.com/laraveltest"
)

// testDB is the SQLite file a test client opens unless it names another.
const testDB = "sqlite:storage/testing.sqlite"

// testEnv is the test app's environment; kv are key, value pairs that
// replace or add keys.
func testEnv(kv ...string) laraveltest.Option {
	env := map[string]string{
		"APP_ENV": "testing", "DATABASE_URL": testDB, "APP_URL": "http://localhost",
		"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
	}
	for i := 0; i+1 < len(kv); i += 2 {
		env[kv[i]] = kv[i+1]
	}

	return laraveltest.Env(env)
}

// seedScenario loads a golden scenario's input (blog, landing…) into
// client's database and travels to the scenario's now.
func seedScenario(t *testing.T, client *laraveltest.Client, scenario string) {
	t.Helper()
	var input goldenInput
	readJSON(t, fixtures+"/"+scenario+"/input.json", &input)
	now, err := time.Parse(time.RFC3339, input.Now)
	if err != nil {
		t.Fatal(err)
	}
	client.TravelTo(now)
	seed(t, client, input)
}
