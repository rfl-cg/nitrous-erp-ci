//go:build linux

package exportacao

import "syscall"

// espacoLivre devolve os bytes livres (para quem não é root) no disco da pasta.
func espacoLivre(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
