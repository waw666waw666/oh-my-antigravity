package main

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransformSource_PreservesGnomeSchemasAndLiterals(t *testing.T) {
	src := `//go:build !windows

package upstream

// proxy.Start and ProcessPayload must stay in comments.
/* upstream.Resolve and config.Store in block comment */
func sample() {
	schemas := []struct {
		schema string ` + "`json:\"proxy.Start\"`" + `
		scheme string
	}{
		{"org.gnome.system.proxy.https", "http"},
		{"org.gnome.system.proxy.http", "http"},
		{"org.gnome.system.proxy.socks", "socks5"},
	}
	_ = schemas
	const msg = "call proxy.Start at https://proxy.example.com and agy-unlocker/internal/proxy"
	const raw = ` + "`proxy.Start raw org.gnome.system.proxy.https`" + `
	const q1 = '"'
	const q2 = '\''
	_, _, _, _ = msg, raw, q1, q2
}
`
	outBytes, err := TransformSource("sysproxy_linux.go", []byte(src))
	if err != nil {
		t.Fatalf("TransformSource failed: %v", err)
	}
	out := string(outBytes)

	mustContain := []string{
		"//go:build !windows\n\npackage k7",
		`"org.gnome.system.proxy.https"`,
		`"org.gnome.system.proxy.http"`,
		`"org.gnome.system.proxy.socks"`,
		"`json:\"proxy.Start\"`",
		`"call proxy.Start at https://proxy.example.com and agy-unlocker/internal/proxy"`,
		"`proxy.Start raw org.gnome.system.proxy.https`",
		`const q1 = '"'`,
		`const q2 = '\''`,
		`// proxy.Start and ProcessPayload must stay in comments.`,
		`/* upstream.Resolve and config.Store in block comment */`,
	}
	for _, want := range mustContain {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q\n--- output ---\n%s", want, out)
		}
	}
	if strings.Contains(out, "k4.") {
		t.Errorf("unexpected k4. rewrite in output:\n%s", out)
	}
}

func TestTransformSource_ImportsAndPackageQualifiers(t *testing.T) {
	src := `package main

import (
	"agy-unlocker/internal/proxy"
	mycfg "agy-unlocker/internal/config"
	_ "agy-unlocker/internal/vault"
)

func run() {
	_, _ = proxy.Start(proxy.Options{})
	_ = mycfg.DefaultSettings()
	_ = proxy.DiagSuccess
}
`
	outBytes, err := TransformSource("main.go", []byte(src))
	if err != nil {
		t.Fatalf("TransformSource failed: %v", err)
	}
	out := string(outBytes)

	mustContain := []string{
		`"app/internal/k4"`,
		`mycfg "app/internal/k2"`,
		`_ "app/internal/k8"`,
		`k4.Start(k4.Options{})`,
		`mycfg.DefaultSettings()`,
		`k4.D03`,
	}
	for _, want := range mustContain {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q\n--- output ---\n%s", want, out)
		}
	}
}

func TestTransformSource_DoesNotRewriteChainedFieldsOrUnimportedVars(t *testing.T) {
	src := `package main

import "agy-unlocker/internal/proxy"

type holder struct {
	proxy  struct{ Stop func() }
	config struct{ Port int }
}

func use(h holder, config struct{ Port int }) {
	h.proxy.Stop()
	_ = h.config.Port
	_ = config.Port
	_ = proxy.DiagPending
}
`
	outBytes, err := TransformSource("chain.go", []byte(src))
	if err != nil {
		t.Fatalf("TransformSource failed: %v", err)
	}
	out := string(outBytes)

	mustContain := []string{
		"h.proxy.Stop()",
		"_ = h.config.Port",
		"_ = config.Port",
		"_ = k4.D04",
	}
	for _, want := range mustContain {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q\n--- output ---\n%s", want, out)
		}
	}
}

