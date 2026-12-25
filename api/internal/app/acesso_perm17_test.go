package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/config"
)

// PERM-17 (docs/modulos/permissoes-v2.md §13): classes de campo sensível. Em compat nada muda; em sombra só se compara; em ativo a API, o
// MCP, as planilhas e os relatórios entregam o dado mascarado ou não entregam, e salvar não apaga o que não se vê.

// Os marcadores do cliente: valores que não se confundem com nada do resto da base.
const (
	cpf17      = "529.982.247-25"
	celular17  = "(71) 98888-1234"
	email17    = "zzmarca@campos.nitrous.test"
	rua17      = "Rua ZZMarcaLogradouro"
	rg17       = "ZZRG17171"
	custo17    = "7319.43"
	limite17   = "8642.17"
	contato17  = "(71) 97777-4321"
	docFunc17  = "111.444.777-35"
	mailFunc17 = "zzfunc@campos.nitrous.test"
)

// marcas17 são as formas em que cada marcador pode vazar (JSON, CSV e XLSX).
var marcas17 = []string{cpf17, "52998224725", "98888-1234", "988881234", email17, "ZZMarcaLogradouro", rg17, custo17, "7319,43", "7.319,43",
	limite17, "8642,17", "8.642,17", "97777-4321", "977774321", docFunc17, "11144477735", mailFunc17}

type cenario17 struct {
	x                          p22
	cliente, item, funcionario string
}

func montar17(t *testing.T, nome string) cenario17 {
	t.Helper()
	// o proxy confiável deixa a varredura do MCP variar o IP do cliente e passar do teto fixo de chamadas por minuto
	h := setupCfg(t, func(c *config.Config) { c.TrustedProxies = "127.0.0.1/32" })
	admin, email := h.empresa(nome)
	x := p22{h: h, admin: admin, tenant: tenantDe(t, h, email)}
	r := x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Protegido", "documento": cpf17, "rg": rg17, "data_nascimento": "1990-03-14",
		"celular": celular17, "email": email17, "limite_credito": limite17,
		"enderecos": []map[string]any{{"cep": "40000-000", "logradouro": rua17, "numero": "77", "cidade": "Salvador", "uf": "BA"}},
		"contatos":  []map[string]any{{"nome": "Recado", "valor": contato17}}})
	expect(t, r, 201)
	s := cenario17{x: x, cliente: r.M()["id"].(string)}
	b := carregarBase(t, x.admin)
	r = x.admin.do("POST", "/v1/produtos", produto(b, "Produto Custo Marcado", map[string]any{"custo": custo17}))
	expect(t, r, 201)
	s.item = r.M()["id"].(string)
	r = x.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Funcionaria Protegida", "cpf": docFunc17, "email": mailFunc17, "lojas": []string{b.loja}, "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	s.funcionario = r.M()["id"].(string)
	return s
}

func campos17(c *client, tipo, id string, modos map[string]string) resp {
	l := []map[string]any{}
	for classe, modo := range modos {
		l = append(l, map[string]any{"classe": classe, "modo": modo})
	}
	corpo := map[string]any{"sujeito_tipo": tipo, "campos": l}
	if id != "" {
		corpo["sujeito_id"] = id
	}
	return c.do("PUT", "/v1/acesso/campos", corpo)
}

const tudoAtivo17 = `{"*":"ativo"}`

