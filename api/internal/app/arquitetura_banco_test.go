package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// ARQ-01 (banco). A parte "toda tabela com tenant_id tem RLS e a policy tenant_isolation" já é conferida por
// TestIsolamentoCatalogoRLS (seguranca_revisao_test.go); aqui ficam as duas regras que faltavam, sobre o mesmo catálogo.

// fkSemTenantExcecoes: "tabela.coluna" -> justificativa de uma linha. Vazia hoje; a lista só encolhe.
// papelApp é o papel de login da aplicação (sujeito ao RLS).
const papelApp = "nitrous_app"

var fkSemTenantExcecoes = map[string]string{}

// Toda tabela com tenant_id ou é FORCE ROW LEVEL SECURITY, ou pertence a um papel que não é o da aplicação
// (o dono ignora RLS sem FORCE; o papel da aplicação nunca pode ser dono de tabela de negócio).
func TestArquiteturaRLSForcadoOuSemDonoApp(t *testing.T) {
	h := setup(t)
	rows, err := h.db.Sys.Query(context.Background(), `
		SELECT c.relname `+tabelasComTenantSQL+`
		  AND NOT c.relforcerowsecurity AND pg_get_userbyid(c.relowner) = $1 ORDER BY 1`, papelApp)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ruins []string
	for rows.Next() {
		var tabela string
		if err := rows.Scan(&tabela); err != nil {
			t.Fatal(err)
		}
		ruins = append(ruins, tabela)
	}
	if len(ruins) > 0 {
		t.Errorf("tabelas com tenant_id cujo dono é o papel da aplicação e sem FORCE RLS (o RLS não vale para o dono):\n  %s", strings.Join(ruins, "\n  "))
	}
}

