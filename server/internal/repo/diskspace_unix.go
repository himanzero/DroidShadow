//go:build unix

package repo

import (
	"os"
	"path/filepath"
	"syscall"
)

func availableBytesAtPath(target string) (int64, bool) {
	cur := filepath.Clean(target)
	for {
		if _, err := os.Stat(cur); err == nil {
			var st syscall.Statfs_t
			if err := syscall.Statfs(cur, &st); err == nil {
				return int64(st.Bavail) * int64(st.Bsize), true
			}
			return -1, false
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return -1, false
		}
		cur = parent
	}
}
