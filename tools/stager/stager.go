package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	oldModule = "agy-unlocker"
	newModule = "app"
)

// pkgMap maps internal package paths relative to the repository root to opaque
// package paths in the staged release build tree.
var pkgMap = map[string]string{
	"internal/cert":     "internal/k1",
	"internal/config":   "internal/k2",
	"internal/launcher": "internal/k3",
	"internal/proxy":    "internal/k4",
	"internal/rewrite":  "internal/k5",
	"internal/ui":       "internal/k6",
	"internal/upstream": "internal/k7",
	"internal/vault":    "internal/k8",
}

// pkgShort maps each internal package's Go package identifier to its opaque
// short package name.
var pkgShort = map[string]string{
	"cert":     "k1",
	"config":   "k2",
	"launcher": "k3",
	"proxy":    "k4",
	"rewrite":  "k5",
	"ui":       "k6",
	"upstream": "k7",
	"vault":    "k8",
}

// symbolMap maps revealing internal symbol identifiers to opaque names so
// .gopclntab / reflection metadata does not expose business terminology.
var symbolMap = map[string]string{
	"ProcessPayload":            "P01",
	"IsInitPath":                "P02",
	"IsStreamPath":              "P03",
	"ClassifyRoute":             "P04",
	"Decompress":                "P05",
	"handleInnerHTTP":           "h01",
	"handleEntryHTTP":           "h02",
	"handleConnect":             "h03",
	"shouldHandleHost":          "h04",
	"recordInitStatus":          "h05",
	"recordSimpleEvent":         "h06",
	"recordChatStatus":          "h07",
	"noticeMainConnected":       "h08",
	"noticeAuthTunnel":          "h09",
	"SyncWSLListeners":          "H10",
	"EffectiveProxyURL":         "H11",
	"DetectClientExe":           "L01",
	"IsClientRunning":           "L02",
	"BuildShellExports":         "L03",
	"buildChildEnv":             "l03",
	"mergeWSLEnv":               "l04",
	"wslVarBase":                "l05",
	"parseSingletonLockPID":     "l06",
	"resolveMacOSAppBinary":     "l07",
	"extractPlistBundleExec":    "l08",
	"resolveLaunchPath":         "l09",
	"ProbeRemoteTLS":            "U01",
	"ReadSystemProxy":           "U02",
	"DialTunnel":                "U03",
	"DetectWSLHostIPs":          "U06",
	"IsWSLMirroredMode":         "U07",
	"ParseWSLMirroredConfig":    "U08",
	"CanDialTCP":                "U09",
	"DecodeConfigText":          "U10",
	"DetectConfiguredWSLDistro": "U11",
	"ProbeWSLGatewayIP":         "U12",
	"ParseProcNetRouteGateway":  "U13",
	"IsLocalInterfaceIP":        "U14",
	"dialHTTPConnect":           "u04",
	"dialSOCKS5":                "u05",
	"readGnomeSystemProxy":      "u06",
	"readKDESystemProxy":        "u07",
	"parseKDEKioslaverc":        "u08",
	"readMacOSSystemProxy":      "u09",
	"parseScutilProxy":          "u10",
	"GetCertificateForHost":     "C01",
	"EnsureCA":                  "C02",
	"StatusSnapshot":            "S01",
	"DiagLevel":                 "D01",
	"DiagWaiting":               "D02",
	"DiagSuccess":               "D03",
	"DiagPending":               "D04",
	"DiagRejected":              "D05",
}

// TransformSource parses Go source code into an AST and rewrites only true Go
// syntax nodes (package declarations, import paths, unshadowed imported package
// qualifiers, and mapped symbol identifiers). String literals, raw strings,
// rune literals, struct tags, comments, chained field selectors, and shadowed
// local variables are never rewritten.
func TransformSource(filename string, src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filename, err)
	}

	if newPkg, ok := pkgShort[file.Name.Name]; ok {
		file.Name.Name = newPkg
	}

	// Rewrite import paths and collect unaliased internal package bindings
	// visible in this file's scope.
	filePkgMap := make(map[string]string)
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		prefix := oldModule + "/"
		if !strings.HasPrefix(importPath, prefix) {
			continue
		}
		rel := strings.TrimPrefix(importPath, prefix)
		newRel, ok := pkgMap[rel]
		if !ok {
			continue
		}
		imp.Path.Value = strconv.Quote(newModule + "/" + newRel)

		// Only unaliased imports expose the default package identifier in
		// SelectorExpr.X; aliased, blank ("_"), and dot (".") imports do not.
		if imp.Name == nil {
			oldShort := rel[strings.LastIndex(rel, "/")+1:]
			if newShort, ok := pkgShort[oldShort]; ok {
				filePkgMap[oldShort] = newShort
			}
		}
	}

	r := &astRewriter{
		filePkgMap: filePkgMap,
		symbolMap:  symbolMap,
	}
	r.rewriteFile(file)

	var buf bytes.Buffer
	if err := format.Node(&buf, fset, file); err != nil {
		return nil, fmt.Errorf("format %s: %w", filename, err)
	}

	out := buf.Bytes()
	if impliedTag := impliedOSBuildTag(filename, file); impliedTag != "" {
		out = append([]byte(impliedTag+"\n\n"), out...)
	}
	return out, nil
}

