package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/retencao"
)

// registroRetencao monta o registro único como o cmd/nitrous monta, sobre o DB da API sob teste (pool Sys = nitrous_sys de verdade).
func registroRetencao(t *testing.T, h *harness) *retencao.Registro {
	t.Helper()
	reg, err := h.app.Retencao(config.Config{AuditExpurgoH: 24}, h.api)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// DB-01: todas as rotinas do projeto estão no registro, nenhuma toca tabela protegida e a de auditoria declara a exceção.
func TestRetencaoRegistroCompleto(t *testing.T) {
	h := setup(t)
	reg := registroRetencao(t, h)
	var nomes []string
	for _, r := range reg.Rotinas() {
		nomes = append(nomes, r.Nome)
		for _, tab := range r.Tabelas {
			if _, protegida := retencao.Protegidas[tab]; protegida {
				t.Errorf("rotina %s toca a tabela protegida %s", r.Nome, tab)
			}
		}
		if r.Intervalo <= 0 || r.Atraso < 0 || r.Regra == "" {
			t.Errorf("rotina %s sem agenda ou regra: %+v", r.Nome, r)
		}
	}
	esperadas := []string{"acesso-divergencias", "aprovacao-propostas", "assinaturas-foto", "audit-log", "cadastros-repetidos", "canais", "cliente-portal-links", "conversas-arquivos", "correio", "email-codigos", "entrada-xml",
		"eventos", "geocodificacoes", "idempotencia", "importacoes-abandonadas", "integracoes-eventos", "liberacao-observacoes", "marketing-eventos", "notificacoes", "oauth-clientes", "oauth-codigos", "oauth-tokens",
		"refresh-tokens", "rotas-visitas", "seguranca", "senha-redefinicoes", "telegram-codigos", "webhook-entregas", "whatsapp-codigos"}
	if !slices.Contains(nomes, "whatsapp-codigos") { // desligada quando NITROUS_WHATSAPP_CODIGOS_RETENCAO_DIAS é 0
		esperadas = slices.DeleteFunc(esperadas, func(n string) bool { return n == "whatsapp-codigos" })
	}
	if strings.Join(nomes, ",") != strings.Join(esperadas, ",") {
		t.Fatalf("rotinas registradas: %v\nesperadas: %v", nomes, esperadas)
	}
	// as rotinas que já existiam rodam como nitrous_sys (grants e policies das migrations) e repetir não muda nada
	for _, nome := range []string{"audit-log", "idempotencia", "eventos", "notificacoes", "seguranca", "marketing-eventos", "canais", "oauth-clientes", "rotas-visitas", "entrada-xml", "correio"} {
		for i := 0; i < 2; i++ {
			if _, err := reg.Rodar(context.Background(), nome); err != nil {
				t.Fatalf("rotina %s (rodada %d): %v", nome, i+1, err)
			}
		}
	}
	if e := reg.Estatisticas()["audit-log"]; e.Rodadas != 2 || e.Erros != 0 {
		t.Fatalf("estatística: %+v", e)
	}
}

// Rotina sobre tabela protegida é recusada; a exceção do audit_log só vale declarada.
func TestRetencaoRecusaProtegidas(t *testing.T) {
	h := setup(t)
	reg := retencao.NovoRegistro()
	for tab := range retencao.Protegidas {
		err := reg.Registrar(retencao.Rotina{Nome: "x-teste", Tabelas: []string{tab}, Regra: "r", Intervalo: time.Hour,
			Executar: func(context.Context) (int64, error) { return 0, nil }})
		if err == nil {
			t.Fatalf("registrou rotina sobre a tabela protegida %s", tab)
		}
	}
	if err := retencao.Validar(audit.RotinaRetencao(h.api, time.Hour)); err != nil {
		t.Fatalf("a rotina do audit_log deveria valer: %v", err)
	}
	sem := audit.RotinaRetencao(h.api, time.Hour)
	sem.Excecao = ""
	if retencao.Validar(sem) == nil {
		t.Fatal("audit_log sem a exceção declarada foi aceito")
	}
	// o banco também recusa: o nitrous_sys não tem DELETE em tabela fiscal ou financeira
	for _, tab := range []string{"notas_fiscais", "nota_eventos", "lancamentos", "pedidos", "compras"} {
		if _, err := h.api.Sys.Exec(context.Background(), `DELETE FROM `+tab+` WHERE false`); err == nil {
			t.Errorf("nitrous_sys pode apagar de %s", tab)
		}
	}
}

// caso de retenção por SQL: $1 empresa, $2 usuário, $3 loja, $4 idade, $5 id, $6 texto único. Rodam com FKs desligadas
// (session_replication_role = replica, só no preparo e como superusuário), porque o que importa aqui é a regra de idade.
type casoRetencao struct {
	nome       string
	tabela     string
	inserir    string
	inelegivel string // linha velha demais mas fora da regra (ex.: entrega ainda pendente); fica
}

var casosRetencao = []casoRetencao{
	{"webhook-entregas", "webhook_entregas",
		`INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_tipo, estado, criado_em) VALUES ($5, $1, gen_random_uuid(), 'x.y', 'entregue', now() - $4::interval)`,
		`INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_tipo, estado, criado_em) VALUES ($5, $1, gen_random_uuid(), 'x.y', 'pendente', now() - $4::interval)`},
	{"refresh-tokens", "refresh_tokens",
		`INSERT INTO refresh_tokens (id, tenant_id, user_id, token_hash, loja_id, expires_at) VALUES ($5, $1, $2, $6, $3, now() - $4::interval)`, ""},
	{"oauth-codigos", "oauth_codigos",
		`INSERT INTO oauth_codigos (id, tenant_id, concessao_id, hash, redirect_uri, challenge, expires_at) VALUES ($5, $1, gen_random_uuid(), $6, 'http://x', 'c', now() - $4::interval)`, ""},
	{"oauth-tokens", "oauth_tokens",
		`INSERT INTO oauth_tokens (id, tenant_id, concessao_id, hash, tipo, expires_at) VALUES ($5, $1, gen_random_uuid(), $6, 'access', now() - $4::interval)`, ""},
	{"senha-redefinicoes", "senha_redefinicoes",
		`INSERT INTO senha_redefinicoes (id, tenant_id, user_id, token_hash, expires_at, revogado_em) VALUES ($5, $1, $2, $6, now() - $4::interval, now())`, ""},
	{"email-codigos", "email_codigos",
		`INSERT INTO email_codigos (id, tenant_id, user_id, destino, codigo_hash, criado_em, expira_em, encerrado) VALUES ($5, $1, $2, 'a@nitrous.test', '\x00', now() - $4::interval, now() - $4::interval, true)`, ""},
	{"telegram-codigos", "telegram_codigos",
		`INSERT INTO telegram_codigos (id, tenant_id, hash, tipo, user_id, bot, expira_em) VALUES ($5, $1, decode(replace($6, '-', ''), 'hex'), 'equipe', $2, 'plataforma', now() - $4::interval)`, ""},
	{"cliente-portal-links", "cliente_portal_links",
		`INSERT INTO cliente_portal_links (id, tenant_id, pessoa_id, token_hash, expira_em, canal) VALUES ($5, $1, gen_random_uuid(), replace($6, '-', '') || replace($6, '-', ''), now() - $4::interval, 'manual')`, ""},
	{"integracoes-eventos", "integracoes_eventos",
		`INSERT INTO integracoes_eventos (id, tenant_id, provedor, em, tipo, resumo) VALUES ($5, $1, 'teste', now() - $4::interval, 'sync', 'r')`, ""},
	{"geocodificacoes", "geocodificacoes",
		`INSERT INTO geocodificacoes (id, tenant_id, hash, achou, consultado_em) VALUES ($5, $1, $6, false, now() - $4::interval)`, ""},
	{"acesso-divergencias", "acesso_divergencias",
		`INSERT INTO acesso_divergencias (id, tenant_id, modulo, acao, sujeito_tipo, sujeito_id, efeito_compat, efeito_novo, motivo, criado_em) VALUES ($5, $1, 'vendas', 'vendas.vendas.ver', 'usuario', $2, 'permitir', 'negar', 'sombra.mais_restrita', now() - $4::interval)`, ""},
	{"aprovacao-propostas", "aprovacao_propostas",
		`INSERT INTO aprovacao_propostas (tenant_id, tipo, alvo_id, usuario_id, loja_id, descricao, valor, hash_base, hash, partes, mudancas, criada_em) VALUES ($1, 'compra', $5, $2, $3, 'x', 1, '\x00', '\x00', '{}', '{}', now() - $4::interval)`, ""},
	{"importacoes-abandonadas", "importacoes",
		`INSERT INTO importacoes (id, tenant_id, entidade, arquivo, status, created_at) VALUES ($5, $1, 'clientes', 'a.csv', 'mapeamento', now() - $4::interval)`,
		`INSERT INTO importacoes (id, tenant_id, entidade, arquivo, status, created_at) VALUES ($5, $1, 'clientes', 'b.csv', 'concluida', now() - $4::interval)`},
}

// Cada rotina nova apaga só o que venceu, como nitrous_sys, e a segunda rodada não muda nada.
func TestRetencaoRotinasSQL(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	h.empresa("DB01 retencao")
	var tenant, user, loja string
	if err := h.db.Sys.QueryRow(ctx, `SELECT t.id::text, u.id::text, l.id::text FROM tenants t JOIN users u ON u.tenant_id = t.id JOIN lojas l ON l.tenant_id = t.id
		WHERE t.nome = 'DB01 retencao' LIMIT 1`).Scan(&tenant, &user, &loja); err != nil {
		t.Fatal(err)
	}
	semear := func(sql, idade string) {
		t.Helper()
		err := pgx.BeginFunc(ctx, h.db.Sys, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
				return err
			}
			// cada caso usa só parte dos 6 parâmetros e o Postgres não deduz o tipo dos que sobram sem uso: o CTE os declara todos
			_, err := tx.Exec(ctx, `WITH _tipos AS (SELECT $1::uuid, $2::uuid, $3::uuid, $4::text, $5::uuid, $6::text) `+sql, tenant, user, loja, idade, uuid.NewString(), uuid.NewString())
			return err
		})
		if err != nil {
			t.Fatalf("semear %s: %v", sql, err)
		}
	}
	conta := func(tabela string) int {
		var n int
		if err := h.db.Sys.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE tenant_id = $1`, tabela), tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	reg := registroRetencao(t, h)
	for _, c := range casosRetencao {
		t.Run(c.nome, func(t *testing.T) {
			base := conta(c.tabela) // linhas que a empresa já tinha (ex.: o refresh token do login do preparo)
			for i := 0; i < 3; i++ {
				semear(c.inserir, "3 years") // vencidas
			}
			semear(c.inserir, "1 hour") // dentro do prazo
			restam := 1
			if c.inelegivel != "" {
				semear(c.inelegivel, "3 years")
				restam = 2
			}
			if n := conta(c.tabela) - base; n != 3+restam {
				t.Fatalf("preparo: %d linhas", n)
			}
			apagadas, err := reg.Rodar(ctx, c.nome)
			if err != nil {
				t.Fatal(err)
			}
			if apagadas < 3 {
				t.Fatalf("a rotina devolveu %d linhas apagadas (esperava ao menos as 3 vencidas)", apagadas)
			}
			if n := conta(c.tabela) - base; n != restam {
				t.Fatalf("depois da rotina restam %d linhas, esperava %d (só as dentro do prazo e as fora da regra)", n, restam)
			}
			if _, err := reg.Rodar(ctx, c.nome); err != nil {
				t.Fatal(err)
			}
			if n := conta(c.tabela) - base; n != restam {
				t.Fatalf("a segunda rodada mudou o resultado: %d", n)
			}
		})
	}
	// o banco recusa o que está dentro do prazo, mesmo que a rotina errasse: a policy repete o prazo
	for _, c := range casosRetencao {
		tag, err := h.api.Sys.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE id IS NOT NULL`, c.tabela))
		if err != nil {
			t.Fatalf("%s: %v", c.tabela, err)
		}
		if n := conta(c.tabela); n < 1 {
			t.Fatalf("%s: o nitrous_sys apagou linha dentro do prazo (apagou %d)", c.tabela, tag.RowsAffected())
		}
	}
}

