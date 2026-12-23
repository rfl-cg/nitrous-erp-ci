package app_test

import (
	"strings"
	"testing"
)

// TEST-45 (seguimento do ROB-71): o `loja_id` bem formado de OUTRA loja da MESMA empresa, pedido por um usuário que só
// tem a loja A (user_lojas), é 403 nas 12 rotas que o ROB-71 passou a ler com `perms.ParseLojaFiltro`. A checagem de
// acesso fica em `perms.LojaAlvo`/`LojaDoFiltro`/`RequireLoja` (CF-02/S-04); o `TestLojaIDMalformadoEh422` só prova o 422
// e o «loja de outra empresa nunca dá 5xx», e nenhum teste pedia a loja B de quem só tem a A.
//
// Rotas e onde cada uma confere o acesso (todas depois do `perms.Require` da permissão, antes de ler dados):
//   - /fiscal/nfe, /fiscal/nfce        → notas.Service.Listar            (notas_lista.go: LojaDoFiltro)
//   - /fiscal/nfse                     → notasservico.Service.Listar     (lista.go: LojaDoFiltro)
//   - /fiscal/config                   → notas.Service.ObterConfig       (config.go: LojaAlvo)
//   - /fiscal/nfse/config              → notasservico.Service.ObterConfig (config.go: LojaAlvo)
//   - /fiscal/{nfe,nfce}/inutilizacoes → notas.Service.Inutilizacoes     (emissao.go: LojaAlvo)
//   - /fiscal/nfe/numeros-pulados      → notas.Service.NumerosPulados    (numeros_pulados.go: LojaAlvo)
//   - /fiscal/nfe-cartas               → notas.Service.Cartas            (emissao.go: LojaAlvo, sem id de nota)
//   - /fiscal/transacoes-pagamento/pix-inter → notas.Service.ListarPixInterPagos (transacoes_pagamento.go: LojaAlvo)
//   - /fiscal/vinculo-pagamento/prontidao    → notas.Service.ProntidaoVinculoPagamento (vinculo_prontidao.go: LojaAlvo)
//   - /produtos/{id}/alternativas-com-saldo  → itens.Service.AlternativasComSaldoDoItem (alternativos.go: LojaAlvo + RequireLoja)
func TestLojaIDDeOutraLojaComUsuarioRestritoEh403(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Mercado Loja Id 403") // lojas A (principal) e «Filial B»; x.soA só tem a A

	// o usuário restrito precisa só das permissões fiscais e de itens que as 12 rotas pedem
	restrito := usuarioComLojas(t, h, x.admin, "So A Fiscal Itens", []string{"fiscal.*", "itens.*"}, []string{x.lojaA})

	b := carregarBase(t, x.admin)
	b.loja = x.lojaA
	prod := prodComSaldo(t, x.admin, b, "Produto Loja 403", "5") // a rota de alternativas dá 404 para um produto que não existe

	rotas := rotasComLojaID(prod)
	for _, rota := range rotas {
		// a própria loja, explícita ou pela loja ativa (vazio): 200
		expect(t, restrito.do("GET", rota, nil), 200)
		expect(t, restrito.do("GET", rota+"?loja_id=", nil), 200)
		expect(t, restrito.do("GET", rota+"?loja_id="+x.lojaA, nil), 200)

		// a outra loja da mesma empresa: 403 com a mensagem de loja, sem o nome da filial
		r := restrito.do("GET", rota+"?loja_id="+x.lojaB, nil)
		ehProblema403(t, r, rota+"?loja_id=<filial>")
		if strings.Contains(string(r.Body), "Filial B") {
			t.Errorf("%s: o 403 vazou o nome da filial: %s", rota, r.Body)
		}
	}

	// o administrador ("*") alcança as duas lojas; quem tem as duas também
	for _, rota := range rotas {
		expect(t, x.admin.do("GET", rota+"?loja_id="+x.lojaB, nil), 200)
		expect(t, x.ambas.do("GET", rota+"?loja_id="+x.lojaB, nil), 200)
	}
}
