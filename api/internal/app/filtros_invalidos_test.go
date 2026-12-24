package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Pacote filtros-58: valor inválido num filtro nunca alarga o resultado. Antes, `pessoa_id=abc` era descartado em silêncio e a
// lista (com os totais) voltava sem o filtro.

func TestFiltroInvalidoHTTPRecusa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Filtros Ruins")
	for _, caso := range []struct{ path, campo string }{
		{"/v1/financeiro/contas-a-receber?pessoa_id=abc", "pessoa_id"},
		{"/v1/financeiro/contas-a-pagar?conta_bancaria_id=abc", "conta_bancaria_id"},
		{"/v1/financeiro/contas-a-receber?plano_conta_id=abc", "plano_conta_id"},
		{"/v1/vendas?cliente_id=abc", "cliente_id"},
		{"/v1/orcamentos?item_id=abc", "item_id"},
		{"/v1/produtos?grupo_id=abc", "grupo_id"},
		{"/v1/produtos?ids=abc", "ids"},
		{"/v1/transferencias?codigo=abc", "codigo"},
		{"/v1/transferencias?de=ontem", "de"},
		{"/v1/cotacoes?numero=abc", "numero"},
		{"/v1/cotacoes?fornecedor_id=abc", "fornecedor_id"},
		{"/v1/compras-produtos?fornecedor_id=abc", "fornecedor_id"},
	} {
		r := c.do("GET", caso.path, nil)
		if r.Status != 422 || !strings.Contains(string(r.Body), caso.campo) {
			t.Errorf("GET %s: esperava 422 no campo %s, veio %d: %s", caso.path, caso.campo, r.Status, r.Body)
		}
	}
	// Vazio continua sem filtrar; os textos que as telas mandam no lugar do id continuam aceitos; um id que não existe
	// devolve vazio, não erro.
	outro := uuid.Must(uuid.NewV7()).String()
	for _, path := range []string{
		"/v1/financeiro/contas-a-receber?pessoa_id=",
		"/v1/financeiro/contas-a-receber?loja_id=todas",
		"/v1/financeiro/contas-a-receber?pessoa_id=" + outro,
		"/v1/vendas?cliente_id=&loja_id=todas",
		"/v1/produtos?loja_id=todas&ativo=true",
		"/v1/transferencias?codigo=12",
		"/v1/cotacoes?numero=12",
	} {
		expect(t, c.do("GET", path, nil), 200)
	}
}

func TestFiltroInvalidoMCPRecusa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Filtros Ruins MCP")
	s := h.sessaoMCP(t, c)
	for _, caso := range []struct {
		ferramenta, campo string
		args              map[string]any
	}{
		{"listar_contas_a_receber", "pessoa_id", map[string]any{"pessoa_id": "abc"}},
		{"listar_contas_a_pagar", "origem_id", map[string]any{"origem_id": "abc"}},
		{"listar_compras", "fornecedor_id", map[string]any{"fornecedor_id": "abc"}},
		{"listar_cotacoes", "respondido", map[string]any{"respondido": "talvez"}},
		{"listar_transferencias", "codigo", map[string]any{"codigo": "abc"}},
		{"listar_transferencias", "loja_origem_id", map[string]any{"loja_origem_id": "abc"}},
		{"listar_oportunidades", "situacao", map[string]any{"situacao": "aberta"}},
		{"listar_cadencias", "ativa", map[string]any{"ativa": "ativas"}},
		{"listar_aprovacoes", "alvo_id", map[string]any{"alvo_id": "abc"}},
	} {
		out, err := chamarMCP(s, caso.ferramenta, caso.args)
		if err == nil || !strings.Contains(err.Error(), caso.campo) {
			t.Errorf("%s %v: esperava erro no campo %s, veio %v (saída %v)", caso.ferramenta, caso.args, caso.campo, err, out)
		}
	}
	if _, err := chamarMCP(s, "listar_contas_a_receber", map[string]any{"pessoa_id": uuid.Must(uuid.NewV7()).String()}); err != nil {
		t.Errorf("id que não existe devolve vazio, não erro: %v", err)
	}
}
