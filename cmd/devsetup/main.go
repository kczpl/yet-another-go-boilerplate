// Command devsetup creates a local .env once for this checkout.
package main

import (
	"errors"
	"fmt"
	"hash/crc32"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func main() {
	if err := setup(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func setup() error {
	if _, err := os.Lstat(".env"); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			fmt.Println("Kept the existing .env.")
		}
		return err
	}
	template, err := os.ReadFile(".env.example")
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	trees, err := worktrees()
	if err != nil {
		return err
	}
	settings, err := settingsFor(string(template), cwd, trees)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(".env", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(settings)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return errors.Join(err, os.Remove(".env"))
	}
	return nil
}

func worktrees() ([]string, error) {
	out, err := exec.Command("git", "worktree", "list", "--porcelain", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("list Git worktrees (run git init in a new project): %w", err)
	}
	var paths []string
	for field := range strings.SplitSeq(string(out), "\x00") {
		if path, ok := strings.CutPrefix(field, "worktree "); ok {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// Give concurrent setups separate starting slots. Keep older reservations
// when a worktree disappears and the order changes.
func settingsFor(template, cwd string, trees []string) (string, error) {
	start := max(0, slices.Index(trees, cwd))
	reserved := reservedPorts(trees)
	pg := strings.Contains(template, "\nPOSTGRES_PORT=")
	for slot := start; slot < 1000; slot += max(1, len(trees)) {
		offset := 10 * slot
		ports := []int{8080 + offset, 6060 + offset}
		if pg {
			ports = append(ports, 6061+offset, 5432+offset, 5433+offset)
		}
		if !available(ports, reserved) {
			continue
		}
		settings := strings.NewReplacer("PORT=8080", "PORT="+strconv.Itoa(ports[0]),
			"POSTGRES_PORT=5432", "POSTGRES_PORT="+strconv.Itoa(5432+offset),
			"POSTGRES_TEST_PORT=5433", "POSTGRES_TEST_PORT="+strconv.Itoa(5433+offset),
			"localhost:5432/", "localhost:"+strconv.Itoa(5432+offset)+"/").Replace(template)
		settings += fmt.Sprintf("\nDEBUG_ADDR=localhost:%d\n", ports[1])
		if pg {
			settings += fmt.Sprintf("WORKER_DEBUG_ADDR=localhost:%d\n", 6061+offset)
		}
		if start != 0 {
			settings += fmt.Sprintf("COMPOSE_PROJECT_NAME=dev-%08x\n", crc32.ChecksumIEEE([]byte(cwd)))
		}
		fmt.Printf("Local API http://localhost:%d (debug port %d)\n", ports[0], ports[1])
		return settings, nil
	}
	return "", errors.New("no free local port set")
}

func reservedPorts(trees []string) map[int]bool {
	ports := map[int]bool{}
	for _, tree := range trees {
		data, err := os.ReadFile(filepath.Join(tree, ".env"))
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			if value, ok := strings.CutPrefix(line, "API_PORT="); ok {
				port, _ := strconv.Atoi(value)
				ports[port] = true
			}
		}
	}
	return ports
}

func available(ports []int, reserved map[int]bool) bool {
	for _, port := range ports {
		if reserved[port] {
			return false
		}
		l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			return false
		}
		_ = l.Close()
	}
	return true
}