// Toda FK de uma tabela com tenant_id para outra tabela com tenant_id tem a FK composta (tenant_id, coluna)
// criada por app_fk_tenant(); quem esquece o `SELECT app_fk_tenant();` na migration falha aqui.
func TestArquiteturaFKCompostaComTenant(t *testing.T) {
	h := setup(t)
	rows, err := h.db.Sys.Query(context.Background(), `
		SELECT c.conrelid::regclass::text || '.' || a.attname, c.confrelid::regclass::text
		FROM pg_constraint c
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		WHERE c.contype = 'f' AND array_length(c.conkey, 1) = 1 AND a.attname <> 'tenant_id'
		  AND c.connamespace = 'public'::regnamespace
		  AND EXISTS (SELECT 1 FROM pg_attribute x WHERE x.attrelid = c.conrelid AND x.attname = 'tenant_id' AND NOT x.attisdropped)
		  AND EXISTS (SELECT 1 FROM pg_attribute x WHERE x.attrelid = c.confrelid AND x.attname = 'tenant_id' AND NOT x.attisdropped)
		  AND NOT EXISTS (
		    SELECT 1 FROM pg_constraint k
		    WHERE k.conrelid = c.conrelid AND k.contype = 'f' AND k.confrelid = c.confrelid AND array_length(k.conkey, 1) = 2
		      AND (SELECT attname FROM pg_attribute WHERE attrelid = k.conrelid AND attnum = k.conkey[1]) = 'tenant_id'
		      AND (SELECT attname FROM pg_attribute WHERE attrelid = k.conrelid AND attnum = k.conkey[2]) = a.attname)
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	achadas := map[string]bool{}
	var novas []string
	for rows.Next() {
		var origem, destino string
		if err := rows.Scan(&origem, &destino); err != nil {
			t.Fatal(err)
		}
		achadas[origem] = true
		if _, ok := fkSemTenantExcecoes[origem]; !ok {
			novas = append(novas, origem+" -> "+destino)
		}
	}
	if len(novas) > 0 {
		t.Errorf("FKs sem a composta (tenant_id, coluna); termine a migration com SELECT app_fk_tenant():\n  %s", strings.Join(novas, "\n  "))
	}
	for k := range fkSemTenantExcecoes {
		if !achadas[k] {
			t.Errorf("a exceção %s já não é violação; tire-a de fkSemTenantExcecoes", k)
		}
	}
}

// PERF-10. Toda FK composta (tenant_id, coluna) precisa de um índice que a sirva, senão apagar ou atualizar a linha-pai varre a tabela-filha
// inteira e a junção pela FK vira varredura sequencial. Serve o índice não parcial que começa pela coluna ou por (tenant_id, coluna), ou o
// parcial «coluna IS NOT NULL» (equivale, para quem busca um valor). A migration 1415 criou os das tabelas que crescem.
const (
	motivoAutoria          = "ponteiro de autoria ou de usuário: usuário é desativado, nunca apagado, e ninguém lista por ele"
	motivoLigacaoSaldo     = "ligação entre saldos e fechamentos de comissão: poucas linhas por vendedor e por mês, e nada filtra por ela"
	motivoCentroPlanoBaixa = "centro e plano de custo de desconto, juros e tarifa da baixa: parte são cadastros poucos e raros, nenhuma tela filtra a baixa por eles e cada índice pesa em toda baixa gravada"
	motivoChaveIdem        = "chave de idempotência expira em horas e é lida só pela chave: a loja não filtra nem junta"
	motivoCadastro         = "cadastro ou configuração com poucas linhas por empresa (ou ligação de cadastro): varrer a tabela inteira custa pouco"
)

// fkSemIndiceExcecoes: "tabela.coluna" -> motivo (obrigatório). A lista só encolhe; a guarda reprova exceção sem motivo e exceção que já ganhou índice.
var fkSemIndiceExcecoes = map[string]string{
	"lancamento_baixas.desconto_centro_id":    motivoCentroPlanoBaixa,
	"lancamento_baixas.desconto_plano_id":     motivoCentroPlanoBaixa,
	"lancamento_baixas.juros_centro_id":       motivoCentroPlanoBaixa,
	"lancamento_baixas.juros_plano_id":        motivoCentroPlanoBaixa,
	"lancamento_baixas.tarifa_centro_id":      motivoCentroPlanoBaixa,
	"lancamento_baixas.tarifa_plano_id":       motivoCentroPlanoBaixa,
	"conciliacao_regras.centro_custo_id":      motivoCadastro,
	"conciliacao_regras.conta_id":             motivoCadastro,
	"conciliacao_regras.forma_pagamento_id":   motivoCadastro,
	"conciliacao_regras.plano_conta_id":       motivoCadastro,
	"chaves_idempotencia.loja_id":             motivoChaveIdem,
	"agenda_ical_tokens.user_id":              motivoCadastro,
	"agenda_itens.concluido_por":              motivoAutoria,
	"usuario_grupos.concedido_por":            motivoAutoria,
	"usuario_ajustes.por_id":                  motivoAutoria,
	"limites.por_id":                          motivoAutoria,
	"politica_campos.por_id":                  motivoAutoria,
	"agenda_lembretes.user_id":                motivoCadastro,
	"agenda_participantes.convidado_por":      motivoCadastro,
	"alcada_regras.loja_id":                   motivoCadastro,
	"api_keys.created_by":                     motivoCadastro,
	"api_keys.loja_id":                        motivoCadastro,
	"aprovacoes.loja_id":                      motivoCadastro,
	"entrada_xml_enderecos.loja_id":           "cadastro com uma linha ativa por empresa (o código da caixa de e-mail de XML): varrer a tabela inteira custa pouco",
	"aviso_destinatarios.user_id":             motivoAutoria,
	"aviso_envios.user_id":                    motivoAutoria,
	"boleto_configuracoes.conta_bancaria_id":  motivoCadastro,
	"cartao_config.conta_bancaria_id":         motivoCadastro,
	"cartao_config.plano_taxa_id":             motivoCadastro,
	"categorias_dre.parent_id":                motivoCadastro,
	"codigos_envios.user_id":                  motivoAutoria,
	"comissao_saldos.consumido_fechamento_id": motivoLigacaoSaldo,
	"comissao_saldos.substituido_por":         motivoLigacaoSaldo,
	"conta_bancaria_lojas.loja_id":            motivoCadastro,
	"contas_fixas.centro_custo_id":            motivoCadastro,
	"contas_fixas.conta_bancaria_id":          motivoCadastro,
	"contas_fixas.forma_pagamento_id":         motivoCadastro,
	"contas_fixas.funcionario_id":             motivoCadastro,
	"contas_fixas.loja_id":                    motivoCadastro,
	"contas_fixas.plano_conta_id":             motivoCadastro,
	"entrega_config.situacao_entregue_id":     motivoCadastro,
	"entrega_entregadores.conta_id":           motivoCadastro,
	"entrega_veiculos.entregador_id":          motivoCadastro,
	"fiscal_homologacoes.loja_id":             motivoCadastro,
	"fiscal_naturezas.grupo_id":               motivoCadastro,
	"formas_pagamento.conta_bancaria_id":      motivoCadastro,
	"frete_regras.loja_id":                    motivoCadastro,
	"funcionario_lojas.loja_id":               motivoCadastro,
	"funcionario_regra_formas.forma_id":       motivoCadastro,
	"funcionario_regra_tabelas.tabela_id":     motivoCadastro,
	"grupos_acesso.created_by":                motivoCadastro,
	"grupos_produtos.pai_id":                  motivoCadastro,
	"ia_atendimento_config.loja_id":           motivoCadastro,
	"ia_gastos.usuario_id":                    motivoCadastro,
	"integracoes_conexoes.loja_id":            motivoCadastro,
	"item_fornecedor_precos.usuario_id":       motivoAutoria,
	"item_lote_lojas.loja_id":                 motivoCadastro,
	"lojas.logo_id":                           motivoCadastro,
	"mcp_aprovacoes.loja_id":                  motivoCadastro,
	"metas_venda.loja_id":                     motivoCadastro,
	"metas_venda.vendedor_id":                 motivoCadastro,
	"migracoes.loja_id":                       motivoCadastro,
	"mk_bloqueios.campanha_id":                motivoCadastro,
	"mk_campanhas.criado_por":                 motivoAutoria,
	"mk_campanhas.loja_id":                    motivoCadastro,
	"mk_campanhas.nao_abriu_de":               motivoCadastro,
	"mkt_contas.canal_venda_id":               motivoCadastro,
	"mkt_contas.centro_tarifa_id":             motivoCadastro,
	"mkt_contas.conta_bancaria_id":            motivoCadastro,
	"mkt_contas.intermediador_id":             motivoCadastro,
	"mkt_contas.plano_tarifa_id":              motivoCadastro,
	"mkt_etiquetas_lotes.conta_id":            motivoCadastro,
	"mkt_mensagens.enviada_por":               motivoCadastro,
	"mkt_oauth_estados.loja_id":               motivoCadastro,
	"mkt_perguntas.respondida_por":            motivoAutoria,
	"mkt_status_mapa.situacao_id":             motivoCadastro,
	"modelos_pedido.loja_id":                  motivoCadastro,
	"monitor_envios.empresa_id":               motivoCadastro,
	"oauth_codigos.concessao_id":              motivoCadastro,
	"oauth_concessoes.loja_id":                motivoCadastro,
	"pedido_liberacoes.liberado_por":          motivoAutoria,
	"pedido_revisoes.criada_por":              motivoCadastro,
	"periodo_excecoes.usuario_id":             motivoCadastro,
	"pessoa_contatos.tipo_contato_id":         motivoCadastro,
	"pessoa_enderecos.tipo_endereco_id":       motivoCadastro,
	"plano_contas.categoria_dre_id":           motivoCadastro,
	"promocao_itens.grupo_id":                 motivoCadastro,
	"promocao_lojas.loja_id":                  motivoCadastro,
	"reajustes_preco.tabela_id":               motivoCadastro,
	"relatorio_agendamentos.layout_id":        motivoCadastro,
	"relatorio_agendamentos.personalizado_id": motivoCadastro,
	"rotas_visita.loja_id":                    motivoCadastro,
	"rotas_visita.vendedor_id":                motivoCadastro,
	"situacoes_pedido.mensagem_id":            motivoCadastro,
	"situacoes_pedido.sugere_venda_id":        motivoCadastro,
	"tabela_preco_lojas.loja_id":              motivoCadastro,
	"tabela_preco_regras.grupo_id":            motivoCadastro,
	"tabela_preco_regras.tabela_id":           motivoCadastro,
	"tabela_rateio_itens.centro_custo_id":     motivoCadastro,
	"tabela_rateio_itens.plano_conta_id":      motivoCadastro,
	"user_lojas.loja_id":                      motivoCadastro,
	"users.grupo_id":                          motivoCadastro,
	"webhooks.loja_id":                        motivoCadastro,
}

type consultaSQL interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// fksSemIndice devolve "tabela.coluna" de cada FK composta (tenant_id, coluna) do schema public sem índice que a sirva.
func fksSemIndice(ctx context.Context, q consultaSQL) (map[string]bool, error) {
	rows, err := q.Query(ctx, `
		WITH fks AS (
		  SELECT c.conrelid, c.conkey,
		    (SELECT attname FROM pg_attribute WHERE attrelid = c.conrelid AND attnum = c.conkey[1]) AS c1,
		    (SELECT attname FROM pg_attribute WHERE attrelid = c.conrelid AND attnum = c.conkey[2]) AS c2
		  FROM pg_constraint c
		  WHERE c.contype = 'f' AND array_length(c.conkey, 1) = 2 AND c.connamespace = 'public'::regnamespace)
		SELECT f.conrelid::regclass::text || '.' || f.c2
		FROM fks f
		WHERE f.c1 = 'tenant_id' AND NOT EXISTS (
		  SELECT 1 FROM pg_index i
		  WHERE i.indrelid = f.conrelid AND i.indisvalid
		    AND (i.indpred IS NULL OR pg_get_expr(i.indpred, i.indrelid) = '(' || f.c2 || ' IS NOT NULL)')
		    AND ((i.indkey::int2[])[0] = f.conkey[2]
		      OR ((i.indkey::int2[])[0] = f.conkey[1] AND (i.indkey::int2[])[1] = f.conkey[2])))
		ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

func TestArquiteturaFKCompostaTemIndice(t *testing.T) {
	h := setup(t)
	sem, err := fksSemIndice(context.Background(), h.db.Sys)
	if err != nil {
		t.Fatal(err)
	}
	var novas []string
	for k := range sem {
		if _, ok := fkSemIndiceExcecoes[k]; !ok {
			novas = append(novas, k)
		}
	}
	if len(novas) > 0 {
		t.Errorf("FKs compostas sem índice (tenant_id, coluna); crie o índice na migration (tabela que cresce) ou registre a exceção com motivo em fkSemIndiceExcecoes (cadastro pequeno):\n  %s", strings.Join(novas, "\n  "))
	}
	for k, motivo := range fkSemIndiceExcecoes {
		if strings.TrimSpace(motivo) == "" {
			t.Errorf("a exceção %s precisa de motivo", k)
		}
		if !sem[k] {
			t.Errorf("a exceção %s já tem índice (ou a FK sumiu); tire-a de fkSemIndiceExcecoes", k)
		}
	}
	t.Logf("FKs compostas sem índice, todas com exceção justificada: %d", len(sem))
}

// A guarda enxerga uma FK composta sem índice plantada (em transação, desfeita no fim) e deixa de enxergá-la quando o índice existe.
func TestArquiteturaFKCompostaTemIndiceReprovaPlantada(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	for _, q := range []string{
		`CREATE TABLE zz_perf10_pai (tenant_id uuid NOT NULL, id uuid NOT NULL, UNIQUE (tenant_id, id))`,
		`CREATE TABLE zz_perf10_filha (tenant_id uuid NOT NULL, id uuid PRIMARY KEY, pai_id uuid, FOREIGN KEY (tenant_id, pai_id) REFERENCES zz_perf10_pai (tenant_id, id))`,
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	sem, err := fksSemIndice(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	if !sem["zz_perf10_filha.pai_id"] {
		t.Fatalf("a guarda não viu a FK sem índice plantada: %v", sem)
	}
	if _, err := tx.Exec(ctx, `CREATE INDEX zz_perf10_filha_pai ON zz_perf10_filha (tenant_id, pai_id)`); err != nil {
		t.Fatal(err)
	}
	sem, err = fksSemIndice(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	if sem["zz_perf10_filha.pai_id"] {
		t.Fatal("a guarda ainda reprova a FK que ganhou o índice (tenant_id, coluna)")
	}
}
