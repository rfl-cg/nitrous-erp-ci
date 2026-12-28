package iam

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/acesso"
)

// A explicação do próprio acesso troca trechos das frases do motor: se a redação de lá mudar, a troca daqui muda junto (LING-64).
func TestSegundaPessoaAcompanhaOsTextosDoMotor(t *testing.T) {
	for _, codigo := range []string{acesso.MotivoConcedida, acesso.MotivoAjusteLiga, acesso.MotivoAjusteDesliga, acesso.MotivoNegadaRestricao, acesso.MotivoNegadaGrupo, ""} {
		motor := acesso.TextoVeredito("vendas.vendas.ver", acesso.Veredito{Codigo: codigo})
		if proprio := naSegundaPessoa.Replace(motor); strings.Contains(proprio, "pessoa") {
			t.Errorf("%q: a explicação própria ainda fala em terceira pessoa: %s", codigo, proprio)
		}
	}
}
