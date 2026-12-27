package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/node"
)

func TestRoutesAfterSet(t *testing.T) {
	got, err := routesAfter([]string{"10.1.20.0/24"}, "set", []string{"10.1.20.0/22,10.18.0.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.1.20.0/22", "10.18.0.0/24"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("set 应该整体覆盖，得到 %v", got)
	}
}

func TestRoutesAfterSetNormalizes(t *testing.T) {
	// 带主机位的写法要按网段收拢，否则配置里会留下 10.1.20.5/22 这种
	got, err := routesAfter(nil, "set", []string{"10.1.20.5/22"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"10.1.20.0/22"}) {
		t.Fatalf("没归一化：%v", got)
	}
}

func TestRoutesAfterAddKeepsExisting(t *testing.T) {
	got, err := routesAfter([]string{"10.1.20.0/22"}, "add", []string{"10.18.0.0/24", "10.1.20.0/22"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.1.20.0/22", "10.18.0.0/24"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("add 应该保留旧段并去重，得到 %v", got)
	}
}

func TestRoutesAfterRm(t *testing.T) {
	got, err := routesAfter([]string{"10.1.20.0/22", "10.18.0.0/24"}, "rm", []string{"10.18.0.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"10.1.20.0/22"}) {
		t.Fatalf("rm 没删对：%v", got)
	}
}

func TestRoutesAfterRmMissing(t *testing.T) {
	if _, err := routesAfter([]string{"10.1.20.0/22"}, "rm", []string{"10.20.6.0/24"}); err == nil {
		t.Fatal("删不存在的网段应该报错")
	}
}

func TestRoutesAfterClear(t *testing.T) {
	got, err := routesAfter([]string{"10.1.20.0/22"}, "set", []string{"--clear"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("--clear 应该清空，得到 %v", got)
	}
}

func TestRoutesAfterRejectsBadInput(t *testing.T) {
	cases := [][]string{
		{"10.1.20.0"},         // 缺掩码
		{"0.0.0.0/0"},         // 出口节点写法，子网通告不收
		{"100.64.0.0/16"},     // 和 tailnet 段重叠
		{"fd00::/64"},         // IPv6 暂不支持
		{"10.1.20.0/22", "x"}, // 混进垃圾
	}
	for _, in := range cases {
		if _, err := routesAfter(nil, "set", in); err == nil {
			t.Errorf("%v 应该被拒掉", in)
		}
	}
}

// 走一遍完整的命令行路径：读配置、调控制接口、按动作改列表、打印结果。
// 用假的控制接口，不建网卡也不连服务端。
func TestCmdRoutesEndToEnd(t *testing.T) {
	var served []string
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/routes", func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if req.Method == http.MethodPut {
			if err := json.NewDecoder(req.Body).Decode(&served); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		_ = json.NewEncoder(w).Encode(served)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := &node.Config{Control: "https://hs.example", Listen: strings.TrimPrefix(srv.URL, "http://")}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "control.token"), []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) string {
		t.Helper()
		old := out
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		out = w
		callErr := cmdRoutes(append([]string{"--config", path}, args...))
		w.Close()
		raw, _ := io.ReadAll(r)
		r.Close()
		out = old
		if callErr != nil {
			t.Fatalf("%v: %v", args, callErr)
		}
		return string(raw)
	}

	if got := run("set", "10.1.20.0/22,10.18.0.0/24"); !strings.Contains(got, "已通告") || !strings.Contains(got, "nodes routes set <节点ID> 10.1.20.0/22,10.18.0.0/24") || !strings.Contains(got, "approve-routes") {
		t.Fatalf("set 的输出不对：%s", got)
	}
	if want := []string{"10.1.20.0/22", "10.18.0.0/24"}; !reflect.DeepEqual(served, want) {
		t.Fatalf("set 发出去的是 %v", served)
	}

	run("add", "10.20.6.0/24")
	if len(served) != 3 {
		t.Fatalf("add 之后是 %v", served)
	}

	run("rm", "10.18.0.0/24")
	if want := []string{"10.1.20.0/22", "10.20.6.0/24"}; !reflect.DeepEqual(served, want) {
		t.Fatalf("rm 之后是 %v", served)
	}

	if got := run(); !strings.Contains(got, "通告 2 段") {
		t.Fatalf("list 的输出不对：%s", got)
	}

	// 删不存在的网段要报错，而且不能把现有列表改掉
	old := out
	r, w, _ := os.Pipe()
	out = w
	err := cmdRoutes([]string{"--config", path, "rm", "10.99.0.0/24"})
	w.Close()
	r.Close()
	out = old
	if err == nil {
		t.Fatal("删不存在的网段应该报错")
	}
	if len(served) != 2 {
		t.Fatalf("报错时不该改列表：%v", served)
	}
}

// 手写的配置里可能带主机位，rm 要认得出是同一段
func TestRoutesAfterRmNormalizesCurrent(t *testing.T) {
	got, err := routesAfter([]string{"10.1.20.5/22"}, "rm", []string{"10.1.20.0/22"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("应该删干净，得到 %v", got)
	}
}
