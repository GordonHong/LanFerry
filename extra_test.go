package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDevices(t *testing.T) {
	s := newServer(t.TempDir())
	srv := httptest.NewServer(s.handler())
	defer srv.Close()
	c := clientTest{t, srv.URL, nil}
	admin, guest := c.join(s.adminKey), c.join(s.code)
	guest.do("POST", "device", `{"action":"rename","name":"我的手机"}`, 204)
	b, _ := admin.do("GET", "state", "", 200)
	var v struct{ Devices []struct{ ID, Name string } }
	if json.Unmarshal(b, &v) != nil || len(v.Devices) != 1 || v.Devices[0].Name != "我的手机" {
		t.Fatal("rename failed")
	}
	id := v.Devices[0].ID
	trust := `{"action":"trust","id":"` + id + `"}`
	guest.do("POST", "device", trust, 403)
	admin.do("POST", "device", trust, 204)
	_, h := guest.do("GET", "state", "", 200)
	if !strings.Contains(h.Get("Set-Cookie"), "Expires=") {
		t.Fatal("cookie not persisted")
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, "settings.json"))
	if err != nil || bytes.Contains(raw, []byte(guest.session.Value)) {
		t.Fatal("invalid trust storage")
	}
	next := newServer(s.dir)
	if err := next.load(); err != nil {
		t.Fatal(err)
	}
	srv2 := httptest.NewServer(next.handler())
	defer srv2.Close()
	guest.url = srv2.URL
	c.url = srv2.URL
	guest.do("GET", "state", "", 200)
	admin = c.join(next.adminKey)
	admin.do("POST", "device", `{"action":"kick","id":"`+id+`"}`, 204)
	guest.do("GET", "state", "", 401)
	again := newServer(s.dir)
	if err := again.load(); err != nil || len(again.sessions) > 0 {
		t.Fatal("kick not permanent")
	}
}
func TestArchiveAndExpiry(t *testing.T) {
	s := newServer(t.TempDir())
	srv := httptest.NewServer(s.handler())
	defer srv.Close()
	c := clientTest{t, srv.URL, nil}
	admin, guest := c.join(s.adminKey), c.join(s.code)
	guest.do("POST", "file?name=hello.txt&folder=../photo/../today", "one", 201)
	guest.do("POST", "file?name=hello.txt&folder=photo/today", "two", 201)
	guest.do("POST", "text", "文字", 201)
	guest.do("POST", "file?name=test.wav", "RIFFxxxxWAVEfmt ", 201)
	b, _ := admin.do("GET", "state", "", 200)
	var v struct{ Items []Item }
	if json.Unmarshal(b, &v) != nil || len(v.Items) != 4 || v.Items[0].Media != "audio/wave" {
		t.Fatal(string(b))
	}
	_, h := admin.do("GET", "file/"+v.Items[0].ID+"?preview=1", "", 206, "Range", "bytes=1-5")
	if h.Get("Content-Disposition") != "" {
		t.Fatal("media download forced")
	}
	keys := []string{}
	for _, i := range v.Items {
		keys = append(keys, i.ID)
	}
	b, _ = guest.do("GET", "archive?ids="+strings.Join(keys, ","), "", 200)
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != 4 || z.File[2].Name != "photo/today/hello.txt" || z.File[3].Name != "photo/today/hello (2).txt" {
		t.Fatal("folder layout")
	}
	f, err := z.File[3].Open()
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil || string(data) != "one" {
		t.Fatal("archive contents changed")
	}
	guest.do("POST", "device", `{"action":"cleanup","hours":1}`, 403)
	admin.do("POST", "device", `{"action":"cleanup","hours":1}`, 204)
	s.Lock()
	defer s.Unlock()
	if len(s.items) != 4 {
		t.Fatal("unexpected deletion")
	}
	s.expire(time.Now().Add(2 * time.Hour))
	if len(s.items) != 0 {
		t.Fatal("expiry failed")
	}
}