func TestAcessoPERM17ModosRevelarEGravacao(t *testing.T) {
	s := montar17(t, "Perm17 Modos")
	x := s.x
	c, uid := x.pessoa(t, "Atendente", []string{"cadastros.clientes.ver", "cadastros.clientes.editar", "cadastros.clientes.exportar", "itens.produtos.ver", "itens.produtos.editar", "relatorios.custos.ver", "config.chaves_api"})
	rota := "/v1/clientes/" + s.cliente
	ver := func() map[string]any {
		t.Helper()
		r := c.do("GET", rota, nil)
		expect(t, r, 200)
		return r.M()
	}
	tudo := func(quando string) {
		t.Helper()
		m := ver()
		if m["documento_formatado"] != cpf17 || m["celular"] != celular17 || m["email"] != email17 || m["campos_ocultos"] != nil {
			t.Fatalf("%s: deveria ver tudo como antes: %v", quando, m)
		}
	}
	expect(t, campos17(x.admin, "empresa", "", map[string]string{"pessoal": "revelar", "contato": "mascarar", "credito": "ocultar", "custo": "ocultar"}), 200)

	tudo("compat")
	chave := [2]string{"clientes", acesso.MotivoSombraMaisRestrita}
	antes := acesso.DivergenciasSombraTotal()[chave]
	x.modo(t, `{"*":"sombra"}`)
	tudo("sombra")
	if acesso.DivergenciasSombraTotal()[chave] <= antes {
		t.Fatal("a sombra deveria registrar a divergência")
	}

	x.modo(t, tudoAtivo17)
	m := ver()
	if m["documento_formatado"] != "•••.982.247-••" || m["celular"] != "(71) •••••-1234" || m["email"] != "z•••@campos.nitrous.test" {
		t.Fatalf("mascarado: %v", m)
	}
	if m["limite_credito"] != nil {
		t.Fatalf("crédito oculto: %v", m["limite_credito"])
	}
	if o, _ := m["campos_ocultos"].([]any); !slices.Contains(o, any("credito")) {
		t.Fatalf("campos_ocultos: %v", m["campos_ocultos"])
	}
	if rv, _ := m["campos_revelaveis"].([]any); !slices.Contains(rv, any("pessoal")) || slices.Contains(rv, any("contato")) {
		t.Fatalf("campos_revelaveis: %v", m["campos_revelaveis"])
	}
	// MCP: o mesmo service e o mesmo moldador
	got, err := chamarMCP(x.h.sessaoMCP(t, c), "ver_cliente", map[string]any{"id": s.cliente})
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := got.(map[string]any); g["documento_formatado"] != "•••.982.247-••" || g["celular"] != "(71) •••••-1234" {
		t.Fatalf("mcp: %v", got)
	}

	// custo oculto: some do cadastro do item mesmo para quem tem «ver custo» e edita o item
	r := c.do("GET", "/v1/produtos/"+s.item, nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), custo17) {
		t.Fatalf("o custo vazou: %s", r.Body)
	}

	// busca por documento ou telefone não revela quem é
	for _, q := range []string{"52998224725", "988881234", "zzmarca"} {
		r := c.do("GET", "/v1/clientes?q="+q, nil)
		expect(t, r, 200)
		if strings.Contains(string(r.Body), s.cliente) {
			t.Fatalf("a busca por %q não pode achar pelo dado protegido: %s", q, r.Body)
		}
	}
	expect(t, c.do("GET", "/v1/clientes?telefone=988881234", nil), 422)
	if r := c.do("GET", "/v1/clientes?q=Protegido", nil); !strings.Contains(string(r.Body), s.cliente) {
		t.Fatalf("a busca pelo nome continua: %s", r.Body)
	}

	// salvar o que a tela recebeu não grava a máscara nem apaga o oculto
	// o que a tela devolve ao salvar: só os campos da entrada, como vieram (mascarados ou sem o oculto)
	entrada := func() map[string]any {
		m := ver()
		out := map[string]any{}
		for _, k := range []string{"tipo_pessoa", "ativo", "nome", "documento", "rg", "data_nascimento", "celular", "email", "limite_credito", "enderecos", "contatos"} {
			if v, ok := m[k]; ok {
				out[k] = v
			}
		}
		return out
	}
	corpo := entrada()
	corpo["nome"] = "Cliente Protegido Editado"
	expect(t, c.do("PUT", rota, corpo), 200)
	var dono map[string]any
	x.admin.do("GET", rota, nil).JSON(&dono)
	x.modo(t, `{}`)
	x.admin.do("GET", rota, nil).JSON(&dono)
	if dono["documento_formatado"] != cpf17 || dono["celular"] != celular17 || dono["email"] != email17 || dono["limite_credito"] != limite17 || dono["rg"] != rg17 || dono["nome"] != "Cliente Protegido Editado" {
		t.Fatalf("salvar mudou o que a pessoa não via: %v", dono)
	}
	if e := dono["enderecos"].([]any)[0].(map[string]any); e["logradouro"] != rua17 {
		t.Fatalf("o endereço foi trocado: %v", e)
	}
	if ct := dono["contatos"].([]any)[0].(map[string]any); ct["valor"] != contato17 {
		t.Fatalf("o contato foi trocado: %v", ct)
	}
	x.modo(t, tudoAtivo17)
	// uma máscara num contato novo é recusada
	corpo = entrada()
	corpo["contatos"] = append(corpo["contatos"].([]any), map[string]any{"nome": "Novo", "valor": "(71) •••••-0000"})
	expect(t, c.do("PUT", rota, corpo), 422)

	// revelar: só o modo «revelar», só a pessoa logada, sempre com registro
	revelar := func(cl *client, campo string) resp {
		return cl.do("POST", "/v1/acesso/revelar", map[string]any{"recurso": "cliente", "id": s.cliente, "campo": campo})
	}
	registros := func() int {
		return contar8(t, x.h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade_id = $2 AND acao = 'campo_revelado'`, x.tenant, s.cliente)
	}
	r = revelar(c, "documento")
	expect(t, r, 200)
	if r.M()["valor"] != "52998224725" || registros() != 1 {
		t.Fatalf("revelar: %s (%d registros)", r.Body, registros())
	}
	expect(t, revelar(c, "celular"), 403)        // contato está «mascarar»
	expect(t, revelar(c, "limite_credito"), 403) // crédito está «ocultar»
	expect(t, revelar(c, "nome"), 422)
	k := x.h.anon()
	k.token, _ = x.h.chaveMCP(t, x.admin, "Chave 17")
	expect(t, revelar(k, "documento"), 401) // a chave de API só vale no MCP, onde não há ferramenta de revelar
	if registros() != 1 {
		t.Fatal("recusa não registra acesso")
	}
	// o histórico não conta o valor protegido
	r = c.do("GET", rota+"/eventos", nil)
	expect(t, r, 200)
	semMarcas17(t, "eventos", r.Body)

	// ajuste da pessoa vale mais que a empresa; grupo de restrição só fecha
	expect(t, campos17(x.admin, "usuario", uid, map[string]string{"pessoal": "ver"}), 200)
	if m := ver(); m["documento_formatado"] != cpf17 {
		t.Fatalf("a linha da pessoa abre o CPF: %v", m["documento_formatado"])
	}
	restricao := x.grupo(t, "Sem dados pessoais", "restricao", nil, []string{"vendas.vendas.excluir"})
	expect(t, x.atribuir(t, x.admin, uid, restricao), 200)
	expect(t, campos17(x.admin, "grupo", restricao, map[string]string{"pessoal": "ocultar"}), 200)
	if m := ver(); m["documento_formatado"] != "" {
		t.Fatalf("a restrição fecha por cima da pessoa: %v", m["documento_formatado"])
	}

	// planilha: a coluna oculta sai do arquivo
	r = c.do("GET", "/v1/clientes/exportar?formato=csv", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "CPF/CNPJ") {
		t.Fatalf("a coluna oculta deveria sair: %s", r.Body)
	}
	semMarcas17(t, "exportar", r.Body)
}

// textoResposta devolve o corpo como texto; de um XLSX, o conteúdo de dentro do zip.
func textoResposta(corpo []byte) string {
	texto := string(corpo)
	if z, err := zip.NewReader(bytes.NewReader(corpo), int64(len(corpo))); err == nil { // XLSX: olha dentro
		var b strings.Builder
		for _, f := range z.File {
			rd, err := f.Open()
			if err != nil {
				continue
			}
			p, _ := io.ReadAll(rd)
			rd.Close()
			b.Write(p)
		}
		texto = b.String()
	}
	return texto
}

func semMarcas17(t *testing.T, onde string, corpo []byte) {
	t.Helper()
	texto := textoResposta(corpo)
	for _, m := range marcas17 {
		if strings.Contains(texto, m) {
			i := strings.Index(texto, m)
			t.Errorf("%s vazou %q: …%.200s", onde, m, texto[max(0, i-80):])
		}
	}
}

// Poder: ninguém muda os próprios campos nem abre o que não vê; modos inválidos para a classe são recusados.
func TestAcessoPERM17Poder(t *testing.T) {
	s := montar17(t, "Perm17 Poder")
	x := s.x
	gestor, gestorID := x.pessoa(t, "Gestor", []string{"config.grupos", "config.usuarios", "cadastros.clientes.ver"})
	_, outroID := x.pessoa(t, "Outro", []string{"cadastros.clientes.ver"})
	expect(t, campos17(x.admin, "empresa", "", map[string]string{"custo": "mascarar"}), 422)
	expect(t, campos17(x.admin, "empresa", "", map[string]string{"nada": "ver"}), 422)
	expect(t, x.admin.do("PUT", "/v1/acesso/campos", map[string]any{"sujeito_tipo": "loja", "campos": []any{}}), 422)
	expect(t, campos17(x.admin, "usuario", gestorID, map[string]string{"pessoal": "ocultar"}), 200)

	expect(t, campos17(gestor, "usuario", gestorID, map[string]string{"pessoal": "ver"}), 403) // os próprios
	expect(t, campos17(x.admin, "usuario", outroID, map[string]string{"pessoal": "ocultar"}), 200)
	r := campos17(gestor, "usuario", outroID, map[string]string{"pessoal": "ver"})
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "campo_acima_do_seu") {
		t.Fatalf("esperava o código campo_acima_do_seu: %s", r.Body)
	}
	expect(t, campos17(gestor, "usuario", outroID, map[string]string{"pessoal": "ocultar", "contato": "mascarar"}), 200) // fechar pode
}

func TestIsolamentoCamposPERM17(t *testing.T) {
	x := novoP22(t, "Perm17 Iso A")
	b, emailB := x.h.empresa("Perm17 Iso B")
	tenantB := tenantDe(t, x.h, emailB)
	gA := x.grupo(t, "Iso Campos A", "papel", []string{"vendas.vendas.ver"}, nil)
	expect(t, campos17(x.admin, "grupo", gA, map[string]string{"pessoal": "ocultar"}), 200)
	expect(t, campos17(x.admin, "empresa", "", map[string]string{"contato": "mascarar"}), 200)

	if r := b.do("GET", "/v1/acesso/campos?sujeito_tipo=grupo&sujeito_id="+gA, nil); r.Status != 422 && r.Status != 404 {
		t.Fatalf("a B não deveria listar os campos do grupo da A: %d %s", r.Status, r.Body)
	}
	if r := campos17(b, "grupo", gA, map[string]string{"pessoal": "ver"}); r.Status != 422 && r.Status != 404 {
		t.Fatalf("a B não deveria gravar no grupo da A: %d %s", r.Status, r.Body)
	}
	r := b.do("GET", "/v1/acesso/campos?sujeito_tipo=empresa", nil)
	expect(t, r, 200)
	if l, _ := r.M()["campos"].([]any); len(l) != 0 {
		t.Fatalf("a B não tem campos configurados: %s", r.Body)
	}
	txEmpresa(t, x.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		var outras int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM politica_campos WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
			return err
		}
		if outras != 0 {
			t.Fatalf("a B enxerga %d linha(s) da A", outras)
		}
		if tag, err := tx.Exec(ctx, `DELETE FROM politica_campos WHERE tenant_id = $1`, x.tenant); err != nil || tag.RowsAffected() != 0 {
			t.Fatalf("B apagou linha da A: %v %v", tag, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO politica_campos (tenant_id, sujeito_tipo, sujeito_id, classe, modo) VALUES ($1, 'empresa', $1, 'custo', 'ver')`, x.tenant); err == nil {
			t.Fatal("B gravou linha com o tenant da A")
		}
		return nil
	})
}

