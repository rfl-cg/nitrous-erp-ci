package app_test

// desfazer-57: o «Desfazer» de 2 h dos módulos não apaga nem reverte o que mudou depois que o Assistente fez (edição, recebimento,
// pagamento, conciliação, envio, contagem). Cada teste faz a ação pelo Assistente, mexe pela tela e tenta desfazer.

import (
	"context"
	"strings"
	"testing"
	"time"
)

func desfazerRecusado(t *testing.T, c *client, motivo string) {
	t.Helper()
	o := desfazerTexto(t, c)
	if m, _ := o["mensagem"].(string); !strings.Contains(m, "Não foi possível desfazer") || !strings.Contains(m, motivo) {
		t.Fatalf("esperava a recusa com «%s»: %v", motivo, o)
	}
}

func textoSys(t *testing.T, h *harness, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func montarContaAssistente(t *testing.T) (*harness, *client, finBase) {
	t.Helper()
	h := setup(t)
	c, _ := h.empresa("Desfazer Financeiro")
	b := montarFin(t, c)
	expect(t, c.do("POST", "/v1/fornecedores", clientePJ("42407426000104", "Distribuidora Norte")), 201)
	o := falarVivo(t, c, "lançar conta a pagar de 350,50 para Distribuidora Norte vence 10/12 referente a aluguel do galpão")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	return h, c, b
}

func TestDesfazerModulosLancamentoEditado(t *testing.T) {
	h, c, b := montarContaAssistente(t)
	id := textoSys(t, h, `SELECT id::text FROM lancamentos WHERE deleted_at IS NULL`)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(map[string]any{"descricao": "Aluguel conferido", "valor": "360,00", "vencimento": "2026-12-10"})), 200)
	desfazerRecusado(t, c, "mudou depois")
	if contarSys(t, h, `SELECT count(*) FROM lancamentos WHERE deleted_at IS NULL AND valor = 360`) != 1 {
		t.Fatal("o lançamento editado foi apagado")
	}
}

func TestDesfazerModulosBaixaConciliada(t *testing.T) {
	h, c, _ := montarContaAssistente(t)
	o := falarVivo(t, c, "baixa a conta da Distribuidora")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	id := textoSys(t, h, `SELECT id::text FROM lancamentos WHERE deleted_at IS NULL`)
	conta := textoSys(t, h, `SELECT conta_id::text FROM lancamento_baixas WHERE estornada_em IS NULL`)
	baixa := textoSys(t, h, `SELECT id::text FROM lancamento_baixas WHERE estornada_em IS NULL`)
	extrato, _ := importarOFX(t, c, conta, lancOFX{time.Now().Format("20060102"), "-350.50", "BX1", "PAGAMENTO ALUGUEL"})
	linha := linhasDe(t, c, extrato)["BX1"].ID
	expect(t, c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+linha+"/conciliar", map[string]any{"lancamento_id": id, "baixa_id": baixa}), 200)
	desfazerRecusado(t, c, "mudou depois")
	if contarSys(t, h, `SELECT count(*) FROM lancamento_baixas WHERE estornada_em IS NULL`) != 1 {
		t.Fatal("a baixa conciliada foi estornada")
	}
}

func TestDesfazerModulosAjusteDepoisDeZerar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Ajuste")
	x := montarVendas(t, c)
	o := falarVivo(t, c, "tira 2 de arroz do estoque")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	expect(t, c.do("POST", "/v1/ajustes-estoque/zerar", map[string]any{"observacoes": "inventário"}), 201)
	desfazerRecusado(t, c, "zerado")
	if s := textoSys(t, h, `SELECT atual::numeric(14,3)::text FROM item_lojas WHERE item_id = $1`, x.arroz); s != "0.000" {
		t.Fatalf("o estoque zerado voltou a ter saldo: %s", s)
	}
}

