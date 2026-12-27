package desktop

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// TestEveryBindingChecksCaller 确保 WeftService 的每个导出方法都先过 callerAllowed。
//
// Wails 会把 *WeftService 的全部导出方法暴露给每个窗口的页面，其中应用内窗口
// 加载的是第三方内网页面。一旦新加的方法漏掉来源校验，那个页面（或它被 XSS
// 打穿的版本）就能直接调用它。这里逐个扫源码兜底，防止以后再漏。
func TestEveryBindingChecksCaller(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", name, err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 || fn.Body == nil {
				continue
			}
			star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			ident, ok := star.X.(*ast.Ident)
			if !ok || ident.Name != "WeftService" {
				continue
			}
			if !fn.Name.IsExported() || fn.Name.Name == "callerAllowed" {
				continue
			}
			checked++
			if !callsCallerAllowed(fn.Body) {
				t.Errorf("%s 的导出方法 %s 没有调用 callerAllowed", name, fn.Name.Name)
			}
		}
	}
	if checked == 0 {
		t.Fatal("没有扫描到任何 WeftService 导出方法，测试本身可能失效了")
	}
}

func callsCallerAllowed(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "callerAllowed" {
			found = true
			return false
		}
		return true
	})
	return found
}
