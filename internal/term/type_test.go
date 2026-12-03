//go:build !windows

package term

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestSendMessage(t *testing.T) {
	dir, err := os.MkdirTemp("", "sock")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan []map[string]any, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var lines []map[string]any
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			var m map[string]any
			_ = json.Unmarshal(sc.Bytes(), &m)
			lines = append(lines, m)
		}
		got <- lines
	}()
	if _, err := Type(Info{Program: "vscode", Socket: sock, Token: "tok"}, "run the\ntests"); err != nil {
		t.Fatal(err)
	}
	lines := <-got
	if len(lines) != 2 || lines[0]["token"] != "tok" {
		t.Fatalf("lines = %v", lines)
	}
	msg, _ := lines[1]["message"].(map[string]any)
	if lines[1]["type"] != "user" || msg["content"] != "run the tests" {
		t.Errorf("message = %v", lines[1])
	}
}