func TestDesfazerModulosTransferenciaRecebida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Transferência")
	montarVendas(t, c)
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte"}), 201)
	ligarTransito(t, c)
	o := falarVivo(t, c, "transfere 3 de arroz para a loja Filial Norte")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	id := textoSys(t, h, `SELECT id::text FROM transferencias`)
	expect(t, c.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{}), 200)
	desfazerRecusado(t, c, "mudou depois")
	if contarSys(t, h, `SELECT count(*) FROM transferencias`) != 1 {
		t.Fatal("a transferência recebida ganhou uma volta")
	}
}

func TestDesfazerModulosCompraEditada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Compra")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/fornecedores", clientePJ("42407426000104", "Distribuidora Norte")), 201)
	o := falarVivo(t, c, "pedido de compra de 20 arroz do fornecedor Distribuidora Norte a 12,50")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	id := textoSys(t, h, `SELECT id::text FROM compras WHERE deleted_at IS NULL`)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, map[string]any{
		"fornecedor_id": textoSys(t, h, `SELECT fornecedor_id::text FROM compras WHERE id = $1`, id),
		"data_emissao":  textoSys(t, h, `SELECT data_emissao::text FROM compras WHERE id = $1`, id),
		"situacao_id":   textoSys(t, h, `SELECT situacao_id::text FROM compras WHERE id = $1`, id),
		"observacoes":   "combinado por telefone",
		"itens":         []map[string]any{{"item_id": x.arroz, "quantidade": "24", "custo_unit": "12,50"}},
	}), 200)
	desfazerRecusado(t, c, "mudou depois")
	if contarSys(t, h, `SELECT count(*) FROM compras WHERE deleted_at IS NULL AND observacoes = 'combinado por telefone'`) != 1 {
		t.Fatal("a compra editada foi apagada")
	}
}

func TestDesfazerModulosCotacaoEditada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Cotação")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/fornecedores", clientePJ("42407426000104", "Distribuidora Norte")), 201)
	o := falarVivo(t, c, "cotação de 20 arroz com Distribuidora Norte")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	id := textoSys(t, h, `SELECT id::text FROM cotacoes WHERE deleted_at IS NULL`)
	expect(t, c.do("PUT", "/v1/cotacoes/"+id, map[string]any{
		"data":         textoSys(t, h, `SELECT data::text FROM cotacoes WHERE id = $1`, id),
		"obs_internas": "pedir prazo de 30 dias",
		"fornecedores": []map[string]any{{"fornecedor_id": textoSys(t, h, `SELECT fornecedor_id::text FROM cotacao_fornecedores WHERE cotacao_id = $1`, id),
			"email": textoSys(t, h, `SELECT email FROM cotacao_fornecedores WHERE cotacao_id = $1`, id)}},
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "30"}},
	}), 200)
	desfazerRecusado(t, c, "mudou depois")
	if contarSys(t, h, `SELECT count(*) FROM cotacoes WHERE deleted_at IS NULL`) != 1 {
		t.Fatal("a cotação editada foi apagada")
	}
}

func TestDesfazerModulosAgendaEditada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Agenda")
	o := falarVivo(t, c, "marca reunião com João sexta 10h por 2 horas")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	id := textoSys(t, h, `SELECT id::text FROM agenda_itens WHERE deleted_at IS NULL`)
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "Reunião com João na filial"}), 200)
	desfazerRecusado(t, c, "mudou depois")
	if contarSys(t, h, `SELECT count(*) FROM agenda_itens WHERE deleted_at IS NULL`) != 1 {
		t.Fatal("o compromisso editado foi apagado")
	}
}

