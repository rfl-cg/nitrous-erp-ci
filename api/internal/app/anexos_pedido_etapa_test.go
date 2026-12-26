package app_test

import (
	"mime"
	"strings"
	"testing"
)

// SEG-15 (auditoria L9): o anexo de pedido segue a etapa do documento; quem só vê orçamento não lê anexo de venda.
// Também confere o Content-Disposition do download com nome de arquivo com aspas, acento e ponto e vírgula.
func TestAnexosDePedidoPorEtapa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Anexos Pedido Etapa")
	x := montarVendas(t, c)
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	orc := func() string {
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
			"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "15,60", "forma_id": x.formaDinheiro}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	alvo := func(id string) string { return "/v1/anexos?entidade=pedido&entidade_id=" + id }
	soOrcamento := orc()
	venda := orc()
	expect(t, c.do("POST", "/v1/orcamentos/"+venda+"/gerar-venda", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)

	nomeEstranho := "relatório \"final\"; v2.pdf"
	r := c.upload(alvo(soOrcamento), nomeEstranho, pdfAnexoLanc)
	expect(t, r, 201)
	anexoOrc := r.M()["id"].(string)
	r = c.upload(alvo(venda), "contrato.pdf", pdfAnexoLanc)
	expect(t, r, 201)
	anexoVenda := r.M()["id"].(string)

	// o cabeçalho do download sai escapado e sem injeção
	r = c.do("GET", "/v1/anexos/"+anexoOrc, nil)
	expect(t, r, 200)
	d := r.Header.Get("Content-Disposition")
	_, par, err := mime.ParseMediaType(d)
	if err != nil || strings.ContainsAny(d, "\r\n") || strings.Count(d, `filename="`) != 1 || par["filename"] != nomeEstranho {
		t.Fatalf("Content-Disposition: %q %v %v", d, par, err)
	}

	soOrc := usuarioComLojas(t, h, c, "Anexo So Orcamento", []string{"vendas.orcamentos.ver", "vendas.orcamentos.editar"}, []string{loja})
	soVen := usuarioComLojas(t, h, c, "Anexo So Venda", []string{"vendas.vendas.ver", "vendas.vendas.editar"}, []string{loja})

	// orçamento: só orçamento
	expect(t, soOrc.do("GET", alvo(soOrcamento), nil), 200)
	expect(t, soOrc.do("GET", "/v1/anexos/"+anexoOrc, nil), 200)
	expect(t, soOrc.upload(alvo(soOrcamento), "novo.pdf", pdfAnexoLanc), 201)
	expect(t, soVen.do("GET", alvo(soOrcamento), nil), 403)
	expect(t, soVen.do("GET", "/v1/anexos/"+anexoOrc, nil), 403)
	expect(t, soVen.upload(alvo(soOrcamento), "x.pdf", pdfAnexoLanc), 403)
	expect(t, soVen.do("DELETE", "/v1/anexos/"+anexoOrc, nil), 403)

	// venda: só venda
	expect(t, soVen.do("GET", alvo(venda), nil), 200)
	expect(t, soVen.do("GET", "/v1/anexos/"+anexoVenda, nil), 200)
	expect(t, soVen.upload(alvo(venda), "outro.pdf", pdfAnexoLanc), 201)
	expect(t, soOrc.do("GET", alvo(venda), nil), 403)
	expect(t, soOrc.do("GET", "/v1/anexos/"+anexoVenda, nil), 403)
	expect(t, soOrc.upload(alvo(venda), "x.pdf", pdfAnexoLanc), 403)
	expect(t, soOrc.do("DELETE", "/v1/anexos/"+anexoVenda, nil), 403)

	// quem tem as duas continua vendo tudo
	expect(t, c.do("GET", alvo(venda), nil), 200)
	expect(t, c.do("GET", alvo(soOrcamento), nil), 200)
}
