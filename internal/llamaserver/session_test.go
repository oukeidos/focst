package llamaserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeLauncher struct{ starts, stops int }

func (m *fakeLauncher) Ensure(ctx context.Context, c LaunchConfig) (ManagedServer, func(context.Context) error, error) {
	m.starts++
	return ManagedServer{BaseURL: c.BaseURL, Config: c, Owned: c.Mode == ModeStart}, func(context.Context) error { m.stops++; return nil }, nil
}

func TestSessionOwnershipAndReuse(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":[{"id":"demo"}]}`) }))
	defer srv.Close()
	launcher := &fakeLauncher{}
	s := NewSession(launcher)
	c := LaunchConfig{Mode: ModeStart, ModelAlias: "demo", BaseURL: srv.URL, Profile: "before"}
	if _, err := s.Start(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Profile = "after"
	if s.NeedsRestart(c) {
		t.Fatal("renaming a preset requires a restart")
	}
	_, release, err := s.Ensure(ctx, c)
	if err != nil || launcher.starts != 1 {
		t.Fatal(launcher, err)
	}
	if s.Stop(ctx) == nil {
		t.Fatal("active lease could be stopped")
	}
	if err = release(ctx); err != nil || launcher.stops != 0 {
		t.Fatal(launcher, err)
	}
	c.CtxSize = 8192
	if !s.NeedsRestart(c) {
		t.Fatal("changed context did not request a restart")
	}
	_, release, err = s.Ensure(ctx, c)
	if err != nil || launcher.stops != 1 || launcher.starts != 2 {
		t.Fatal(launcher, err)
	}
	for range 2 {
		if err = release(ctx); err != nil {
			t.Fatal(err)
		}
	}
	c.Mode = ModeExternal
	_, release, err = s.Ensure(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if release(ctx) != nil || s.Stop(ctx) != nil || launcher.stops != 2 {
		t.Fatal("external server touched", launcher)
	}
}

func TestMTPProfileAndGPUChecks(t *testing.T) {
	p := DefaultProfile()
	p.Launch.CtxSize = 10240
	p.Launch.MTP = true
	p.Launch.GPUOnly = true
	p.Launch.CacheType = "q8_0"
	p.Launch.Reasoning = "off"
	p.Launch.ModelPath = "my.gguf"
	if p.Validate() == nil {
		t.Fatal("missing draft accepted")
	}
	p.Launch.MTPPath = "mtp.gguf"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	args, _ := BuildArgs(p.Launch)
	for _, want := range []string{"--ctx-size 10240", "--gpu-layers all", "--fit off", "--cache-type-v q8_0", "--spec-draft-type-k q8_0", "--reasoning off", "--spec-type draft-mtp", "--spec-draft-model mtp.gguf"} {
		if !strings.Contains(strings.Join(args, " "), want) {
			t.Error(want)
		}
	}
	path := filepath.Join(t.TempDir(), "test.log")
	const main = "offloaded 61/61 layers to GPU\n"
	const draft = "offloaded 5/5 layers to GPU\n"
	for _, c := range []struct {
		current string
		ok      bool
	}{{"", false}, {main, false}, {main + "offloaded 3/5 layers to GPU", false}, {main + draft, true}} {
		if err := os.WriteFile(path, []byte(main+draft+c.current), 0600); err != nil {
			t.Fatal(err)
		}
		if err := verifyGPULayers(path, int64(len(main+draft)), true); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.current, err)
		}
	}
}

func TestPortConflictAndCanceledStartup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"unrelated"}]}`)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	if err := ensurePortFree("127.0.0.1", port); err == nil {
		t.Fatal("occupied port accepted")
	}
	c := LaunchConfig{BaseURL: srv.URL, ModelAlias: "unrelated", LoadTimeout: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := waitReady(ctx, c, make(chan error)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	c.LoadTimeout = 20 * time.Millisecond
	if _, err := waitReady(context.Background(), c, make(chan error)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if status, err := Probe(context.Background(), c.BaseURL); err != nil || !status.HasModel(c.ModelAlias) {
		t.Fatal("external server should be unaffected", err)
	}
}
