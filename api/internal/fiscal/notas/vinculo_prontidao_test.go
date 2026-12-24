package notas

import "testing"

// X-36c: o selo «Pronto para 14/12» é vermelho só quando algo bloqueia (esquema divergente, chave ligada sem transações).
func TestMontarProntidaoVinculo(t *testing.T) {
	casos := []struct {
		nome       string
		xsd        []string
		chave      bool
		transacoes int
		pronto     bool
		cadastro   string
	}{
		{"padrão seguro", nil, false, 0, true, "atencao"},
		{"desligada com cadastro", nil, false, 3, true, "ok"},
		{"ligada com cadastro", nil, true, 1, true, "ok"},
		{"ligada sem cadastro", nil, true, 0, false, "erro"},
		{"esquema divergente", []string{"nfe_v4.00.xsd não confere"}, false, 2, false, "ok"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			p := montarProntidaoVinculo(c.xsd, c.chave, c.transacoes)
			if p.Pronto != c.pronto || len(p.Verificacoes) != 3 || p.Verificacoes[2].Situacao != c.cadastro || p.DataAlvo != "2026-12-14" {
				t.Fatalf("%+v", p)
			}
			if (len(c.xsd) > 0) != (p.Verificacoes[0].Situacao == "erro") {
				t.Fatalf("xsd: %+v", p.Verificacoes[0])
			}
		})
	}
}
