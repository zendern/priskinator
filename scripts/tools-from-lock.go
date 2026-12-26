//go:build ignore

// Tools-from-lock downloads the ast-grep and gitleaks that mise.lock pins for
// linux, checks each against the checksum there and writes the binaries. The
// image build runs it, so versions and checksums stay in one place:
//
//	go run scripts/tools-from-lock.go mise.lock <amd64|arm64> <output directory>
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// platforms maps Go's architecture names to mise's.
var platforms = map[string]string{"amd64": "linux-x64", "arm64": "linux-arm64"}

// tools maps each binary to its name in mise.lock.
var tools = map[string]string{
	"ast-grep": "aqua:ast-grep/ast-grep",
	"gitleaks": "aqua:gitleaks/gitleaks",
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 4 {
		log.Fatal("usage: tools-from-lock <mise.lock> <amd64|arm64> <output directory>")
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		log.Fatal("tools-from-lock: ", err)
	}
}

func run(lock, arch, out string) error {
	content, err := os.ReadFile(lock)
	if err != nil {
		return err
	}
	for binary, tool := range tools {
		url, checksum, err := pin(string(content), tool, arch)
		if err != nil {
			return fmt.Errorf("%s: %w", lock, err)
		}
		if err := install(url, checksum, binary, filepath.Join(out, binary)); err != nil {
			return err
		}
	}
	return nil
}

// install downloads the archive at url and writes the binary in it to out.
func install(url, checksum, binary, out string) error {
	archive, err := download(url)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != checksum {
		return fmt.Errorf("%s has sha256 %s, want %s", url, got, checksum)
	}
	extract := fromZip
	if strings.HasSuffix(url, ".tar.gz") {
		extract = fromTarGz
	}
	program, err := extract(archive, binary)
	if err != nil {
		return fmt.Errorf("%s in %s: %w", binary, url, err)
	}
	return os.WriteFile(out, program, 0o755)
}

func fromZip(archive []byte, name string) ([]byte, error) {
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func fromTarGz(archive []byte, name string) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	for r := tar.NewReader(z); ; {
		h, err := r.Next()
		if err != nil {
			return nil, err
		}
		if h.Name == name {
			return io.ReadAll(r)
		}
	}
}

// pin reads the download address and checksum from the lockfile's table for
// tool on arch.
func pin(lock, tool, arch string) (url, checksum string, err error) {
	header := `[tools."` + tool + `"."platforms.` + platforms[arch] + `"]` + "\n"
	_, table, ok := strings.Cut(lock, header)
	if !ok {
		return "", "", fmt.Errorf("no %s for architecture %q", tool, arch)
	}
	table, _, _ = strings.Cut(table, "\n[")
	u := regexp.MustCompile(`(?m)^url = "(https://[^"]+)"$`).FindStringSubmatch(table)
	c := regexp.MustCompile(`(?m)^checksum = "sha256:([0-9a-f]{64})"$`).FindStringSubmatch(table)
	if u == nil || c == nil {
		return "", "", fmt.Errorf("no https url and sha256 checksum for %s on %s", tool, arch)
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
