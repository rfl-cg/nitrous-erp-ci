package app_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
)

// Revisão do VENDA-77: a conversa diz quando a conta é só das lojas de quem pergunta e explica as vendas aprovadas; a lista de
// produtos contados sai sempre na mesma ordem. Dados inventados.

func TestFichaNaConversaDeQuemVeSoAlgumasLojas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Credito Por Loja Na Conversa")
	x := montarVendas(t, c)
	execSys(t, h, `UPDATE pessoas SET limite_credito = 1000 WHERE id = $1`, x.cliente)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial B", "cnpj": "11222333000181"})
	expect(t, r, 201)
	tituloAReceber(t, h, x.b.loja, x.cliente, 9401, 10, "150.00")
	tituloAReceber(t, h, r.M()["id"].(string), x.cliente, 9402, 10, "70.00")
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Aprovada a faturar", "cor": "verde", "lanca_estoque": true})
	expect(t, r, 201)
	vence := br.DataEm(relogioFixo(t).AddDate(0, 0, 30))
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": br.Hoje(), "situacao_id": r.M()["id"],
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "6", "valor_unit": "100.00"}},
		"parcelas": []map[string]any{{"vencimento": vence, "valor": "600.00", "forma_id": x.formaDinheiro}}})
	expect(t, r, 201)
	vendedor, _ := funcionarioComAcesso(t, h, c, "Agente Loja A", []string{"vendas.orcamentos.criar", "cadastros.clientes.ver"}, []string{x.b.loja})

	perg := func(quem *client) string {
		t.Helper()
		return falarVivo(t, quem, "o mercado serra esta devendo")["mensagem"].(string)
	}
	msg := perg(vendedor)
	for _, quer := range []string{"saldo devedor de R$ 150,00 em aberto nas suas lojas.", "Há R$ 600,00 em vendas aprovadas ainda sem financeiro nas suas lojas.",
		"Limite de crédito: R$ 1.000,00.", "Crédito disponível nas suas lojas: R$ 250,00."} {
		if !strings.Contains(msg, quer) {
			t.Errorf("vendedor de uma loja, falta %q: %q", quer, msg)
		}
	}
	msg = perg(c)
	for _, quer := range []string{"saldo devedor de R$ 220,00 em aberto.", "Há R$ 600,00 em vendas aprovadas ainda sem financeiro.", "Crédito disponível: R$ 180,00."} {
		if !strings.Contains(msg, quer) {
			t.Errorf("quem vê todas as lojas, falta %q: %q", quer, msg)
		}
	}
	if strings.Contains(msg, "nas suas lojas") {
		t.Errorf("quem vê todas as lojas não recebe a ressalva: %q", msg)
	}
}

func TestContagemProdutosContadosEmOrdemFixa(t *testing.T) {
	h := setup(t)
	x := montarContagem(t, h, "Contagem Em Ordem")
	id := x.abrir(t, "Ordem")
	expect(t, x.ler(t, x.contador, id, x.arroz, "1", nil), 201)
	for i := range 7 {
		expect(t, x.ler(t, x.contador, id, x.produto(t, fmt.Sprintf("Item em ordem %d", i), "5", "1"), "1", nil), 201)
	}
	r := x.contador.do("GET", "/v1/contagens/"+id+"/minhas", nil)
	expect(t, r, 200)
	var out struct {
		Contados []string `json:"contados"`
	}
	r.JSON(&out)
	// oito produtos: a ordem de um mapa só sairia ordenada por acaso em uma de 40.320 vezes
	if len(out.Contados) != 8 || !slices.IsSorted(out.Contados) {
		t.Fatalf("contados fora de ordem: %v", out.Contados)
	}
}