// rotasQueEntregamTudo: rotas que, por definição, entregam o dado inteiro e têm guarda própria.
var rotasQueEntregamTudo = []string{
	"/privacidade", // LGPD: o relatório do próprio titular (cadastros.privacidade)
}

// TestAcessoVarreduraCampos (§26.4): com todas as classes em «ocultar», nenhuma rota de leitura, planilha, relatório ou ferramenta do MCP
// devolve os valores marcados do cliente, do funcionário e o custo do produto, nem para quem tem todas as permissões.
func TestAcessoVarreduraCampos(t *testing.T) {
	s := montar17(t, "Perm17 Varredura")
	x, h := s.x, s.x.h
	r := x.admin.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": s.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": s.item, "quantidade": "1"}}})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)

	// sem configuração nada muda (e prova que os marcadores estão mesmo nas respostas)
	if r = x.admin.do("GET", "/v1/clientes/"+s.cliente, nil); !strings.Contains(string(r.Body), cpf17) || !strings.Contains(string(r.Body), email17) {
		t.Fatalf("o cenário não devolve os marcadores: %s", r.Body)
	}
	todas := map[string]string{}
	for _, c := range acesso.CatalogoClasses() {
		todas[c.Classe] = "ocultar"
	}
	expect(t, campos17(x.admin, "empresa", "", todas), 200)
	x.modo(t, tudoAtivo17)

	ids := []string{s.cliente, s.item, s.funcionario, pedido}
	doc := h.app.API.OpenAPI()
	visitadas, ok := 0, 0
	conferir := func(onde string, res resp) {
		t.Helper()
		visitadas++
		if res.Status >= 500 {
			t.Errorf("%s: %d %.200s", onde, res.Status, res.Body)
		}
		if res.Status >= 200 && res.Status < 300 {
			ok++
			semMarcas17(t, onde, res.Body)
		}
	}
	for _, rt := range rotasComSeguranca(doc) {
		if rt.metodo != "GET" || escopoRotasSemProva[rt.id] || slices.ContainsFunc(rotasQueEntregamTudo, func(p string) bool { return strings.HasPrefix(rt.caminho, p) }) {
			continue
		}
		onde := rt.metodo + " " + rt.caminho + " (" + rt.id + ")"
		alvos := []string{""}
		if reParamVarredura.MatchString(rt.caminho) {
			alvos = ids
		}
		for _, alvo := range alvos {
			req := requisicaoDaRota(h, doc, rt.metodo, rt.caminho, rt.op, x.admin.token)
			if alvo != "" {
				req.URL.Path = "/v1" + reParamVarredura.ReplaceAllString(rt.caminho, alvo)
			}
			conferir(onde, x.admin.send(req))
		}
	}
	// planilhas e relatórios, com os formatos
	var catalogo []map[string]any
	x.admin.do("GET", "/v1/relatorios", nil).JSON(&catalogo)
	for _, rel := range catalogo {
		id := rel["id"].(string)
		conferir("relatório "+id, x.admin.do("GET", "/v1/relatorios/"+id+"?per_page=200", nil))
		for _, f := range []string{"csv", "xlsx"} {
			conferir("relatório "+id+" "+f, x.admin.do("GET", "/v1/relatorios/"+id+"/exportar?formato="+f, nil))
		}
	}
	for _, base := range []string{"/v1/clientes", "/v1/fornecedores", "/v1/produtos", "/v1/funcionarios"} {
		for _, f := range []string{"csv", "xlsx"} {
			conferir(base+" "+f, x.admin.do("GET", base+"/exportar?formato="+f, nil))
		}
	}
	if visitadas < 100 || ok < 60 || len(catalogo) < 10 {
		t.Fatalf("a varredura visitou pouco: %d chamadas, %d com 2xx, %d relatórios", visitadas, ok, len(catalogo))
	}

	// MCP: toda ferramenta de leitura, sem argumentos e com cada id
	chave, _ := h.chaveMCP(t, x.admin, "Varredura de campos")
	sessao, err := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: h.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: &ipRodando{token: chave}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sessao.Close() })
	ferramentas, err := sessao.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	chamadas := 0
	for _, f := range ferramentas.Tools {
		if f.Annotations == nil || !f.Annotations.ReadOnlyHint {
			continue
		}
		args := []map[string]any{{}}
		for _, id := range ids {
			args = append(args, map[string]any{"id": id})
		}
		for _, a := range args {
			res, err := sessao.CallTool(context.Background(), &mcp.CallToolParams{Name: f.Name, Arguments: a})
			if err != nil || res.IsError {
				continue
			}
			chamadas++
			b, _ := json.Marshal(res)
			semMarcas17(t, "mcp "+f.Name, b)
		}
	}
	if chamadas < 100 {
		t.Fatalf("o MCP respondeu só %d chamadas", chamadas)
	}
	t.Logf("%d chamadas HTTP (%d 2xx), %d do MCP", visitadas, ok, chamadas)
}

// ipRodando manda a chave e um IP de cliente diferente a cada pedido (atrás do proxy confiável do teste).
type ipRodando struct {
	token string
	n     atomic.Int64
}

func (r *ipRodando) RoundTrip(req *http.Request) (*http.Response, error) {
	n := r.n.Add(1)
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.17.%d.%d", n/250, n%250+1))
	return http.DefaultTransport.RoundTrip(req)
}
