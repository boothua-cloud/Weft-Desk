package lang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// 源码里用了 lang.T/F/E/Errf/Const("…") 却没人翻，界面上就会冒出中文。
// 这种漏翻只有切到英文才看得见，所以用测试扫一遍源码，
// 不指望每次改文案的人都记得回来补 en.go。
func TestEveryKeyHasTranslation(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "internal")

	type use struct {
		key string
		pos string
	}
	uses := map[string]use{}
	fset := token.NewFileSet()

	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		// 语言包自己不用查，键就在这里
		if filepath.Dir(path) == filepath.Join(dir, "lang") {
			return nil
		}
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return perr
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "lang" {
				return true
			}
			switch sel.Sel.Name {
			case "T", "F", "E", "Errf", "Const":
			default:
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				// 键是变量拼出来的，静态查不了
				return true
			}
			key, uerr := strconv.Unquote(lit.Value)
			if uerr != nil {
				return true
			}
			rel, _ := filepath.Rel(root, path)
			uses[key] = use{key: key, pos: rel + ":" + strconv.Itoa(fset.Position(lit.Pos()).Line)}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var missing []string
	for key, u := range uses {
		if _, ok := en[key]; ok {
			continue
		}
		if _, ok := enUI[key]; ok {
			continue
		}
		missing = append(missing, u.pos+"  "+key)
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("有 %d 条文案没翻，英文界面会显示中文：\n%s",
			len(missing), strings.Join(missing, "\n"))
	}
}