func saldoSys(t *testing.T, h *harness, item, loja string) string {
	t.Helper()
	return textoSys(t, h, `SELECT atual::numeric(14,3)::text FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, item, loja)
}

// A transferência ainda em trânsito não chegou: desfazer é cancelar, sem tocar no saldo próprio do destino.
func TestDesfazerModulosTransferenciaEmTransito(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Trânsito")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte"}), 201)
	filial := textoSys(t, h, `SELECT id::text FROM lojas WHERE nome = 'Filial Norte'`)
	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": filial,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5"}}}), 201)
	ligarTransito(t, c)
	o := falarVivo(t, c, "transfere 3 de arroz para a loja Filial Norte")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	if r := desfazerTexto(t, c); !strings.HasPrefix(r["mensagem"].(string), "Desfeito") {
		t.Fatalf("o desfazer do que está em trânsito devia cancelar: %v", r)
	}
	if origem, destino := saldoSys(t, h, x.arroz, x.b.loja), saldoSys(t, h, x.arroz, filial); origem != "3.000" || destino != "5.000" {
		t.Fatalf("saldos depois do desfazer: origem %s, destino %s", origem, destino)
	}
	if contarSys(t, h, `SELECT count(*) FROM transferencias`) != 2 || contarSys(t, h, `SELECT count(*) FROM transferencias WHERE situacao = 'cancelada'`) != 1 {
		t.Fatal("esperava a transferência do Assistente cancelada, sem uma de volta")
	}
}

// Trânsito ligado depois de uma transferência imediata: a volta ficaria pendente, então não responde «Desfeito».
func TestDesfazerModulosTransitoLigadoDepois(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Trânsito Depois")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte"}), 201)
	o := falarVivo(t, c, "transfere 3 de arroz para a loja Filial Norte")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	ligarTransito(t, c)
	desfazerRecusado(t, c, "Transferências")
	if contarSys(t, h, `SELECT count(*) FROM transferencias`) != 1 || saldoSys(t, h, x.arroz, x.b.loja) != "5.000" {
		t.Fatal("a volta pendente foi criada")
	}
}

// A contagem que bate com o saldo não gera movimento, mas vale do mesmo jeito: a prateleira tem 6.
func TestDesfazerModulosAjusteDepoisDeContagemSemDiferenca(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Desfazer Contagem")
	x := montarVendas(t, c)
	o := falarVivo(t, c, "tira 2 de arroz do estoque")
	confirmarPorToque(t, c, acaoIDDe(t, o))
	r := c.do("POST", "/v1/contagens", map[string]any{"nome": "Conferência", "area": "Corredor 1"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/contagens/"+id+"/leituras", map[string]any{"item_id": x.arroz, "quantidade": "6", "chave": chaveC()}), 201)
	expect(t, c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 200)
	desfazerRecusado(t, c, "contado")
	if s := saldoSys(t, h, x.arroz, x.b.loja); s != "6.000" {
		t.Fatalf("o ajuste voltou por cima da contagem: saldo %s", s)
	}
}

func TestDesfazerModulosLancamentoComAnexo(t *testing.T) {
	h, c, _ := montarContaAssistente(t)
	id := textoSys(t, h, `SELECT id::text FROM lancamentos WHERE deleted_at IS NULL`)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	expect(t, c.upload("/v1/anexos?entidade=lancamento&entidade_id="+id, "comprovante.png", png), 201)
	desfazerRecusado(t, c, "mudou depois")
	if contarSys(t, h, `SELECT count(*) FROM lancamentos WHERE deleted_at IS NULL`) != 1 {
		t.Fatal("o lançamento com comprovante foi apagado")
	}
}

func TestDesfazerModulosLancamentoComAnotacao(t *testing.T) {
	h, c, _ := montarContaAssistente(t)
	id := textoSys(t, h, `SELECT id::text FROM lancamentos WHERE deleted_at IS NULL`)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/anotacoes", map[string]any{"texto": "combinado pagar na sexta"}), 201)
	desfazerRecusado(t, c, "mudou depois")
	if contarSys(t, h, `SELECT count(*) FROM lancamentos WHERE deleted_at IS NULL`) != 1 {
		t.Fatal("o lançamento com anotação foi apagado")
	}
}

// Passo gravado antes da marca (já feito na hora do deploy): sem como saber se mudou, não desfaz; o ajuste dá para saber pelas contagens.
func TestDesfazerModulosPassoSemMarca(t *testing.T) {
	h, c, _ := montarContaAssistente(t)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE ia_passos SET reverso = reverso - 'marca'`); err != nil {
		t.Fatal(err)
	}
	desfazerRecusado(t, c, "Financeiro")
	if contarSys(t, h, `SELECT count(*) FROM lancamentos WHERE deleted_at IS NULL`) != 1 {
		t.Fatal("o passo sem marca apagou o lançamento")
	}
}
