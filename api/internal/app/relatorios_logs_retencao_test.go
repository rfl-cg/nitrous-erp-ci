package app_test

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/audit"
)

// semeiaAudit grava um registro de auditoria com a idade dada, direto no banco (superusuário do teste).
func semeiaAudit(t *testing.T, h *harness, tenant, entidade, idade, ip string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal, ip, created_at)
		VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), 'teste_r13', 'usuario', 'api', $4, now() - $3::interval)`, tenant, entidade, idade, ip); err != nil {
		t.Fatal(err)
	}
}

func contaAudit(t *testing.T, h *harness, tenant, entidade, filtro string) int {
	t.Helper()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = $2 AND acao = 'teste_r13' `+filtro, tenant, entidade).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Expurgo: aos seis meses o IP some de todos os registros e os que nenhuma tela lê são excluídos; o histórico das fichas
// e a numeração fiscal ficam. Roda entre empresas, pelo papel nitrous_sys.
func TestLogsExpurgo(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	h.empresa("R13 expurgo A")
	h.empresa("R13 expurgo B")
	var tenants []string
	rows, err := h.db.Sys.Query(ctx, `SELECT id::text FROM tenants WHERE nome LIKE 'R13 expurgo %'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		rows.Scan(&id)
		tenants = append(tenants, id)
	}
	rows.Close()
	if len(tenants) != 2 {
		t.Fatalf("empresas: %v", tenants)
	}
	for _, tn := range tenants {
		semeiaAudit(t, h, tn, "cliente", "7 months", "203.0.113.9")
		semeiaAudit(t, h, tn, "nota_fiscal", "13 months", "203.0.113.9")
		semeiaAudit(t, h, tn, "email_config", "7 months", "203.0.113.9")
		semeiaAudit(t, h, tn, "sessao", "7 months", "203.0.113.9")
		semeiaAudit(t, h, tn, "cliente", "5 months", "203.0.113.9")
		semeiaAudit(t, h, tn, "email_config", "5 months", "203.0.113.9")
	}
	// o papel nitrous_sys não apaga nem reescreve registro recente, nem muda outra coluna
	if tag, err := h.api.Sys.Exec(ctx, `DELETE FROM audit_log WHERE created_at > now() - interval '6 months'`); err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("sys apagou registro recente: %v %v", tag, err)
	}
	if tag, err := h.api.Sys.Exec(ctx, `UPDATE audit_log SET ip = '' WHERE created_at > now() - interval '6 months'`); err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("sys mexeu em registro recente: %v %v", tag, err)
	}
	if _, err := h.api.Sys.Exec(ctx, `UPDATE audit_log SET acao = 'x' WHERE created_at < now() - interval '6 months'`); err == nil {
		t.Fatal("sys alterou coluna além do ip")
	}
	for i := 0; i < 2; i++ { // a segunda rodada não muda nada
		r, err := audit.Expurgar(ctx, h.api)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && (r.Excluidos != 4 || r.IPsApagados != 8) {
			t.Fatalf("rodada: %+v", r)
		}
		if i == 1 && (r.Excluidos != 0 || r.IPsApagados != 0) {
			t.Fatalf("rodada repetida: %+v", r)
		}
	}
	for _, tn := range tenants {
		if n := contaAudit(t, h, tn, "cliente", "AND created_at < now() - interval '6 months' AND ip = ''"); n != 1 {
			t.Fatalf("ficha antiga: IP não apagado ou registro perdido (%d)", n)
		}
		if n := contaAudit(t, h, tn, "nota_fiscal", "AND ip = ''"); n != 1 {
			t.Fatalf("numeração fiscal: %d", n)
		}
		if n := contaAudit(t, h, tn, "email_config", "AND created_at < now() - interval '6 months'"); n != 0 {
			t.Fatalf("configuração antiga não foi excluída (%d)", n)
		}
		if n := contaAudit(t, h, tn, "sessao", ""); n != 0 {
			t.Fatalf("acesso antigo não foi excluído (%d)", n)
		}
		if n := contaAudit(t, h, tn, "cliente", "AND ip = '203.0.113.9'"); n != 1 {
			t.Fatalf("registro de cinco meses perdeu o IP (%d)", n)
		}
		if n := contaAudit(t, h, tn, "email_config", "AND ip = '203.0.113.9'"); n != 1 {
			t.Fatalf("registro recente mexido (%d)", n)
		}
	}
}

// A loja gravada na auditoria é da mesma empresa (FK composta) e o IP é um endereço.
func TestIsolamentoAuditContexto(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	h.empresa("R13 iso A")
	h.empresa("R13 iso B")
	var tenantA, lojaB string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'R13 iso A'`).Scan(&tenantA); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT l.id::text FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'R13 iso B' LIMIT 1`).Scan(&lojaB); err != nil {
		t.Fatal(err)
	}
	ins := `INSERT INTO audit_log (id, tenant_id, entidade, acao, ator_tipo, canal, ip, loja_id) VALUES (gen_random_uuid(), $1, 'x', 'y', 'usuario', 'api', $2, $3)`
	if _, err := h.db.Sys.Exec(ctx, ins, tenantA, "", lojaB); err == nil {
		t.Fatal("audit_log aceitou loja de outra empresa")
	}
	if _, err := h.db.Sys.Exec(ctx, ins, tenantA, "não-é-ip", nil); err == nil {
		t.Fatal("audit_log aceitou IP inválido")
	}
	if _, err := h.db.Sys.Exec(ctx, ins, tenantA, "2001:db8::1", nil); err != nil {
		t.Fatalf("IPv6 válido recusado: %v", err)
	}
}

// Acessos entram nos logs: login (com loja), senha errada (só o usuário), renovação e saída, sempre com IP e sem dados.
func TestLogsAcessos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("R13 acessos")
	senha := "senha-forte-123"
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "errada"}), 401)
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "ninguem@nitrous.test", "senha": "errada"}), 401)
	r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": senha})
	expect(t, r, 200)
	r = h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": r.M()["refresh_token"].(string)})
	expect(t, r, 200)
	h.anon().do("POST", "/v1/auth/logout", map[string]any{"refresh_token": r.M()["refresh_token"].(string)})
	h.anon().do("POST", "/v1/auth/logout", map[string]any{"refresh_token": r.M()["refresh_token"].(string)}) // já revogado: nada novo

	tem := map[string]int{}
	rows, err := h.db.Sys.Query(ctx, `SELECT acao, ip, loja_id IS NOT NULL, dados IS NULL, ator_nome, ator_tipo FROM audit_log WHERE entidade = 'sessao'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var acao, ip, nome, tipo string
		var comLoja, semDados bool
		if err := rows.Scan(&acao, &ip, &comLoja, &semDados, &nome, &tipo); err != nil {
			t.Fatal(err)
		}
		tem[acao]++
		if ip == "" || !semDados || nome == "" || tipo != "usuario" || (acao != "login_falhou" && !comLoja) {
			t.Fatalf("%s: ip=%q semDados=%v loja=%v nome=%q tipo=%q", acao, ip, semDados, comLoja, nome, tipo)
		}
	}
	rows.Close()
	// o login do cadastro não conta: só entrar, errar a senha (e-mail existente), renovar e sair
	if tem["login"] != 1 || tem["login_falhou"] != 1 || tem["sessao_renovada"] != 1 || tem["logout"] != 1 || len(tem) != 4 {
		t.Fatalf("acessos gravados: %v", tem)
	}
	// a falha de senha não tem loja: aparece em "todas as lojas", não na loja ativa
	if g := gerarRel(t, c, "/v1/relatorios/logs?descricao=sessao"); g.Total != 3 {
		t.Fatalf("relatório de logs (loja ativa): %d acessos, esperava 3", g.Total)
	}
	if g := gerarRel(t, c, "/v1/relatorios/logs?descricao=sessao&loja_id=todas"); g.Total != 4 {
		t.Fatalf("relatório de logs (todas): %d acessos, esperava 4", g.Total)
	}
}