// impliedOSBuildTag preserves Go's implicit GOOS/GOARCH filename build
// constraints (e.g., *_windows.go, *_linux_arm64.go, *_amd64.go) when staging
// renames the file to an opaque filename and the source has no explicit
// //go:build or // +build directive before the package clause.
func impliedOSBuildTag(filename string, file *ast.File) string {
	for _, cg := range file.Comments {
		if cg.Pos() >= file.Package {
			continue
		}
		for _, c := range cg.List {
			if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) {
				return ""
			}
		}
	}
	base := strings.TrimSuffix(filepath.Base(filename), ".go")
	parts := strings.Split(base, "_")
	if len(parts) < 2 {
		return ""
	}
	knownOS := map[string]bool{"windows": true, "linux": true, "darwin": true, "freebsd": true}
	knownArch := map[string]bool{"amd64": true, "arm64": true, "386": true, "arm": true}

	last := parts[len(parts)-1]
	if knownArch[last] {
		if len(parts) >= 3 && knownOS[parts[len(parts)-2]] {
			return "//go:build " + parts[len(parts)-2] + " && " + last
		}
		return "//go:build " + last
	}
	if knownOS[last] {
		return "//go:build " + last
	}
	return ""
}

type astRewriter struct {
	filePkgMap map[string]string
	symbolMap  map[string]string
	scopes     []map[string]bool
}

func (r *astRewriter) pushScope() {
	r.scopes = append(r.scopes, make(map[string]bool))
}

func (r *astRewriter) popScope() {
	r.scopes = r.scopes[:len(r.scopes)-1]
}

func (r *astRewriter) declare(ident *ast.Ident) {
	if ident == nil || ident.Name == "" || ident.Name == "_" || len(r.scopes) == 0 {
		return
	}
	r.scopes[len(r.scopes)-1][ident.Name] = true
}

func (r *astRewriter) isShadowed(name string) bool {
	for i := len(r.scopes) - 1; i >= 0; i-- {
		if r.scopes[i][name] {
			return true
		}
	}
	return false
}

func (r *astRewriter) renameSymbolIdent(ident *ast.Ident) {
	if ident == nil {
		return
	}
	if newSym, ok := r.symbolMap[ident.Name]; ok {
		ident.Name = newSym
	}
}

func (r *astRewriter) rewriteFile(file *ast.File) {
	for _, decl := range file.Decls {
		r.rewriteDecl(decl, false)
	}
}

func (r *astRewriter) rewriteDecl(decl ast.Decl, declareLocal bool) {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		r.renameSymbolIdent(d.Name)

		// Receiver, parameter, and result types are evaluated in the enclosing
		// scope (outside the function body), while their names shadow imported
		// package identifiers only inside the function body.
		r.rewriteFieldListTypes(d.Recv)
		r.rewriteFieldListTypes(d.Type.TypeParams)
		r.rewriteFieldListTypes(d.Type.Params)
		r.rewriteFieldListTypes(d.Type.Results)

		if d.Body != nil {
			r.pushScope()
			r.declareFieldListNames(d.Recv)
			r.declareFieldListNames(d.Type.TypeParams)
			r.declareFieldListNames(d.Type.Params)
			r.declareFieldListNames(d.Type.Results)
			r.rewriteStmtList(d.Body.List)
			r.popScope()
		}

	case *ast.GenDecl:
		if d.Tok == token.IMPORT {
			return
		}
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.ValueSpec:
				r.rewriteExpr(s.Type)
				for _, v := range s.Values {
					r.rewriteExpr(v)
				}
				for _, name := range s.Names {
					r.renameSymbolIdent(name)
					if declareLocal {
						r.declare(name)
					}
				}
			case *ast.TypeSpec:
				r.renameSymbolIdent(s.Name)
				if declareLocal {
					r.declare(s.Name)
				}
				r.pushScope()
				r.rewriteFieldListTypes(s.TypeParams)
				r.declareFieldListNames(s.TypeParams)
				r.rewriteExpr(s.Type)
				r.popScope()
			}
		}
	}
}

