package app_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/authctx"
)

// PERM-27 (docs/modulos/permissoes-v2.md §20): a trilha de acesso. Cadeia de hash com escritores concorrentes, só inserção, verificação
// que acha adulteração, expurgo por partição inteira com a âncora, visão só da própria pessoa, fila assíncrona e isolamento entre empresas.

func ctx27(tenant, usuario uuid.UUID) context.Context {
	return authctx.With(context.Background(), authctx.Principal{TenantID: tenant, UserID: usuario, Tipo: "usuario", Canal: "api", Nome: "Teste PERM-27"})
}

// grava27 registra n eventos síncronos da pessoa, cada um na própria transação (é o que cada requisição faz).
func grava27(t *testing.T, h *harness, tenant, usuario uuid.UUID, n int, ev acessolog.EventoAcesso) {
	t.Helper()
	ctx := ctx27(tenant, usuario)
	for range n {
		if err := h.api.Tx(ctx, func(tx pgx.Tx) error { return acessolog.Registrar(ctx, tx, ev) }); err != nil {
			t.Error(err)
			return
		}
	}
}

func verificar27(t *testing.T, h *harness, tenant uuid.UUID, de, ate time.Time) acessolog.IntegridadeTrilha {
	t.Helper()
	ctx := ctx27(tenant, uuid.New())
	var r acessolog.IntegridadeTrilha
	if err := h.api.Tx(ctx, func(tx pgx.Tx) (e error) { r, e = acessolog.Verificar(ctx, tx, de, ate); return }); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAcessoPERM27CadeiaConcorrente(t *testing.T) {
	h := setup(t)
	_, emailA := h.empresa("Trilha Conc A")
	_, emailB := h.empresa("Trilha Conc B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	ev := acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes", Quantidade: acessolog.Quantidade(12), Classes: []string{"contato"}}
	var wg sync.WaitGroup
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		for range 10 { // 10 escritores por empresa ao mesmo tempo, 6 linhas cada
			wg.Add(1)
			go func() {
				defer wg.Done()
				grava27(t, h, tenant, uuid.New(), 6, ev)
			}()
		}
	}
	wg.Wait()
	de, ate := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		r := verificar27(t, h, tenant, de, ate)
		if !r.Integro || r.Verificadas != 60 || r.PontoInicial != "zero" {
			t.Fatalf("a cadeia da empresa devia ter 60 linhas íntegras a partir do zero: %+v primeiro=%+v", r, r.Primeiro)
		}
		var seqMax, n int64
		h.db.Sys.QueryRow(context.Background(), `SELECT max(seq), count(DISTINCT seq) FROM acesso_log WHERE tenant_id = $1`, tenant).Scan(&seqMax, &n)
		if seqMax != 60 || n != 60 {
			t.Fatalf("seq sem buraco nem repetição: max=%d distintos=%d", seqMax, n)
		}
	}
}

