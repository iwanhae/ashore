package dockerctx

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestEnsureCreatesUpdatesAndSelects(t *testing.T) {
	origLook, origRun, origEnv := lookDocker, runDocker, envLookup
	t.Cleanup(func() {
		lookDocker, runDocker, envLookup = origLook, origRun, origEnv
	})

	lookDocker = func() (string, error) { return "/usr/local/bin/docker", nil }
	envLookup = func(string) string { return "" }

	var calls []string
	active := "default"
	ashoreHost := ""

	runDocker = func(args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		switch {
		case len(args) >= 2 && args[0] == "context" && args[1] == "show":
			return active, nil
		case len(args) >= 3 && args[0] == "context" && args[1] == "inspect" && args[2] == ContextName:
			if ashoreHost == "" {
				return "", errors.New("not found")
			}
			return ashoreHost, nil
		case len(args) >= 3 && args[0] == "context" && args[1] == "create":
			ashoreHost = strings.TrimPrefix(args[len(args)-1], "host=")
			return ContextName, nil
		case len(args) >= 3 && args[0] == "context" && args[1] == "update":
			ashoreHost = strings.TrimPrefix(args[len(args)-1], "host=")
			return ContextName, nil
		case len(args) >= 3 && args[0] == "context" && args[1] == "use":
			active = args[2]
			return active, nil
		case len(args) >= 4 && args[0] == "context" && args[1] == "rm":
			ashoreHost = ""
			return ContextName, nil
		}
		return "", errors.New("unexpected call")
	}

	// First Ensure creates and selects.
	info, err := Ensure("/tmp/a/docker.sock")
	if err != nil {
		t.Fatal(err)
	}
	if !info.ActiveIsAshore("/tmp/a/docker.sock") {
		t.Fatalf("info = %+v", info)
	}

	// Second Ensure with same socket is a no-op (only inspect calls).
	calls = nil
	if _, err := Ensure("/tmp/a/docker.sock"); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls {
		if strings.Contains(c, "create") || strings.Contains(c, "update") || strings.Contains(c, "use") {
			t.Fatalf("unexpected mutating call on idempotent Ensure: %v", calls)
		}
	}

	// Changing socket updates endpoint.
	calls = nil
	if _, err := Ensure("/tmp/b/docker.sock"); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(calls, func(s string) bool { return strings.HasPrefix(s, "context update ") }) {
		t.Fatalf("expected update call, got %v", calls)
	}

	// Remove switches back to default and removes ashore.
	calls = nil
	if err := Remove(); err != nil {
		t.Fatal(err)
	}
	if active != "default" || ashoreHost != "" {
		t.Fatalf("after remove: active=%q host=%q", active, ashoreHost)
	}
}

func TestEnsureMissingDocker(t *testing.T) {
	origLook := lookDocker
	t.Cleanup(func() { lookDocker = origLook })
	lookDocker = func() (string, error) { return "", errors.New("not found") }

	if _, err := Ensure("/tmp/docker.sock"); !errors.Is(err, ErrNoDocker) {
		t.Fatalf("err = %v, want ErrNoDocker", err)
	}
}
