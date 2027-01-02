package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// PERM-02: empresa em sombra grava divergência simulada (a compat segue valendo), a métrica sobe, a outra empresa não vê nada,
// desligar volta ao compat na hora, a variável de forçar compat vence o acesso_config e a empresa sem linha de acesso_config vale compat.
func TestAcessoSombraDivergenciaEDesligar(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	t.Cleanup(func() {
		acesso.RegistrarDecisorNovo(nil)
		acesso.ForcarCompat(false)
		acesso.UsarBancoSombra(nil)
	})
	a, emailA := h.empresa("Sombra A")
	b, emailB := h.empresa("Sombra B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)

	var linhas int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM acesso_config WHERE tenant_id = ANY($1)`, []uuid.UUID{tenantA, tenantB}).Scan(&linhas); err != nil || linhas != 2 {
		t.Fatalf("empresa nova nasce com a linha de acesso_config: %d %v", linhas, err)
	}
	versao := func() (v int64) {
		h.db.Sys.QueryRow(ctx, `SELECT politica_versao FROM tenant_config WHERE tenant_id = $1`, tenantA).Scan(&v)
		return
	}
	definirModo := func(json string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, tenantA, json); err != nil {
			t.Fatal(err)
		}
	}
	divergencias := func(tenant any) (n int) {
		h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM acesso_divergencias WHERE tenant_id = $1`, tenant).Scan(&n)
		return
	}
	// a métrica conta toda divergência (a gravação é amostrada, 1 por minuto por ação), então é ela que prova «não registrou»
	metrica := func() (n int64) {
		for _, v := range acesso.DivergenciasSombraTotal() {
			n += v
		}
		return
	}
	acesso.UsarBancoSombra(h.api)
	acesso.RegistrarDecisorNovo(func(authctx.Principal, acesso.Pergunta) acesso.Efeito { return acesso.Negar }) // a «configuração nova» discorda de tudo
	gravar := func() int {
		t.Helper()
		n, err := acesso.DescarregarSombra(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	// compat (padrão): nada a registrar
	expect(t, a.do("GET", "/v1/clientes", nil), 200)
	if gravar() != 0 {
		t.Fatal("empresa em compat não grava divergência")
	}

	// sombra: a resposta é a da compat (200), a divergência é gravada e contada
	v0 := versao()
	definirModo(`{"*":"sombra"}`)
	if versao() <= v0 {
		t.Fatal("mudar o modo deveria subir a versão da política da empresa")
	}
	expect(t, a.do("GET", "/v1/clientes", nil), 200)
	expect(t, b.do("GET", "/v1/clientes", nil), 200)
	if gravar() == 0 || divergencias(tenantA) == 0 {
		t.Fatal("a empresa em sombra deveria ter gravado a divergência simulada")
	}
	if divergencias(tenantB) != 0 {
		t.Fatal("a empresa B está em compat e não pode ter divergência")
	}
	var motivo, efeitoCompat, efeitoNovo string
	if err := h.db.Sys.QueryRow(ctx, `SELECT motivo, efeito_compat, efeito_novo FROM acesso_divergencias WHERE tenant_id = $1 LIMIT 1`, tenantA).Scan(&motivo, &efeitoCompat, &efeitoNovo); err != nil {
		t.Fatal(err)
	}
	if motivo != acesso.MotivoSombraMaisRestrita || efeitoCompat != "permitir" || efeitoNovo != "negar" {
		t.Fatalf("divergência errada: %s %s %s", motivo, efeitoCompat, efeitoNovo)
	}
	if metrica() == 0 {
		t.Fatal("a métrica nitrous_acesso_sombra_divergencias_total deveria ter subido")
	}
	// a tela mostra «nos últimos 7 dias, N ações teriam mudado»
	txEmpresa(t, h, tenantA, false, func(ctx context.Context, tx pgx.Tx) error {
		n, err := acesso.DivergenciasRecentes(ctx, tx, 7)
		if err != nil || n != divergencias(tenantA) {
			t.Fatalf("DivergenciasRecentes = %d (%v), esperava %d", n, err, divergencias(tenantA))
		}
		return nil
	})

	// desligar volta ao compat na hora: a próxima requisição já não registra
	antes, contadas := divergencias(tenantA), metrica()
	definirModo(`{}`)
	expect(t, a.do("GET", "/v1/clientes", nil), 200)
	if gravar() != 0 || divergencias(tenantA) != antes || metrica() != contadas {
		t.Fatal("voltar a compat deveria parar o registro imediatamente")
	}

	// NITROUS_ACESSO_FORCAR_COMPAT vence o acesso_config
	definirModo(`{"*":"sombra"}`)
	acesso.ForcarCompat(true)
	expect(t, a.do("GET", "/v1/clientes", nil), 200)
	if gravar() != 0 || metrica() != contadas {
		t.Fatal("com a variável de forçar compat o motor ignora o acesso_config")
	}
	acesso.ForcarCompat(false)

	// empresa sem linha de acesso_config (criada antes da 1600 ou por fora do cadastro) vale compat
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM acesso_config WHERE tenant_id = $1`, tenantA); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("GET", "/v1/clientes", nil), 200)
	if gravar() != 0 || metrica() != contadas {
		t.Fatal("sem linha de acesso_config vale compat")
	}
}

// Isolamento da tabela acesso_divergencias entre empresas: ninguém lê nem grava a linha da outra.
func TestIsolamentoAcessoDivergencias(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, emailA := h.empresa("Sombra Iso A")
	_, emailB := h.empresa("Sombra Iso B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO acesso_divergencias (id, tenant_id, modulo, acao, sujeito_tipo, efeito_compat, efeito_novo, motivo)
		VALUES (gen_random_uuid(), $1, 'vendas', 'vendas.vendas.ver', 'usuario', 'permitir', 'negar', 'sombra.mais_restrita')`, tenantA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM acesso_divergencias`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatalf("a empresa B enxerga %d divergência(s) de acesso_divergencias da A", n)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO acesso_divergencias (id, tenant_id, modulo, acao, sujeito_tipo, efeito_compat, efeito_novo, motivo)
			VALUES (gen_random_uuid(), $1, 'vendas', 'x.y.z', 'usuario', 'permitir', 'negar', 'm')`, tenantA); err == nil {
			t.Fatal("a empresa B gravou divergência na empresa A")
		}
		return nil
	})
}
