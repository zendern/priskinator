//go:build ignore

// Ast-grep-from-lock downloads the ast-grep that mise.lock pins for linux,
// checks it against the checksum there and writes the binary. The image build
// runs it, so the version and checksum stay in one place:
//
//	go run scripts/ast-grep-from-lock.go mise.lock <amd64|arm64> <output file>
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// platforms maps Go's architecture names to mise's.
var platforms = map[string]string{"amd64": "linux-x64", "arm64": "linux-arm64"}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 4 {
		log.Fatal("usage: ast-grep-from-lock <mise.lock> <amd64|arm64> <output file>")
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		log.Fatal("ast-grep-from-lock: ", err)
	}
}

func run(lock, arch, out string) error {
	content, err := os.ReadFile(lock)
	if err != nil {
		return err
	}
	url, checksum, err := pin(string(content), arch)
	if err != nil {
		return fmt.Errorf("%s: %w", lock, err)
	}
	archive, err := download(url)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != checksum {
		return fmt.Errorf("%s has sha256 %s, want %s", url, got, checksum)
	}
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return err
	}
	f, err := r.Open("ast-grep")
	if err != nil {
		return err
	}
	defer f.Close()
	binary, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	return os.WriteFile(out, binary, 0o755)
}

// pin reads the download address and checksum from the lockfile's table for
// arch.
func pin(lock, arch string) (url, checksum string, err error) {
	header := `[tools."aqua:ast-grep/ast-grep"."platforms.` + platforms[arch] + `"]` + "\n"
	_, table, ok := strings.Cut(lock, header)
	if !ok {
		return "", "", fmt.Errorf("no ast-grep for architecture %q", arch)
	}
	table, _, _ = strings.Cut(table, "\n[")
	u := regexp.MustCompile(`(?m)^url = "(https://[^"]+)"$`).FindStringSubmatch(table)
	c := regexp.MustCompile(`(?m)^checksum = "sha256:([0-9a-f]{64})"$`).FindStringSubmatch(table)
	if u == nil || c == nil {
		return "", "", fmt.Errorf("no https url and sha256 checksum for ast-grep on %s", arch)
	}
	return u[1], c[1], nil
}

func download(url string) ([]byte, error) {
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get %s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}
