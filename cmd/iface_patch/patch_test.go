package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPatchWasmobjIdempotent(t *testing.T) {
	src := `package wasm

import "cmd/internal/obj"

func f(p *obj.Prog, appendp func(*obj.Prog, obj.As, ...obj.Addr) *obj.Prog) {
	switch call.To.Type {
	case obj.TYPE_MEM:
		p = appendp(p, ACall, call.To)
	case obj.TYPE_NONE:
		p = appendp(p, AI64Const, constAddr(16))
		p = appendp(p, ACallIndirect)
	}
	switch jmp.To.Type {
	case obj.TYPE_NONE:
		p = appendp(p, AI64Const, constAddr(16))
		p = appendp(p, ACallIndirect)
	}
}
`
	for _, tc := range []struct{ version, source string }{
		{"go1.27", src},
		{"go1.28rc1", strings.ReplaceAll(src, "appendp(p, AI64Const, constAddr(16))", "appendIndirectIndex(p)")},
	} {
		t.Run(tc.version, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "wasmobj.go", tc.source, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			changed, err := patchWasmobj(fset, f, mustVer(tc.version))
			if err != nil {
				t.Fatal(err)
			}
			if !changed {
				t.Fatal("expected first patch to change file")
			}
			changed, err = patchWasmobj(fset, f, mustVer(tc.version))
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				t.Fatal("expected second patch to be idempotent")
			}
		})
	}
}

