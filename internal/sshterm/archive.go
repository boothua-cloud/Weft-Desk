package sshterm

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/pkg/sftp"
)

// 压缩包的识别、解压和打包。
//
// 都在远端直接跑 tar / unzip 这类系统工具，不把文件拉回本机再传回去：
// 服务器上的压缩包动辄几个 GB，来回搬一遍既慢又占本地磁盘。

// 按后缀长度从长到短排：.tar.gz 要先于 .gz 匹配。
var archiveSuffixes = []struct {
	suffix string
	kind   string
}{
	{".tar.gz", "tar.gz"},
	{".tar.bz2", "tar.bz2"},
	{".tar.xz", "tar.xz"},
	{".tgz", "tar.gz"},
	{".tbz2", "tar.bz2"},
	{".tbz", "tar.bz2"},
	{".txz", "tar.xz"},
	{".tar", "tar"},
	{".zip", "zip"},
	{".gz", "gz"},
	{".bz2", "bz2"},
	{".xz", "xz"},
}

// ArchiveKind 按文件名判断是不是能处理的压缩包，返回类型；认不出返回空串。
// 只看后缀，不解开读文件头：列目录时对每个文件开一次流太浪费。
func ArchiveKind(name string) string {
	lower := strings.ToLower(name)
	for _, s := range archiveSuffixes {
		if strings.HasSuffix(lower, s.suffix) {
			return s.kind
		}
	}
	return ""
}

// ArchiveBase 去掉压缩包后缀后的名字，用来当默认目录名或压缩包名。
func ArchiveBase(name string) string {
	lower := strings.ToLower(name)
	for _, s := range archiveSuffixes {
		if strings.HasSuffix(lower, s.suffix) {
			base := name[:len(name)-len(s.suffix)]
			if base != "" {
				return base
			}
			return ""
		}
	}
	return ""
}

// Extract 把远端压缩包解压到它旁边新建的目录，返回那个目录。
//
// 解压前先在同级建一个临时目录，解完再看里面是不是只有一个顶层目录：
// 是就把它改名成自己的名字（dist.tar.gz 里是 dist/，结果就是 dist/），
// 不是就用压缩包名字建目录（一堆散文件收进 foo/）。这样不会出现
// dist/dist 这种套娃，也不会把几百个文件直接撒在当前目录里。
func (s *Session) Extract(archivePath string) (string, error) {
	c, err := s.SFTP()
	if err != nil {
		return "", err
	}
	name := path.Base(archivePath)
	kind := ArchiveKind(name)
	if kind == "" {
		return "", lang.E("认不出这个压缩包格式")
	}
	st, err := c.Stat(archivePath)
	if err != nil {
		return "", lang.Errf("读不到 %s：%v", name, err)
	}
	if st.IsDir() {
		return "", lang.E("这是个目录，不是压缩包")
	}
	parent := path.Dir(archivePath)
	tmp := path.Join(parent, ".weft-extract-"+randHex(6))
	if err := c.Mkdir(tmp); err != nil {
		return "", lang.Errf("建不了解压目录：%v", err)
	}
	nuke := func() { _ = s.execRemote("rm -rf -- " + shellQuote(tmp)) }
	if err := s.execRemote(extractCommand(kind, archivePath, tmp, ArchiveBase(name))); err != nil {
		nuke()
		return "", lang.Errf("解压失败：%v", err)
	}
	entries, err := c.ReadDir(tmp)
	if err != nil {
		nuke()
		return "", lang.Errf("解压失败：%v", err)
	}
	real := make([]string, 0, len(entries))
	onlyDir := ""
	for _, e := range entries {
		// 打包工具留下的元数据不算内容
		if e.Name() == "__MACOSX" || e.Name() == ".DS_Store" || strings.HasPrefix(e.Name(), "._") {
			continue
		}
		real = append(real, e.Name())
		if e.IsDir() {
			onlyDir = e.Name()
		} else {
			onlyDir = ""
		}
	}
	if len(real) == 0 {
		nuke()
		return "", lang.E("压缩包是空的")
	}
	base := ArchiveBase(name)
	if base == "" {
		base = "extracted"
	}
	from := tmp
	if len(real) == 1 && onlyDir != "" {
		base = onlyDir
		from = path.Join(tmp, onlyDir)
	}
	dest := uniqueRemotePath(c, parent, base)
	if err := c.Rename(from, dest); err != nil {
		nuke()
		return "", lang.Errf("解压失败：%v", err)
	}
	// 单目录的情况临时目录还空着，顺手删掉；另一种情况它已经改名搬走了
	_ = c.RemoveDirectory(tmp)
	return dest, nil
}

