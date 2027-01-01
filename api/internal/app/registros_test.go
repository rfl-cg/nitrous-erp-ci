package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rotuloslog"
)

// REG-03: a consulta única dos registros, na empresa e no console.

const diaReg = "2026-03-10"

// segredos são os textos plantados onde a central nunca lê: nenhum pode aparecer em nenhuma resposta.
var segredosReg = []string{"529.982.247-25", "Fulano Sigiloso", "fulano.sigiloso@nitrous.test", "7777.77"}

func emReg(hora string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", diaReg+" "+hora, br.Fuso)
	if err != nil {
		panic(err)
	}
	return t
}

func execReg(t *testing.T, h *harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

type alteracaoReg struct {
	tenant              uuid.UUID
	entidade, acao, op  string
	quando              time.Time
	loja, ator, entidID *uuid.UUID
}

func gravarAlteracao(t *testing.T, h *harness, a alteracaoReg) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	obj := uuid.Must(uuid.NewV7())
	if a.entidID != nil {
		obj = *a.entidID
	}
	execReg(t, h, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, ator_id, ator_nome, canal, dados, created_at, loja_id, operacao_id)
		VALUES ($1,$2,$3,$4,$5,'usuario',$6,$7,'web',$8,$9,$10,NULLIF($11,''))`,
		id, a.tenant, a.entidade, obj, a.acao, a.ator, segredosReg[1],
		`{"nome":"Fulano Sigiloso","cpf":"529.982.247-25","email":"fulano.sigiloso@nitrous.test","custo":"7777.77"}`, a.quando, a.loja, a.op)
	return id
}

func gravarOutrasFontes(t *testing.T, h *harness, tenant uuid.UUID, quando time.Time) {
	t.Helper()
	execReg(t, h, `INSERT INTO integracoes_eventos (tenant_id, provedor, em, tipo, resultado, resumo, ref) VALUES ($1,'mp',$2,'sync','falhou',$3,$3)`,
		tenant, quando, strings.Join(segredosReg, " "))
	execReg(t, h, `INSERT INTO acesso_log (id, tenant_id, seq, criado_em, ator_tipo, ator_id, usuario_id, canal, evento, dominio, motivo, ip_mascarado, hash_anterior, hash)
		VALUES ($1,$2,$3,$4,'usuario',$5,$5,'api','negado','clientes','sem_permissao','203.0.113.0','\x00','\x01')`,
		uuid.Must(uuid.NewV7()), tenant, seq.Add(1), quando, uuid.Must(uuid.NewV7()))
	// o aviso do banco sem montar a conta inteira (o teste olha só a leitura)
	tx, err := h.db.Sys.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(context.Background(), `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `INSERT INTO banco_api_eventos (id, tenant_id, conexao_id, chave, tipo, resultado, mensagem, created_at) VALUES ($1,$2,$3,$4,'pix','nao_confirmado',$5,$6)`,
		uuid.Must(uuid.NewV7()), tenant, uuid.Must(uuid.NewV7()), uuid.NewString(), strings.Join(segredosReg, " "), quando); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	var loja uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM lojas WHERE tenant_id = $1 ORDER BY created_at, id LIMIT 1`, tenant).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	gravarNota(t, h, tenant, loja, quando)
}

// gravarNota grava uma nota e uma carta de correção recusada, com os segredos onde a central nunca lê.
func gravarNota(t *testing.T, h *harness, tenant, loja uuid.UUID, quando time.Time) {
	t.Helper()
	nota, plantado := uuid.Must(uuid.NewV7()), strings.Join(segredosReg, " ")
	execReg(t, h, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token) VALUES ($1,$2,$3,55,$4,$5)`, nota, tenant, loja, seq.Add(1), uuid.NewString())
	execReg(t, h, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, texto, status, cstat, motivo, protocolo, xml, ator_nome, created_at)
		VALUES ($1,$2,$3,'carta_correcao',$4,'rejeitado',573,$4,$4,$4,$4,$5)`, uuid.Must(uuid.NewV7()), tenant, nota, plantado, quando)
}

func todasDisponiveis(t *testing.T, p paginaReg) {
	t.Helper()
	for _, f := range p.Fontes {
		if !f.Disponivel && f.Fonte != "tecnicos" {
			t.Fatalf("fonte indisponível: %+v", f)
		}
	}
}

type paginaReg struct {
	Items []struct {
		ID, Fonte, Gravidade, Tipo, Area, Acao, Rotulo, Usuario, Agente, Operacao, Resultado string
		Empresa                                                                              string
		EmpresaNome                                                                          string `json:"empresa_nome"`
		Loja                                                                                 string
		Quando                                                                               time.Time
	}
	Total      int
	TotalExato bool `json:"total_exato"`
	Proximo    string
	De, Ate    time.Time
	Fontes     []struct {
		Fonte, Nome, Motivo string
		Disponivel          bool
	}
}

func lerReg(t *testing.T, c *client, caminho string) (paginaReg, string) {
	t.Helper()
	r := c.do("GET", caminho, nil)
	expect(t, r, 200)
	var p paginaReg
	r.JSON(&p)
	return p, string(r.Body)
}

func semSegredos(t *testing.T, onde, corpo string) {
	t.Helper()
	for _, s := range append([]string{`"dados"`, "203.0.113", "sem_permissao"}, segredosReg...) {
		if strings.Contains(corpo, s) {
			t.Errorf("%s: vazou %q em %.400s", onde, s, corpo)
		}
	}
}

const noDia = "?de=" + diaReg + "&ate=" + diaReg

func TestIsolamentoRegistrosEmpresaEMCP(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Registros A")
	b, emailB := h.empresa("Registros B")
	ta, tb := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	gravarAlteracao(t, h, alteracaoReg{tenant: ta, entidade: "pedido", acao: "cancelado", op: "op-da-a", quando: emReg("10:00:00")})
	gravarAlteracao(t, h, alteracaoReg{tenant: tb, entidade: "pedido", acao: "cancelado", op: "op-da-b", quando: emReg("10:00:00")})
	gravarOutrasFontes(t, h, ta, emReg("11:00:00"))
	gravarOutrasFontes(t, h, tb, emReg("11:00:00"))

	p, corpo := lerReg(t, a, "/v1/registros"+noDia)
	if p.Total != 5 || len(p.Items) != 5 || !p.TotalExato {
		t.Fatalf("A deveria ver os 5 dela: %s", corpo)
	}
	todasDisponiveis(t, p)
	semSegredos(t, "empresa", corpo)
	gravidades := map[string]string{}
	for _, i := range p.Items {
		gravidades[i.Fonte] = i.Gravidade
		if i.Empresa != ta.String() || i.Operacao == "op-da-b" {
			t.Fatalf("registro de outra empresa: %+v", i)
		}
	}
	if fmt.Sprint(gravidades) != "map[acessos:aviso alteracoes:info banco:aviso integracoes:erro notas:erro]" {
		t.Fatalf("gravidades: %v", gravidades)
	}
	if f := p.Fontes[len(p.Fontes)-1]; f.Fonte != "tecnicos" || f.Disponivel || !strings.Contains(f.Motivo, "ainda não são armazenados") {
		t.Fatalf("técnicos: %+v", f)
	}
	for _, q := range []string{"&codigo=op-da-b", "&q=op-da-b", "&tipo=tecnicos"} {
		if x, c := lerReg(t, a, "/v1/registros"+noDia+q); x.Total != 0 || len(x.Items) != 0 {
			t.Fatalf("%s: %s", q, c)
		}
	}
	// filtros: área, gravidade, tipo, código e texto (pelo nome em português)
	for q, n := range map[string]int{"&area=vendas": 1, "&area=financeiro": 1, "&area=cadastros": 1, "&area=integracoes": 1, "&area=fiscal": 1, "&gravidade=erro": 2,
		"&gravidade=aviso": 2, "&tipo=integracoes": 3, "&tipo=acessos": 1, "&codigo=op-da-a": 1, "&codigo=pedido.cancelado": 1,
		"&q=" + url.QueryEscape("orçamento"): 1, "&q=CANCEL": 1, "&q=" + url.QueryEscape("carta de correção"): 1, "&q=" + url.QueryEscape("mercado pago"): 1,
		"&q=" + url.QueryEscape("consultou uma lista"): 0, "&q=" + url.QueryEscape("acesso recusado"): 1, "&q=Sigiloso": 0, "&q=7777": 0, "&q=100%25": 0} {
		if x, c := lerReg(t, a, "/v1/registros"+noDia+q); x.Total != n {
			t.Errorf("%s: esperava %d, veio %d %s", q, n, x.Total, c)
		}
	}
	expect(t, a.do("GET", "/v1/registros"+noDia+"&tipo=console", nil), 422)
	expect(t, a.do("GET", "/v1/registros"+noDia+"&area=inexistente", nil), 422)
	expect(t, a.do("GET", "/v1/registros"+noDia+"&cursor=xxx", nil), 422)

	// MCP: nenhum escopo leva config.seguranca (SEG-17), então chave e OAuth são recusados, como na trilha de acesso
	chave := h.sessaoMCP(t, a)
	oauth, err := mcpSession(t, h, oauthAccess(t, b, oauthPedido(t, b))["access_token"].(string)) // mcp-sessao:ok token de OAuth, não chave de API
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oauth.Close() })
	for _, s := range []*mcp.ClientSession{chave, oauth} {
		if _, err := chamarMCP(s, "listar_registros", map[string]any{"de": diaReg, "ate": diaReg}); err == nil {
			t.Error("agente sem config.seguranca não deveria ler os registros")
		}
	}
	// com a permissão, a ferramenta (o mesmo caminho do assistente) responde só a empresa de quem pede
	_, defs := mcpserver.Build(h.app.MCPDeps)
	rodou := false
	for _, d := range defs {
		if d.Tool.Name != "listar_registros" {
			continue
		}
		rodou = true
		p := authctx.Principal{TenantID: tb, UserID: uuid.New(), Tipo: "usuario", Canal: "mcp", Perms: []string{"config.seguranca"}, TodasLojas: true}
		res, err := d.Run(authctx.With(context.Background(), p), json.RawMessage(`{"de":"`+diaReg+`","ate":"`+diaReg+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		bruto, _ := json.Marshal(res)
		semSegredos(t, "mcp", string(bruto))
		if strings.Contains(string(bruto), "op-da-a") || strings.Contains(string(bruto), ta.String()) || !strings.Contains(string(bruto), "op-da-b") {
			t.Fatalf("mcp de B: %s", bruto)
		}
	}
	if !rodou {
		t.Fatal("ferramenta listar_registros ausente")
	}
}

func TestRegistrosEmpresaPermissaoELojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Registros Lojas")
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	a, b := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)
	for op, loja := range map[string]*uuid.UUID{"loja-a": &a, "loja-b": &b, "sem-loja": nil} {
		gravarAlteracao(t, h, alteracaoReg{tenant: tenant, entidade: "produto", acao: "atualizado", op: op, quando: emReg("09:00:00"), loja: loja})
	}
	auditor := usuarioComLojas(t, h, x.admin, "Auditor A", []string{"config.seguranca"}, []string{x.lojaA})
	p, corpo := lerReg(t, auditor, "/v1/registros"+noDia+"&codigo=produto.atualizado")
	var ops []string
	for _, i := range p.Items {
		ops = append(ops, i.Operacao)
	}
	if p.Total != 2 || strings.Contains(strings.Join(ops, " "), "loja-b") {
		t.Fatalf("só a própria loja e o sem loja: %s", corpo)
	}
	semSegredos(t, "auditor", corpo)
	if todos, c := lerReg(t, x.admin, "/v1/registros"+noDia+"&codigo=produto.atualizado"); todos.Total != 3 {
		t.Fatalf("o administrador vê as três: %s", c)
	}
	gravarNota(t, h, tenant, a, emReg("09:30:00"))
	gravarNota(t, h, tenant, b, emReg("09:31:00"))
	if x, c := lerReg(t, auditor, "/v1/registros"+noDia+"&codigo=nota.carta_correcao"); x.Total != 1 || x.Items[0].Loja != a.String() {
		t.Fatalf("a nota segue a loja da própria nota: %s", c)
	}
	if todos, c := lerReg(t, x.admin, "/v1/registros"+noDia+"&codigo=nota.carta_correcao"); todos.Total != 2 {
		t.Fatalf("o administrador vê as duas notas: %s", c)
	}
	sem := usuarioComLojas(t, h, x.admin, "Sem Auditoria", []string{"vendas.vendas.ver"}, []string{x.lojaA})
	expect(t, sem.do("GET", "/v1/registros"+noDia, nil), 403)
	expect(t, h.anon().do("GET", "/v1/registros", nil), 401)
}