func TestTransformSource_ScopeShadowing(t *testing.T) {
	src := `package main

import (
	"agy-unlocker/internal/config"
	"agy-unlocker/internal/proxy"
)

func paramShadow(config config.Settings) string {
	return config.UpstreamMode
}

func shortDeclAndBlockShadow(items []struct{ Addr string }, x any) {
	config := config.DefaultSettings()
	_ = config.UpstreamMode

	if proxy := x; proxy != nil {
		_ = proxy
	}
	_ = proxy.DiagWaiting

	for _, proxy := range items {
		_ = proxy.Addr
	}
	_ = proxy.DiagSuccess

	switch proxy := x.(type) {
	case *proxy.Server:
		_ = proxy.EffectiveProxyURL()
	}
}
`
	outBytes, err := TransformSource("shadow.go", []byte(src))
	if err != nil {
		t.Fatalf("TransformSource failed: %v", err)
	}
	out := string(outBytes)

	mustContain := []string{
		"func paramShadow(config k2.Settings) string",
		"return config.UpstreamMode",
		"config := k2.DefaultSettings()",
		"_ = config.UpstreamMode",
		"_ = k4.D02",
		"_ = proxy.Addr",
		"_ = k4.D03",
		"case *k4.Server:",
		"_ = proxy.H11()",
	}
	for _, want := range mustContain {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q\n--- output ---\n%s", want, out)
		}
	}
}

func TestTransformSource_SynthesizesImpliedOSBuildTag(t *testing.T) {
	cases := []struct {
		filename string
		src      string
		prefix   string
	}{
		{
			filename: "helper_windows.go",
			src:      "package launcher\n\nfunc f() {}\n",
			prefix:   "//go:build windows\n\npackage k3",
		},
		{
			filename: "helper_linux_arm64.go",
			src:      "package launcher\n\n// //go:build comment after package does not count\nfunc f() {}\n",
			prefix:   "//go:build linux && arm64\n\npackage k3",
		},
		{
			filename: "helper_amd64.go",
			src:      "package launcher\n\nfunc f() {}\n",
			prefix:   "//go:build amd64\n\npackage k3",
		},
	}
	for _, tc := range cases {
		outBytes, err := TransformSource(tc.filename, []byte(tc.src))
		if err != nil {
			t.Fatalf("TransformSource(%s) failed: %v", tc.filename, err)
		}
		if !strings.HasPrefix(string(outBytes), tc.prefix) {
			t.Fatalf("%s: expected prefix %q, got:\n%s", tc.filename, tc.prefix, string(outBytes))
		}
	}
}

func TestStageTree_RealRepoInvariants(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	stageDir := t.TempDir()
	if err := StageTree(repoRoot, stageDir, false); err != nil {
		t.Fatalf("StageTree failed: %v", err)
	}

	requiredLiterals := map[string]bool{
		`"org.gnome.system.proxy.https"`: false,
		`"org.gnome.system.proxy.http"`:  false,
		`"org.gnome.system.proxy.socks"`: false,
		`agy-launcher.desktop`:           false,
		`"scutil"`:                       false,
		`AppIcon.icns`:                   false,
		`"launch.command"`:               false,
	}

	fset := token.NewFileSet()
	goFiles := 0
	err = filepath.WalkDir(stageDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		goFiles++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, path, raw, parser.ParseComments)
		if err != nil {
			t.Errorf("staged file %s failed to parse: %v", path, err)
			return nil
		}
		for _, imp := range file.Imports {
			if strings.Contains(imp.Path.Value, "agy-unlocker/") {
				t.Errorf("unrewritten internal import %s in %s", imp.Path.Value, path)
			}
		}
		text := string(raw)
		if strings.Contains(text, "org.gnome.system.k4") {
			t.Errorf("corrupted gsettings schema found in %s", path)
		}
		for lit := range requiredLiterals {
			if strings.Contains(text, lit) {
				requiredLiterals[lit] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk staged tree: %v", err)
	}
	if goFiles < 15 {
		t.Fatalf("expected >= 15 staged .go files, got %d", goFiles)
	}
	for lit, found := range requiredLiterals {
		if !found {
			t.Errorf("expected staged repo to preserve literal %s", lit)
		}
	}
}
