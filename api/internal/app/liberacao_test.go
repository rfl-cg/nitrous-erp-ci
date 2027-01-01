package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/authctx"
)

// SAAS-02: liberação de serviços só observando. Nada é negado; o que seria bloqueado é contado.

// contaConsultas conta as consultas do papel da aplicação que citam o trecho.
type contaConsultas struct {
	trecho string
	n      atomic.Int64
}

func (c *contaConsultas) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, c.trecho) {
		c.n.Add(1)
	}
	return ctx
}

func (c *contaConsultas) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func empresaDe(t *testing.T, h *harness, nome string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = $1`, nome).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// foraDoPlano tira a empresa do teste e a põe num plano sem serviço nenhum, como um cliente que só contratou a base.
func foraDoPlano(t *testing.T, h *harness, empresa uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_planos (codigo, nome, todos_servicos) VALUES ('so_base', 'Só a base', false) ON CONFLICT (codigo) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE tenants SET situacao = 'ativa', plano = 'so_base', teste_ate = NULL WHERE id = $1`, empresa); err != nil {
		t.Fatal(err)
	}
	h.app.Liberacao.Invalidar()
	t.Cleanup(func() { // o catálogo é compartilhado entre os testes
		for _, q := range []string{`UPDATE tenants SET plano = 'essencial' WHERE plano = 'so_base'`, `DELETE FROM plataforma_planos WHERE codigo = 'so_base'`} {
			execSys(t, h, q)
		}
	})
}

