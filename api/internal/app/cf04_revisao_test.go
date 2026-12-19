package app_test

import (
	"strings"
	"testing"
)

// Revisão CF-04 (Opus): cada teste reproduz um achado da revisão e garante a correção.

func permitirRepetidos(t *testing.T, c *client) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": false}), 200)
}

// Achado 1a: com repetidos permitidos, a migração de contas acha dois clientes pelo CNPJ e recusa a linha com a
// mensagem de homônimo sem documento ("nenhum CPF/CNPJ"), que é falsa: o documento foi informado.
func TestRevisaoCF04MigracaoContasComDocumentoRepetido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev CF04 Contas")
	permitirRepetidos(t, c)
	expect(t, c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Primeiro")), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Segundo")), 201)
	planilha := "Nº Documento;Cliente;CPF/CNPJ;Data de Emissão;Data de Vencimento;Valor Total;Descrição\n" +
		"1001;Primeiro;11.222.333/0001-81;01/10/2026;15/11/2026;\"100,00\";Venda a prazo\n"
	l := lancaMigracao(t, c, "tipo=contas&tipo_conta=receber", "receber.csv", latin1(planilha))
	p := previaMigracao(t, c, l["id"].(string), nil)
	for _, e := range p["erros"].([]any) {
		msg, _ := e.(map[string]any)["mensagem"].(string)
		if strings.Contains(msg, "nenhum CPF/CNPJ") {
			t.Fatalf("mensagem falsa para documento repetido: %q", msg)
		}
	}
}

// Achado 1b: na migração de pessoas (lote), o CNPJ repetido casa com um dos cadastros escolhido sem ordem
// (ids[0] sem ORDER BY) e atualiza esse, em silêncio. O caminho por linha (UpsertTx) recusa; o lote deveria também.
func TestRevisaoCF04MigracaoPessoasComDocumentoRepetido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev CF04 Pessoas")
	permitirRepetidos(t, c)
	expect(t, c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Primeiro")), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Segundo")), 201)
	planilha := "Nome/Razão Social;CPF/CNPJ;E-mail;Telefone;Cidade;UF;Limite de Crédito\n" +
		"Terceiro Nome;11.222.333/0001-81;novo@nitrous.test;;Salvador;BA;\n"
	l := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "clientes.csv", latin1(planilha))
	p := previaMigracao(t, c, l["id"].(string), nil)
	if num(p, "com_erro") != 1 {
		t.Fatalf("a migração escolheu um dos cadastros repetidos sem avisar: %v", p)
	}
}

// Achado 2: com repetidos permitidos, a importação de planilha de clientes ainda recusa a segunda linha com o
// mesmo documento ("Documento repetido na planilha"), enquanto o cadastro manual aceita.
func TestRevisaoCF04ImportacaoPlanilhaComDocumentoRepetido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev CF04 Import")
	permitirRepetidos(t, c)
	csv := "Nome;CPF/CNPJ;E-mail;Telefone;Cidade;UF\n" +
		"Matriz;23.033.425/0001-00;a@nitrous.test;;Salvador;BA\n" +
		"Filial;23.033.425/0001-00;b@nitrous.test;;Salvador;BA\n"
	r := c.upload("/v1/clientes/importacoes", "clientes.csv", []byte(csv))
	expect(t, r, 201)
	imp := r.M()
	r = c.do("PUT", "/v1/importacoes/"+imp["id"].(string)+"/mapeamento", map[string]any{"mapeamento": imp["mapeamento"]})
	expect(t, r, 200)
	var prev struct {
		Validas int `json:"validas"`
	}
	r.JSON(&prev)
	if prev.Validas != 2 {
		t.Fatalf("importação ignora a opção de permitir repetidos: %s", r.Body)
	}
}
