package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"time"
	"unicode"
	"unicode/utf8"
)

const (
	fileLimit  = 10 << 30
	totalLimit = 20 << 30
	itemLimit  = 500
	textLimit  = 100_000 // Unicode code points
)

type Item struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name,omitempty"`
	Text      string `json:"text,omitempty"`
	Size      int64  `json:"size"`
	From      string `json:"from"`
	Created   int64  `json:"created"`
	ImageType string `json:"-"`
	Owner     string `json:"-"`
	Guest     bool   `json:"guest,omitempty"`
	Folder    string `json:"folder,omitempty"`
	Media     string `json:"media,omitempty"`
	Mine      bool   `json:"mine,omitempty"`
}

func (s *Server) path(id, suffix string) string { return filepath.Join(s.dir, id+suffix) }

var recordFile = regexp.MustCompile(`^[A-Za-z0-9_-]{32}\.(json|bin|part)$`)

func (s *Server) load() error {
	if err := s.readPreferences(); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, f := range entries {
		n := f.Name()
		if !recordFile.MatchString(n) || !f.Type().IsRegular() {
			continue
		}
		id := strings.Split(n, ".")[0]
		switch filepath.Ext(n) {
		case ".part":
			os.Remove(s.path(id, ".part"))
		case ".bin":
			if _, err := os.Stat(s.path(id, ".json")); errors.Is(err, os.ErrNotExist) {
				os.Remove(s.path(id, ".bin"))
			}
		case ".json":
			b, err := os.ReadFile(s.path(id, ".json"))
			if err != nil {
				return err
			}
			var i Item
			if json.Unmarshal(b, &i) != nil || i.ID != id {
				continue
			}
			if i.Kind != "text" {
				file, err := os.Open(s.path(id, ".bin"))
				if err != nil {
					continue
				}
				rd := bufio.NewReader(file)
				i.Kind, i.ImageType = detect(rd)
				i.Media = mediaType(rd)
				file.Close()
			}
			s.items = append(s.items, i)
		}
	}
	s.expire(time.Now())
	sort.Slice(s.items, func(i, j int) bool { return s.items[i].Created > s.items[j].Created })
	return nil
}
func detect(rd *bufio.Reader) (string, string) {
	sample, _ := rd.Peek(512)
	content := http.DetectContentType(sample)
	switch content {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return "image", content
	}
	return "file", ""
}
func (s *Server) used() int64 {
	var n int64
	for _, i := range s.items {
		n += i.Size
	}
	return n
}
func (s *Server) reserve(size int64) string {
	s.Lock()
	defer s.Unlock()
	if len(s.items)+s.active >= itemLimit {
		return "记录已达 500 条，请先清理"
	}
	if s.active >= 8 {
		return "正在接收多个文件，请稍后再试"
	}
	if s.used()+s.reserved+size > totalLimit {
		return "共享空间不足，请先清理记录"
	}
	if diskLow(s.dir, size+s.reserved+(1<<30)) {
		return "主机磁盘剩余空间不足"
	}
	s.reserved += size
	s.active++
	return ""
}
func (s *Server) release(size int64) {
	s.Lock()
	defer s.Unlock()
	s.reserved -= size
	s.active--
}

