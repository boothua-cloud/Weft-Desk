package sshterm

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/pkg/sftp"
)

// SFTP 懒加载一个 SFTP 子系统连接，复用到会话结束。
//
// 单独一个 channel 而不复用 shell 那条：shell 那条被 PTY 占着，
// 混着传文件会让两边互相卡。
func (s *Session) SFTP() (*sftp.Client, error) {
	if s.client == nil {
		return nil, lang.Errf("串口会话没有文件传输")
	}
	s.sftpMu.Lock()
	defer s.sftpMu.Unlock()
	if s.sftp != nil {
		return s.sftp, nil
	}
	// 并发写：默认的 io.Copy 每发 32KB 就等一次 SSH_FXP_STATUS 回执，
	// 上传速度 = 32KB / 往返延迟（50ms 的链路只有 640KB/s）。
	// 打开并发写后同时在途 64 个包，把往返延迟藏掉；下载方向的并发读本来就是开的。
	c, err := sftp.NewClient(s.client, sftp.UseConcurrentWrites(true))
	if err != nil {
		return nil, lang.Errf("服务器不支持 SFTP：%v", err)
	}
	s.sftp = c
	return c, nil
}

// dropSFTP 在传输出错后把连接作废，下次重新建一条。
// 半死的 SFTP channel 复用起来只会一直报同一个错。
func (s *Session) dropSFTP() {
	s.sftpMu.Lock()
	if s.sftp != nil {
		_ = s.sftp.Close()
		s.sftp = nil
	}
	s.sftpMu.Unlock()
}

// ListDir 列目录。p 为空时用 home。
//
// 界面上路径可以直接敲，所以这里要认三种写法：`~`（含 `~/x`）、
// 相对路径（按 home 展开）、绝对路径。SFTP 的 ReadDir 只认绝对路径。
func (s *Session) ListDir(p string) (string, []model.SshFile, error) {
	c, err := s.SFTP()
	if err != nil {
		return p, nil, err
	}
	p = ResolveRemotePath(p, s.Home, c)
	entries, err := c.ReadDir(p)
	if err != nil {
		s.dropSFTP()
		return p, nil, lang.Errf("打不开 %s：%v", p, err)
	}
	out := make([]model.SshFile, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		// 隐藏文件照常列出：配置文件（.env、.bashrc）恰恰是最常改的，
		// 这里不做「看起来干净」的过滤。
		f := model.SshFile{
			Name:    name,
			Path:    path.Join(p, name),
			Dir:     e.IsDir(),
			Size:    e.Size(),
			Mode:    e.Mode().String(),
			ModTime: e.ModTime().Format("2006-01-02 15:04"),
			Link:    e.Mode()&os.ModeSymlink != 0,
		}
		if !f.Dir && !f.Link {
			f.Archive = ArchiveKind(name)
		}
		out = append(out, f)
	}
	// 目录在前，然后按名字排（不区分大小写，名字里的数字按字面排——
	// 自然排序在文件管理器里值得做，在这里只会让「怎么排的」变得难以预期）。
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return p, out, nil
}

// ResolveRemotePath 把界面上敲的路径变成绝对路径。
// home 为空时退回 SFTP 的 Getwd（登录目录）。
func ResolveRemotePath(p, home string, c *sftp.Client) string {
	p = strings.TrimSpace(p)
	if home == "" && c != nil {
		if wd, err := c.Getwd(); err == nil {
			home = wd
		}
	}
	if home == "" {
		home = "/"
	}
	switch {
	case p == "":
		return path.Clean(home)
	case p == "~":
		return path.Clean(home)
	case strings.HasPrefix(p, "~/"):
		return path.Join(home, p[2:])
	case strings.HasPrefix(p, "/"):
		return path.Clean(p)
	default:
		return path.Join(home, p)
	}
}

// Mkdir 建目录。
func (s *Session) Mkdir(p string) error {
	c, err := s.SFTP()
	if err != nil {
		return err
	}
	if err := c.Mkdir(p); err != nil {
		return lang.Errf("建不了目录：%v", err)
	}
	return nil
}

// MkdirAll 建目录，父级缺了也会一起建出来（上传整个目录时用）。
func (s *Session) MkdirAll(p string) error {
	c, err := s.SFTP()
	if err != nil {
		return err
	}
	if err := c.MkdirAll(p); err != nil {
		return lang.Errf("建不了目录：%v", err)
	}
	return nil
}

// Remove 删文件或目录。目录会连同里面的内容一起删掉：SFTP 的
// RemoveDirectory 只能删空目录，所以自己走一遍 ReadDir/Lstat 逐层删。
// 符号链接按文件删，不跟进去。
func (s *Session) Remove(p string, dir bool) error {
	c, err := s.SFTP()
	if err != nil {
		return err
	}
	if !dir {
		if err := c.Remove(p); err != nil {
			return lang.Errf("删不掉文件：%v", err)
		}
		return nil
	}
	if err := removeTreeSFTP(c, p); err != nil {
		return lang.Errf("删不掉目录：%v", err)
	}
	return nil
}

func removeTreeSFTP(c *sftp.Client, dir string) error {
	entries, err := c.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		child := path.Join(dir, e.Name())
		st, err := c.Lstat(child)
		if err != nil {
			return err
		}
		if st.IsDir() {
			if err := removeTreeSFTP(c, child); err != nil {
				return err
			}
			continue
		}
		if err := c.Remove(child); err != nil {
			return err
		}
	}
	return c.RemoveDirectory(dir)
}

// Rename 重命名/移动。同盘是原子的。
func (s *Session) Rename(from, to string) error {
	c, err := s.SFTP()
	if err != nil {
		return err
	}
	return c.Rename(from, to)
}

