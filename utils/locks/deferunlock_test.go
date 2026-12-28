// Copyright 2026 Sonic Operations Ltd
// This file is part of the Sonic Client
//
// Sonic is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// Sonic is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with Sonic. If not, see <http://www.gnu.org/licenses/>.

package locks

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const module = "github.com/0xsoniclabs/sonic"

// unlockOf maps the checked lock methods to their unlock methods.
var unlockOf = map[string]string{
	"(*sync.Mutex).Lock":       "(*sync.Mutex).Unlock",
	"(*sync.Mutex).TryLock":    "(*sync.Mutex).Unlock",
	"(*sync.RWMutex).Lock":     "(*sync.RWMutex).Unlock",
	"(*sync.RWMutex).TryLock":  "(*sync.RWMutex).Unlock",
	"(*sync.RWMutex).RLock":    "(*sync.RWMutex).RUnlock",
	"(*sync.RWMutex).TryRLock": "(*sync.RWMutex).RUnlock",
	"(sync.Locker).Lock":       "(sync.Locker).Unlock",

	"(*" + module + "/utils/wgmutex.WgMutex).Lock":     "(*sync.RWMutex).Unlock",
	"(*" + module + "/utils/wgmutex.WgMutex).RLock":    "(*sync.RWMutex).RUnlock",
	"(*" + module + "/api/ethapi.AddrLocker).LockAddr": "(*" + module + "/api/ethapi.AddrLocker).UnlockAddr",
}

// lockImplementations lists the functions that are not checked, since they
// implement one half of a lock themselves.
var lockImplementations = map[string]bool{
	"(*" + module + "/utils/wgmutex.WgMutex).Lock":       true,
	"(*" + module + "/utils/wgmutex.WgMutex).RLock":      true,
	"(*" + module + "/api/ethapi.AddrLocker).LockAddr":   true,
	"(*" + module + "/api/ethapi.AddrLocker).UnlockAddr": true,
}

func TestLocks_AreReleasedByDefer(t *testing.T) {
	require.Empty(t, findUndeferredUnlocks(t, "./..."))
}

func TestFindUndeferredUnlocks_ReportsMarkedLines(t *testing.T) {
	const dir = "utils/locks/testdata/deferunlock"
	file, err := os.Open(filepath.Join("../..", dir, "deferunlock.go"))
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()

	var want []string
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		if _, message, found := strings.Cut(scanner.Text(), "// want: "); found {
			want = append(want, fmt.Sprintf("%s/deferunlock.go:%d: %s", dir, line, message))
		}
	}
	require.NoError(t, scanner.Err())
	require.ElementsMatch(t, want, findUndeferredUnlocks(t, "./"+dir))
}

// findUndeferredUnlocks lists the violations in the non-test code of the given
// packages, except for the integration test tooling in /tests.
func findUndeferredUnlocks(t *testing.T, packagePattern string) []string {
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	cmd := exec.Command("go", "list", "-deps", "-export", "-json=ImportPath,Dir,GoFiles,Export,DepOnly", packagePattern)
	cmd.Dir = root
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	require.NoError(t, err)

	fset := token.NewFileSet()
	exports := map[string]string{}
	compiled := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})

	var res []string
	for decoder := json.NewDecoder(bytes.NewReader(out)); decoder.More(); {
		var pkg struct {
			ImportPath, Dir, Export string
			GoFiles                 []string
			DepOnly                 bool
		}
		require.NoError(t, decoder.Decode(&pkg))
		exports[pkg.ImportPath] = pkg.Export // dependencies are listed first
		if pkg.DepOnly || strings.HasPrefix(pkg.ImportPath+"/", module+"/tests/") {
			continue
		}

		// Go only reruns a cached test if something it opened itself has changed.
		// Opening the directories makes it notice added files and packages.
		for dir := pkg.Dir; len(dir) >= len(root); dir = filepath.Dir(dir) {
			_, err := os.ReadDir(dir)
			require.NoError(t, err)
		}

		var files []*ast.File
		for _, name := range pkg.GoFiles {
			file, err := parser.ParseFile(fset, filepath.Join(pkg.Dir, name), nil, parser.SkipObjectResolution)
			require.NoError(t, err)
			files = append(files, file)
		}
		info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
		_, err := (&types.Config{Importer: compiled}).Check(pkg.ImportPath, fset, files, info)
		require.NoError(t, err)

		checkUnlocksAreDeferred(files, info, func(node ast.Node, message string) {
			pos := fset.Position(node.Pos())
			file, err := filepath.Rel(root, pos.Filename)
			require.NoError(t, err)
			res = append(res, fmt.Sprintf("%s:%d: %s", file, pos.Line, message))
		})
	}
	return res
}