func (r *astRewriter) rewriteFieldListTypes(fl *ast.FieldList) {
	if fl == nil {
		return
	}
	for _, f := range fl.List {
		r.rewriteExpr(f.Type)
	}
}

func (r *astRewriter) declareFieldListNames(fl *ast.FieldList) {
	if fl == nil {
		return
	}
	for _, f := range fl.List {
		for _, name := range f.Names {
			r.renameSymbolIdent(name)
			r.declare(name)
		}
	}
}

func (r *astRewriter) rewriteStmtList(stmts []ast.Stmt) {
	for _, st := range stmts {
		r.rewriteStmt(st)
	}
}

func (r *astRewriter) rewriteStmt(stmt ast.Stmt) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BadStmt, *ast.EmptyStmt, *ast.BranchStmt:
		// BranchStmt.Label is a label, never a package or mapped symbol.
		return

	case *ast.DeclStmt:
		r.rewriteDecl(s.Decl, true)

	case *ast.LabeledStmt:
		// Keep s.Label untouched.
		r.rewriteStmt(s.Stmt)

	case *ast.ExprStmt:
		r.rewriteExpr(s.X)

	case *ast.SendStmt:
		r.rewriteExpr(s.Chan)
		r.rewriteExpr(s.Value)

	case *ast.IncDecStmt:
		r.rewriteExpr(s.X)

	case *ast.AssignStmt:
		if s.Tok == token.DEFINE {
			// In `x := pkg.Fn()`, RHS is evaluated before LHS binds `x`.
			for _, rhs := range s.Rhs {
				r.rewriteExpr(rhs)
			}
			for _, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					r.renameSymbolIdent(id)
					r.declare(id)
				} else {
					r.rewriteExpr(lhs)
				}
			}
		} else {
			for _, lhs := range s.Lhs {
				r.rewriteExpr(lhs)
			}
			for _, rhs := range s.Rhs {
				r.rewriteExpr(rhs)
			}
		}

	case *ast.GoStmt:
		r.rewriteExpr(s.Call)

	case *ast.DeferStmt:
		r.rewriteExpr(s.Call)

	case *ast.ReturnStmt:
		for _, res := range s.Results {
			r.rewriteExpr(res)
		}

	case *ast.BlockStmt:
		r.pushScope()
		r.rewriteStmtList(s.List)
		r.popScope()

	case *ast.IfStmt:
		r.pushScope()
		r.rewriteStmt(s.Init)
		r.rewriteExpr(s.Cond)
		r.rewriteStmt(s.Body)
		r.rewriteStmt(s.Else)
		r.popScope()

	case *ast.SwitchStmt:
		r.pushScope()
		r.rewriteStmt(s.Init)
		r.rewriteExpr(s.Tag)
		r.rewriteStmt(s.Body)
		r.popScope()

	case *ast.TypeSwitchStmt:
		r.pushScope()
		r.rewriteStmt(s.Init)
		var boundIdent *ast.Ident
		if assign, ok := s.Assign.(*ast.AssignStmt); ok && assign.Tok == token.DEFINE {
			for _, rhs := range assign.Rhs {
				r.rewriteExpr(rhs)
			}
			if len(assign.Lhs) == 1 {
				if id, ok := assign.Lhs[0].(*ast.Ident); ok {
					r.renameSymbolIdent(id)
					boundIdent = id
				}
			}
		} else {
			r.rewriteStmt(s.Assign)
		}
		if s.Body != nil {
			for _, st := range s.Body.List {
				cc, ok := st.(*ast.CaseClause)
				if !ok {
					r.rewriteStmt(st)
					continue
				}
				// Case type list is evaluated before the type-switch variable
				// enters the case body scope (per Go spec).
				for _, expr := range cc.List {
					r.rewriteExpr(expr)
				}
				r.pushScope()
				r.declare(boundIdent)
				r.rewriteStmtList(cc.Body)
				r.popScope()
			}
		}
		r.popScope()

	case *ast.CaseClause:
		for _, expr := range s.List {
			r.rewriteExpr(expr)
		}
		r.pushScope()
		r.rewriteStmtList(s.Body)
		r.popScope()

	case *ast.SelectStmt:
		r.rewriteStmt(s.Body)

	case *ast.CommClause:
		r.pushScope()
		r.rewriteStmt(s.Comm)
		r.rewriteStmtList(s.Body)
		r.popScope()

	case *ast.ForStmt:
		r.pushScope()
		r.rewriteStmt(s.Init)
		r.rewriteExpr(s.Cond)
		r.rewriteStmt(s.Post)
		r.rewriteStmt(s.Body)
		r.popScope()

	case *ast.RangeStmt:
		r.pushScope()
		// Range expression X is evaluated before loop variables are declared.
		r.rewriteExpr(s.X)
		if s.Tok == token.DEFINE {
			if id, ok := s.Key.(*ast.Ident); ok {
				r.renameSymbolIdent(id)
				r.declare(id)
			} else {
				r.rewriteExpr(s.Key)
			}
			if id, ok := s.Value.(*ast.Ident); ok {
				r.renameSymbolIdent(id)
				r.declare(id)
			} else {
				r.rewriteExpr(s.Value)
			}
		} else {
			r.rewriteExpr(s.Key)
			r.rewriteExpr(s.Value)
		}
		r.rewriteStmt(s.Body)
		r.popScope()
	}
}

