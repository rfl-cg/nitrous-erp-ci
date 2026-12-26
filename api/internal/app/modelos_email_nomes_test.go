package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// DUP-156: o Estoque e o Financeiro guardam os modelos de e-mail pelo mesmo código (platform/modelosemail), cada um só com os seus
// nomes. Quem tem a permissão de um módulo não grava o modelo do outro, nem pela API HTTP nem pelo MCP.

// recusada diz se a chamada da ferramenta foi recusada: o esquema do MCP (enum) pode barrar antes do service, ou o service devolve o erro.
func recusada(t *testing.T, s *mcp.ClientSession, ferramenta string, args map[string]any) bool {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: ferramenta, Arguments: args})
	return err != nil || res.IsError
}

func modelosPorNome(t *testing.T, c *client, rota string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, m := range lista(t, c, rota) {
		out[m["modelo"].(string)] = m
	}
	return out
}

func TestModelosEmailSoGravaOsNomesDoModulo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Modelos Email Nomes")
	est, _ := usuarioComPerms(t, h, c, "Estoquista", "estoquista@nitrous.test", []string{"estoque.auxiliares.ver", "estoque.auxiliares.editar"})
	fin, _ := usuarioComPerms(t, h, c, "Financeiro", "financeiro@nitrous.test", []string{"financeiro.auxiliares.ver", "financeiro.auxiliares.editar"})
	corpo := map[string]any{"assunto": "Assunto", "corpo": "Texto"}

	antesFin := modelosPorNome(t, c, "/v1/financeiro/modelos-email")
	antesEst := modelosPorNome(t, c, "/v1/modelos-email")

	// HTTP: com a permissão do Estoque, os nomes do Financeiro são recusados (e vice-versa)
	for _, nome := range []string{"boleto", "link_pagamento", "pix", "qualquer"} {
		expect(t, est.do("PUT", "/v1/modelos-email/"+nome, corpo), 422)
	}
	for _, nome := range []string{"cotacao", "compra", "qualquer"} {
		expect(t, fin.do("PUT", "/v1/financeiro/modelos-email/"+nome, corpo), 422)
	}
	// a permissão de um módulo não abre a rota do outro
	expect(t, est.do("PUT", "/v1/financeiro/modelos-email/boleto", corpo), 403)
	expect(t, fin.do("PUT", "/v1/modelos-email/cotacao", corpo), 403)

	// MCP: o agente (dono) também não grava o nome do outro módulo
	regrasMCP(t, c, true, map[string]string{"estoque": "liberar", "financeiro": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente modelos")
	for _, nome := range []string{"boleto", "link_pagamento", "pix", "qualquer"} {
		if !recusada(t, ag.s, "salvar_modelo_email_compra", map[string]any{"modelo": nome, "assunto": "A", "corpo": "B"}) {
			t.Errorf("salvar_modelo_email_compra aceitou o modelo %q do Financeiro", nome)
		}
	}
	for _, nome := range []string{"cotacao", "compra", "qualquer"} {
		if !recusada(t, ag.s, "salvar_modelo_email_financeiro", map[string]any{"modelo": nome, "assunto": "A", "corpo": "B"}) {
			t.Errorf("salvar_modelo_email_financeiro aceitou o modelo %q do Estoque", nome)
		}
	}

	// nada foi gravado: as duas listas ficam como estavam (o Pix segue no padrão, sem linha própria)
	depoisFin := modelosPorNome(t, c, "/v1/financeiro/modelos-email")
	depoisEst := modelosPorNome(t, c, "/v1/modelos-email")
	if len(depoisFin) != len(antesFin) || len(depoisEst) != len(antesEst) {
		t.Fatalf("as listas mudaram de tamanho: fin %d→%d, estoque %d→%d", len(antesFin), len(depoisFin), len(antesEst), len(depoisEst))
	}
	for nome, m := range antesFin {
		if depoisFin[nome]["atualizado_em"] != m["atualizado_em"] || depoisFin[nome]["assunto"] != m["assunto"] {
			t.Errorf("modelo %q do Financeiro mudou: %v → %v", nome, m, depoisFin[nome])
		}
	}
	for nome, m := range antesEst {
		if depoisEst[nome]["atualizado_em"] != m["atualizado_em"] || depoisEst[nome]["assunto"] != m["assunto"] {
			t.Errorf("modelo %q do Estoque mudou: %v → %v", nome, m, depoisEst[nome])
		}
	}

	// os nomes de cada módulo continuam gravando, com as mesmas respostas (HTTP e MCP)
	for _, nome := range []string{"boleto", "link_pagamento", "pix"} {
		r := fin.do("PUT", "/v1/financeiro/modelos-email/"+nome, map[string]any{"assunto": "Fin " + nome, "corpo": "Texto"})
		expect(t, r, 200)
		if r.M()["modelo"] != nome || r.M()["assunto"] != "Fin "+nome || r.M()["atualizado_em"] == nil {
			t.Fatalf("resposta do Financeiro: %s", r.Body)
		}
	}
	for _, nome := range []string{"cotacao", "compra"} {
		r := est.do("PUT", "/v1/modelos-email/"+nome, map[string]any{"assunto": "Est " + nome, "corpo": "Texto"})
		expect(t, r, 200)
		if r.M()["modelo"] != nome || r.M()["assunto"] != "Est "+nome || r.M()["atualizado_em"] == nil {
			t.Fatalf("resposta do Estoque: %s", r.Body)
		}
	}
	if m := mapaMCP(t, ag, "salvar_modelo_email_compra", map[string]any{"modelo": "cotacao", "assunto": "MCP cotação", "corpo": "Texto"}); m["assunto"] != "MCP cotação" {
		t.Fatalf("MCP do Estoque: %v", m)
	}
	if m := mapaMCP(t, ag, "salvar_modelo_email_financeiro", map[string]any{"modelo": "boleto", "assunto": "MCP boleto", "corpo": "Texto"}); m["assunto"] != "MCP boleto" {
		t.Fatalf("MCP do Financeiro: %v", m)
	}

	// as listas continuam separadas, na ordem de sempre (Financeiro crescente; Estoque em ordem decrescente: cotacao antes de compra)
	var nomesFin, nomesEst []string
	for _, m := range lista(t, c, "/v1/financeiro/modelos-email") {
		nomesFin = append(nomesFin, m["modelo"].(string))
	}
	for _, m := range lista(t, c, "/v1/modelos-email") {
		nomesEst = append(nomesEst, m["modelo"].(string))
	}
	if strings.Join(nomesFin, ",") != "boleto,link_pagamento,pix" || strings.Join(nomesEst, ",") != "cotacao,compra" {
		t.Fatalf("listas: fin %v, estoque %v", nomesFin, nomesEst)
	}
}

// O esquema da ferramenta mostra ao agente os nomes que valem (DUP-156).
func TestModelosEmailEsquemaDoMCPTemOEnum(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Modelos Email Enum")
	ag, _ := novoAgente(t, h, c, "Agente enum")
	tools, err := ag.s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	esperado := map[string]string{"salvar_modelo_email_compra": "cotacao,compra", "salvar_modelo_email_financeiro": "boleto,link_pagamento,pix", "salvar_modelo_email_fiscal": "nfe,nfse"}
	achou := 0
	for _, tl := range tools.Tools {
		want, ok := esperado[tl.Name]
		if !ok {
			continue
		}
		achou++
		props, _ := tl.InputSchema.(map[string]any)["properties"].(map[string]any)
		modelo, _ := props["modelo"].(map[string]any)
		var got []string
		for _, v := range modelo["enum"].([]any) {
			got = append(got, v.(string))
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%s: enum de modelo %v, esperava %s", tl.Name, got, want)
		}
	}
	if achou != 3 {
		t.Fatalf("achei %d das 3 ferramentas", achou)
	}
}
