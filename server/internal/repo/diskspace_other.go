//go:build !unix

package repo

func availableBytesAtPath(_ string) (int64, bool) {
	return -1, false
}