// EmLotes repete a transação enquanto o lote vem cheio e para no primeiro lote incompleto.
func TestRetencaoEmLotes(t *testing.T) {
	h := setup(t)
	chamadas := 0
	total, err := retencao.EmLotes(context.Background(), h.api, 4, func(ctx context.Context, tx pgx.Tx, lote int) (int64, error) {
		chamadas++
		if chamadas < 3 {
			return int64(lote), nil
		}
		return 1, nil
	})
	if err != nil || total != 9 || chamadas != 3 {
		t.Fatalf("total %d, chamadas %d, err %v", total, chamadas, err)
	}
	_, err = retencao.EmLotes(context.Background(), h.api, 4, func(context.Context, pgx.Tx, int) (int64, error) { return 0, fmt.Errorf("falha") })
	if err == nil {
		t.Fatal("erro do passo não voltou")
	}
}

// Duas réplicas não rodam a mesma rotina ao mesmo tempo: com a trava (advisory lock) presa por outra conexão, a rodada é pulada.
func TestRetencaoTravaEntreReplicas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	var rodou int
	reg := retencao.NovoRegistro().ComTrava(h.api)
	if err := reg.Registrar(retencao.Rotina{Nome: "trava-teste", Tabelas: []string{"tabela_qualquer"}, Regra: "r", Intervalo: time.Hour,
		Executar: func(context.Context) (int64, error) { rodou++; return 1, nil }}); err != nil {
		t.Fatal(err)
	}
	outra, err := h.db.Sys.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer outra.Release()
	if _, err := outra.Exec(ctx, `SELECT pg_advisory_lock(hashtext('retencao:trava-teste'))`); err != nil {
		t.Fatal(err)
	}
	if n, err := reg.Rodar(ctx, "trava-teste"); err != nil || n != 0 || rodou != 0 {
		t.Fatalf("rodou com a trava presa: n=%d rodou=%d err=%v", n, rodou, err)
	}
	if _, err := outra.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('retencao:trava-teste'))`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ { // solta a trava ao fim: a rodada seguinte também passa
		if n, err := reg.Rodar(ctx, "trava-teste"); err != nil || n != 1 || rodou != i {
			t.Fatalf("rodada %d: n=%d rodou=%d err=%v", i, n, rodou, err)
		}
	}
}