func TestRegistrosPeriodoCursorEPaginas(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Registros Periodo")
	tenant := tenantDe(t, h, email)

	for _, q := range []string{"?de=2025-01-01&ate=2026-02-04", "?de=2026-03-11&ate=2026-03-09", "?de=ontem", "?de=2026-02-01&ate=2026-03-04"} {
		expect(t, a.do("GET", "/v1/registros"+q, nil), 422)
	}
	expect(t, a.do("GET", "/v1/registros"+noDia+"&page=51&per_page=100", nil), 422)
	expect(t, a.do("GET", "/v1/registros"+noDia+"&per_page=101", nil), 422)
	// mês expurgado (ou sem nada): vazio, não erro
	if p, c := lerReg(t, a, "/v1/registros?de=2025-01-01&ate=2025-01-31"); p.Total != 0 || len(p.Items) != 0 || p.Proximo != "" {
		t.Fatal(c)
	}
	// virada do dia em Brasília
	gravarAlteracao(t, h, alteracaoReg{tenant: tenant, entidade: "cliente", acao: "criado", op: "ultimo-segundo", quando: emReg("23:59:59")})
	gravarAlteracao(t, h, alteracaoReg{tenant: tenant, entidade: "cliente", acao: "criado", op: "meia-noite", quando: emReg("23:59:59").Add(time.Second)})
	if p, c := lerReg(t, a, "/v1/registros"+noDia+"&codigo=cliente.criado"); p.Total != 1 || p.Items[0].Operacao != "ultimo-segundo" {
		t.Fatal(c)
	}
	// o mesmo instante em cinco fontes: o cursor de um em um não repete nem pula
	empate := time.Date(2026, 2, 10, 12, 0, 0, 0, br.Fuso)
	gravarAlteracao(t, h, alteracaoReg{tenant: tenant, entidade: "cliente", acao: "criado", op: "empate", quando: empate})
	gravarOutrasFontes(t, h, tenant, empate)
	um := "/v1/registros?de=2026-02-10&ate=2026-02-10&per_page=1"
	fontes := map[string]bool{}
	for x, _ := lerReg(t, a, um); ; {
		for _, i := range x.Items {
			if fontes[i.Fonte] {
				t.Fatalf("repetido no empate: %s", i.Fonte)
			}
			fontes[i.Fonte] = true
		}
		if x.Proximo == "" || len(fontes) > 5 {
			break
		}
		x, _ = lerReg(t, a, um+"&cursor="+x.Proximo)
	}
	if len(fontes) != 5 {
		t.Fatalf("empate entre fontes: %v", fontes)
	}
	// o padrão são as últimas 24 horas
	execReg(t, h, `INSERT INTO audit_log (id, tenant_id, entidade, acao, ator_tipo, canal, created_at, operacao_id) VALUES
		($1,$2,'cheque','criado','sistema','api', now() - interval '1 hour', 'recente'), ($3,$2,'cheque','criado','sistema','api', now() - interval '25 hours', 'antigo')`,
		uuid.Must(uuid.NewV7()), tenant, uuid.Must(uuid.NewV7()))
	if p, c := lerReg(t, a, "/v1/registros?codigo=cheque.criado"); p.Total != 1 || p.Items[0].Agente != "Sistema" {
		t.Fatal(c)
	}

	// 31 dias, milhares de linhas, muitas no mesmo instante: nem repete nem pula
	execReg(t, h, `INSERT INTO audit_log (id, tenant_id, entidade, acao, ator_tipo, canal, created_at)
		SELECT gen_random_uuid(), $1, 'lancamento', 'criado', 'sistema', 'api', timestamptz '2026-01-01 03:00:00+00' + ((n / 700) * interval '3 days') FROM generate_series(0, 5999) n`, tenant)
	const periodo = "/v1/registros?de=2026-01-01&ate=2026-01-31&per_page=100"
	vistos := map[string]bool{}
	juntar := func(p paginaReg) {
		for _, i := range p.Items {
			if vistos[i.ID] {
				t.Fatalf("repetido: %s", i.ID)
			}
			vistos[i.ID] = true
		}
	}
	for page := 1; page <= 3; page++ {
		p, _ := lerReg(t, a, fmt.Sprintf("%s&page=%d", periodo, page))
		if p.Total != 5001 || p.TotalExato || len(p.Items) != 100 {
			t.Fatalf("total com teto: %d %v %d", p.Total, p.TotalExato, len(p.Items))
		}
		juntar(p)
	}
	p, _ := lerReg(t, a, periodo+"&page=3")
	for paginas := 0; p.Proximo != ""; paginas++ {
		if paginas > 70 {
			t.Fatal("o cursor não termina")
		}
		p, _ = lerReg(t, a, periodo+"&cursor="+p.Proximo)
		juntar(p)
	}
	if len(vistos) != 6000 {
		t.Fatalf("esperava 6000 registros percorridos, veio %d", len(vistos))
	}
}

