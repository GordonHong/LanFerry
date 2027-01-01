package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

func mediaType(r *bufio.Reader) string {
	b, _ := r.Peek(512)
	t := http.DetectContentType(b)
	if strings.HasPrefix(t, "video/") || strings.HasPrefix(t, "audio/") {
		return t
	}
	if bytes.HasPrefix(b, []byte("fLaC")) {
		return "audio/flac"
	}
	if bytes.HasPrefix(b, []byte("OggS")) {
		return "audio/ogg"
	}
	if len(b) > 12 && string(b[4:8]) == "ftyp" {
		switch string(b[8:12]) {
		case "M4A ", "M4B ":
			return "audio/mp4"
		case "qt  ":
			return "video/quicktime"
		}
	}
	if len(b) > 2 && b[0] == 255 && b[1]&0xe0 == 0xe0 && b[1]&6 != 0 {
		return "audio/mpeg"
	}
	return ""
}
func cleanFolder(input string) string {
	var parts []string
	for _, v := range strings.Split(strings.ReplaceAll(input, "\\", "/"), "/") {
		v = strings.TrimSpace(v)
		if v == "" || v == "." || v == ".." {
			continue
		}
		parts = append(parts, cleanName(v))
		if len(parts) >= 64 {
			break
		}
	}
	return strings.Join(parts, "/")
}
func archiveName(item Item, seen map[string]bool) string {
	name := cleanName(item.Name)
	if item.Kind == "text" {
		name = "文字 " + time.UnixMilli(item.Created).Format("20060102-150405") + ".txt"
	}
	folder := cleanFolder(item.Folder)
	ext := path.Ext(name)
	result := path.Join(folder, name)
	for k := 2; seen[strings.ToLower(result)]; k++ {
		result = path.Join(folder, fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), k, ext))
	}
	seen[strings.ToLower(result)] = true
	return result
}
func (s *Server) archive(w http.ResponseWriter, r *http.Request, u *Session) {
	wanted := map[string]bool{}
	for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
		wanted[id] = true
	}
	s.Lock()
	var selected []Item
	for _, v := range s.items {
		if wanted[v.ID] {
			selected = append(selected, v)
		}
	}
	s.Unlock()
	if len(selected) == 0 || len(selected) != len(wanted) {
		fail(w, 404, "所选内容已变化，请刷新重试")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="Jinchuan-`+time.Now().Format("20060102-150405")+`.zip"`)
	z := zip.NewWriter(w)
	used := map[string]bool{}
	for _, v := range selected {
		header := &zip.FileHeader{Name: archiveName(v, used), Method: zip.Store, Modified: time.UnixMilli(v.Created)}
		dst, err := z.CreateHeader(header)
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		if v.Kind == "text" {
			_, err = io.WriteString(dst, v.Text)
		} else {
			f, e := os.Open(s.path(v.ID, ".bin"))
			if e != nil {
				panic(http.ErrAbortHandler)
			}
			_, err = io.CopyN(dst, f, v.Size)
			f.Close()
		}
		if err != nil {
			panic(http.ErrAbortHandler)
		}
	}
	if z.Close() != nil {
		panic(http.ErrAbortHandler)
	}
}
