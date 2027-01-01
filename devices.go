package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func sessionKey(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

type preferences struct {
	Hours   int
	Trusted map[string]*Session
}

func (s *Server) readPreferences() error {
	data, err := os.ReadFile(filepath.Join(s.dir, "settings.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var p preferences
	if err = json.Unmarshal(data, &p); err != nil {
		return err
	}
	s.hours = p.Hours
	for id, u := range p.Trusted {
		if u != nil && !u.Admin && u.Until.After(time.Now()) {
			u.Seen = time.Time{}
			s.sessions[id] = u
		}
	}
	return nil
}

// Only hashes of approved guest cookies persist. Administration is always local.
func (s *Server) savePreferences() error {
	p := preferences{s.hours, make(map[string]*Session)}
	for id, u := range s.sessions {
		if !u.Admin && u.Until.After(time.Now()) {
			p.Trusted[id] = u
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	dest := filepath.Join(s.dir, "settings.json")
	if err = os.WriteFile(dest+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(dest+".tmp", dest)
}
func (s *Server) devices(w http.ResponseWriter, r *http.Request, u *Session) {
	var v struct {
		Action, ID, Name string
		Hours            int
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&v) != nil {
		fail(w, 400, "参数不正确")
		return
	}
	s.Lock()
	defer s.Unlock()
	c, _ := r.Cookie(cookieName)
	if s.sessions[sessionKey(c.Value)] != u {
		fail(w, 401, "请重新连接")
		return
	}
	if !u.Admin && v.Action != "rename" {
		fail(w, 403, "仅主机可操作")
		return
	}
	var target *Session
	var id string
	for k, user := range s.sessions {
		if user.ID == v.ID {
			target = user
			id = k
			break
		}
	}
	switch v.Action {
	case "rename":
		n := strings.TrimSpace(v.Name)
		if n == "" || utf8.RuneCountInString(n) > 20 || strings.IndexFunc(n, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 || (!u.Admin && n == "主机") {
			fail(w, 400, "请使用 1 至 20 个可见字符")
			return
		}
		u.Name = n
	case "kick", "trust":
		if target == nil || target.Admin {
			fail(w, 400, "设备不可用")
			return
		}
		if v.Action == "kick" {
			delete(s.sessions, id)
		} else {
			target.Until = time.Now().Add(30 * 24 * time.Hour)
		}
	case "cleanup":
		switch v.Hours {
		case 0, 1, 24, 168:
			s.hours = v.Hours
		default:
			fail(w, 400, "时间选项无效")
			return
		}
	default:
		fail(w, 400, "操作无效")
		return
	}
	if err := s.savePreferences(); err != nil {
		fail(w, 500, "设置无法写入磁盘")
		return
	}
	if v.Action == "cleanup" {
		s.expire(time.Now())
	}
	w.WriteHeader(204)
}
func (s *Server) expire(now time.Time) {
	if s.hours == 0 {
		return
	}
	before := now.Add(-time.Duration(s.hours) * time.Hour).UnixMilli()
	kept := s.items[:0]
	for _, v := range s.items {
		if v.Created <= before && s.deleteItem(v) {
			s.version++
			continue
		}
		kept = append(kept, v)
	}
	clear(s.items[len(kept):])
	s.items = kept
}
func (s *Server) cleanupLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for now := range ticker.C {
		s.Lock()
		s.expire(now)
		s.Unlock()
	}
}
func (s *Server) deleteItem(v Item) bool {
	if v.Kind != "text" {
		if err := os.Remove(s.path(v.ID, ".bin")); err != nil && !os.IsNotExist(err) {
			return false
		}
	}
	err := os.Remove(s.path(v.ID, ".json"))
	return err == nil || os.IsNotExist(err)
}
func (u *Session) expired() bool {
	if !u.Until.IsZero() {
		return !time.Now().Before(u.Until)
	}
	return time.Since(u.Seen) > 24*time.Hour
}
func setCookie(w http.ResponseWriter, key string, until time.Time) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: key, HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/", Expires: until})
}