func (r *astRewriter) rewriteExpr(expr ast.Expr) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.BadExpr, *ast.BasicLit:
		// String, raw string, rune, and numeric literals are never rewritten.
		return

	case *ast.Ident:
		r.renameSymbolIdent(e)

	case *ast.SelectorExpr:
		// Only a bare identifier on the left of '.' can be an imported package
		// qualifier; chained selectors (a.proxy.b) have a *ast.SelectorExpr
		// as X and are never confused with package names.
		if xIdent, ok := e.X.(*ast.Ident); ok {
			if newPkg, isPkg := r.filePkgMap[xIdent.Name]; isPkg && !r.isShadowed(xIdent.Name) {
				xIdent.Name = newPkg
			} else {
				r.renameSymbolIdent(xIdent)
			}
		} else {
			r.rewriteExpr(e.X)
		}
		r.renameSymbolIdent(e.Sel)

	case *ast.Ellipsis:
		r.rewriteExpr(e.Elt)

	case *ast.FuncLit:
		r.rewriteFieldListTypes(e.Type.TypeParams)
		r.rewriteFieldListTypes(e.Type.Params)
		r.rewriteFieldListTypes(e.Type.Results)
		if e.Body != nil {
			r.pushScope()
			r.declareFieldListNames(e.Type.TypeParams)
			r.declareFieldListNames(e.Type.Params)
			r.declareFieldListNames(e.Type.Results)
			r.rewriteStmtList(e.Body.List)
			r.popScope()
		}

	case *ast.CompositeLit:
		r.rewriteExpr(e.Type)
		for _, elt := range e.Elts {
			r.rewriteExpr(elt)
		}

	case *ast.ParenExpr:
		r.rewriteExpr(e.X)

	case *ast.IndexExpr:
		r.rewriteExpr(e.X)
		r.rewriteExpr(e.Index)

	case *ast.IndexListExpr:
		r.rewriteExpr(e.X)
		for _, idx := range e.Indices {
			r.rewriteExpr(idx)
		}

	case *ast.SliceExpr:
		r.rewriteExpr(e.X)
		r.rewriteExpr(e.Low)
		r.rewriteExpr(e.High)
		r.rewriteExpr(e.Max)

	case *ast.TypeAssertExpr:
		r.rewriteExpr(e.X)
		r.rewriteExpr(e.Type)

	case *ast.CallExpr:
		r.rewriteExpr(e.Fun)
		for _, arg := range e.Args {
			r.rewriteExpr(arg)
		}

	case *ast.StarExpr:
		r.rewriteExpr(e.X)

	case *ast.UnaryExpr:
		r.rewriteExpr(e.X)

	case *ast.BinaryExpr:
		r.rewriteExpr(e.X)
		r.rewriteExpr(e.Y)

	case *ast.KeyValueExpr:
		r.rewriteExpr(e.Key)
		r.rewriteExpr(e.Value)

	case *ast.ArrayType:
		r.rewriteExpr(e.Len)
		r.rewriteExpr(e.Elt)

	case *ast.StructType:
		if e.Fields != nil {
			for _, f := range e.Fields.List {
				for _, name := range f.Names {
					r.renameSymbolIdent(name)
				}
				r.rewriteExpr(f.Type)
				// f.Tag (*ast.BasicLit) is intentionally untouched.
			}
		}

	case *ast.FuncType:
		r.rewriteFieldListTypes(e.TypeParams)
		r.rewriteFieldListTypes(e.Params)
		r.rewriteFieldListTypes(e.Results)

	case *ast.InterfaceType:
		if e.Methods != nil {
			for _, m := range e.Methods.List {
				for _, name := range m.Names {
					r.renameSymbolIdent(name)
				}
				r.rewriteExpr(m.Type)
			}
		}

	case *ast.MapType:
		r.rewriteExpr(e.Key)
		r.rewriteExpr(e.Value)

	case *ast.ChanType:
		r.rewriteExpr(e.Value)
	}
}

