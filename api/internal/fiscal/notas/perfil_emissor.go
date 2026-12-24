package notas

import "nitrous/api/internal/fiscal"

// Perfil do emissor por loja (X-41, NT 2026.007 v1.11): «normal» é o padrão; «exclusivo_ibscbs» emite NF-e sem IE nem ICMS.
const PerfilExclusivoIBSCBS = fiscal.PerfilExclusivoIBSCBS

func PerfilEmissorValido(p string) bool {
	return p == fiscal.PerfilNormal || p == PerfilExclusivoIBSCBS
}

// avisosPerfil são avisos de prontidão do perfil, que não impedem a emissão.
func avisosPerfil(c FiscalConfig) []string {
	if c.PerfilEmissor == PerfilExclusivoIBSCBS && !fiscal.ListaCFOPExclusivoIBSCBSCompleta() {
		return []string{fiscal.AvisoListaCFOPExclusivo}
	}
	return nil
}