// Compress 把 dir 下选中的项打成压缩包放在 dir 里。
// names 只能是单级名字（不带 /、不是 . 或 ..），format 支持 zip 与 tar.gz。
// 返回压缩包在远端的完整路径。
func (s *Session) Compress(dir string, names []string, archiveName, format string) (string, error) {
	c, err := s.SFTP()
	if err != nil {
		return "", err
	}
	clean, err := cleanCompressNames(names)
	if err != nil {
		return "", err
	}
	ext, err := compressExt(format)
	if err != nil {
		return "", err
	}
	stem := strings.TrimSpace(archiveName)
	if stem == "" {
		if len(clean) == 1 {
			stem = clean[0]
		} else {
			stem = path.Base(dir)
		}
	}
	if stem == "" || stem == "." || stem == "/" {
		stem = "archive"
	}
	if strings.ContainsAny(stem, `/\`) {
		return "", lang.E("压缩包名字不能带 /")
	}
	// 选中的压缩包再压一次：去掉旧后缀，别得到 foo.tar.gz.zip
	if ArchiveKind(stem) != "" {
		if b := ArchiveBase(stem); b != "" {
			stem = b
		}
	}
	archive := uniqueArchivePath(c, dir, stem, ext)
	if err := s.execRemote(compressCommand(format, dir, archive, clean)); err != nil {
		_ = s.execRemote("rm -f -- " + shellQuote(archive))
		return "", lang.Errf("压缩失败：%v", err)
	}
	return archive, nil
}

// cleanCompressNames 校验要打包的名字：只能是当前目录下的单级名字。
func cleanCompressNames(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, lang.E("没选要压缩的项")
	}
	clean := make([]string, 0, len(names))
	for _, n := range names {
		if n == "" || n == "." || n == ".." || strings.ContainsAny(n, `/\`) {
			return nil, lang.Errf("名字不对劲：%s", n)
		}
		// 名字以 - 开头会被远端工具当成选项
		if strings.HasPrefix(n, "-") {
			return nil, lang.E("名字以 - 开头的项压缩不了，先重命名")
		}
		clean = append(clean, n)
	}
	return clean, nil
}

func compressExt(format string) (string, error) {
	switch format {
	case "zip":
		return ".zip", nil
	case "tar.gz":
		return ".tar.gz", nil
	}
	return "", lang.Errf("不支持的压缩格式：%s", format)
}

// uniqueRemotePath 在 dir 下给 base 找一个没人用的名字：base、base-2、base-3……
func uniqueRemotePath(c *sftp.Client, dir, base string) string {
	for i := 1; i <= 999; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		p := path.Join(dir, name)
		if _, err := c.Lstat(p); err != nil {
			return p
		}
	}
	return path.Join(dir, fmt.Sprintf("%s-%d", base, time.Now().UnixNano()))
}

// uniqueArchivePath 同上，后缀加在扩展名后面：foo.zip、foo-2.zip。
func uniqueArchivePath(c *sftp.Client, dir, stem, ext string) string {
	for i := 1; i <= 999; i++ {
		name := stem + ext
		if i > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		p := path.Join(dir, name)
		if _, err := c.Lstat(p); err != nil {
			return p
		}
	}
	return path.Join(dir, fmt.Sprintf("%s-%d%s", stem, time.Now().UnixNano(), ext))
}

// extractCommand 拼解压命令。zip 依次退到 unzip、bsdtar、python3：
// 精简过的容器里常常没装 unzip，python3 却基本都在。
func extractCommand(kind, archive, dest, base string) string {
	a, d := shellQuote(archive), shellQuote(dest)
	switch kind {
	case "tar.gz":
		return "tar -xzf " + a + " -C " + d
	case "tar.bz2":
		return "tar -xjf " + a + " -C " + d
	case "tar.xz":
		return "tar -xJf " + a + " -C " + d
	case "tar":
		return "tar -xf " + a + " -C " + d
	case "gz", "bz2", "xz":
		tool := map[string]string{"gz": "gzip", "bz2": "bzip2", "xz": "xz"}[kind]
		name := base
		if name == "" {
			name = "extracted"
		}
		return tool + " -dc " + a + " > " + shellQuote(path.Join(dest, name))
	case "zip":
		msg := shellQuote(lang.T("远端没有能解压 zip 的工具：装一个 unzip 或 python3"))
		return "if command -v unzip >/dev/null 2>&1; then unzip -o -q " + a + " -d " + d +
			"; elif command -v bsdtar >/dev/null 2>&1; then bsdtar -xf " + a + " -C " + d +
			"; elif command -v python3 >/dev/null 2>&1; then python3 -m zipfile -e " + a + " " + d +
			"; else echo " + msg + " >&2; exit 125; fi"
	}
	return "exit 1"
}

// compressCommand 拼打包命令。zip 同样依次退到 zip、bsdtar、python3。
func compressCommand(format, dir, archive string, names []string) string {
	var list strings.Builder
	for _, n := range names {
		list.WriteString(" ")
		list.WriteString(shellQuote(n))
	}
	a, d := shellQuote(archive), shellQuote(dir)
	if format == "tar.gz" {
		return "cd " + d + " && tar -czf " + a + " --" + list.String()
	}
	msg := shellQuote(lang.T("远端没有能压缩成 zip 的工具：装一个 zip 或 python3"))
	return "cd " + d + " && if command -v zip >/dev/null 2>&1; then zip -r -q " + a + list.String() +
		"; elif command -v bsdtar >/dev/null 2>&1; then bsdtar -a -cf " + a + list.String() +
		"; elif command -v python3 >/dev/null 2>&1; then python3 -m zipfile -c " + a + list.String() +
		"; else echo " + msg + " >&2; exit 125; fi"
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
