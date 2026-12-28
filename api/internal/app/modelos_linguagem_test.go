package app_test

import (
	"context"
	"database/sql"
	"maps"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// Os textos que a 2340 grava na empresa nova, por «tabela modelo coluna».
var modelosCorporativos = map[string]string{
	"email cotacao corpo":   "Olá, [fornecedor].\n\nSolicitamos os preços para a cotação nº [codigo].\nResponda pelo link abaixo:\n\n[link]\n\nPrazo para resposta: [prazo]\n\nAtenciosamente,\n[empresa]",
	"email compra assunto":  "Compra de [data], no valor de R$ [valor_total]",
	"email compra corpo":    "Olá, [fornecedor].\n\nSegue a compra nº [codigo], de [data], no valor de R$ [valor_total].\n\nAtenciosamente,\n[empresa]",
	"email boleto corpo":    "Olá, [cliente].\n\nSegue o boleto nº [codigo], no valor de R$ [valor], com vencimento em [vencimento].\n\n[link]\n\nAtenciosamente,\n[empresa]",
	"venda orcamento corpo": "Olá, [nome_cliente].\nSegue a nossa proposta comercial. Em caso de dúvida, estamos à disposição.\n\n[link]",
	"venda orcamento sms":   "Olá, [nome_cliente]. Segue a nossa proposta comercial. Em caso de dúvida, estamos à disposição.",
	"venda venda corpo":     "Olá, [nome_cliente].\nSegue a venda realizada em [data]. Em caso de dúvida, estamos à disposição.\n\n[link]",
	"venda venda sms":       "Olá, [nome_cliente]. A venda [codigo], de [data], no valor de R$ [valor_total], está disponível.",
}

// lerModelos junta os modelos de e-mail e de mensagem de uma empresa.
func lerModelos(t *testing.T, consultar func(string, ...any) (*sql.Rows, error), tenant uuid.UUID) map[string]string {
	t.Helper()
	linhas, err := consultar(`SELECT 'email ' || modelo || ' assunto', assunto FROM modelos_email WHERE tenant_id = $1
		UNION ALL SELECT 'email ' || modelo || ' corpo', corpo FROM modelos_email WHERE tenant_id = $1
		UNION ALL SELECT 'venda ' || modelo || ' assunto', assunto FROM modelos_mensagem WHERE tenant_id = $1
		UNION ALL SELECT 'venda ' || modelo || ' corpo', corpo_email FROM modelos_mensagem WHERE tenant_id = $1
		UNION ALL SELECT 'venda ' || modelo || ' sms', corpo_sms FROM modelos_mensagem WHERE tenant_id = $1`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = linhas.Close() }()
	out := map[string]string{}
	for linhas.Next() {
		var k, v string
		if err := linhas.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		out[k] = v
	}
	if err := linhas.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func confereModelosCorporativos(t *testing.T, tem map[string]string) {
	t.Helper()
	for k, quer := range modelosCorporativos {
		if tem[k] != quer {
			t.Errorf("%s:\n tem %q\nquer %q", k, tem[k], quer)
		}
	}
	// o mesmo texto que o envio usa quando não há modelo gravado
	if tem["email link_pagamento corpo"] != financeiro.CorpoLinkPadrao {
		t.Errorf("link_pagamento:\n tem %q\nquer %q", tem["email link_pagamento corpo"], financeiro.CorpoLinkPadrao)
	}
}

// LING-64: a empresa criada pelo cadastro nasce com os modelos em linguagem corporativa, e a que já existia quando a 2340 entrou
// continua com os textos dela. Um banco à parte é migrado até antes da 2340, recebe a empresa «antiga» e só então termina de migrar.
func TestEmpresaExistenteMantemOsModelos(t *testing.T) {
	ctx := context.Background()
	urls := dbtest.Exigir(t)
	admin, err := sql.Open("pgx", urls.Admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	nome := "nitrous_test_ling64_" + uuid.NewString()[:8]
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+nome); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+nome+` WITH (FORCE)`)
	})
	u, err := url.Parse(urls.Admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + nome
	banco, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = banco.Close() })
	provedor, err := goose.NewProvider(goose.DialectPostgres, banco, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provedor.UpTo(ctx, 2330); err != nil {
		t.Fatal(err)
	}
	criar := func(empresa string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		tx, err := banco.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `INSERT INTO tenants (id, nome) VALUES ($1, $2)`, id, empresa); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `SELECT set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			t.Fatal(err)
		}
		// na ordem do cadastro (iam.criarEmpresaTx)
		for _, semente := range []string{"app_seed_estoque", "app_seed_vendas", "app_seed_financeiro"} {
			if _, err := tx.ExecContext(ctx, `SELECT `+semente+`($1)`, id); err != nil {
				t.Fatalf("%s: %v", semente, err)
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return id
	}
	consultar := func(q string, args ...any) (*sql.Rows, error) { return banco.QueryContext(ctx, q, args...) }
	antiga := criar("Antiga")
	antes := lerModelos(t, consultar, antiga)
	if antes["email compra assunto"] == "" || antes["email compra assunto"] == modelosCorporativos["email compra assunto"] {
		t.Fatalf("a empresa antiga deveria ter o texto anterior: %q", antes["email compra assunto"])
	}
	if _, err := provedor.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if depois := lerModelos(t, consultar, antiga); !maps.Equal(antes, depois) {
		t.Fatalf("a migration mexeu nos modelos de quem já existia:\n antes %v\ndepois %v", antes, depois)
	}
	confereModelosCorporativos(t, lerModelos(t, consultar, criar("Nova")))
}

// O mesmo pelo cadastro de verdade (papel nitrous_app, com RLS).
func TestEmpresaNovaRecebeModelosCorporativos(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Modelos Novos")
	ctx := context.Background()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM users WHERE email = $1`, email).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	var assuntoCompra, corpoLink, smsVenda string
	if err := h.db.Sys.QueryRow(ctx, `SELECT
		(SELECT assunto FROM modelos_email WHERE tenant_id = $1 AND modelo = 'compra'),
		(SELECT corpo FROM modelos_email WHERE tenant_id = $1 AND modelo = 'link_pagamento'),
		(SELECT corpo_sms FROM modelos_mensagem WHERE tenant_id = $1 AND modelo = 'venda')`, tenant).Scan(&assuntoCompra, &corpoLink, &smsVenda); err != nil {
		t.Fatal(err)
	}
	if assuntoCompra != modelosCorporativos["email compra assunto"] || corpoLink != financeiro.CorpoLinkPadrao || smsVenda != modelosCorporativos["venda venda sms"] {
		t.Fatalf("modelos da empresa nova: %q | %q | %q", assuntoCompra, corpoLink, smsVenda)
	}
}
