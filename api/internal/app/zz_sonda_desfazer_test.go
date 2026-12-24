package app_test

import (
	"testing"
)

func TestSondaDesfazerTransitoNaoRetiraDoDestino(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Sonda Transito")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte"}), 201)
	filial := textoSys(t, h, `SELECT id::text FROM lojas WHERE nome = 'Filial Norte'`)
	// o destino já tem saldo próprio (transferência instantânea antes de ligar o trânsito)
	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": filial,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5"}}}), 201)
	cfg := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	cfg["transferencia_transito"] = true
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	saldos := func() string {
		return textoSys(t, h, `SELECT string_agg(l.nome || '=' || il.atual::numeric(14,3)::text, ' ' ORDER BY l.nome) FROM item_lojas il JOIN lojas l ON l.id = il.loja_id WHERE il.item_id = $1`, x.arroz)
	}
	o := falarVivo(t, c, "transfere 3 de arroz para a loja Filial Norte")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	antes := saldos()
	o = desfazerTexto(t, c)
	t.Logf("SONDA transito: antes %s | depois %s | resposta %v", antes, saldos(), o["mensagem"])
	t.Logf("SONDA transito: %s", textoSys(t, h, `SELECT string_agg(numero::text || ':' || situacao, ' ' ORDER BY created_at) FROM transferencias`))
	if textoSys(t, h, `SELECT atual::numeric(14,3)::text FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, x.arroz, filial) != "5.000" {
		t.Errorf("o destino perdeu saldo próprio: %s", saldos())
	}
}

func TestSondaDesfazerAjusteDepoisDeContagemSemDiferenca(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Sonda Contagem")
	x := montarVendas(t, c)
	saldo := func() string {
		return textoSys(t, h, `SELECT atual::numeric(14,3)::text FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, x.arroz, x.b.loja)
	}
	o := falarVivo(t, c, "tira 2 de arroz do estoque")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	contado := saldo()
	r := c.do("POST", "/v1/contagens", map[string]any{"nome": "Inventário", "area": "Corredor 1"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/contagens/"+id+"/leituras", map[string]any{"item_id": x.arroz, "quantidade": contado, "chave": chaveC()}), 201)
	expect(t, c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 200)
	o = desfazerTexto(t, c)
	t.Logf("SONDA contagem: contado %s | depois %s | resposta %v", contado, saldo(), o["mensagem"])
	if saldo() != contado {
		t.Errorf("o desfazer somou por cima da contagem: contado %s, ficou %s", contado, saldo())
	}
}

func TestSondaDesfazerComAnexo(t *testing.T) {
	h, c, _ := montarContaAssistente(t)
	id := textoSys(t, h, `SELECT id::text FROM lancamentos WHERE deleted_at IS NULL`)
	expect(t, c.upload("/v1/anexos?entidade=lancamento&entidade_id="+id, "comprovante.pdf", pdfAnexoLanc), 201)
	o := desfazerTexto(t, c)
	t.Logf("SONDA anexo: resposta %v", o["mensagem"])
	if contarSys(t, h, `SELECT count(*) FROM lancamentos WHERE deleted_at IS NULL`) != 1 {
		t.Errorf("o lançamento com anexo foi apagado")
	}
}
