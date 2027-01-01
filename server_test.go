package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

type clientTest struct {
	t       *testing.T
	url     string
	session *http.Cookie
}

func (c clientTest) do(method, path, data string, want int, extra ...string) ([]byte, http.Header) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.url+"/api/"+path, strings.NewReader(data))
	if err != nil {
		c.t.Fatal(err)
	}
	if c.session != nil {
		req.AddCookie(c.session)
	}
	req.Header.Set("X-Jinchuan", "1")
	for n := 0; n < len(extra); n += 2 {
		req.Header.Set(extra[n], extra[n+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		c.t.Fatalf("%s: status %d, want %d %s (%v)", path, res.StatusCode, want, b, err)
	}
	return b, res.Header
}
func (c clientTest) join(key string) clientTest {
	c.t.Helper()
	_, h := c.do("POST", "join", fmt.Sprintf(`{"key":%q,"name":"iPhone"}`, key), 204)
	res := http.Response{Header: h}
	c.session = res.Cookies()[0]
	return c
}
func TestPairSendAndRecover(t *testing.T) {
	s := newServer(t.TempDir())
	srv := httptest.NewServer(s.handler())
	defer srv.Close()
	c := clientTest{t, srv.URL, nil}
	c.do("GET", "state", "", 401)
	c.do("POST", "join", `{"key":"wrong"}`, 403)
	host, guest, other := c.join(s.adminKey), c.join(s.code), c.join(s.pairKey)
	guest.do("POST", "reset", "", 403)
	guest.do("POST", "delete?id=all", "", 403)
	guest.do("POST", "text", "test", 403, "Origin", "http://example.org")
	guest.do("POST", "text", "test", 403, "X-Jinchuan", "")
	guest.do("POST", "text", "   ", 400)
	guest.do("POST", "text", "测试\n<>", 201)
	host.do("POST", "file?name="+url.QueryEscape("../测试.bin"), "abc\x00xyz", 201)
	b, _ := guest.do("GET", "state", "", 200)
	if bytes.Contains(b, []byte(s.pairKey)) || bytes.Contains(b, []byte(guest.session.Value)) {
		t.Fatal("leaked credential")
	}
	var view struct {
		Items []Item
		Admin bool
	}
	if err := json.Unmarshal(b, &view); err != nil || view.Admin || len(view.Items) != 2 || view.Items[0].Name != "测试.bin" || view.Items[0].Mine || !view.Items[1].Mine {
		t.Fatal(string(b))
	}
	file, text := view.Items[0].ID, view.Items[1].ID
	c.do("GET", "file/"+file, "", 401)
	b, h := guest.do("GET", "file/"+file, "", 206, "Range", "bytes=1-4")
	if string(b) != "bc\x00x" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		t.Fatal("range download")
	}
	other.do("POST", "delete?id="+text, "", 403)
	guest.do("POST", "delete?id="+file, "", 403)
	host.do("POST", "reset", "", 204)
	other.do("GET", "state", "", 401)
	guest.do("GET", "file/"+file, "", 401)
	host.do("GET", "state", "", 200)
	s2 := newServer(s.dir)
	part := s2.path(token(), ".part")
	if err := os.WriteFile(part, []byte("unfinished"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s2.load(); err != nil || len(s2.items) != 2 {
		t.Fatalf("could not restore: %v", err)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatal("temporary file not cleaned")
	}
	next := httptest.NewServer(s2.handler())
	defer next.Close()
	c.url = next.URL
	admin := c.join(s2.adminKey)
	b, _ = admin.do("GET", "file/"+file, "", 200)
	if string(b) != "abc\x00xyz" {
		t.Fatal("file data changed")
	}
	admin.do("POST", "delete?id=all", "", 204)
	admin.do("GET", "file/"+file, "", 404)
	entries, err := os.ReadDir(s.dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "settings.json" {
		t.Fatalf("cleanup failed %v %v", entries, err)
	}
}

func TestLimits(t *testing.T) {
	s := newServer(t.TempDir())
	srv := httptest.NewServer(s.handler())
	defer srv.Close()
	c := clientTest{t, srv.URL, nil}
	for i := 0; i < 6; i++ {
		c.do("POST", "join", `{"key":"bad"}`, 403)
	}
	c.do("POST", "join", `{"key":"bad"}`, 429)
	user := c.join(s.pairKey)
	for _, char := range []string{"a", "字", "🌱"} {
		content := strings.Repeat(char, 100_000)
		user.do("POST", "text", content, 201)
		user.do("POST", "text", content+char, 400)
	}
	var view struct {
		TextLimit int
		Items     []Item
	}
	data, _ := user.do("GET", "state", "", 200)
	if err := json.Unmarshal(data, &view); err != nil || view.TextLimit != 100_000 || len(view.Items) != 3 || view.Items[0].Text != strings.Repeat("🌱", 100_000) {
		t.Fatal("100,000 character limit or roundtrip failed")
	}
	user.do("POST", "file?name=empty", "", 201)
	b, _ := user.do("GET", "state", "", 200)
	if !bytes.Contains(b, []byte("empty")) {
		t.Fatal("empty file not recorded")
	}
}
