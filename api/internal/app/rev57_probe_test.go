package app_test

// Sondas da revisão independente do tetos-57. Só registram o que o servidor faz; não vão para o repositório.

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func log57(t *testing.T, passo string, r resp) {
	t.Helper()
	t.Logf("SONDA %s => %d %s", passo, r.Status, r.Body)
}

func (k cen57) pix57(t *testing.T) {
	t.Helper()
	pix := formasPorTipo(t, k.admin)["pix"]
	expect(t, k.admin.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
}

// P1: aprovação de compra gasta no mesmo PUT que troca o fornecedor e os itens e lança.
func TestRev57DocumentoTrocadoNoMesmoSalvar(t *testing.T) {
	k := montar57(t, "Rev57 P1", perms56Compra)
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	id := k.compraAberta(t, k.a.c, "20")
	k.aprovado(t, "compra", id)
	outro := fornecedor(t, k.admin, "11444777000161", "Outro Fornecedor")
	corpo := k.al.compra(k.al.confirm, "1")
	corpo["fornecedor_id"] = outro
	corpo["itens"] = []map[string]any{{"item_id": k.al.prod, "quantidade": "1", "custo_unit": "199,00"}}
	r := k.a.c.do("PUT", "/v1/compras-produtos/"+id, corpo)
	log57(t, "P1 trocar fornecedor, item e valor e lançar no mesmo PUT", r)
	t.Logf("SONDA P1 usadas=%d consumido=%d", k.usadas(t, id), k.consumido(t, k.a.id, comprMes56))
}

// P2: o mesmo com a aprovação de PAGAMENTO da compra paga no ato: o dinheiro vai para outro fornecedor.
func TestRev57PagamentoBeneficiarioTrocado(t *testing.T) {
	k := montar57(t, "Rev57 P2", append(slices.Clone(perms56Compra), perms56Fin...))
	k.pix57(t)
	k.teto(t, k.a.id, pagDia56, 100, 800)
	k.modo(t, `{"financeiro":"ativo"}`)
	m := k.al.compra(k.al.emAberto, "20")
	m["forma_pagamento"] = "avista"
	m["parcelas"] = []map[string]any{{"vencimento": "2026-11-12", "valor": "200,00", "forma": "pix"}}
	r := k.a.c.do("POST", "/v1/compras-produtos", m)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	k.aprovado(t, "pagamento", id)
	outro := fornecedor(t, k.admin, "11444777000161", "Outro Fornecedor")
	m["situacao_id"] = k.al.confirm
	m["fornecedor_id"] = outro
	r = k.a.c.do("PUT", "/v1/compras-produtos/"+id, m)
	log57(t, "P2 trocar o fornecedor e pagar no mesmo PUT", r)
	t.Logf("SONDA P2 usadas=%d consumido=%d", k.usadas(t, id), k.consumido(t, k.a.id, pagDia56))
}

// P3: compra paga no ato em duas parcelas: uma liberação só, duas baixas.
func TestRev57DuasParcelasNoAto(t *testing.T) {
	k := montar57(t, "Rev57 P3", append(slices.Clone(perms56Compra), perms56Fin...))
	k.pix57(t)
	k.teto(t, k.a.id, pagDia56, 100, 800)
	k.modo(t, `{"financeiro":"ativo"}`)
	m := k.al.compra(k.al.emAberto, "40")
	m["forma_pagamento"] = "parcelado"
	m["parcelas"] = []map[string]any{{"vencimento": "2026-11-12", "valor": "200,00", "forma": "pix"}, {"vencimento": "2026-12-12", "valor": "200,00", "forma": "pix"}}
	r := k.a.c.do("POST", "/v1/compras-produtos", m)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	log57(t, "P3 lançar sem aprovação", k.lancar(k.a.c, id))
	k.aprovado(t, "pagamento", id)
	log57(t, "P3 lançar com a aprovação do pagamento", k.lancar(k.a.c, id))
	log57(t, "P3 pedir de novo", pedirTeto57(k.a.c, "pagamento", id))
}

// P4: caminhos que só têm o código do gerente: o que a mensagem promete e o que o pedido responde.
func TestRev57SoCodigo(t *testing.T) {
	k := montar57(t, "Rev57 P4", append(append(slices.Clone(perms56Compra), perms56Fin...), "financeiro.receber.editar"))
	k.teto(t, k.a.id, pagDia56, 100, 800)
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"financeiro":"ativo","compras":"ativo"}`)
	fin := k.al.fin

	r := k.a.c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"valor": "200,00", "forma_pagamento_id": fin.din, "pago": true, "data_pagamento": br.HojeData().Format(time.DateOnly)}))
	log57(t, "P4a conta nova já paga", r)

	r = k.a.c.do("POST", "/v1/compras-produtos", k.al.compra(k.al.confirm, "20"))
	log57(t, "P4b compra nova já lançada", r)

	r = k.a.c.do("POST", "/v1/compras-produtos", k.al.compra(k.al.confirm, "5"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = k.a.c.do("PUT", "/v1/compras-produtos/"+id, k.al.compra(k.al.confirm, "20"))
	log57(t, "P4c edição que aumenta compra já lançada", r)
	log57(t, "P4c pedir a aprovação prometida", pedirTeto57(k.a.c, "compra", id))
	t.Logf("SONDA P4c situacao=%v", situacao57(t, k.a.c, "compra", id))

	forn := fornecedor(t, k.admin, "11444777000161", "Adiantado Fornecedor")
	r = k.a.c.do("POST", "/v1/financeiro/adiantamentos", map[string]any{"fornecedor_id": forn, "valor": "200,00",
		"forma_pagamento_id": fin.din, "conta_bancaria_id": fin.conta2})
	log57(t, "P4d adiantamento", r)
}

// P5: acima do teto máximo.
func TestRev57AcimaDoTetoMaximo(t *testing.T) {
	k := montar57(t, "Rev57 P5", perms56Compra)
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	id := k.compraAberta(t, k.a.c, "90") // 900 > 800
	log57(t, "P5 lançar", k.lancar(k.a.c, id))
	log57(t, "P5 pedir", pedirTeto57(k.a.c, "compra", id))
	t.Logf("SONDA P5 situacao=%v", situacao57(t, k.a.c, "compra", id))
}

// P6: a liberação pedida por Alfa é gasta pelo teto de Beta.
func TestRev57OutraPessoaGasta(t *testing.T) {
	k := montar57(t, "Rev57 P6", perms56Fin)
	c, cid := k.pessoa(t, "Gama57", perms56Fin)
	k.teto(t, k.a.id, pagDia56, 60, 1000)
	k.teto(t, cid, pagDia56, 10, 1000)
	k.modo(t, `{"financeiro":"ativo"}`)
	conta := k.conta(t, k.al.fin, "200,00", nil)
	k.aprovado(t, "pagamento", conta)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/baixas", map[string]any{"valor": "200,00"})
	log57(t, "P6 Gama paga com a liberação pedida por Alfa", r)
}

// P7: alçada de compra junto com o teto: recebimento em duas partes.
func TestRev57AlcadaERecebimentoParcial(t *testing.T) {
	for _, comCodigo := range []bool{false, true} {
		t.Run(fmt.Sprint("codigo=", comCodigo), func(t *testing.T) {
			k := montar57(t, fmt.Sprint("Rev57 P7 ", comCodigo), perms56Compra)
			k.teto(t, k.a.id, comprMes56, 100, 800)
			k.modo(t, `{"compras":"ativo"}`)
			definirAlcada(t, k.admin, "compra", "100,00", true, nil)
			id := k.compraAberta(t, k.a.c, "20")
			k.aprovado(t, "compra", id)
			corpo := map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "5"}}}
			if comCodigo {
				corpo[codigoCampo] = codigo56
			}
			log57(t, "P7 primeiro recebimento", k.a.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", corpo))
			log57(t, "P7 segundo recebimento", k.a.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}))
		})
	}
}

// P8: aprovação com o aprovador desativado depois.
func TestRev57AprovadorDesativado(t *testing.T) {
	k := montar57(t, "Rev57 P8", perms56Compra)
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	id := k.compraAberta(t, k.a.c, "20")
	k.aprovado(t, "compra", id)
	if _, err := k.h.db.Sys.Exec(t.Context(), `UPDATE users SET ativo = false WHERE id = $1`, k.b.id); err != nil {
		t.Fatal(err)
	}
	log57(t, "P8 lançar com o aprovador desativado", k.lancar(k.a.c, id))
}
