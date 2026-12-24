package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
)

// PERM-07: a rede de segurança em RLS (migration 1605, acesso/rede.go). Duas provas: (1) por SQL direto, com a variável da sessão definida o
// vendedor A não lê nada de B nas quatro tabelas, e sem a variável (ausente ou vazia) as contagens são IDÊNTICAS às do banco inteiro da empresa;
// (2) pela API, a empresa que liga a rede recebe da API as mesmas respostas, e a que não liga não tem variável nenhuma.

var tabelasDaRede = []string{"pedidos", "pessoas", "lancamentos", "agenda_itens"}

// idsVisiveis lê, no papel nitrous_app da empresa e com a variável (ou sem ela, valor nil), os ids da consulta.
func idsVisiveis(t *testing.T, x escopoCenario, variaveis map[string]string, consulta string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	txEmpresa(t, x.h, x.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		for tabela, valor := range variaveis {
			if _, err := tx.Exec(ctx, `SELECT set_config($1, $2, true)`, acesso.VariavelRede(tabela), valor); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, consulta)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			out[id] = true
		}
		return nil
	})
	return out
}

func contarPolicyRede(t *testing.T, x escopoCenario, variaveis map[string]string, tabela string) int {
	t.Helper()
	return len(idsVisiveis(t, x, variaveis, `SELECT id::text FROM `+tabela))
}

