package iam

import "nitrous/api/internal/platform/acesso"

func IPPermitido(regras []string, remoto string) bool {
	if len(regras) == 0 {
		return true
	}
	redes, _ := acesso.ParseRedes(regras)
	return acesso.IPEmRedes(redes, remoto)
}