func TestPatchWasmobjWrongSiteCount(t *testing.T) {
	src := `package wasm

import "cmd/internal/obj"

func f(p *obj.Prog, appendp func(*obj.Prog, obj.As, ...obj.Addr) *obj.Prog) {
	switch call.To.Type {
	case obj.TYPE_NONE:
		p = appendp(p, AI64Const, constAddr(16))
		p = appendp(p, ACallIndirect)
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "wasmobj.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := patchWasmobj(fset, f, testVer()); err == nil {
		t.Fatal("expected error when only one CALL site is present")
	}
}

func TestPatchCompileFlagInserts(t *testing.T) {
	src := `package base

import (
	"cmd/internal/obj"
	"cmd/internal/objabi"
	"log"
)

type CmdFlags struct {
	ErrorURL bool "help:\"print url\""
	Cfg      struct{}
}

func ParseFlags() {
	registerFlags()
	objabi.Flagparse(usage)
	counter.CountFlags("compile/flag:", *flag.CommandLine)
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "flag.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchCompileFlag(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	changed, err = patchCompileFlag(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestPatchCompileFlagUpgradesOld(t *testing.T) {
	src := `package base

import (
	"cmd/internal/objabi"
	"log"
)

type CmdFlags struct {
	ErrorURL     bool "help:\"print url\""
	IfaceFuncval bool ` + "`help:\"treat tagged itab.Fun as MakeFunc funcval (goplus.ifacefuncval; wasm/arm64/amd64)\"`" + `
	Cfg          struct{}
}

func ParseFlags() {
	registerFlags()
	objabi.Flagparse(usage)
	counter.CountFlags("compile/flag:", *flag.CommandLine)
	if Flag.IfaceFuncval {
		if buildcfg.GOARCH != "wasm" && buildcfg.GOARCH != "arm64" && buildcfg.GOARCH != "amd64" {
			log.Fatal("-ifacefuncval is only supported on wasm, arm64, and amd64")
		}
		objabi.EnableIfaceFuncval = true
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "flag.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchCompileFlag(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected upgrade")
	}
	fn := funcDecl(f, "ParseFlags")
	stmt := stmtWithIdent(fn.Body, "EnableIfaceFuncval")
	if stmt == nil || !ifaceFuncvalBlockCurrent(stmt, testVer()) {
		t.Fatal("ParseFlags still missing 386")
	}
	if hasSelectorExpr(stmt, "wasm", "EnableIfaceFuncval") {
		t.Fatal("EnableIfaceFuncval must stay on objabi")
	}
	changed, err = patchCompileFlag(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent after upgrade")
	}
}

func TestPatchGoGcInserts(t *testing.T) {
	src := `package work

func (gcToolchain) gc() {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "gc.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchGoGc(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	if funcDecl(f, "ifaceFuncvalEnabled") == nil {
		t.Fatal("missing ifaceFuncvalEnabled func")
	}
	changed, err = patchGoGc(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestPatchGoGcRenamesOld(t *testing.T) {
	src := `package work

func wasmIfaceFuncval() bool { return false }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "gc.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchGoGc(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected rename")
	}
	if funcDecl(f, "wasmIfaceFuncval") != nil {
		t.Fatal("old name still present")
	}
	if funcDecl(f, "ifaceFuncvalEnabled") == nil {
		t.Fatal("missing ifaceFuncvalEnabled")
	}
}

func TestPatchGoInitInserts(t *testing.T) {
	src := `package work

func BuildInit() {
	modload.Init(ld)
	instrumentInit()
	buildModeInit()
	initCompilerConcurrencyPool()
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "init.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchGoInit(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	if !hasIdentExpr(funcDecl(f, "BuildInit").Body, "forcedGcflags") {
		t.Fatal("missing forcedGcflags")
	}
	if !hasIdentExpr(funcDecl(f, "BuildInit").Body, "forcedAsmflags") {
		t.Fatal("missing forcedAsmflags")
	}
	changed, err = patchGoInit(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestPatchGoInitRenamesOld(t *testing.T) {
	src := `package work

func BuildInit() {
	buildModeInit()
	if wasmIfaceFuncval() {
		forcedGcflags = append(forcedGcflags, "-ifacefuncval")
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "init.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchGoInit(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected rename")
	}
	if hasIdentExpr(funcDecl(f, "BuildInit").Body, "wasmIfaceFuncval") {
		t.Fatal("old name still present")
	}
	if !hasIdentExpr(funcDecl(f, "BuildInit").Body, "ifaceFuncvalEnabled") {
		t.Fatal("missing ifaceFuncvalEnabled")
	}
	if !hasIdentExpr(funcDecl(f, "BuildInit").Body, "forcedAsmflags") {
		t.Fatal("missing forcedAsmflags after upgrade")
	}
	changed, err = patchGoInit(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent after upgrade")
	}
}

func TestPatchGoInitAddsAsmflags(t *testing.T) {
	src := `package work

func BuildInit() {
	buildModeInit()
	if ifaceFuncvalEnabled() {
		forcedGcflags = append(forcedGcflags, "-ifacefuncval")
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "init.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchGoInit(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected asmflags upgrade")
	}
	if !hasIdentExpr(funcDecl(f, "BuildInit").Body, "forcedAsmflags") {
		t.Fatal("missing forcedAsmflags")
	}
	changed, err = patchGoInit(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent after asmflags upgrade")
	}
}

func testVer() versionData {
	return mustVer("go1.27")
}

func TestGoVersion(t *testing.T) {
	if _, err := goVersion("/no/such"); err == nil {
		t.Fatal("expected error")
	}
}

func TestPatchArm64SSA(t *testing.T) {
	src := `package arm64

import (
	"cmd/internal/obj"
	"cmd/internal/obj/arm64"
)

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.OpARM64CALLstatic, ssa.OpARM64CALLclosure, ssa.OpARM64CALLinter:
		s.Call(v)
	case ssa.OpARM64CALLtail, ssa.OpARM64CALLtailinter:
		s.TailCall(v)
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchArm64SSA(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	if funcDecl(f, "ssaGenIfaceFuncvalCall") == nil {
		t.Fatal("missing ssaGenIfaceFuncvalCall")
	}
	if funcDecl(f, "ssaGenIfaceFuncvalCallReg") == nil {
		t.Fatal("missing ssaGenIfaceFuncvalCallReg")
	}
	if funcDecl(f, "ssaGenIfaceFuncvalTailCall") == nil {
		t.Fatal("missing ssaGenIfaceFuncvalTailCall")
	}
	if dedicatedCaseHasIdent(f, "OpARM64CALLinter", "Call") {
		t.Fatal("CALLinter still uses stock s.Call")
	}
	if dedicatedCaseHasIdent(f, "OpARM64CALLtailinter", "TailCall") {
		t.Fatal("CALLtailinter still uses stock s.TailCall")
	}
	if !dedicatedCaseHasIdent(f, "OpARM64CALLtailinter", "ssaGenIfaceFuncvalTailCall") {
		t.Fatal("CALLtailinter missing ssaGenIfaceFuncvalTailCall")
	}
	changed, err = patchArm64SSA(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestPatchArm64SSAUpgradeOld(t *testing.T) {
	src := `package arm64

import (
	"cmd/internal/obj/arm64"
	"cmd/internal/objabi"
)

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.OpARM64CALLstatic, ssa.OpARM64CALLclosure:
		s.Call(v)
	case ssa.OpARM64CALLinter:
		ssaGenIfaceFuncvalCall(s, v)
		s.Call(v)
	case ssa.OpARM64CALLtail:
		s.TailCall(v)
	case ssa.OpARM64CALLtailinter:
		ssaGenIfaceFuncvalCall(s, v)
		s.TailCall(v)
	}
}

func ssaGenIfaceFuncvalCall(s *ssagen.State, v *ssa.Value) {
	if !objabi.EnableIfaceFuncval {
		return
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchArm64SSA(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected upgrade")
	}
	if funcDecl(f, "ssaGenIfaceFuncvalCallReg") == nil {
		t.Fatal("missing ssaGenIfaceFuncvalCallReg after upgrade")
	}
	if dedicatedCaseHasIdent(f, "OpARM64CALLinter", "Call") {
		t.Fatal("upgraded CALLinter still uses stock s.Call")
	}
	if dedicatedCaseHasIdent(f, "OpARM64CALLtailinter", "TailCall") {
		t.Fatal("upgraded CALLtailinter still uses stock s.TailCall")
	}
	if !dedicatedCaseHasIdent(f, "OpARM64CALLtailinter", "ssaGenIfaceFuncvalTailCall") {
		t.Fatal("upgraded CALLtailinter missing ssaGenIfaceFuncvalTailCall")
	}
	fn := funcDecl(f, "ssaGenIfaceFuncvalCallReg")
	if fn == nil || !hasIdentExpr(fn, "REG_R20") {
		t.Fatal("helper missing R20 path for REGCTXT")
	}
	changed, err = patchArm64SSA(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent after upgrade")
	}
}

func dedicatedCaseHasIdent(f *ast.File, op, ident string) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		cc, ok := n.(*ast.CaseClause)
		if !ok || len(cc.List) != 1 || !selectorInList(cc.List, op) {
			return true
		}
		if hasIdentExpr(cc, ident) {
			found = true
		}
		return true
	})
	return found
}

func TestArm64SSAHandlesREGCTXT(t *testing.T) {
	for _, ver := range []string{"go1.25", "go1.26", "go1.27", "go1.28rc1"} {
		src := mustVer(ver).read("arm64_ssa.go")
		for _, want := range []string{"ssaGenIfaceFuncvalCallReg", "REGCTXT", "REG_R20"} {
			if !strings.Contains(src, want) {
				t.Errorf("%s missing %s", ver, want)
			}
		}
	}
}

func TestArm64SnippetsIdenticalAcrossVersions(t *testing.T) {
	base := mustVer("go1.25")
	for _, name := range []string{"arm64_ssa.go", "arm64_callinter.go", "arm64_calltailinter.go"} {
		want := base.read(name)
		for _, ver := range []string{"go1.26", "go1.27", "go1.28rc1"} {
			got := mustVer(ver).read(name)
			if got != want {
				t.Errorf("%s/%s differs from go1.25", ver, name)
			}
		}
	}
}

func TestPatchArm64SSAMissingLayout(t *testing.T) {
	src := `package arm64

import "cmd/internal/obj/arm64"

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.OpARM64CALLstatic:
		s.Call(v)
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	_, err = patchArm64SSA(fset, f, testVer())
	if err == nil {
		t.Fatal("expected error when CALL cases are missing")
	}
}

func TestPatchAsmArm64(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/asm_arm64.s"
	old := testVer().bytes("arm64_callfn_old.s")
	src := "TEXT x(SB), $0\n" + string(old) + "RET\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	changed, err := patchAsmReplace(path, old, testVer().bytes("arm64_callfn_new.s"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	changed, err = patchAsmReplace(path, old, testVer().bytes("arm64_callfn_new.s"), false)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestPatchAmd64SSA(t *testing.T) {
	src := `package amd64

import (
	"cmd/internal/obj"
	"cmd/internal/obj/x86"
)

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.OpAMD64CALLstatic, ssa.OpAMD64CALLtail, ssa.OpAMD64CALLtailinter:
		s.Call(v)
	case ssa.OpAMD64CALLclosure, ssa.OpAMD64CALLinter:
		s.Call(v)
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patchAmd64SSA(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	if funcDecl(f, "ssaGenIfaceFuncvalCall") == nil {
		t.Fatal("missing ssaGenIfaceFuncvalCall")
	}
	changed, err = patchAmd64SSA(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestPatchAmd64SSARC1(t *testing.T) {
	src := `package amd64
import "cmd/internal/obj/x86"
func f() {
	switch v.Op {
	case ssaop.OpAMD64CALLstatic, ssaop.OpAMD64CALLtail, ssaop.OpAMD64CALLtailinter:
		s.TailCall(v)
	case ssaop.OpAMD64CALLclosure, ssaop.OpAMD64CALLinter:
		s.Call(v)
	}
}`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ssa.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	v := mustVer("go1.28rc1")
	if changed, err := patchAmd64SSA(fset, f, v); err != nil || !changed {
		t.Fatalf("patch: changed=%t, err=%v", changed, err)
	}
	found := 0
	ast.Inspect(f, func(n ast.Node) bool {
		cc, ok := n.(*ast.CaseClause)
		if ok && (selectorInList(cc.List, "OpAMD64CALLinter") || selectorInList(cc.List, "OpAMD64CALLtailinter")) {
			found++
			if len(cc.List) != 1 || !isIdent(cc.List[0].(*ast.SelectorExpr).X, "ssaop") || !hasIdentExpr(cc, "vzeroupperBeforeCall") {
				t.Error("indirect call case must preserve ssaop and the SIMD preamble")
			}
		}
		return true
	})
	if found != 2 {
		t.Fatalf("found %d indirect call cases, want 2", found)
	}
	if changed, err := patchAmd64SSA(fset, f, v); err != nil || changed {
		t.Fatalf("second patch: changed=%t, err=%v", changed, err)
	}
}

func TestPatchAmd64SSAMissingLayout(t *testing.T) {
	src := `package amd64

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.OpAMD64CALLstatic:
		s.Call(v)
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	_, err = patchAmd64SSA(fset, f, testVer())
	if err == nil {
		t.Fatal("expected error when CALL cases are missing")
	}
}

func TestPatchAsmAmd64(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/asm_amd64.s"
	old := testVer().bytes("amd64_callfn_old.s")
	src := "TEXT x(SB), $0\n" + string(old) + "RET\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	changed, err := patchAsmReplace(path, old, testVer().bytes("amd64_callfn_new.s"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	changed, err = patchAsmReplace(path, old, testVer().bytes("amd64_callfn_new.s"), false)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestPatch386SSA(t *testing.T) {
	src := `package x86

import "cmd/internal/obj/x86"

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.Op386CALLstatic, ssa.Op386CALLclosure, ssa.Op386CALLinter:
		s.Call(v)
	case ssa.Op386CALLtail, ssa.Op386CALLtailinter:
		s.TailCall(v)
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := patch386SSA(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	if funcDecl(f, "ssaGenIfaceFuncvalCall") == nil {
		t.Fatal("missing ssaGenIfaceFuncvalCall")
	}
	changed, err = patch386SSA(fset, f, testVer())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestPatch386SSAMissingLayout(t *testing.T) {
	src := `package x86

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.Op386CALLstatic:
		s.Call(v)
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	_, err = patch386SSA(fset, f, testVer())
	if err == nil {
		t.Fatal("expected error when CALL cases are missing")
	}
}

func TestPatchAsm386(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/asm_386.s"
	old := testVer().bytes("386_callfn_old.s")
	src := "TEXT x(SB), $0\n" + string(old) + "RET\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	changed, err := patchAsmReplace(path, old, testVer().bytes("386_callfn_new.s"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected change")
	}
	changed, err = patchAsmReplace(path, old, testVer().bytes("386_callfn_new.s"), false)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected idempotent")
	}
}

func TestLoadVersion(t *testing.T) {
	if _, err := loadVersion("go1.0.0"); err == nil {
		t.Fatal("expected unsupported version")
	}
	for _, tc := range []struct{ in, want string }{
		{"go1.25", "go1.25"},
		{"go1.25.0", "go1.25"},
		{"go1.25.10", "go1.25"},
		{"go1.25.14", "go1.25"},
		{"go1.26", "go1.26"},
		{"go1.26.0", "go1.26"},
		{"go1.26.3", "go1.26"},
		{"go1.26.8", "go1.26"},
		{"go1.27", "go1.27"},
		{"go1.27.0", "go1.27"},
		{"go1.27.1", "go1.27"},
		{"go1.28rc1", "go1.28rc1"},
	} {
		v, err := loadVersion(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if v.ver != tc.want {
			t.Fatalf("%s resolved to %s, want %s", tc.in, v.ver, tc.want)
		}
	}
	if _, err := loadVersion("go1.25.14rc1"); err == nil {
		t.Fatal("expected unsupported go1.25.14rc1")
	}
	if _, err := loadVersion("go1.26.8rc1"); err == nil {
		t.Fatal("expected unsupported go1.26.8rc1")
	}
	if _, err := loadVersion("go1.27.1rc1"); err == nil {
		t.Fatal("expected unsupported go1.27.1rc1")
	}
	for _, ver := range []string{"go1.28rc2", "go1.28", "go1.28.0"} {
		if _, err := loadVersion(ver); err == nil {
			t.Errorf("expected unsupported version %s", ver)
		}
	}
}

func mustVer(name string) versionData {
	v, err := loadVersion(name)
	if err != nil {
		panic(err)
	}
	return v
}

func noTailinterVers() []string {
	return []string{"go1.25", "go1.26"}
}

func TestPatchAmd64SSANoTailinter(t *testing.T) {
	src := `package amd64

import "cmd/internal/obj/x86"

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.OpAMD64CALLstatic, ssa.OpAMD64CALLtail:
		s.Call(v)
	case ssa.OpAMD64CALLclosure, ssa.OpAMD64CALLinter:
		s.Call(v)
	}
}
`
	for _, ver := range noTailinterVers() {
		t.Run(ver, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			v := mustVer(ver)
			changed, err := patchAmd64SSA(fset, f, v)
			if err != nil {
				t.Fatal(err)
			}
			if !changed {
				t.Fatal("expected change")
			}
			if funcDecl(f, "ssaGenIfaceFuncvalCall") == nil {
				t.Fatal("missing helper")
			}
			if hasIdentExpr(f, "OpAMD64CALLtailinter") {
				t.Fatalf("%s must not introduce CALLtailinter", ver)
			}
			changed, err = patchAmd64SSA(fset, f, v)
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				t.Fatal("expected idempotent")
			}
		})
	}
}

func TestPatchArm64SSANoTailinter(t *testing.T) {
	src := `package arm64

import "cmd/internal/obj/arm64"

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.OpARM64CALLstatic, ssa.OpARM64CALLclosure, ssa.OpARM64CALLinter:
		s.Call(v)
	case ssa.OpARM64CALLtail:
		s.TailCall(v)
	}
}
`
	for _, ver := range noTailinterVers() {
		t.Run(ver, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			v := mustVer(ver)
			changed, err := patchArm64SSA(fset, f, v)
			if err != nil {
				t.Fatal(err)
			}
			if !changed {
				t.Fatal("expected change")
			}
			if hasIdentExpr(f, "OpARM64CALLtailinter") {
				t.Fatalf("%s must not introduce CALLtailinter", ver)
			}
			changed, err = patchArm64SSA(fset, f, v)
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				t.Fatal("expected idempotent")
			}
		})
	}
}

func TestPatch386SSANoTailinter(t *testing.T) {
	src := `package x86

import "cmd/internal/obj/x86"

func ssaGenValue(s *ssagen.State, v *ssa.Value) {
	switch v.Op {
	case ssa.Op386CALLstatic, ssa.Op386CALLclosure, ssa.Op386CALLinter:
		s.Call(v)
	case ssa.Op386CALLtail:
		s.TailCall(v)
	}
}
`
	for _, ver := range noTailinterVers() {
		t.Run(ver, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "ssa.go", src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			v := mustVer(ver)
			changed, err := patch386SSA(fset, f, v)
			if err != nil {
				t.Fatal(err)
			}
			if !changed {
				t.Fatal("expected change")
			}
			if hasIdentExpr(f, "Op386CALLtailinter") {
				t.Fatalf("%s must not introduce CALLtailinter", ver)
			}
			changed, err = patch386SSA(fset, f, v)
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				t.Fatal("expected idempotent")
			}
		})
	}
}

func TestPatchAsmFlagsNoStd(t *testing.T) {
	src := `package flags

import (
	"cmd/internal/obj"
	"cmd/internal/objabi"
	"flag"
	"fmt"
)

var (
	Shared  = flag.Bool("shared", false, "shared")
	Spectre = flag.String("spectre", "", "spectre")
)

func Parse() {
	objabi.Flagparse(Usage)
	if flag.NArg() == 0 {
		flag.Usage()
	}
}
`
	for _, ver := range noTailinterVers() {
		t.Run(ver, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "flags.go", src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			v := mustVer(ver)
			changed, err := patchAsmFlags(fset, f, v)
			if err != nil {
				t.Fatal(err)
			}
			if !changed {
				t.Fatal("expected change")
			}
			if !hasIdent(f, "IfaceFuncval") {
				t.Fatal("missing IfaceFuncval flag")
			}
			if !hasIdentExpr(funcDecl(f, "Parse").Body, "EnableIfaceFuncval") {
				t.Fatal("Parse missing EnableIfaceFuncval")
			}
			changed, err = patchAsmFlags(fset, f, v)
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				t.Fatal("expected idempotent")
			}
		})
	}
}

func TestHasStringLit(t *testing.T) {
	src := `package p
func f() { x := base.Tool("asm") }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "t.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !hasStringLit(f, "asm") {
		t.Fatal("want string lit asm")
	}
	if strings.Contains(src, "ifacefuncval") {
		t.Fatal("fixture should be unpatched")
	}
}

func TestPatchTFlagSnippets(t *testing.T) {
	cases := [][2]string{
		{"iface_ifn_old.txt", "iface_ifn_new.txt"},
		{"reflect_method_old.txt", "reflect_method_new.txt"},
	}
	for _, ver := range []string{"go1.25", "go1.28rc1"} {
		v := mustVer(ver)
		pairs := cases
		if ver != "go1.28rc1" {
			pairs = append(pairs, [2]string{"iface_ifn_ptr_old.txt", "iface_ifn_ptr_new.txt"})
		}
		for _, pair := range pairs {
			path := filepath.Join(t.TempDir(), pair[0]+".go")
			if err := os.WriteFile(path, v.bytes(pair[0]), 0o644); err != nil {
				t.Fatal(err)
			}
			changed, err := patchAsmReplace(path, v.bytes(pair[0]), v.bytes(pair[1]), false)
			if err != nil {
				t.Fatalf("%s: %v", pair[0], err)
			}
			if !changed {
				t.Fatalf("expected %s to change", pair[0])
			}
			out, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(out, v.bytes(pair[1])) {
				t.Fatalf("patched %s missing rewrite:\n%s", pair[0], out)
			}
			changed, err = patchAsmReplace(path, v.bytes(pair[0]), v.bytes(pair[1]), false)
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				t.Fatalf("expected %s rewrite to be idempotent", pair[0])
			}
		}
	}
}

func TestPatchAsmReplaceRejectsAmbiguousState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ambiguous.s")
	old := []byte("old sequence\n")
	new := []byte("new sequence\n")
	for _, src := range [][]byte{
		append(append([]byte{}, old...), old...),
		append(append([]byte{}, old...), new...),
		append(append([]byte{}, new...), new...),
		[]byte("neither sequence\n"),
	} {
		if err := os.WriteFile(path, src, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := patchAsmReplace(path, old, new, false); err == nil {
			t.Fatalf("expected ambiguous state error for %q", src)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, src) {
			t.Fatalf("file changed after rejected patch: got %q, want %q", got, src)
		}
	}
}

func TestRestorePatchFiles(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.go")
	created := filepath.Join(dir, "created.go")
	if err := os.WriteFile(existing, []byte("original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalInfo, err := os.Stat(existing)
	if err != nil {
		t.Fatal(err)
	}
	backups := []fileBackup{
		{path: existing, data: []byte("original\n"), mode: originalInfo.Mode(), exists: true},
		{path: created},
	}
	if err := os.WriteFile(existing, []byte("patched\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(created, []byte("generated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := restorePatchFiles(backups); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original\n" {
		t.Fatalf("restored content = %q", got)
	}
	info, err := os.Stat(existing)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != originalInfo.Mode().Perm() {
		t.Fatalf("restored mode = %v, want %v", info.Mode().Perm(), originalInfo.Mode().Perm())
	}
	if _, err := os.Stat(created); !os.IsNotExist(err) {
		t.Fatalf("generated file still exists or stat failed: %v", err)
	}
}

func TestUpgradePreviousRC1(t *testing.T) {
	v := mustVer("go1.28rc1")
	old := testVer() // The previous RC1 patch used the same four-architecture gates.
	const oldHelp = "treat tagged itab.Fun as MakeFunc funcval (goplus.ifacefuncval; wasm/arm64/amd64/386)"
	compile := strings.Replace(old.read("compile.go"), "func _()", "type CmdFlags struct { IfaceFuncval bool `help:\""+oldHelp+"\"` }\nfunc ParseFlags()", 1)
	asm := strings.Replace(old.read("asm.go"), "func _()", "import (\"internal/buildcfg\"; \"log\")\nvar IfaceFuncval = flag.Bool(\"ifacefuncval\", false, \""+oldHelp+"\")\nfunc Parse()", 1)
	const site = `switch target.To.Type { case obj.TYPE_NONE: p = unwrapIfaceFuncvalPC(p, appendp); p = appendIndirectIndex(p) }`
	wasm := old.read("wasmobj.go") + "\nfunc sites() {\n" + site + "\n" + site + "\n}\n"
	for _, tc := range []struct {
		name, src string
		fn        patchFunc
		want      []string
	}{
		{"compile", compile, patchCompileFlag, []string{`"wasm32"`, ifaceFuncvalHelp}},
		{"asm", asm, patchAsmFlags, []string{`"wasm32"`, ifaceFuncvalHelp}},
		{"gc", old.read("gc.go"), patchGoGc, []string{`"wasm32"`}},
		{"wasmobj", wasm, patchWasmobj, []string{`"internal/buildcfg"`, `"wasm32"`, "AI64Load32U", "AI64Shl"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name+".go")
			if err := os.WriteFile(path, []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			if changed, err := patchFile(path, tc.fn, v, false); err != nil || !changed {
				t.Fatalf("upgrade: changed=%t, err=%v", changed, err)
			}
			out, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !bytes.Contains(out, []byte(want)) {
					t.Errorf("missing %q after upgrade", want)
				}
			}
			if bytes.Contains(out, []byte(oldHelp)) {
				t.Error("obsolete flag help remains")
			}
			if changed, err := patchFile(path, tc.fn, v, false); err != nil || changed {
				t.Fatalf("second patch: changed=%t, err=%v", changed, err)
			}
		})
	}
}

func TestUpgradePreviousRC1Reflect(t *testing.T) {
	v := mustVer("go1.28rc1")
	for _, op := range patchOperations(v) {
		if op.rel != "src/reflect/value.go" {
			continue
		}
		path := filepath.Join(t.TempDir(), "value.go")
		if err := os.WriteFile(path, v.bytes("reflect_method_previous.txt"), 0o644); err != nil {
			t.Fatal(err)
		}
		if changed, err := op.apply(path, false); err != nil || !changed {
			t.Fatalf("upgrade: changed=%t, err=%v", changed, err)
		}
		out, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out, v.bytes("reflect_method_new.txt")) {
			t.Fatal("reflect upgrade did not produce the current fragment")
		}
		if changed, err := op.apply(path, false); err != nil || changed {
			t.Fatalf("second patch: changed=%t, err=%v", changed, err)
		}
		return
	}
	t.Fatal("missing reflect operation")
}
