package sshterm

import (
	"strings"
	"testing"
)

func TestArchiveKind(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"dist.zip", "zip"},
		{"备份.TAR.GZ", "tar.gz"},
		{"app.tgz", "tar.gz"},
		{"app.tar.bz2", "tar.bz2"},
		{"app.tbz2", "tar.bz2"},
		{"app.tar.xz", "tar.xz"},
		{"app.txz", "tar.xz"},
		{"app.tar", "tar"},
		{"access.log.gz", "gz"},
		{"data.bz2", "bz2"},
		{"data.xz", "xz"},
		{"readme.txt", ""},
		{"zip", ""},
		{"app.zip.bak", ""},
	}
	for _, c := range cases {
		if got := ArchiveKind(c.name); got != c.want {
			t.Errorf("ArchiveKind(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestArchiveBase(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"dist.zip", "dist"},
		{"备份.tar.gz", "备份"},
		{"app.TGZ", "app"},
		{"app.tar.bz2", "app"},
		{"app.tbz2", "app"},
		{"app.tar.xz", "app"},
		{"app.txz", "app"},
		{"app.tar", "app"},
		{"access.log.gz", "access.log"},
		{"a.b.c.zip", "a.b.c"},
		{"readme.txt", ""},
		{".zip", ""},
	}
	for _, c := range cases {
		if got := ArchiveBase(c.name); got != c.want {
			t.Errorf("ArchiveBase(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestExtractCommand(t *testing.T) {
	if got, want := extractCommand("tar.gz", "/srv/备份.tar.gz", "/srv/.t", "备份"),
		"tar -xzf '/srv/备份.tar.gz' -C '/srv/.t'"; got != want {
		t.Errorf("tar.gz 命令不对:\n got %s\nwant %s", got, want)
	}
	if got := extractCommand("tar.bz2", "/srv/a.tar.bz2", "/srv/.t", "a"); !strings.HasPrefix(got, "tar -xjf ") {
		t.Errorf("tar.bz2 命令不对: %s", got)
	}
	if got := extractCommand("tar.xz", "/srv/a.tar.xz", "/srv/.t", "a"); !strings.HasPrefix(got, "tar -xJf ") {
		t.Errorf("tar.xz 命令不对: %s", got)
	}
	if got := extractCommand("tar", "/srv/a.tar", "/srv/.t", "a"); got != "tar -xf '/srv/a.tar' -C '/srv/.t'" {
		t.Errorf("tar 命令不对: %s", got)
	}
	// 单文件解压：重定向到目标目录里去掉后缀的名字，单引号要转义
	got := extractCommand("gz", "/srv/it's.log.gz", "/srv/.t", "it's.log")
	want := `gzip -dc '/srv/it'\''s.log.gz' > '/srv/.t/it'\''s.log'`
	if got != want {
		t.Errorf("gz 命令不对:\n got %s\nwant %s", got, want)
	}
	if got := extractCommand("bz2", "/srv/a.bz2", "/srv/.t", "a"); got != "bzip2 -dc '/srv/a.bz2' > '/srv/.t/a'" {
		t.Errorf("bz2 命令不对: %s", got)
	}
	if got := extractCommand("xz", "/srv/a.xz", "/srv/.t", "a"); got != "xz -dc '/srv/a.xz' > '/srv/.t/a'" {
		t.Errorf("xz 命令不对: %s", got)
	}
	zipCmd := extractCommand("zip", "/srv/dist.zip", "/srv/.t", "dist")
	for _, part := range []string{
		"command -v unzip", "unzip -o -q '/srv/dist.zip' -d '/srv/.t'",
		"command -v bsdtar", "bsdtar -xf '/srv/dist.zip' -C '/srv/.t'",
		"command -v python3", "python3 -m zipfile -e '/srv/dist.zip' '/srv/.t'",
		"exit 125",
	} {
		if !strings.Contains(zipCmd, part) {
			t.Errorf("zip 回退链缺少 %q:\n%s", part, zipCmd)
		}
	}
}

func TestCompressCommand(t *testing.T) {
	got := compressCommand("tar.gz", "/srv/d", "/srv/d/out.tar.gz", []string{"a.txt", "b c", "it's"})
	want := `cd '/srv/d' && tar -czf '/srv/d/out.tar.gz' -- 'a.txt' 'b c' 'it'\''s'`
	if got != want {
		t.Errorf("tar.gz 命令不对:\n got %s\nwant %s", got, want)
	}
	zipCmd := compressCommand("zip", "/srv/d", "/srv/d/out.zip", []string{"a.txt", "b c"})
	for _, part := range []string{
		"cd '/srv/d' && ", "command -v zip", "zip -r -q '/srv/d/out.zip' 'a.txt' 'b c'",
		"command -v bsdtar", "bsdtar -a -cf '/srv/d/out.zip' 'a.txt' 'b c'",
		"command -v python3", "python3 -m zipfile -c '/srv/d/out.zip' 'a.txt' 'b c'",
		"exit 125",
	} {
		if !strings.Contains(zipCmd, part) {
			t.Errorf("zip 回退链缺少 %q:\n%s", part, zipCmd)
		}
	}
}

func TestCleanCompressNames(t *testing.T) {
	if _, err := cleanCompressNames(nil); err == nil {
		t.Error("空列表应当报错")
	}
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "-rf", "../x"} {
		if _, err := cleanCompressNames([]string{"ok", bad}); err == nil {
			t.Errorf("应拒绝名字 %q", bad)
		}
	}
	got, err := cleanCompressNames([]string{"dist", "- 副本.txt"})
	if err == nil {
		t.Errorf("以 - 开头的名字应被拒绝，实际得到 %v", got)
	}
	got, err = cleanCompressNames([]string{"dist", "备份 2026", "a.txt"})
	if err != nil || len(got) != 3 || got[1] != "备份 2026" {
		t.Errorf("正常名字不该被改: %v %v", got, err)
	}
}

func TestCompressExt(t *testing.T) {
	if e, err := compressExt("zip"); err != nil || e != ".zip" {
		t.Errorf("zip 后缀 = %q %v", e, err)
	}
	if e, err := compressExt("tar.gz"); err != nil || e != ".tar.gz" {
		t.Errorf("tar.gz 后缀 = %q %v", e, err)
	}
	if _, err := compressExt("rar"); err == nil {
		t.Error("不支持的格式应当报错")
	}
}