func deterministicObfName(idx int, relKey string) string {
	sum := sha256.Sum256([]byte(relKey))
	return fmt.Sprintf("f_%02d_%s.go", idx, hex.EncodeToString(sum[:2]))
}

func readGoVersion(srcRoot string) string {
	data, err := os.ReadFile(filepath.Join(srcRoot, "go.mod"))
	if err != nil {
		return "1.23"
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" {
			return fields[1]
		}
	}
	return "1.23"
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// StageTree stages an AST-obfuscated copy of the repository into dstRoot ready
// for `go build -trimpath ./cmd/main`.
func StageTree(srcRoot, dstRoot string, includeSyso bool) error {
	if err := os.MkdirAll(dstRoot, 0o755); err != nil {
		return err
	}
	goVer := readGoVersion(srcRoot)
	goMod := fmt.Sprintf("module %s\n\ngo %s\n", newModule, goVer)
	if err := os.WriteFile(filepath.Join(dstRoot, "go.mod"), []byte(goMod), 0o644); err != nil {
		return err
	}

	// Stage cmd/agy-unlocker -> cmd/main
	cmdSrc := filepath.Join(srcRoot, "cmd", "agy-unlocker")
	cmdDst := filepath.Join(dstRoot, "cmd", "main")
	if err := os.MkdirAll(cmdDst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(cmdSrc)
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	cmdIdx := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		srcPath := filepath.Join(cmdSrc, name)
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			raw, err := os.ReadFile(srcPath)
			if err != nil {
				return err
			}
			out, err := TransformSource(name, raw)
			if err != nil {
				return err
			}
			dstName := deterministicObfName(cmdIdx, "cmd/agy-unlocker/"+name)
			cmdIdx++
			if err := os.WriteFile(filepath.Join(cmdDst, dstName), out, 0o644); err != nil {
				return err
			}
		} else if includeSyso && strings.HasSuffix(name, ".syso") {
			if err := copyFile(srcPath, filepath.Join(cmdDst, name)); err != nil {
				return err
			}
		}
	}

	// Stage internal/* -> internal/k1..k8 in deterministic order.
	oldPkgs := make([]string, 0, len(pkgMap))
	for oldRel := range pkgMap {
		oldPkgs = append(oldPkgs, oldRel)
	}
	sort.Strings(oldPkgs)

	for _, oldRel := range oldPkgs {
		newRel := pkgMap[oldRel]
		srcDir := filepath.Join(srcRoot, filepath.FromSlash(oldRel))
		dstDir := filepath.Join(dstRoot, filepath.FromSlash(newRel))
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			return err
		}
		dirEntries, err := os.ReadDir(srcDir)
		if err != nil {
			return err
		}
		sort.Slice(dirEntries, func(i, j int) bool { return dirEntries[i].Name() < dirEntries[j].Name() })
		idx := 0
		for _, e := range dirEntries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(srcDir, name))
			if err != nil {
				return err
			}
			out, err := TransformSource(name, raw)
			if err != nil {
				return err
			}
			dstName := deterministicObfName(idx, oldRel+"/"+name)
			idx++
			if err := os.WriteFile(filepath.Join(dstDir, dstName), out, 0o644); err != nil {
				return err
			}
		}
	}

	return nil
}
