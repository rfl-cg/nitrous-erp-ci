package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/iam"
)

// PERM-34 (prontidão): relatório do piloto em dados sintéticos e ensaio de volta a compat. Nada aqui liga a sombra ou o ativo em empresa real.

type pilotoResp struct {
	Modos       map[string]string    `json:"modos"`
	EmSombra    bool                 `json:"em_sombra"`
	SombraDesde *string              `json:"sombra_desde"`
	Contagens   []iam.PilotoContagem `json:"contagens"`
	PorDia      []iam.PilotoDia      `json:"por_dia"`
	Janela      struct {
		DiasLimpos     int    `json:"dias_limpos"`
		Atingida       bool   `json:"atingida"`
		MotivoReinicio string `json:"motivo_reinicio"`
	} `json:"janela"`
	Marcos []iam.PilotoMarco `json:"marcos"`
}

// meioDiaHa devolve o SQL do meio-dia civil (America/Sao_Paulo) de n dias atrás, para a data de uma linha sintética.
func meioDiaHa(n int) string {
	return fmt.Sprintf(`((date_trunc('day', now() AT TIME ZONE 'America/Sao_Paulo') - interval '%d days' + interval '12 hours') AT TIME ZONE 'America/Sao_Paulo')`, n)
}

func TestPilotoRelatorioSombraSintetico(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Piloto Relatorio A")
	outra, emailB := h.empresa("Piloto Relatorio B")
	tenant, tenantB := tenantDe(t, h, email), tenantDe(t, h, emailB)
	relatorio := func(cl *client) pilotoResp {
		t.Helper()
		r := cl.do("GET", "/v1/configuracoes/acesso/piloto?dias=14", nil)
		expect(t, r, 200)
		var out pilotoResp
		r.JSON(&out)
		return out
	}
	diverge := func(tn uuid.UUID, modulo, acao, motivo string, haDias int) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO acesso_divergencias (id, tenant_id, modulo, acao, sujeito_tipo, efeito_compat, efeito_novo, motivo, criado_em)
			VALUES (gen_random_uuid(), $1, $2, $3, 'usuario', 'permitir', 'negar', $4, `+meioDiaHa(haDias)+`)`, tn, modulo, acao, motivo); err != nil {
			t.Fatal(err)
		}
	}

	// compat (padrão): fora de sombra, nenhum dia vale
	r := relatorio(c)
	if r.EmSombra || r.Janela.DiasLimpos != 0 || r.Janela.Atingida || r.Modos["vendas"] != "compat" {
		t.Fatalf("empresa em compat não conta dias: %+v", r)
	}

	// liga a sombra em vendas e clientes (só na empresa sintética). O gatilho grava a troca; recua a data para 10 dias atrás
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo = '{"vendas":"sombra","clientes":"sombra"}' WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE audit_log SET created_at = `+meioDiaHa(10)+` WHERE tenant_id = $1 AND acao = 'modo_alterado'`, tenant); err != nil {
		t.Fatal(err)
	}
	r = relatorio(c)
	if !r.EmSombra || r.SombraDesde == nil || !r.Janela.Atingida || r.Janela.DiasLimpos != 7 {
		t.Fatalf("10 dias em sombra sem divergência fecham a janela: %+v", r)
	}

	// divergências: contagem por módulo, ação e motivo; uma de outra empresa não aparece
	diverge(tenant, "vendas", "vendas.vendas.excluir", "sombra.mais_restrita", 3)
	diverge(tenant, "vendas", "vendas.vendas.excluir", "sombra.mais_restrita", 3)
	diverge(tenant, "clientes", "cadastros.clientes.editar", "sombra.mais_permissiva", 1)
	diverge(tenantB, "vendas", "vendas.vendas.ver", "sombra.mais_restrita", 1)
	diverge(tenant, "financeiro", "financeiro.lancamentos.ver", "sombra.mais_restrita", 1) // fora do piloto
	r = relatorio(c)
	if len(r.Contagens) != 2 || r.Contagens[0].Total != 2 || r.Contagens[0].Acao != "vendas.vendas.excluir" || r.Contagens[0].Explicada {
		t.Fatalf("contagens erradas: %+v", r.Contagens)
	}
	if r.Janela.Atingida || r.Janela.DiasLimpos != 0 || r.Janela.MotivoReinicio != "divergencia_inexplicada" {
		t.Fatalf("divergência de ontem (clientes) reinicia a contagem: %+v", r.Janela)
	}
	if rb := relatorio(outra); len(rb.Contagens) != 0 && rb.Contagens[0].Acao != "vendas.vendas.ver" {
		t.Fatalf("a empresa B só vê as próprias linhas: %+v", rb.Contagens)
	}

	// explicar não apaga a linha, só tira da conta dos inexplicados
	expect(t, c.do("POST", "/v1/configuracoes/acesso/piloto/marcos", map[string]any{"tipo": "explicacao", "modulo": "clientes", "acao": "cadastros.clientes.editar",
		"motivo": "sombra.mais_permissiva", "texto": "Grupo antigo sem a edição; ajuste previsto."}), 200)
	expect(t, c.do("POST", "/v1/configuracoes/acesso/piloto/marcos", map[string]any{"tipo": "explicacao", "modulo": "vendas", "acao": "vendas.vendas.excluir",
		"motivo": "sombra.mais_restrita", "texto": "Excluir só com o gerente: esperado pela nova política."}), 200)
	r = relatorio(c)
	if !r.Janela.Atingida || r.Janela.DiasLimpos != 7 || len(r.Contagens) != 2 || !r.Contagens[0].Explicada || len(r.Marcos) != 2 {
		t.Fatalf("explicadas voltam a fechar a janela: %+v", r)
	}

	// correção relevante há 2 dias reinicia: só ontem conta depois dela
	expect(t, c.do("POST", "/v1/configuracoes/acesso/piloto/marcos", map[string]any{"tipo": "correcao", "texto": "Corrigido o grupo Vendedor (PERM-xx)."}), 200)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE audit_log SET created_at = `+meioDiaHa(2)+` WHERE tenant_id = $1 AND acao = 'piloto_correcao_registrada'`, tenant); err != nil {
		t.Fatal(err)
	}
	r = relatorio(c)
	if r.Janela.Atingida || r.Janela.DiasLimpos != 1 || r.Janela.MotivoReinicio != "correcao_registrada" {
		t.Fatalf("correção reinicia a contagem: %+v", r.Janela)
	}

	// validação do marco
	expect(t, c.do("POST", "/v1/configuracoes/acesso/piloto/marcos", map[string]any{"tipo": "explicacao", "modulo": "vendas", "acao": "clientes.x.y", "motivo": "x", "texto": "curto"}), 422)

	// voltar a compat zera a conta na hora
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo = '{}' WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	if r = relatorio(c); r.EmSombra || r.Janela.DiasLimpos != 0 {
		t.Fatalf("em compat não há janela: %+v", r)
	}
}

// Ensaio de reversão: empresa sintética em «ativo» e de volta a «compat» responde igual ao antes da ativação nos fluxos de vendas e clientes,
// sem perder dado, e o histórico registra as duas trocas.
func TestPilotoEnsaioReversaoParaCompat(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Piloto Reversao")
	tenant := tenantDe(t, h, email)
	x := montarVendas(t, c)

	type fotografia struct{ listaClientes, listaVendas, novoCliente, novaVenda int }
	rodada := func(n int) fotografia {
		t.Helper()
		var f fotografia
		f.listaClientes = c.do("GET", "/v1/clientes", nil).Status
		f.listaVendas = c.do("GET", "/v1/vendas", nil).Status
		f.novoCliente = c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": fmt.Sprintf("Cliente ensaio %d", n), "razao_social": fmt.Sprintf("Cliente ensaio %d LTDA", n)}).Status
		f.novaVenda = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}).Status
		return f
	}
	conta := func(tabela string) (n int) { // clientes são as pessoas de papel «cliente»
		if tabela == "clientes" {
			tabela = "(SELECT * FROM pessoas WHERE papel = 'cliente') c"
		}
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	modo := func(json string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, tenant, json); err != nil {
			t.Fatal(err)
		}
	}
	antes := rodada(1)
	if antes.novoCliente != 201 || antes.novaVenda != 201 || antes.listaClientes != 200 || antes.listaVendas != 200 {
		t.Fatalf("a base em compat deveria funcionar: %+v", antes)
	}
	clientes1, pedidos1 := conta("clientes"), conta("pedidos")

	modo(`{"vendas":"ativo","clientes":"ativo"}`)
	ativo := rodada(2)
	clientes2, pedidos2 := conta("clientes"), conta("pedidos")
	if ativo != antes {
		t.Fatalf("o administrador segue com os mesmos resultados em ativo: antes %+v, ativo %+v", antes, ativo)
	}

	modo(`{}`) // a volta: a mesma consulta que a operação usa
	depois := rodada(3)
	if depois != antes {
		t.Fatalf("de volta a compat o comportamento é o de antes da ativação: antes %+v, depois %+v", antes, depois)
	}
	// nenhum dado se perdeu na ida nem na volta
	if conta("clientes") != clientes2+1 || conta("pedidos") != pedidos2+1 || clientes2 != clientes1+1 || pedidos2 != pedidos1+1 {
		t.Fatalf("dados perdidos: clientes %d→%d→%d, pedidos %d→%d→%d", clientes1, clientes2, conta("clientes"), pedidos1, pedidos2, conta("pedidos"))
	}
	var linhas int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'politica' AND acao = 'modo_alterado'`, tenant).Scan(&linhas); err != nil || linhas != 2 {
		t.Fatalf("o histórico deveria ter a ida e a volta: %d %v", linhas, err)
	}
	var ultimoDepois string
	if err := h.db.Sys.QueryRow(ctx, `SELECT dados->>'depois' FROM audit_log WHERE tenant_id = $1 AND acao = 'modo_alterado' ORDER BY created_at DESC, id DESC LIMIT 1`, tenant).Scan(&ultimoDepois); err != nil || ultimoDepois != "{}" {
		t.Fatalf("a última troca é a volta a compat: %q %v", ultimoDepois, err)
	}
}