func TestAcessoPERM27SoInsercao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, email := h.empresa("Trilha Insercao")
	tenant := tenantDe(t, h, email)
	grava27(t, h, tenant, uuid.New(), 2, acessolog.EventoAcesso{Tipo: acessolog.EventoImprimir, Dominio: "financeiro.receber"})
	txEmpresa(t, h, tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, sql := range []string{`UPDATE acesso_log SET quantidade = 99`, `DELETE FROM acesso_log`, `TRUNCATE acesso_log`} {
			if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, sql); err == nil {
				t.Errorf("o nitrous_app executou %q na trilha", sql)
			}
			if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`); err != nil {
				return err
			}
		}
		return nil
	})
	// nem o superusuário muda ou apaga uma linha: a trigger recusa (defesa dupla)
	for _, sql := range []string{`UPDATE acesso_log SET quantidade = 99 WHERE tenant_id = $1`, `DELETE FROM acesso_log WHERE tenant_id = $1`} {
		if _, err := h.db.Sys.Exec(ctx, sql, tenant); err == nil {
			t.Errorf("a trigger deixou passar %q", sql)
		}
	}
	// as âncoras também só recebem inserção
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO acesso_log_ancoras (tenant_id, dia, ultimo_seq, ultimo_hash, quantidade) VALUES ($1, '2020-01-01', 1, '\x00', 1)`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_log_ancoras SET quantidade = 1`); err == nil {
		t.Error("a trigger deixou mudar uma âncora")
	}
}

func TestAcessoPERM27VerificacaoAchaAdulteracao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, email := h.empresa("Trilha Adultera")
	tenant := tenantDe(t, h, email)
	grava27(t, h, tenant, uuid.New(), 6, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes", Quantidade: acessolog.Quantidade(5)})
	de, ate := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	if r := verificar27(t, h, tenant, de, ate); !r.Integro {
		t.Fatalf("antes de mexer devia estar íntegra: %+v", r)
	}
	mexer := func(sql string) {
		t.Helper()
		tx, err := h.db.Sys.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil { // só o superusuário do teste atravessa a trigger
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, tenant); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	mexer(`UPDATE acesso_log SET quantidade = 500 WHERE tenant_id = $1 AND seq = 3`)
	r := verificar27(t, h, tenant, de, ate)
	if r.Integro || r.Primeiro == nil || r.Primeiro.Seq != 3 || r.Primeiro.Motivo != acessolog.QuebraHash {
		t.Fatalf("linha alterada: esperava hash_diferente na seq 3, veio %+v / %+v", r, r.Primeiro)
	}
	mexer(`UPDATE acesso_log SET quantidade = 5 WHERE tenant_id = $1 AND seq = 3`) // desfaz
	mexer(`DELETE FROM acesso_log WHERE tenant_id = $1 AND seq = 4`)
	r = verificar27(t, h, tenant, de, ate)
	if r.Integro || r.Primeiro == nil || r.Primeiro.Motivo != acessolog.QuebraLacuna || r.Primeiro.Seq != 5 {
		t.Fatalf("linha apagada: esperava lacuna na seq 5, veio %+v / %+v", r, r.Primeiro)
	}
}

// Expurgo por partição: a empresa que pediu 60 meses segura a partição; no padrão (12 meses) ela cai, e a cadeia das linhas que ficam
// continua verificável pela âncora. O piso de 6 meses vale mesmo chamando a função direto.
func TestAcessoPERM27ExpurgoPorParticao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, email := h.empresa("Trilha Expurgo")
	tenant := tenantDe(t, h, email)
	if _, err := h.db.Sys.Exec(ctx, `SELECT acesso_log_garantir_particao((date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') - interval '18 months')::date)`); err != nil {
		t.Fatal(err)
	}
	var antigo time.Time // o dia 11 daquele mês, em Brasília: dentro da partição de 18 meses atrás em qualquer dia de hoje
	if err := h.db.Sys.QueryRow(ctx, `SELECT (date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') - interval '18 months' + interval '10 days') AT TIME ZONE 'America/Sao_Paulo'`).Scan(&antigo); err != nil {
		t.Fatal(err)
	}
	volta := acessolog.ComRelogio(func() time.Time { return antigo })
	grava27(t, h, tenant, uuid.New(), 4, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes"})
	volta()
	grava27(t, h, tenant, uuid.New(), 3, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes"})

	// o período máximo de uma verificação é de 400 dias: as linhas antigas e as recentes se conferem em duas janelas
	if r := verificar27(t, h, tenant, antigo.Add(-time.Hour), antigo.Add(24*time.Hour)); !r.Integro || r.Verificadas != 4 || r.PontoInicial != "zero" {
		t.Fatalf("as 4 linhas antigas devem estar íntegras antes do expurgo: %+v", r)
	}
	de, ate := time.Now().Add(-24*time.Hour), time.Now().Add(time.Hour)
	if r := verificar27(t, h, tenant, de, ate); !r.Integro || r.Verificadas != 3 || r.PontoInicial != "linha" {
		t.Fatalf("as 3 linhas recentes devem estar íntegras antes do expurgo, ligadas à linha de antes: %+v", r)
	}
	// o piso de 6 meses não depende de quem chama
	if _, err := h.db.Sys.Exec(ctx, `SELECT acesso_log_descartar_particao('log_' || to_char(date_trunc('month', now()), 'YYYYMM'))`); err == nil {
		t.Fatal("a função derrubou a partição do mês corrente")
	}
	// 60 meses de retenção: nada cai
	ctxA := ctx27(tenant, uuid.New())
	if err := h.api.Tx(ctxA, func(tx pgx.Tx) error { _, e := acessolog.SalvarConfig(ctxA, tx, 60, uuid.New()); return e }); err != nil {
		t.Fatal(err)
	}
	if n, err := acessolog.Expurgar(ctx, h.api); err != nil || n != 0 {
		t.Fatalf("com 60 meses a partição não pode cair: n=%d err=%v", n, err)
	}
	if err := h.api.Tx(ctxA, func(tx pgx.Tx) error { _, e := acessolog.SalvarConfig(ctxA, tx, 6, uuid.New()); return e }); err != nil {
		t.Fatal(err)
	}
	if err := h.api.Tx(ctxA, func(tx pgx.Tx) error { _, e := acessolog.SalvarConfig(ctxA, tx, 5, uuid.New()); return e }); err == nil {
		t.Fatal("aceitou retenção abaixo de 6 meses")
	}
	n, err := acessolog.Expurgar(ctx, h.api)
	if err != nil || n < 1 {
		t.Fatalf("com 6 meses a partição de 18 meses atrás devia cair: n=%d err=%v", n, err)
	}
	var restam int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM acesso_log WHERE tenant_id = $1`, tenant).Scan(&restam)
	if restam != 3 {
		t.Fatalf("restam as 3 linhas recentes, veio %d", restam)
	}
	r := verificar27(t, h, tenant, de, ate)
	if !r.Integro || r.Verificadas != 3 || r.PontoInicial != "ancora" {
		t.Fatalf("depois do expurgo a cadeia continua verificável pela âncora: %+v / %+v", r, r.Primeiro)
	}
	// a âncora do dia expurgado fica (a janela de verificação é só das linhas recentes, e de madrugada ainda não há dia fechado nela)
	var ancoras int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM acesso_log_ancoras WHERE tenant_id = $1`, tenant).Scan(&ancoras)
	if ancoras < 1 {
		t.Fatalf("a âncora do dia expurgado devia ficar, veio %d", ancoras)
	}
}

func TestAcessoPERM27FilaAssincrona(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	t.Cleanup(func() { acessolog.UsarBanco(nil) })
	acessolog.UsarBanco(h.api)
	_, email := h.empresa("Trilha Fila")
	tenant := tenantDe(t, h, email)
	pessoa := uuid.New()
	c := ctx27(tenant, pessoa)
	alvo := uuid.New()
	for range 3 { // o mesmo registro aberto pela mesma pessoa conta uma vez a cada 10 minutos
		acessolog.Enfileirar(c, acessolog.EventoAcesso{Tipo: acessolog.EventoVer, Dominio: "clientes", EntidadeID: alvo})
	}
	for range 3 { // a mesma recusa conta uma vez por minuto
		acessolog.Enfileirar(c, acessolog.EventoAcesso{Tipo: acessolog.EventoNegado, Motivo: "escopo.fora_da_carteira"})
	}
	acessolog.Enfileirar(c, acessolog.EventoAcesso{Tipo: acessolog.EventoListar, Dominio: "clientes", Quantidade: acessolog.Quantidade(250), Filtros: map[string]string{"busca": "cpf 123"}})
	acessolog.Enfileirar(c, acessolog.EventoAcesso{Tipo: acessolog.EventoVer, Dominio: "texto com espaço e valor"}) // não é código: ignorado
	if n, err := acessolog.Descarregar(ctx); err != nil || n != 3 {
		t.Fatalf("esperava 3 linhas gravadas (ver, negado, listar), veio %d err=%v", n, err)
	}
	var comFiltro, semValor int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FILTER (WHERE filtros_hash IS NOT NULL), count(*) FILTER (WHERE motivo IS NULL OR motivo ~ '^[a-z0-9_.:-]+$') FROM acesso_log WHERE tenant_id = $1 AND usuario_id = $2`, tenant, pessoa).Scan(&comFiltro, &semValor)
	if comFiltro != 1 || semValor != 3 {
		t.Fatalf("a lista leva só o hash dos filtros e nenhuma linha leva texto livre: %d %d", comFiltro, semValor)
	}
	if r := verificar27(t, h, tenant, time.Now().Add(-time.Hour), time.Now().Add(time.Hour)); !r.Integro || r.Verificadas != 3 {
		t.Fatalf("a escrita em lote também encadeia: %+v", r)
	}
	// fila cheia: descarta e conta, sem travar
	antes := acessolog.Descartes()
	for range acessolog.TamanhoFila + 5 {
		acessolog.Enfileirar(c, acessolog.EventoAcesso{Tipo: acessolog.EventoVer, Dominio: "clientes", EntidadeID: uuid.New()})
	}
	if d := acessolog.Descartes() - antes; d != 5 || acessolog.TamanhoDaFila() != acessolog.TamanhoFila {
		t.Fatalf("esperava 5 descartes com a fila no teto: descartes=%d fila=%d", d, acessolog.TamanhoDaFila())
	}
}

func TestAcessoPERM27RegistrarRecusaTextoLivre(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Trilha Texto")
	tenant := tenantDe(t, h, email)
	c := ctx27(tenant, uuid.New())
	for _, ev := range []acessolog.EventoAcesso{
		{Tipo: acessolog.EventoExportar, Motivo: "João pediu o relatório do cliente 123.456.789-09"},
		{Tipo: acessolog.EventoExportar, Dominio: "Clientes"},
		{Tipo: acessolog.EventoExportar, Classes: []string{"contato e telefone"}},
		{Tipo: "inventado"},
	} {
		err := h.api.Tx(c, func(tx pgx.Tx) error { return acessolog.Registrar(c, tx, ev) })
		if err == nil {
			t.Errorf("a trilha aceitou %+v", ev)
		}
	}
}

// Só o auditor (config.seguranca) lê a trilha e a integridade; qualquer pessoa lê só o PRÓPRIO histórico; a recusa vira linha «negado».
func TestAcessoPERM27HTTPVisaoDoAuditorEDaPessoa(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	t.Cleanup(func() { acessolog.UsarBanco(nil) })
	acessolog.UsarBanco(h.api)
	admin, email := h.empresa("Trilha HTTP")
	tenant := tenantDe(t, h, email)
	comum, _ := usuarioNoGrupo(t, h, admin, "Pessoa Comum", []string{"cadastros.clientes.ver"})
	var meAdmin, meComum map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&meAdmin)
	comum.do("GET", "/v1/auth/me", nil).JSON(&meComum)
	idAdmin, idComum := uuid.MustParse(meAdmin["user_id"].(string)), uuid.MustParse(meComum["user_id"].(string))
	grava27(t, h, tenant, idAdmin, 2, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes", Quantidade: acessolog.Quantidade(30)})
	grava27(t, h, tenant, idComum, 3, acessolog.EventoAcesso{Tipo: acessolog.EventoImprimir, Dominio: "financeiro.receber"})

	// auditor: vê as 5 e a integridade
	r := admin.do("GET", "/v1/acesso/auditoria", nil)
	expect(t, r, 200)
	if got := r.M()["total"].(float64); got != 5 {
		t.Fatalf("o auditor devia ver as 5 linhas, viu %v", got)
	}
	expect(t, admin.do("GET", "/v1/acesso/auditoria?evento=imprimir", nil), 200)
	if r := admin.do("GET", "/v1/acesso/auditoria/integridade", nil); r.Status != 200 || r.M()["integro"] != true {
		t.Fatalf("integridade: %d %s", r.Status, r.Body)
	}
	if r := admin.do("PUT", "/v1/acesso/auditoria/config", map[string]any{"retencao_meses": 24}); r.Status != 200 || r.M()["retencao_meses"].(float64) != 24 {
		t.Fatalf("retenção: %d %s", r.Status, r.Body)
	}
	expect(t, admin.do("PUT", "/v1/acesso/auditoria/config", map[string]any{"retencao_meses": 3}), 422)

	// pessoa comum: recusada na auditoria e na integridade; vê só o próprio histórico (o dela tem 3 linhas, e o admin 2 + a mudança de política)
	expect(t, comum.do("GET", "/v1/acesso/auditoria", nil), 403)
	expect(t, comum.do("GET", "/v1/acesso/auditoria/integridade", nil), 403)
	expect(t, comum.do("PUT", "/v1/acesso/auditoria/config", map[string]any{"retencao_meses": 24}), 403)
	meu := comum.do("GET", "/v1/eu/acesso/historico", nil)
	expect(t, meu, 200)
	if got := meu.M()["total"].(float64); got != 3 {
		t.Fatalf("a pessoa devia ver só as 3 próprias linhas, viu %v", got)
	}
	for _, it := range meu.M()["items"].([]any) {
		if it.(map[string]any)["usuario_id"] != idComum.String() {
			t.Fatalf("o histórico trouxe linha de outra pessoa: %v", it)
		}
	}
	// as duas recusas viram linha «negado» da pessoa (assíncrona, depois de descarregar a fila)
	if n, err := acessolog.Descarregar(ctx); err != nil || n < 1 {
		t.Fatalf("a recusa devia ter ido para a fila: n=%d err=%v", n, err)
	}
	var negadas int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM acesso_log WHERE tenant_id = $1 AND evento = 'negado' AND usuario_id = $2`, tenant, idComum).Scan(&negadas)
	if negadas < 1 {
		t.Fatalf("a recusa do 403 não entrou na trilha")
	}
}

// Isolamento: a empresa B não lê, não grava nem enxerga a cabeça, a âncora ou a retenção da A.
func TestIsolamentoAcessoLog(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, emailA := h.empresa("Trilha Iso A")
	_, emailB := h.empresa("Trilha Iso B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	grava27(t, h, tenantA, uuid.New(), 2, acessolog.EventoAcesso{Tipo: acessolog.EventoExportar, Dominio: "clientes"})
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO acesso_log_config (tenant_id, retencao_meses) VALUES ($1, 24)`, tenantA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tabela := range []string{"acesso_log", "acesso_log_cabeca", "acesso_log_ancoras", "acesso_log_config"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("a empresa B enxerga %d linha(s) de %s da A", n, tabela)
			}
		}
		for _, sql := range []string{
			`INSERT INTO acesso_log (id, tenant_id, seq, criado_em, ator_tipo, canal, evento, hash_anterior, hash) VALUES (gen_random_uuid(), '` + tenantA.String() + `', 99, now(), 'usuario', 'api', 'ver', '\x00', '\x00')`,
			`INSERT INTO acesso_log_config (tenant_id, retencao_meses) VALUES ('` + tenantA.String() + `', 7)`,
		} {
			if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, sql); err == nil {
				t.Errorf("a empresa B gravou na A: %s", sql)
			}
			if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestAcessoPERM27AtosReais(t *testing.T) {
	x := novoP22(t, "Atos reais")
	acessolog.UsarBanco(x.h.api)
	t.Cleanup(func() { acessolog.UsarBanco(nil) })
	c := x.admin
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da trilha"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	exportar := func() { expect(t, c.do("GET", "/v1/clientes/exportar?formato=csv", nil), 200) }
	contarExportacoes := func() int {
		return contar(t, x.h, "SELECT count(*) FROM acesso_log WHERE tenant_id=$1 AND evento='exportar' AND quantidade>0", x.tenant)
	}
	exportar()
	if contarExportacoes() != 0 {
		t.Fatal("compat gravou exportação")
	}
	x.modo(t, tudoAtivo17)
	exportar()
	if contarExportacoes() != 1 {
		t.Fatal("exportação sem trilha")
	}
	expect(t, c.do("GET", "/v1/clientes/"+id, nil), 200)
	if _, err := acessolog.Descarregar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if contar(t, x.h, "SELECT count(*) FROM acesso_log WHERE tenant_id=$1 AND evento='ver' AND entidade_id=$2", x.tenant, id) != 1 {
		t.Fatal("leitura sem trilha")
	}
	if _, err := chamarMCP(x.h.sessaoMCP(t, c), "meu_historico_acesso", map[string]any{}); err != nil {
		t.Fatal(err)
	}
}