func descarregar(t *testing.T, h *harness) {
	t.Helper()
	if _, err := h.app.Liberacao.Descarregar(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// observadas devolve «serviço/canal=contagem» da empresa, em ordem.
func observadas(t *testing.T, h *harness, empresa uuid.UUID) string {
	t.Helper()
	var s string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(string_agg(servico || '/' || canal || '=' || contagem, ' ' ORDER BY servico, canal, dia), '')
		FROM plataforma_liberacao_observacoes WHERE empresa_id = $1`, empresa).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// intermediadorPor cadastra um intermediador (ação fiscal simples) pelo HTTP.
func intermediadorPor(t *testing.T, c *client, n int) {
	t.Helper()
	expect(t, c.do("POST", "/v1/fiscal/intermediadores", map[string]any{"nome": fmt.Sprintf("Marketplace %d", n), "cnpj": "11222333000181", "id_cad_int_tran": fmt.Sprintf("loja-%d", n)}), 201)
}

func TestLiberacaoContaSemBloquearHTTPMCPERotina(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Liberacao Fora")
	id := empresaDe(t, h, "Liberacao Fora")
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	agente := h.sessaoMCP(t, c, "mcp:write")
	descarregar(t, h) // o que aconteceu no teste não conta
	foraDoPlano(t, h, id)

	// HTTP: a ação fiscal funciona igual
	intermediadorPor(t, c, 1)
	// base: não conta
	expect(t, c.do("GET", "/v1/fiscal/intermediadores", nil), 200)
	// MCP
	if _, err := chamarMCP(agente, "salvar_tributacao", map[string]any{"grupo": map[string]any{"nome": "Grupo fora do plano", "regras": regrasTributacaoMCP("18")}}); err != nil {
		t.Fatalf("o MCP não pode ser bloqueado: %v", err)
	}
	// rotina de fundo (principal de sistema), pelo mesmo service
	ctxRotina := authctx.With(context.Background(), authctx.Principal{TenantID: id, Nome: "Rotina de teste", Tipo: "sistema", Canal: "agendador", TodasLojas: true,
		Perms: []string{"fiscal.auxiliares.criar"}})
	if _, err := h.app.Fiscal.SalvarIntermediador(ctxRotina, uuid.Nil, notas.IntermediadorInput{Nome: "Da rotina", CNPJ: "11222333000181", IDCadastro: "rotina"}); err != nil {
		t.Fatalf("a rotina não pode ser bloqueada: %v", err)
	}
	if n := observadas(t, h, id); n != "" {
		t.Fatalf("nada é gravado dentro da requisição: %s", n)
	}
	descarregar(t, h)
	if n := observadas(t, h, id); n != "fiscal/http=1 fiscal/job=1 fiscal/mcp=1" {
		t.Fatalf("observações: %q", n)
	}
	// soma no mesmo dia
	intermediadorPor(t, c, 2)
	descarregar(t, h)
	if n := observadas(t, h, id); n != "fiscal/http=2 fiscal/job=1 fiscal/mcp=1" {
		t.Fatalf("observações somadas: %q", n)
	}
}

func TestLiberacaoConsoleDoDono(t *testing.T) {
	h := setupConsole(t)
	ctx := context.Background()
	dono := donoComDuasEtapas(t, h)
	c, _ := h.empresa("Liberacao Console")
	id := empresaDe(t, h, "Liberacao Console")
	descarregar(t, h)
	foraDoPlano(t, h, id)
	intermediadorPor(t, c, 1)
	descarregar(t, h)

	// quem não é dono não vê nem grava
	for _, rota := range []string{"/v1/plataforma/liberacoes", "/v1/plataforma/liberacoes/observacoes"} {
		expect(t, h.anon().do("GET", rota, nil), 401)
		expect(t, c.do("GET", rota, nil), 404)
	}
	pedido := map[string]any{"empresa_id": id, "servico": "fiscal", "motivo": "cortesia combinada com o cliente"}
	expect(t, c.do("POST", "/v1/plataforma/liberacoes", pedido), 404)
	expect(t, c.do("POST", "/v1/plataforma/liberacoes/"+uuid.NewString()+"/retirar", map[string]any{"motivo": "tentando sem ser o dono"}), 404)

	var obs struct {
		Total int
		Itens []struct {
			Empresa, Servico, Canal string
			Contagem                int
		}
	}
	dono.do("GET", "/v1/plataforma/liberacoes/observacoes?empresa="+id.String()+"&servico=fiscal&canal=http", nil).JSON(&obs)
	if obs.Total != 1 || len(obs.Itens) != 1 || obs.Itens[0].Empresa != "Liberacao Console" || obs.Itens[0].Contagem != 1 {
		t.Fatalf("observações: %+v", obs)
	}
	dono.do("GET", "/v1/plataforma/liberacoes/observacoes?empresa="+id.String()+"&canal=mcp", nil).JSON(&obs)
	if obs.Total != 0 {
		t.Fatalf("filtro por canal: %+v", obs)
	}
	expect(t, dono.do("GET", "/v1/plataforma/liberacoes/observacoes?de=ontem", nil), 422)

	for _, ruim := range []map[string]any{
		{"empresa_id": id, "servico": "fiscal", "motivo": "curto"},
		{"empresa_id": id, "servico": "inventado", "motivo": "serviço que não existe no catálogo"},
		{"empresa_id": uuid.NewString(), "servico": "fiscal", "motivo": "empresa que não existe no sistema"},
		{"empresa_id": id, "servico": "fiscal", "motivo": "prazo que já passou faz tempo", "ate": "2001-01-01T00:00:00Z"},
	} {
		expect(t, dono.do("POST", "/v1/plataforma/liberacoes", ruim), 422)
	}
	r := dono.do("POST", "/v1/plataforma/liberacoes", pedido)
	expect(t, r, 201)
	liberacao := r.M()["id"].(string)
	if r.M()["origem"] != "manual" || r.M()["empresa"] != "Liberacao Console" {
		t.Fatalf("liberação: %s", r.Body)
	}
	expect(t, dono.do("POST", "/v1/plataforma/liberacoes", pedido), 409)

	// liberada: o uso deixa de contar, sem esperar o cache vencer
	intermediadorPor(t, c, 2)
	descarregar(t, h)
	if n := observadas(t, h, id); n != "fiscal/http=1" {
		t.Fatalf("liberada não conta: %q", n)
	}
	var lista struct{ Total int }
	dono.do("GET", "/v1/plataforma/liberacoes?empresa="+id.String(), nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("lista: %+v", lista)
	}
	// CON-69A: vencida, deixa de aparecer entre as vigentes e continua no histórico
	relogio := h.app.Liberacao.Agora
	execSys(t, h, `UPDATE plataforma_liberacoes SET ate = now() + interval '1 hour' WHERE empresa_id = '`+id.String()+`' AND revogado_em IS NULL`)
	h.app.Liberacao.Agora = func() time.Time { return relogio().Add(48 * time.Hour) }
	dono.do("GET", "/v1/plataforma/liberacoes?empresa="+id.String(), nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatalf("vencida entre as vigentes: %+v", lista)
	}
	dono.do("GET", "/v1/plataforma/liberacoes?retiradas=true&empresa="+id.String(), nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("vencida no histórico: %+v", lista)
	}
	h.app.Liberacao.Agora = relogio
	execSys(t, h, `UPDATE plataforma_liberacoes SET ate = NULL WHERE empresa_id = '`+id.String()+`' AND revogado_em IS NULL`)
	retirar := "/v1/plataforma/liberacoes/" + liberacao + "/retirar"
	expect(t, dono.do("POST", retirar, map[string]any{"motivo": "curto"}), 422)
	expect(t, dono.do("POST", retirar, map[string]any{"motivo": "fim da cortesia combinada"}), 200)
	expect(t, dono.do("POST", retirar, map[string]any{"motivo": "fim da cortesia combinada"}), 409)
	expect(t, dono.do("POST", "/v1/plataforma/liberacoes/"+uuid.NewString()+"/retirar", map[string]any{"motivo": "liberação que não existe"}), 404)
	dono.do("GET", "/v1/plataforma/liberacoes?empresa="+id.String(), nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatalf("retirada some da lista: %+v", lista)
	}
	dono.do("GET", "/v1/plataforma/liberacoes?retiradas=true&empresa="+id.String(), nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("retirada fica no histórico: %+v", lista)
	}
	intermediadorPor(t, c, 3)
	descarregar(t, h)
	if n := observadas(t, h, id); n != "fiscal/http=2" {
		t.Fatalf("retirada volta a contar: %q", n)
	}

	var auditoria string
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(string_agg(acao || ':' || alvo_nome, ' ' ORDER BY ocorrido_em, id), '') FROM plataforma_auditoria WHERE acao LIKE 'liberacao.%'`).Scan(&auditoria); err != nil {
		t.Fatal(err)
	}
	if auditoria != "liberacao.conceder:Liberacao Console liberacao.retirar:Liberacao Console" {
		t.Fatalf("auditoria: %s", auditoria)
	}
}

// A consulta que falha nunca chega à requisição: a ação segue, e a contagem espera o banco voltar.
func TestLiberacaoFalhaNoBancoNaoMudaARequisicao(t *testing.T) {
	espiao := &contaConsultas{trecho: "app_liberacao_empresa"}
	h := setupTracer(t, 0, espiao, nil)
	ctx := context.Background()
	c, _ := h.empresa("Liberacao Falha")
	id := empresaDe(t, h, "Liberacao Falha")
	descarregar(t, h)
	foraDoPlano(t, h, id)

	restaurar := func() {
		if _, err := h.db.Sys.Exec(ctx, `GRANT EXECUTE ON FUNCTION app_liberacao_empresa() TO nitrous_app`); err != nil {
			t.Error(err)
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `REVOKE EXECUTE ON FUNCTION app_liberacao_empresa() FROM nitrous_app`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restaurar)

	antes := espiao.n.Load()
	intermediadorPor(t, c, 1)
	intermediadorPor(t, c, 2)
	// SAAS-03: a autenticação das gravações lê o estado; a falha fica guardada, sem uma consulta por requisição
	if n := espiao.n.Load() - antes; n > 1 {
		t.Fatalf("as duas requisições consultaram a liberação %d vez(es)", n)
	}
	admin := authctx.With(ctx, authctx.Principal{TenantID: id, Tipo: "usuario"})
	if ok, motivo := h.app.Liberacao.Pode(admin, "fiscal"); !ok || motivo != "indisponivel" {
		t.Fatalf("falha libera: %v %s", ok, motivo)
	}
	if _, err := h.app.Liberacao.Descarregar(ctx); err == nil {
		t.Fatal("a descarga deveria relatar a falha")
	}
	restaurar()
	descarregar(t, h)
	if n := observadas(t, h, id); n != "fiscal/http=2" {
		t.Fatalf("a contagem guardada é gravada depois: %q", n)
	}
	if ok, motivo := h.app.Liberacao.Pode(admin, "fiscal"); ok || motivo != "fora_do_plano" {
		t.Fatalf("depois de voltar: %v %s", ok, motivo)
	}
}

// Quem já era cliente recebe tudo na migration, e por isso nada conta.
func TestLiberacaoMigracaoLiberaQuemJaExiste(t *testing.T) {
	ctx := context.Background()
	banco, provedor := bancoNaVersao(t, "saas02", 2619)
	antigas := []uuid.UUID{uuid.New(), uuid.New()}
	for i, id := range antigas {
		if _, err := banco.ExecContext(ctx, `INSERT INTO tenants (id, nome, situacao, plano) VALUES ($1, $2, 'ativa', 'essencial')`, id, fmt.Sprintf("Antiga %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := provedor.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := banco.QueryRowContext(ctx, `SELECT count(*) FROM plataforma_liberacoes WHERE servico = '*' AND origem = 'manual' AND ate IS NULL AND revogado_em IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(antigas) {
		t.Fatalf("liberações das empresas antigas: %d", n)
	}
}

func TestLiberacaoEmpresaComTudoLiberadoNaoConta(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Liberacao Antiga")
	id := empresaDe(t, h, "Liberacao Antiga")
	descarregar(t, h)
	foraDoPlano(t, h, id)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO plataforma_liberacoes (id, empresa_id, servico, origem, motivo) VALUES ($1, $2, '*', 'manual', 'antiga')`, uuid.New(), id); err != nil {
		t.Fatal(err)
	}
	h.app.Liberacao.Invalidar()
	intermediadorPor(t, c, 1)
	descarregar(t, h)
	if n := observadas(t, h, id); n != "" {
		t.Fatalf("empresa antiga não conta: %q", n)
	}
}

// «Todos os serviços» é o catálogo inteiro, inclusive o que foi arquivado: arquivar não tira de quem já tinha.
func TestLiberacaoServicoArquivadoSegueNoPlanoComTodos(t *testing.T) {
	h := setup(t)
	limpaCatalogo(t, h)
	c, _ := h.empresa("Liberacao Arquivado")
	id := empresaDe(t, h, "Liberacao Arquivado")
	descarregar(t, h)
	execSys(t, h, `UPDATE tenants SET situacao = 'ativa', plano = 'essencial', teste_ate = NULL WHERE nome = 'Liberacao Arquivado'`)
	// só a marca de arquivado: salvar o serviço pelo console substitui o registro inteiro, e o catálogo é compartilhado entre os testes
	execSys(t, h, `UPDATE plataforma_servicos SET ativo = false WHERE codigo IN ('fiscal', 'contabilidade_sped')`)
	h.app.Liberacao.Invalidar()
	intermediadorPor(t, c, 1)
	descarregar(t, h)
	if n := observadas(t, h, id); n != "" {
		t.Fatalf("serviço arquivado continua liberado no plano com todos: %q", n)
	}
	admin := authctx.With(context.Background(), authctx.Principal{TenantID: id, Tipo: "usuario"})
	if ok, motivo := h.app.Liberacao.Pode(admin, "fiscal"); !ok || motivo != "plano" {
		t.Fatalf("liberado pelo plano: %v %s", ok, motivo)
	}
}

func TestIsolamentoLiberacoesDaPropriaEmpresa(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	h.empresa("Liberacao A")
	h.empresa("Liberacao B")
	a, b := empresaDe(t, h, "Liberacao A"), empresaDe(t, h, "Liberacao B")
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_liberacoes (id, empresa_id, servico, origem, motivo) VALUES ($1, $2, 'fiscal', 'manual', 'só da A')`, uuid.New(), a); err != nil {
		t.Fatal(err)
	}
	ler := func(empresa uuid.UUID) string {
		var s string
		if err := h.api.Tx(authctx.With(ctx, authctx.Principal{TenantID: empresa, Tipo: "usuario"}), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT liberacoes::text FROM app_liberacao_empresa()`).Scan(&s)
		}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := ler(a); !strings.Contains(s, "fiscal") {
		t.Fatalf("A lê a própria: %s", s)
	}
	if s := ler(b); s != "[]" {
		t.Fatalf("B não lê a de A: %s", s)
	}
	// o banco recusa apagar observação dentro do prazo, mesmo que a rotina erre
	for _, dia := range []string{"2001-01-01", "2999-01-01"} {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_liberacao_observacoes (empresa_id, servico, canal, dia, contagem, primeiro_em, ultimo_em) VALUES ($1, 'fiscal', 'http', $2::date, 1, now(), now())`, a, dia); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.api.Sys.Exec(ctx, `DELETE FROM plataforma_liberacao_observacoes WHERE empresa_id = $1`, a); err != nil {
		t.Fatal(err)
	}
	var restam []string
	rows, err := h.db.Sys.Query(ctx, `SELECT to_char(dia, 'YYYY-MM-DD') FROM plataforma_liberacao_observacoes WHERE empresa_id = $1`, a)
	if err != nil {
		t.Fatal(err)
	}
	if restam, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(restam, []string{"2999-01-01"}) {
		t.Fatalf("só a vencida sai: %v", restam)
	}
}
