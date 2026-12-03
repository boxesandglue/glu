package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/go-lua"
)

// writeModule creates dir/name with the given Lua source.
func writeModule(t *testing.T, dir, name, src string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// requireValue runs `return require(name).value` in a state set up like
// the CLI does it and returns the result or the Lua error.
func requireValue(t *testing.T, safe bool, searchPath []string, name string) (string, error) {
	t.Helper()
	l := lua.NewState()
	makeSetupLua(safe, searchPath)(l)
	if err := lua.DoString(l, `result = require("`+name+`").value`); err != nil {
		return "", err
	}
	l.Global("result")
	s, _ := l.ToString(-1)
	return s, nil
}

func TestRequireFromSearchPath(t *testing.T) {
	one, two := t.TempDir(), t.TempDir()
	writeModule(t, one, "first.lua", `return { value = "one" }`)
	writeModule(t, two, "first.lua", `return { value = "two" }`)
	writeModule(t, two, "pkg/init.lua", `return { value = "init" }`)
	sp := []string{one, two}

	for _, tc := range []struct{ name, want string }{
		{"first", "one"}, // the first directory wins
		{"pkg", "init"},  // ?/init.lua
	} {
		got, err := requireValue(t, false, sp, tc.name)
		if err != nil {
			t.Fatalf("require(%q): %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("require(%q).value = %q; want %q", tc.name, got, tc.want)
		}
	}
}

// --safe keeps require() restricted to the preloaded glu modules, a
// search path or not.
func TestRequireFromSearchPathSafe(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "first.lua", `return { value = "one" }`)
	_, err := requireValue(t, true, []string{dir}, "first")
	if err == nil || !strings.Contains(err.Error(), "not available in --safe mode") {
		t.Errorf("require in --safe mode: got %v, want the sandbox error", err)
	}
}

// The search path goes in front; $LUA_PATH (or the default ./?.lua)
// stays behind it.
func TestPackagePathKeepsLuaPath(t *testing.T) {
	t.Setenv("LUA_PATH", "/from/env/?.lua")
	dir := t.TempDir()
	l := lua.NewState()
	makeSetupLua(false, []string{dir})(l)
	if err := lua.DoString(l, `result = package.path`); err != nil {
		t.Fatal(err)
	}
	l.Global("result")
	got, _ := l.ToString(-1)
	want := filepath.Join(dir, "?.lua") + ";" + filepath.Join(dir, "?", "init.lua") + ";/from/env/?.lua"
	if got != want {
		t.Errorf("package.path = %q; want %q", got, want)
	}
}