func TestRegistrosConsole(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	execReg(t, h, `TRUNCATE acesso_log`) // a trilha não tem FK: linhas de outros testes sobrevivem ao TRUNCATE das empresas
	a, emailA := h.empresa("Registros Console A")
	_, emailB := h.empresa("Registros Console B")
	ta, tb := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	ator := uuid.Must(uuid.NewV7())
	gravarAlteracao(t, h, alteracaoReg{tenant: ta, entidade: "pedido", acao: "cancelado", op: "op-console", quando: emReg("10:00:00"), ator: &ator})
	gravarAlteracao(t, h, alteracaoReg{tenant: tb, entidade: "nota_fiscal", acao: "consulta_falhou", op: "op-b", quando: emReg("12:00:00")})
	gravarOutrasFontes(t, h, ta, emReg("11:00:00"))
	execReg(t, h, `INSERT INTO plataforma_auditoria (id, ocorrido_em, ator_id, ator_email, acao, alvo_tipo, empresa_id, alvo_nome, motivo, dados, ip, operacao_id)
		VALUES ($1,$2,$3,'dono@nitrous.test','empresa.suspender','empresa',$4,$5,$6,'{"x":"7777.77"}','203.0.113.9','op-console')`,
		uuid.Must(uuid.NewV7()), emReg("10:00:02"), uuid.Must(uuid.NewV7()), ta, segredosReg[1], strings.Join(segredosReg, " "))
	// evento publicado pela mesma operação, entregue a um consumidor, que grava com o código da entrega
	evento := uuid.Must(uuid.NewV7())
	execReg(t, h, `INSERT INTO eventos (id, tenant_id, tipo, agregado, agregado_id, ator_tipo, ator_nome, canal, carga, ocorrido_em, distribuido_em, operacao_id)
		VALUES ($1,$2,'venda.cancelada','pedido',$3,'usuario',$4,'web',$5,$6,$6,'op-console')`,
		evento, ta, uuid.Must(uuid.NewV7()), segredosReg[1], `{"cpf":"529.982.247-25"}`, emReg("10:00:01"))
	execReg(t, h, `INSERT INTO evento_entregas (tenant_id, evento_id, consumidor, seq, agregado, agregado_id, estado, tentativas, entregue_em, operacao_id)
		SELECT tenant_id, id, 'avisos', seq, agregado, agregado_id, 'entregue', 1, $2, 'op-entrega' FROM eventos WHERE id = $1`, evento, emReg("10:00:05"))
	gravarAlteracao(t, h, alteracaoReg{tenant: ta, entidade: "lancamento", acao: "criado", op: "op-entrega", quando: emReg("10:00:04")})

	// só o dono; os demais nem sabem que existe
	rotas := []string{"/v1/plataforma/registros", "/v1/plataforma/registros/resumo", "/v1/plataforma/registros/operacao/op-console", "/v1/plataforma/registros/exportar"}
	for _, rota := range rotas {
		expect(t, h.anon().do("GET", rota, nil), 401)
		expect(t, a.do("GET", rota, nil), 404)
	}

	filtro := noDia + "&empresa=" + ta.String()
	p, corpo := lerReg(t, dono, "/v1/plataforma/registros"+filtro)
	semSegredos(t, "console", corpo)
	todasDisponiveis(t, p)
	if p.Total != 7 || strings.Contains(corpo, ator.String()) || !strings.Contains(corpo, "Usuário "+ator.String()[32:]) || !strings.Contains(corpo, "Registros Console A") {
		t.Fatalf("console da empresa A: %s", corpo)
	}
	if x, c := lerReg(t, dono, "/v1/plataforma/registros"+noDia); x.Total != 8 {
		t.Fatalf("todas as empresas: %s", c)
	}
	if x, c := lerReg(t, dono, "/v1/plataforma/registros"+filtro+"&tipo=console"); x.Total != 1 || x.Items[0].Acao != "empresa.suspender" || x.Items[0].Rotulo != "Empresa suspensa" {
		t.Fatalf("ações do console: %s", c)
	}
	if x, c := lerReg(t, dono, "/v1/plataforma/registros"+filtro+"&q="+url.QueryEscape("empresa suspensa")); x.Total != 1 {
		t.Fatalf("busca pelo nome da ação: %s", c)
	}

	r := dono.do("GET", "/v1/plataforma/registros/resumo"+noDia, nil)
	expect(t, r, 200)
	var res struct {
		Intervalo                   string
		Total, Erros, Avisos, Areas int
		Pontos                      []struct {
			Inicio            time.Time
			Info, Aviso, Erro int
		}
		ErrosPorArea []struct {
			Area  string
			Total int
		} `json:"erros_por_area"`
	}
	r.JSON(&res)
	semSegredos(t, "resumo", string(r.Body))
	if res.Intervalo != "hora" || res.Total != 8 || res.Erros != 3 || res.Avisos != 2 || len(res.Pontos) != 24 || res.Pontos[10].Info != 3 || res.Pontos[12].Erro != 1 || len(res.ErrosPorArea) != 2 {
		t.Fatalf("resumo: %s", r.Body)
	}
	r = dono.do("GET", "/v1/plataforma/registros/resumo?de=2026-03-01&ate=2026-03-31", nil)
	expect(t, r, 200)
	r.JSON(&res)
	if res.Intervalo != "dia" || len(res.Pontos) != 31 || res.Pontos[9].Erro != 3 {
		t.Fatalf("resumo por dia: %s", r.Body)
	}

	r = dono.do("GET", "/v1/plataforma/registros/operacao/op-console", nil)
	expect(t, r, 200)
	semSegredos(t, "caminho", string(r.Body))
	var cam struct {
		Passos []struct {
			Fonte, Acao, Operacao string
			Origem                string `json:"operacao_origem"`
			Deslocamento          int    `json:"deslocamento_ms"`
		}
		Cortado bool
	}
	r.JSON(&cam)
	var passos []string
	for _, x := range cam.Passos {
		passos = append(passos, fmt.Sprintf("%s %s %d %s", x.Fonte, x.Acao, x.Deslocamento, x.Origem))
	}
	esperado := []string{"alteracoes pedido.cancelado 0 ", "eventos venda.cancelada 1000 ", "console empresa.suspender 2000 ",
		"alteracoes lancamento.criado 4000 op-console", "entregas entrega.avisos 5000 op-console"}
	if strings.Join(passos, "|") != strings.Join(esperado, "|") || cam.Cortado {
		t.Fatalf("caminho:\n%s", strings.Join(passos, "\n"))
	}
	expect(t, dono.do("GET", "/v1/plataforma/registros/operacao/nao-existe", nil), 404)

	// aberto pelo código da entrega: a entrega, o evento e a operação que o publicou
	caminho := func(q string) []string {
		t.Helper()
		r := dono.do("GET", "/v1/plataforma/registros/operacao/"+q, nil)
		expect(t, r, 200)
		cam.Passos, cam.Cortado = nil, false
		r.JSON(&cam)
		var out []string
		for _, x := range cam.Passos {
			out = append(out, fmt.Sprintf("%s %s %d %s", x.Fonte, x.Acao, x.Deslocamento, x.Origem))
		}
		return out
	}
	if x := caminho("op-entrega"); strings.Join(x, "|") != strings.Join(esperado, "|") {
		t.Fatalf("caminho pela entrega:\n%s", strings.Join(x, "\n"))
	}
	// duas empresas com o mesmo código: o filtro separa
	gravarAlteracao(t, h, alteracaoReg{tenant: tb, entidade: "cliente", acao: "criado", op: "op-console", quando: emReg("09:00:00")})
	if x := caminho("op-console?empresa=" + ta.String()); strings.Join(x, "|") != strings.Join(esperado, "|") {
		t.Fatalf("caminho de A:\n%s", strings.Join(x, "\n"))
	}
	if x := caminho("op-console?empresa=" + tb.String()); len(x) != 1 || x[0] != "alteracoes cliente.criado 0 " {
		t.Fatalf("caminho de B: %v", x)
	}
	// caminho longo: do primeiro passo em diante
	execReg(t, h, `INSERT INTO audit_log (id, tenant_id, entidade, acao, ator_tipo, canal, created_at, operacao_id)
		SELECT gen_random_uuid(), $1, 'lancamento', 'criado', 'sistema', 'api', $2::timestamptz + n * interval '1 second', 'op-longa' FROM generate_series(0, 249) n`, tb, emReg("13:00:00"))
	if x := caminho("op-longa"); len(x) != 200 || !cam.Cortado || cam.Passos[0].Deslocamento != 0 || cam.Passos[199].Deslocamento != 199000 {
		t.Fatalf("caminho longo: %d %v", len(x), cam.Cortado)
	}

	// o arquivo do dia inteiro, de todas as fontes e empresas, sem segredos e sem fórmula
	execReg(t, h, `UPDATE tenants SET nome = '=1+1 Registros' WHERE id = $1`, tb)
	r = dono.do("GET", "/v1/plataforma/registros/exportar"+noDia, nil)
	expect(t, r, 200)
	semSegredos(t, "csv", string(r.Body))
	csv := string(r.Body)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/csv") || r.Header.Get("X-Registros-Cortado") != "false" || !strings.Contains(csv, "Registros Console A") ||
		!strings.Contains(csv, "Empresa suspensa") || !strings.Contains(csv, "Carta de correção") {
		t.Fatalf("csv: %v %s", r.Header, csv)
	}
	if !strings.Contains(csv, "'=1+1 Registros") || strings.Contains(csv, ";=1+1") || strings.Contains(csv, ",=1+1") {
		t.Fatalf("fórmula no csv: %s", csv)
	}
	expect(t, dono.do("GET", "/v1/plataforma/registros/exportar"+filtro+"&q=pedido", nil), 200)
	var dados string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT dados::text FROM plataforma_auditoria WHERE acao = 'registros.exportar' AND empresa_id = $1`, ta).Scan(&dados); err != nil || strings.Contains(dados, "pedido") {
		t.Fatalf("a exportação precisa ser registrada, sem o texto buscado: %v %s", err, dados)
	}
	// a leitura é registrada, com a empresa filtrada e a operação aberta
	for onde, sql := range map[string]string{
		"leitura":  `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'console.ler' AND alvo_nome = 'registros' AND empresa_id IS NULL`,
		"empresa":  `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'console.ler' AND alvo_nome = 'registros' AND empresa_id IS NOT NULL`,
		"operacao": `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'console.ler' AND alvo_nome = 'registros' AND dados->>'operacao' = 'op-entrega'`,
	} {
		var n int
		if err := h.db.Sys.QueryRow(context.Background(), sql).Scan(&n); err != nil || n == 0 {
			t.Fatalf("%s sem registro: %d %v", onde, n, err)
		}
	}
	if _, err := h.db.Sys.Exec(context.Background(), `SELECT * FROM app_console_registros_contar('alteracoes', '{}'::jsonb, '', 10)`); err == nil {
		t.Fatal("contagem sem período deveria ser recusada dentro da função")
	}

	// o papel da aplicação não executa as funções do dono, e o nitrous_sys não lê as tabelas de negócio pelas da empresa
	for _, fn := range []string{"app_console_registros_listar(text, jsonb, integer)", "app_console_registros_contar(text, jsonb, text, integer)"} {
		var app bool
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT has_function_privilege('nitrous_app', $1, 'EXECUTE')`, fn).Scan(&app); err != nil || app {
			t.Fatalf("%s aberta ao nitrous_app (%v)", fn, err)
		}
	}
	var sys bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT has_function_privilege('nitrous_sys', 'app_registros_listar(text, jsonb, integer)', 'EXECUTE')`).Scan(&sys); err != nil || sys {
		t.Fatalf("app_registros_listar aberta ao nitrous_sys (%v)", err)
	}
}

// Uma fonte que falha ou estoura o tempo aparece marcada; as outras respondem, sem 500.
func TestRegistrosFonteIndisponivel(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Registros Falha")
	gravarAlteracao(t, h, alteracaoReg{tenant: tenantDe(t, h, email), entidade: "pedido", acao: "criado", quando: emReg("10:00:00")})
	trava, err := h.db.Sys.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = trava.Rollback(context.Background()) }()
	if _, err := trava.Exec(context.Background(), `LOCK TABLE banco_api_eventos IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	gravarAlteracao(t, h, alteracaoReg{tenant: tenantDe(t, h, email), entidade: "pedido", acao: "cancelado", quando: emReg("11:00:00")})
	p, corpo := lerReg(t, a, "/v1/registros"+noDia+"&per_page=1")
	if len(p.Items) != 1 || p.TotalExato || p.Proximo != "" {
		t.Fatalf("com fonte faltando não há total exato nem cursor: %s", corpo)
	}
	for _, f := range p.Fontes {
		if f.Fonte == "banco" && (f.Disponivel || !strings.Contains(f.Motivo, "demorou") || f.Nome != "Avisos do banco") {
			t.Fatalf("fonte travada: %+v", f)
		}
		if f.Fonte == "alteracoes" && !f.Disponivel {
			t.Fatalf("as outras respondem: %+v", f)
		}
	}
}

