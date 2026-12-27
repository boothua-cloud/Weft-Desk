package desktop

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/boothua/weft/internal/model"
)

// 授权 Key 在本机之外被删掉后，列表刷新时要把当前服务端下对应的本地备注
// 一起清掉；还在的 Key 备注要保留，别的服务端的备注不能动。
func TestPruneAuthKeyNotesRemovesOnlyGoneKeys(t *testing.T) {
	s := aiTestService(t, nil)
	prefix := s.authNotePrefix()
	for id, note := range map[string]string{"k1": "给小王", "k2": "临时机器", "k3": "已删的"} {
		if err := s.store.SetKV(prefix+id, note); err != nil {
			t.Fatal(err)
		}
	}
	// 另一个服务端恰好也有 ID 为 k1 的 Key 与备注
	if err := s.store.SetKV("authkey_note:other:k1", "另一家的"); err != nil {
		t.Fatal(err)
	}
	s.pruneAuthKeyNotes([]model.AuthKey{{ID: "k1"}, {ID: "k2"}})

	got, err := s.store.ListKV(prefix)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"k1": "给小王", "k2": "临时机器"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("当前服务端剩余备注 = %v，期望 %v", got, want)
	}
	other, err := s.store.ListKV("authkey_note:other:")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(other, map[string]string{"k1": "另一家的"}) {
		t.Fatalf("别的服务端备注被动了：%v", other)
	}
}

// 旧版备注键没有服务端标识：第一次读取时迁到当前服务端，并只返回当前服务端的。
func TestAuthKeyNotesScopedAndLegacyMigrated(t *testing.T) {
	s := aiTestService(t, nil)
	if err := s.store.SetKV("authkey_note:9", "老备注"); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SetKV("authkey_note:other:7", "别的服务端的"); err != nil {
		t.Fatal(err)
	}
	raw, err := s.AuthKeyNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]string{"9": "老备注"}) {
		t.Fatalf("当前服务端备注 = %v", got)
	}
	// 旧键迁走、新键落在当前服务端前缀下（ListKV 会去掉前缀）
	scoped, err := s.store.ListKV(s.authNotePrefix())
	if err != nil {
		t.Fatal(err)
	}
	if scoped["9"] != "老备注" {
		t.Fatalf("新键没写入：%v", scoped)
	}
	left, err := s.store.ListKV("authkey_note:")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := left["9"]; ok {
		t.Fatalf("旧键没迁走：%v", left)
	}
	if err := s.SetAuthKeyNote(context.Background(), "9", "改一下"); err != nil {
		t.Fatal(err)
	}
	raw, err = s.AuthKeyNotes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got["9"] != "改一下" {
		t.Fatalf("改完备注没生效：%v", got)
	}
}

func TestOrphanAuthKeyNotes(t *testing.T) {
	notes := map[string]string{"a": "1", "b": "2", "c": "3"}
	gone := orphanAuthKeyNotes(notes, []model.AuthKey{{ID: "a"}, {ID: "c"}})
	if !reflect.DeepEqual(gone, []string{"b"}) {
		t.Fatalf("孤备注 = %v", gone)
	}
}