// execRemote 在远端跑一条命令，失败时把远端自己的报错带回来。
//
// 复制/移动走这里：SFTP 协议没有复制，目录递归用 SFTP 自己走一遍既慢，
// 还要处理符号链接、权限位这些边角。cp -a / mv 是远端本来就有、
// 行为也最接近用户预期的做法。
func (s *Session) execRemote(cmd string) error {
	sess, err := s.client.NewSession()
	if err != nil {
		return lang.Errf("开不了新的会话：%v", err)
	}
	defer sess.Close()
	out, err := sess.CombinedOutput(cmd)
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		msg = err.Error()
	}
	return fmt.Errorf("%s", msg)
}

// shellQuote 把路径包进单引号，里面的单引号按 shell 的写法转义。
func shellQuote(p string) string {
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// Copy 复制文件或目录（递归），保留权限与时间。
// 目标已有同名项时直接拒绝：cp 遇到同名目录会把源塞进去，
// 遇到同名文件会静默覆盖，两种都不是「复制一份」的意思。
func (s *Session) Copy(from, to string) error {
	c, err := s.SFTP()
	if err != nil {
		return err
	}
	if _, err := c.Lstat(to); err == nil {
		return lang.Errf("目标位置已有同名项")
	}
	if err := s.execRemote("cp -a -- " + shellQuote(from) + " " + shellQuote(to)); err != nil {
		return lang.Errf("复制失败：%v", err)
	}
	return nil
}

// Move 移动/改名。同一个分区走 SFTP 的 Rename（原子），
// 跨分区 Rename 会失败，再退回 mv。
func (s *Session) Move(from, to string) error {
	c, err := s.SFTP()
	if err != nil {
		return err
	}
	if _, err := c.Lstat(to); err == nil {
		return lang.Errf("目标位置已有同名项")
	}
	if err := c.Rename(from, to); err == nil {
		return nil
	}
	if err := s.execRemote("mv -- " + shellQuote(from) + " " + shellQuote(to)); err != nil {
		return lang.Errf("移动失败：%v", err)
	}
	return nil
}

// Upload 把本地文件传到远端目录，返回远端路径。
// progress 每 100ms 最多调一次，传文件本身比报进度重要。
func (s *Session) Upload(localPath, remoteDir string, progress func(done, total int64)) (string, error) {
	c, err := s.SFTP()
	if err != nil {
		return "", err
	}
	st, err := os.Stat(localPath)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", lang.Errf("目录需要整体传输时，请先在远端创建目录，再逐个传输文件")
	}
	src, err := os.Open(localPath)
	if err != nil {
		return "", err
	}
	defer src.Close()

	target := path.Join(remoteDir, filepath.Base(localPath))
	dst, err := c.Create(target)
	if err != nil {
		return "", lang.Errf("远端写不了 %s：%v", target, err)
	}

	total := st.Size()
	r := &progressReader{r: src, total: total, cb: progress}
	if _, err := io.Copy(dst, r); err != nil {
		_ = dst.Close()
		s.dropSFTP()
		return "", lang.Errf("传到一半失败了：%v", err)
	}
	if err := dst.Close(); err != nil {
		return "", lang.Errf("收尾失败：%v", err)
	}
	if progress != nil {
		progress(total, total)
	}
	// 权限照本地来：脚本传上去还能直接跑，配置文件不会变成人人可读。
	mode := os.FileMode(0o644)
	if st.Mode()&0o111 != 0 {
		mode = 0o755
	}
	_ = c.Chmod(target, mode)
	_ = c.Chtimes(target, time.Now(), st.ModTime())
	return target, nil
}

// Download 把远端文件拉到本地路径。localPath 是完整文件路径，不是目录。
func (s *Session) Download(remotePath, localPath string, progress func(done, total int64)) (int64, error) {
	c, err := s.SFTP()
	if err != nil {
		return 0, err
	}
	st, err := c.Stat(remotePath)
	if err != nil {
		return 0, lang.Errf("读不到 %s：%v", remotePath, err)
	}
	if st.IsDir() {
		return 0, lang.Errf("目录不能直接下载")
	}
	src, err := c.Open(remotePath)
	if err != nil {
		return 0, err
	}
	defer src.Close()

	if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
		return 0, err
	}
	mode := os.FileMode(0o644)
	if st.Mode()&0o111 != 0 {
		mode = 0o755
	}
	dst, err := os.OpenFile(localPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return 0, err
	}
	defer dst.Close()

	total := st.Size()
	r := &progressReader{r: src, total: total, cb: progress}
	n, err := io.Copy(dst, r)
	if err != nil {
		return n, lang.Errf("下到一半失败了：%v", err)
	}
	if progress != nil {
		progress(n, n)
	}
	_ = os.Chtimes(localPath, time.Now(), st.ModTime())
	return n, nil
}

// progressReader 把读取字节数报出去，但最多每 100ms 一次：
// 一个 1GB 的文件按每 32KB 报一次会有三万多条事件，界面直接被刷死。
type progressReader struct {
	r     io.Reader
	total int64
	done  int64
	last  time.Time
	cb    func(done, total int64)
}

// Size 让 pkg/sftp 的 ReadFrom 知道总长度，才会按长度拆分并发写；
// 没有它时并发写退化成逐块等待回执。
func (p *progressReader) Size() int64 { return p.total }

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.done += int64(n)
		if p.cb != nil && time.Since(p.last) >= 100*time.Millisecond {
			p.last = time.Now()
			p.cb(p.done, p.total)
		}
	}
	return n, err
}