// CON-70B: o arquivo do console diz o nome da fonte que não respondeu, e o resumo traz as áreas do filtro.
func TestRegistrosNomesDeFonteEDeArea(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	var res struct {
		Areas []struct{ Area, Nome string } `json:"areas_filtro"`
	}
	dono.do("GET", "/v1/plataforma/registros/resumo"+noDia, nil).JSON(&res)
	if len(res.Areas) < 10 || res.Areas[len(res.Areas)-1].Area != "outros" || !slices.ContainsFunc(res.Areas, func(a struct{ Area, Nome string }) bool { return a.Area == "vendas" && a.Nome == "Vendas e entregas" }) {
		t.Fatalf("áreas do filtro: %+v", res.Areas)
	}
	trava, err := h.db.Sys.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = trava.Rollback(context.Background()) }()
	if _, err := trava.Exec(context.Background(), `LOCK TABLE banco_api_eventos IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	r := dono.do("GET", "/v1/plataforma/registros/exportar"+noDia, nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "a fonte «Avisos do banco» não respondeu") {
		t.Fatalf("arquivo: %s", r.Body)
	}
}

// Todo consumidor de evento ligado no sistema tem nome em português na central.
func TestRegistrosNomeDeCadaConsumidor(t *testing.T) {
	h := setup(t)
	nomes := h.app.Eventos.Nomes()
	if len(nomes) < 5 {
		t.Fatalf("consumidores: %v", nomes)
	}
	for _, n := range nomes {
		if rotuloslog.Consumidores[n] == "" {
			t.Errorf("consumidor %q sem nome: acrescente em platform/rotuloslog.Consumidores", n)
		}
	}
}
