// 近传 is a small, local-only shared inbox. No external service is needed.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"syscall"
	"time"
)

//go:embed web/*
var assets embed.FS

const cookieName = "jinchuan_session"

type Session struct {
	Name   string
	Admin  bool
	Seen   time.Time
	ID     string
	Until  time.Time
	Native bool
}
type attempts struct {
	since    time.Time
	failures int
}
type Server struct {
	sync.Mutex
	dir, port, adminKey, pairKey, code string
	sessions                           map[string]*Session
	attempts                           map[string]attempts
	items                              []Item
	version                            int64
	reserved                           int64
	active                             int
	hours                              int
	desktop                            bool
}

func token() string {
	var buf [24]byte
	rand.Read(buf[:])
	return base64.RawURLEncoding.EncodeToString(buf[:])
}
func (s *Server) reset() {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		panic(err)
	}
	code := fmt.Sprintf("%06d", n)
	if code == s.code {
		code = fmt.Sprintf("%06d", (n.Int64()+1)%1000000)
	}
	s.code = code
	s.pairKey = token()
	s.attempts = make(map[string]attempts)
	for k, v := range s.sessions {
		if !v.Admin {
			delete(s.sessions, k)
		}
	}
}
func newServer(dir string) *Server {
	s := &Server{dir: dir, adminKey: token(), sessions: make(map[string]*Session), version: time.Now().UnixMilli()}
	s.reset()
	return s
}
func addresses(port string) []string {
	var urls = []string{}
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagPointToPoint != 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ip, ok := a.(*net.IPNet)
			if ok && ip.IP.To4() != nil && (ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast()) {
				urls = append(urls, "http://"+net.JoinHostPort(ip.IP.String(), port))
			}
		}
	}
	return urls
}
func respond(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, status int, msg string) { http.Error(w, msg, status) }
func peer(r *http.Request) netip.Addr {
	a, _ := netip.ParseAddrPort(r.RemoteAddr)
	return a.Addr().Unmap()
}
func allowed(ip netip.Addr) bool { return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() }

// Allow slow large uploads, but release an upload slot after a stalled connection.
type transferBody struct {
	io.ReadCloser
	controller *http.ResponseController
	refresh    time.Time
}

