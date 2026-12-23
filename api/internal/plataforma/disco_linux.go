//go:build linux

package plataforma

import "syscall"

// medirDisco devolve o total e o usado, em bytes, do ponto de montagem, na conta do df (o espaço reservado ao root não conta como livre).
func medirDisco(path string) (total, usado int64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, false
	}
	bs := int64(st.Bsize)
	usado = (int64(st.Blocks) - int64(st.Bfree)) * bs
	return usado + int64(st.Bavail)*bs, usado, true
}