// checkUnlocksAreDeferred reports every use of a lock or unlock method that is
// not part of a lock directly followed by its deferred unlock. A TryLock must be
// the condition of an if statement, and the unlock must directly follow on the
// path where it succeeded. Deferred unlocks in loops are reported as well, since
// they only run when the function returns.
func checkUnlocksAreDeferred(files []*ast.File, info *types.Info, report func(ast.Node, string)) {
	isUnlock := map[string]bool{}
	for _, unlock := range unlockOf {
		isUnlock[unlock] = true
	}
	methodName := func(expr ast.Expr) string {
		if selector, ok := expr.(*ast.SelectorExpr); ok {
			if method, ok := info.Uses[selector.Sel].(*types.Func); ok {
				return method.FullName()
			}
		}
		return ""
	}

	paired := map[ast.Expr]bool{}
	sameExpr := func(a, b ast.Expr) bool { return types.ExprString(a) == types.ExprString(b) }
	checkPair := func(lock *ast.CallExpr, next ast.Stmt) {
		deferred, ok := next.(*ast.DeferStmt)
		if !ok || lock == nil || unlockOf[methodName(lock.Fun)] == "" ||
			unlockOf[methodName(lock.Fun)] != methodName(deferred.Call.Fun) ||
			!sameExpr(lock.Fun.(*ast.SelectorExpr).X, deferred.Call.Fun.(*ast.SelectorExpr).X) ||
			!slices.EqualFunc(lock.Args, deferred.Call.Args, sameExpr) {
			return
		}
		paired[lock.Fun], paired[deferred.Call.Fun] = true, true
	}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.FuncDecl:
				function, ok := info.Defs[node.Name].(*types.Func)
				return !ok || !lockImplementations[function.FullName()]
			case *ast.SelectorExpr:
				if name := methodName(node); !paired[node] && (unlockOf[name] != "" || isUnlock[name]) {
					report(node.Sel, "not a lock directly followed by its deferred unlock")
				}
				return true
			case *ast.IfStmt:
				if body := node.Body.List; len(body) > 0 {
					checkPair(asCall(node.Cond), body[0])
				}
				return true
			case *ast.ForStmt, *ast.RangeStmt:
				ast.Inspect(node, func(inner ast.Node) bool {
					switch inner := inner.(type) {
					case *ast.FuncLit:
						return false
					case *ast.ForStmt, *ast.RangeStmt:
						return inner == node // nested loops are visited on their own
					case *ast.DeferStmt:
						if isUnlock[methodName(inner.Call.Fun)] {
							report(inner, "deferred unlock in a loop")
						}
					}
					return true
				})
				return true
			}

			statements := statementsOf(node)
			for i := 1; i < len(statements); i++ {
				checkPair(lockedAfter(statements[i-1]), statements[i])
			}
			return true
		})
	}
}

func statementsOf(node ast.Node) []ast.Stmt {
	switch node := node.(type) {
	case *ast.BlockStmt:
		return node.List
	case *ast.CaseClause:
		return node.Body
	case *ast.CommClause:
		return node.Body
	}
	return nil
}

// lockedAfter returns the lock call that has succeeded after the statement,
// which is either mu.Lock() or if !mu.TryLock() { return }.
func lockedAfter(statement ast.Stmt) *ast.CallExpr {
	switch statement := statement.(type) {
	case *ast.ExprStmt:
		if call := asCall(statement.X); call != nil {
			if method, ok := call.Fun.(*ast.SelectorExpr); ok && !strings.HasPrefix(method.Sel.Name, "Try") {
				return call
			}
		}
	case *ast.IfStmt:
		not, ok := statement.Cond.(*ast.UnaryExpr)
		if ok && not.Op == token.NOT && statement.Else == nil && endsWithReturn(statement.Body.List) {
			return asCall(not.X)
		}
	}
	return nil
}

func asCall(expr ast.Expr) *ast.CallExpr {
	call, _ := expr.(*ast.CallExpr)
	return call
}

func endsWithReturn(statements []ast.Stmt) bool {
	if len(statements) == 0 {
		return false
	}
	_, ok := statements[len(statements)-1].(*ast.ReturnStmt)
	return ok
}