func (b *transferBody) Read(p []byte) (int, error) {
	if now := time.Now(); now.After(b.refresh) {
		b.controller.SetReadDeadline(now.Add(2 * time.Minute))
		b.refresh = now.Add(30 * time.Second)
	}
	return b.ReadCloser.Read(p)
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(assets, "web")
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	mux.HandleFunc("POST /api/join", s.join)
	mux.HandleFunc("POST /api/device", s.auth(s.devices))
	mux.HandleFunc("GET /api/archive", s.auth(s.archive))
	mux.HandleFunc("GET /api/state", s.auth(s.state))
	mux.HandleFunc("POST /api/text", s.auth(s.text))
	mux.HandleFunc("POST /api/file", s.auth(s.upload))
	mux.HandleFunc("GET /api/file/{id}", s.auth(s.file))
	mux.HandleFunc("POST /api/delete", s.auth(s.remove))
	mux.HandleFunc("POST /api/reset", s.auth(func(w http.ResponseWriter, r *http.Request, u *Session) {
		if !u.Admin {
			fail(w, 403, "仅主机可操作")
			return
		}
		s.Lock()
		s.reset()
		err := s.savePreferences()
		s.Unlock()
		if err != nil {
			fail(w, 500, "信任列表未能更新，请检查磁盘")
			return
		}
		w.WriteHeader(204)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		local := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
		// An IP literal that matches the listening interface prevents DNS rebinding.
		if !allowed(peer(r)) || !allowed(local.AddrPort().Addr().Unmap()) || r.Host != local.String() {
			fail(w, 403, "请使用近传显示的局域网地址")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			fail(w, 403, "来源不符")
			return
		}
		if r.Method == "POST" && r.Header.Get("X-Jinchuan") != "1" {
			fail(w, 403, "请求无效")
			return
		}
		if r.Method == "POST" {
			r.Body = &transferBody{ReadCloser: r.Body, controller: http.NewResponseController(w)}
		}
		mux.ServeHTTP(w, r)
	})
}
func (s *Server) auth(next func(http.ResponseWriter, *http.Request, *Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		var u *Session
		if err == nil {
			s.Lock()
			id := sessionKey(c.Value)
			u = s.sessions[id]
			if u != nil && u.expired() {
				delete(s.sessions, id)
				u = nil
			}
			if u != nil && u.Admin && !peer(r).IsLoopback() {
				u = nil
			}
			if u != nil {
				u.Seen = time.Now()
				if !u.Until.IsZero() {
					setCookie(w, c.Value, u.Until)
				}
			}
			s.Unlock()
		}
		if u == nil {
			fail(w, 401, "请重新连接")
			return
		}
		next(w, r, u)
	}
}
func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	var v struct{ Key, Name string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&v) != nil {
		fail(w, 400, "请检查连接码")
		return
	}
	s.Lock()
	defer s.Unlock()
	ip := peer(r)
	admin := ip.IsLoopback() && v.Key == s.adminKey
	if !admin && v.Key != s.pairKey {
		a := s.attempts[ip.String()]
		if time.Since(a.since) > time.Minute {
			a = attempts{since: time.Now()}
		}
		if a.failures >= 6 {
			fail(w, 429, "尝试次数过多，请稍后再试")
			return
		}
		if v.Key != s.code {
			a.failures++
			s.attempts[ip.String()] = a
			fail(w, 403, "连接码不正确或已过期")
			return
		}
	}
	for k, user := range s.sessions {
		if user.expired() {
			delete(s.sessions, k)
		}
	}
	name := "其他设备"
	for _, n := range []string{"Mac", "iPhone", "iPad", "Android", "Windows", "Linux"} {
		if v.Name == n {
			name = n
		}
	}
	if admin {
		name = "主机"
	}
	if c, err := r.Cookie(cookieName); err == nil {
		if prev := s.sessions[sessionKey(c.Value)]; prev != nil && prev.Admin == admin {
			prev.Seen = time.Now()
			w.WriteHeader(204)
			return
		}
	}
	if len(s.sessions) >= 256 && !admin {
		fail(w, 429, "设备过多，请让主机重置连接码")
		return
	}
	id := token()
	s.sessions[sessionKey(id)] = &Session{Name: name, Admin: admin, Seen: time.Now(), ID: token(), Native: admin && v.Name == "native"}
	setCookie(w, id, time.Time{})
	w.WriteHeader(204)
}
func (s *Server) state(w http.ResponseWriter, r *http.Request, u *Session) {
	s.Lock()
	out := map[string]any{"hours": s.hours, "desktop": s.desktop, "admin": u.Admin, "name": u.Name, "version": s.version, "used": s.used(), "textLimit": textLimit}
	if r.URL.Query().Get("v") != strconv.FormatInt(s.version, 10) {
		list := make([]Item, len(s.items))
		copy(list, s.items)
		c, _ := r.Cookie(cookieName)
		for i := range list {
			list[i].Mine = list[i].Owner == sessionKey(c.Value)
			if u.Native && len(list[i].Text) > 160 {
				list[i].Text = list[i].Text[:160]
			}
		}
		out["items"] = list
	}
	others := []string{}
	devices := []map[string]any{}
	for _, p := range s.sessions {
		if p.Native || p == u {
			continue
		}
		online := time.Since(p.Seen) < 12*time.Second
		if u.Admin && !p.Admin && !p.expired() {
			devices = append(devices, map[string]any{"id": p.ID, "online": online, "name": p.Name, "trusted": p.Until.After(time.Now())})
		}
		if online {
			others = append(others, p.Name)
		}
	}
	sort.Strings(others)
	out["others"] = others
	if u.Admin {
		out["devices"] = devices
		out["code"] = s.code
		out["key"] = s.pairKey
	}
	s.Unlock()
	if u.Admin {
		out["urls"] = addresses(s.port)
	}
	respond(w, out)
}
func main() {
	home, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	dir := flag.String("data", filepath.Join(home, "Jinchuan"), "storage directory")
	port := flag.Int("port", 8787, "HTTP port")
	desktop := flag.Bool("desktop", false, "exit when desktop launcher closes stdin")
	flag.Parse()
	if err = os.MkdirAll(*dir, 0700); err != nil {
		log.Fatal(err)
	}
	lock, err := lockDirectory(filepath.Join(*dir, ".lock"))
	if err != nil {
		log.Fatal("无法锁定数据目录，请检查权限或是否已运行近传。", err)
	}
	defer lock.Close()
	s := newServer(*dir)
	s.desktop = *desktop
	if err = s.load(); err != nil {
		log.Fatal(err)
	}
	go s.cleanupLoop()
	listener, err := net.Listen("tcp4", fmt.Sprintf(":%d", *port))
	if errors.Is(err, syscall.EADDRINUSE) {
		listener, err = net.Listen("tcp4", ":0")
	}
	if err != nil {
		log.Fatal(err)
	}
	s.port = strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	url := "http://127.0.0.1:" + s.port + "/#" + s.adminKey
	if *desktop {
		fmt.Println(url)
		go func() { io.Copy(io.Discard, os.Stdin); listener.Close() }()
	} else {
		launchBrowser(url)
		fmt.Println("请在本机浏览器打开（请勿分享此管理链接）", url)
		fmt.Println("局域网地址", addresses(s.port), "  连接码", s.code)
	}
	server := http.Server{Handler: s.handler(), ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16384}
	if err = server.Serve(listener); err != nil && !errors.Is(err, net.ErrClosed) {
		log.Fatal(err)
	}
}