// The JSON file is the commit marker. An interrupted transfer is never listed.
func (s *Server) commit(w http.ResponseWriter, r *http.Request, u *Session, item Item) {
	s.Lock()
	defer s.Unlock()
	c, _ := r.Cookie(cookieName)
	if s.sessions[sessionKey(c.Value)] != u {
		fail(w, 401, "连接已断开")
		return
	}
	item.Created = time.Now().UnixMilli()
	item.Owner = sessionKey(c.Value)
	item.Guest = !u.Admin
	item.From = u.Name
	meta, _ := json.Marshal(item)
	part := s.path(item.ID, ".part")
	defer os.Remove(part)
	if os.WriteFile(part, meta, 0600) != nil || os.Rename(part, s.path(item.ID, ".json")) != nil {
		fail(w, 500, "保存失败，请检查主机磁盘")
		return
	}
	s.items = append([]Item{item}, s.items...)
	s.version++
	w.WriteHeader(201)
}
func (s *Server) text(w http.ResponseWriter, r *http.Request, u *Session) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, textLimit*utf8.UTFMax))
	if err != nil || !utf8.Valid(b) || utf8.RuneCount(b) > textLimit || strings.TrimSpace(string(b)) == "" {
		fail(w, 400, fmt.Sprintf("请发送 1 至 %d 字的文字", textLimit))
		return
	}
	item := Item{ID: token(), Text: string(b), Kind: "text", Size: int64(len(b))}
	if msg := s.reserve(item.Size); msg != "" {
		fail(w, 409, msg)
		return
	}
	defer s.release(item.Size)
	s.commit(w, r, u, item)
}
func cleanName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == ':' || r == '/' {
			return '_'
		}
		return r
	}, n))
	if n == "" || n == "." || n == ".." {
		return "未命名文件"
	}
	for len(n) > 240 {
		_, size := utf8.DecodeLastRuneInString(n)
		n = n[:len(n)-size]
	}
	return n
}
func (s *Server) upload(w http.ResponseWriter, r *http.Request, u *Session) {
	size := r.ContentLength
	if size < 0 || size > fileLimit {
		fail(w, 413, "单个文件最大 10 GB")
		return
	}
	if msg := s.reserve(size); msg != "" {
		fail(w, 409, msg)
		return
	}
	defer s.release(size)
	item := Item{ID: token(), Folder: cleanFolder(r.URL.Query().Get("folder")), Name: cleanName(r.URL.Query().Get("name")), Size: size}
	part, dest := s.path(item.ID, ".part"), s.path(item.ID, ".bin")
	defer os.Remove(part)
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		fail(w, 500, "无法创建文件")
		return
	}
	rd := bufio.NewReader(r.Body)
	item.Kind, item.ImageType = detect(rd)
	if item.Kind == "file" {
		item.Media = mediaType(rd)
	}
	n, err := io.Copy(f, rd)
	if f.Close() != nil || err != nil || n != size || os.Rename(part, dest) != nil {
		fail(w, 500, "上传中断或磁盘空间不足")
		return
	}
	s.commit(w, r, u, item)
	if _, err := os.Stat(s.path(item.ID, ".json")); errors.Is(err, os.ErrNotExist) {
		os.Remove(dest)
	}
}
func (s *Server) file(w http.ResponseWriter, r *http.Request, u *Session) {
	s.Lock()
	var item Item
	for _, v := range s.items {
		if v.ID == r.PathValue("id") && v.Kind != "text" {
			item = v
			break
		}
	}
	s.Unlock()
	if item.ID == "" {
		fail(w, 404, "文件已删除")
		return
	}
	f, err := os.Open(s.path(item.ID, ".bin"))
	if err != nil {
		fail(w, 404, "文件不存在")
		return
	}
	defer f.Close()
	if r.URL.Query().Get("preview") == "1" && item.Media != "" {
		w.Header().Set("Content-Type", item.Media)
	} else if r.URL.Query().Get("preview") == "1" && item.ImageType != "" {
		w.Header().Set("Content-Type", item.ImageType)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": item.Name}))
	}
	http.ServeContent(w, r, item.Name, time.UnixMilli(item.Created), f)
}
func (s *Server) remove(w http.ResponseWriter, r *http.Request, u *Session) {
	s.Lock()
	defer s.Unlock()
	c, _ := r.Cookie(cookieName)
	id := r.URL.Query().Get("id")
	if id == "all" && !u.Admin {
		fail(w, 403, "只有主机可以清空记录")
		return
	}
	remaining := []Item{}
	failed := false
	for _, v := range s.items {
		if id != "all" && v.ID != id {
			remaining = append(remaining, v)
			continue
		}
		if !u.Admin && v.Owner != sessionKey(c.Value) {
			fail(w, 403, "只能删除自己发送的内容")
			return
		}
		if !s.deleteItem(v) {
			remaining = append(remaining, v)
			failed = true
		}
	}
	s.items = remaining
	s.version++
	if failed {
		fail(w, 500, "部分记录删除失败，请检查主机磁盘权限")
		return
	}
	w.WriteHeader(204)
}