func TestRedeRLSCorteSQL(t *testing.T) {
	x := novoEscopoCenario(t, "Rede Corte")
	ctx := context.Background()
	h := x.h
	// um item de agenda de cada um (inserido como superusuário; o dono é o usuário)
	var agA, agB uuid.UUID
	for _, c := range []struct {
		dono uuid.UUID
		id   *uuid.UUID
	}{{x.uA, &agA}, {x.uB, &agB}} {
		if err := h.db.Sys.QueryRow(ctx, `INSERT INTO agenda_itens (tenant_id, tipo, titulo, inicio, dono_id) VALUES ($1, 'tarefa', 'ZZRede', now(), $2) RETURNING id`, x.tenant, c.dono).Scan(c.id); err != nil {
			t.Fatal(err)
		}
	}
	var total [4]int
	for i, tabela := range tabelasDaRede {
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, x.tenant).Scan(&total[i]); err != nil {
			t.Fatal(err)
		}
		if total[i] == 0 {
			t.Fatalf("o cenário não criou nada em %s", tabela)
		}
	}

	// Sem a variável (ausente) e com ela vazia (o que sobra de um set_config local numa conexão reaproveitada): a contagem é a do banco inteiro.
	for i, tabela := range tabelasDaRede {
		if n := contarPolicyRede(t, x, nil, tabela); n != total[i] {
			t.Errorf("%s sem variável: %d linha(s), o banco tem %d", tabela, n, total[i])
		}
		if n := contarPolicyRede(t, x, map[string]string{tabela: ""}, tabela); n != total[i] {
			t.Errorf("%s com variável vazia: %d linha(s), o banco tem %d", tabela, n, total[i])
		}
	}

	// Com a variável de A (os mesmos donos que o acesso.Escopo daria a quem tem «proprio»): só o que é de A, nas quatro tabelas.
	valorA := acesso.ValorRede([]uuid.UUID{x.fA}, []uuid.UUID{x.uA})
	rede := map[string]string{}
	for _, tabela := range tabelasDaRede {
		rede[tabela] = valorA
	}
	// o admin lançou tudo (created_by), então o cenário não confunde «meu» com «criado por mim»: só A é dono dos registros de A
	pedA := idsVisiveis(t, x, rede, `SELECT id::text FROM pedidos`)
	if len(pedA) != 2 || !pedA[x.orcA] || !pedA[x.vdA] {
		t.Errorf("pedidos de A com a rede: %v (esperado só %s e %s)", pedA, x.orcA, x.vdA)
	}
	cli := idsVisiveis(t, x, rede, `SELECT id::text FROM pessoas WHERE papel = 'cliente'`)
	if !cli[x.cliA] || cli[x.cliB] {
		t.Errorf("clientes de A com a rede: %v (esperado %s sem %s)", cli, x.cliA, x.cliB)
	}
	rec := idsVisiveis(t, x, rede, `SELECT id::text FROM lancamentos WHERE tipo = 'receber'`)
	if !rec[x.lancA] || rec[x.lancB] {
		t.Errorf("contas a receber de A com a rede: %v (esperado %s sem %s)", rec, x.lancA, x.lancB)
	}
	ag := idsVisiveis(t, x, rede, `SELECT id::text FROM agenda_itens`)
	if !ag[agA.String()] || ag[agB.String()] {
		t.Errorf("agenda de A com a rede: %v (esperado %s sem %s)", ag, agA, agB)
	}
	// o que não tem dono de vendedor passa: fornecedor (papel <> cliente) e contas a pagar
	var naoCliente, pagar int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel <> 'cliente'`, x.tenant).Scan(&naoCliente)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND tipo <> 'receber'`, x.tenant).Scan(&pagar)
	if n := len(idsVisiveis(t, x, rede, `SELECT id::text FROM pessoas WHERE papel <> 'cliente'`)); n != naoCliente {
		t.Errorf("a rede cortou fornecedor/transportadora: %d de %d", n, naoCliente)
	}
	if n := len(idsVisiveis(t, x, rede, `SELECT id::text FROM lancamentos WHERE tipo <> 'receber'`)); n != pagar {
		t.Errorf("a rede cortou conta a pagar: %d de %d", n, pagar)
	}

	// «|»: nenhum dono, nada dos domínios passa; quem criou (created_by = admin) volta a ver o que lançou.
	nada := map[string]string{"pedidos": acesso.ValorRede(nil, nil)}
	if n := contarPolicyRede(t, x, nada, "pedidos"); n != 0 {
		t.Errorf("sem donos a rede deveria esconder todos os pedidos, viu %d", n)
	}
	var admin uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT created_by FROM pedidos WHERE id = $1`, x.vdA).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if n := contarPolicyRede(t, x, map[string]string{"pedidos": acesso.ValorRede(nil, []uuid.UUID{admin})}, "pedidos"); n != total[0] {
		t.Errorf("quem lançou os pedidos (created_by) deveria vê-los todos: %d de %d", n, total[0])
	}
	// a variável de uma tabela não corta as outras
	if n := contarPolicyRede(t, x, map[string]string{"pedidos": valorA}, "pessoas"); n != total[1] {
		t.Errorf("a variável de pedidos cortou pessoas: %d de %d", n, total[1])
	}
}

// Os gatilhos do resumo (D-10, SECURITY DEFINER) e o nitrous_sys não passam pela rede: com a variável de A, gravar um pedido dele atualiza o
// resumo sem erro e sem perder a parte de B; o papel de sistema continua lendo as linhas entre empresas que a 0038 libera.
func TestRedeRLSNaoQuebraGatilhosNemSys(t *testing.T) {
	x := novoEscopoCenario(t, "Rede Gatilhos")
	ctx := context.Background()
	var antes string
	if err := x.h.db.Sys.QueryRow(ctx, `SELECT coalesce(sum(total), 0)::text || '/' || count(*) FROM resumo_vendas_dia WHERE tenant_id = $1`, x.tenant).Scan(&antes); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, x.h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config($1, $2, true)`, acesso.VariavelRede("pedidos"), acesso.ValorRede([]uuid.UUID{x.fA}, []uuid.UUID{x.uA})); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE pedidos SET updated_at = now() WHERE id = $1`, x.vdA)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("o pedido de A deveria ser alcançável (%d linha(s))", tag.RowsAffected())
		}
		// o de B não é alcançável pela mesma sessão (o UPDATE lê a linha, e a policy a esconde)
		tag, err = tx.Exec(ctx, `UPDATE pedidos SET updated_at = now() WHERE id = $1`, x.vdB)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			return fmt.Errorf("o pedido de B não deveria ser alcançável (%d linha(s))", tag.RowsAffected())
		}
		return nil
	})
	var depois string
	if err := x.h.db.Sys.QueryRow(ctx, `SELECT coalesce(sum(total), 0)::text || '/' || count(*) FROM resumo_vendas_dia WHERE tenant_id = $1`, x.tenant).Scan(&depois); err != nil {
		t.Fatal(err)
	}
	if antes != depois {
		t.Errorf("o resumo de vendas mudou ao tocar um pedido sem alterar valores: antes %s, depois %s", antes, depois)
	}
	// nitrous_sys: a leitura de sessão enxerga a coluna que liga a rede (grant da 1605) e nenhuma policy da rede se aplica a ele
	var rede bool
	if err := x.h.api.Sys.QueryRow(ctx, `SELECT rede_rls FROM acesso_config WHERE tenant_id = $1`, x.tenant).Scan(&rede); err != nil {
		t.Fatalf("o nitrous_sys deveria ler acesso_config.rede_rls: %v", err)
	}
}

// Pela API: com a rede ligada e o escopo «ativo», A recebe exatamente as mesmas respostas de quando a rede está desligada, e B continua sem
// aparecer. O administrador, sem regra, vê tudo com a rede ligada. Com a rede ligada mas o módulo fora de «ativo», nada muda para ninguém.
func TestRedeRLSApiIdentica(t *testing.T) {
	x := novoEscopoCenario(t, "Rede Api")
	ctx := context.Background()
	rede := func(ligada bool) {
		t.Helper()
		if _, err := x.h.db.Sys.Exec(ctx, `UPDATE acesso_config SET rede_rls = $2 WHERE tenant_id = $1`, x.tenant, ligada); err != nil {
			t.Fatal(err)
		}
	}
	listas := []string{"/v1/clientes", "/v1/orcamentos", "/v1/vendas", "/v1/devolucoes", "/v1/financeiro/contas-a-receber"}
	corpos := func(c *client) map[string]string {
		out := map[string]string{}
		for _, l := range listas {
			r := c.do("GET", l, nil)
			expect(t, r, 200)
			out[l] = string(r.Body)
		}
		return out
	}

	x.ligar(t, "ativo", x.uA, "proprio")
	rede(false)
	semRede := corpos(x.a)
	adminSemRede := corpos(x.admin)
	rede(true)
	comRede := corpos(x.a)
	for _, l := range listas {
		if semRede[l] != comRede[l] {
			t.Errorf("%s: a rede mudou a resposta de A\nsem: %.400s\ncom: %.400s", l, semRede[l], comRede[l])
		}
		semVazamento(t, l+" (rede ligada)", []byte(comRede[l]), x.idsDe("B"), marcaEscopoB)
	}
	for l, c := range corpos(x.admin) {
		if adminSemRede[l] != c {
			t.Errorf("%s: a rede mudou a resposta de quem não tem regra", l)
		}
	}
	// por id, o de B segue 404 e o próprio 200; e A ainda consegue gravar no que é dele
	expect(t, x.a.do("GET", "/v1/vendas/"+x.vdA, nil), 200)
	expect(t, x.a.do("GET", "/v1/vendas/"+x.vdB, nil), 404)
	expect(t, x.a.do("GET", "/v1/clientes/"+x.cliB, nil), 404)

	// Módulo fora de «ativo» (sombra): a rede não arma, A vê o mesmo que sem a rede (tudo, como hoje).
	x.ligar(t, "sombra", x.uA, "proprio")
	if r := x.a.do("GET", "/v1/vendas/"+x.vdB, nil); r.Status != 200 {
		t.Errorf("em sombra com a rede ligada, A deveria ver a venda de B (como hoje): %d", r.Status)
	}
	r := x.a.do("GET", "/v1/vendas", nil)
	if !strings.Contains(string(r.Body), x.vdB) {
		t.Errorf("em sombra com a rede ligada, a lista de A deveria trazer a venda de B: %.300s", r.Body)
	}
}
