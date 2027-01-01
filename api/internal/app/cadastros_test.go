package app_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xuri/excelize/v2"
)

func TestAutenticacao(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Teste")

	me := c.do("GET", "/v1/auth/me", nil)
	expect(t, me, 200)
	if me.M()["empresa"] != "Loja Teste" || me.M()["email"] != email {
		t.Fatalf("me inesperado: %s", me.Body)
	}

	// login errado
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "errada"}), 401)
	// login certo (modo cookie: refresh vai no cookie, não no corpo)
	r := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, r, 200)
	if r.M()["refresh_token"] != nil || !strings.Contains(r.Header.Get("Set-Cookie"), "nitrous_refresh=") || !strings.Contains(r.Header.Get("Set-Cookie"), "HttpOnly") {
		t.Fatalf("cookie de refresh esperado: %v", r.Header)
	}
	// refresh rotativo (modo token)
	r = h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	rt := r.M()["refresh_token"].(string)
	r2 := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt})
	expect(t, r2, 200)
	// o refresh antigo não vale mais depois da janela de graça (S-07: dentro dela, reapresentar o token rotado dá outra sessão;
	// veja seguranca_refresh_graca_test.go). Aqui a rotação é envelhecida além da janela e o reuso segue dando 401.
	envelheceRotacao(t, h, rt)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt}), 401)
	// logout revoga
	rt2 := r2.M()["refresh_token"].(string)
	h.anon().do("POST", "/v1/auth/logout", map[string]any{"refresh_token": rt2})
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt2}), 401)

	// sem token
	expect(t, h.anon().do("GET", "/v1/clientes", nil), 401)
	expect(t, (&client{h: h, token: "lixo"}).do("GET", "/v1/clientes", nil), 401)

	// e-mail repetido no cadastro de empresa
	expect(t, h.anon().do("POST", "/v1/auth/cadastro", map[string]any{"empresa": "Outra", "nome": "X", "email": email, "senha": "senha-forte-123"}), 422)
	// senha curta
	expect(t, h.anon().do("POST", "/v1/auth/cadastro", map[string]any{"empresa": "Outra", "nome": "X", "email": "x@y.com", "senha": "123"}), 422)
}

func clientePJ(doc, nome string) map[string]any {
	return map[string]any{
		"tipo_pessoa": "PJ", "nome": nome, "razao_social": nome + " LTDA", "documento": doc, "ie": "203887769", "tipo_contribuinte": 1,
		"email": strings.ToLower(strings.ReplaceAll(nome, " ", "")) + "@empresa.com.br", "telefone": "(75) 3221-6181",
		"enderecos": []map[string]any{{"cep": "44001-000", "logradouro": "Rua das Flores", "numero": "120", "bairro": "Centro", "cidade": "Feira de Santana", "uf": "BA"}},
		"contatos":  []map[string]any{{"nome": "Marcos", "valor": "(75) 99999-0000"}},
	}
}

func TestClientesCRUD(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja CRUD")

	// validações
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "", "documento": "11.111.111/1111-11"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "CNPJ inválido") || !strings.Contains(string(r.Body), "nome fantasia") {
		t.Fatalf("erros de validação esperados: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Ana", "documento": "123.456.789-00"}), 422)

	// cria PJ
	r = c.do("POST", "/v1/clientes", clientePJ("04.221.987/0001-25", "Bom Preco"))
	expect(t, r, 201)
	pj := r.M()
	id := pj["id"].(string)
	if pj["codigo"].(float64) != 1 || pj["documento"] != "04221987000125" || pj["documento_formatado"] != "04.221.987/0001-25" || pj["situacao"] != "novo" {
		t.Fatalf("cliente criado inesperado: %s", r.Body)
	}
	end := pj["enderecos"].([]any)[0].(map[string]any)
	if end["principal"] != true || end["cep"] != "44001000" {
		t.Fatalf("endereço: %v", end)
	}

	// documento duplicado
	r = c.do("POST", "/v1/clientes", clientePJ("04221987000125", "Outro"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Já existe cliente") {
		t.Fatalf("duplicado: %s", r.Body)
	}
	// mesmo CNPJ pode ser fornecedor
	expect(t, c.do("POST", "/v1/fornecedores", clientePJ("04221987000125", "Bom Preco Fornecedor")), 201)

	// PF e estrangeiro
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Ana Paula Ribeiro", "documento": "123.456.789-09", "email": "ana@email.com", "celular": "(75) 99104-9960", "limite_credito": "1500,50"}), 201)
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "EX", "nome": "John Smith", "documento": "P123", "pais": "Estados Unidos"}), 201)
	for i := 0; i < 30; i++ {
		expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": fmt.Sprintf("Cliente %02d", i)}), 201)
	}

	// lista, busca, filtros, ordenação e paginação
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	c.do("GET", "/v1/clientes?per_page=10&page=2", nil).JSON(&page)
	if page.Total != 33 || len(page.Items) != 10 {
		t.Fatalf("paginação: total %d itens %d", page.Total, len(page.Items))
	}
	c.do("GET", "/v1/clientes?q=bom%20preco", nil).JSON(&page)
	if page.Total != 1 {
		t.Fatalf("busca por nome: %d", page.Total)
	}
	c.do("GET", "/v1/clientes?q=04.221.987", nil).JSON(&page)
	if page.Total != 1 {
		t.Fatalf("busca por documento: %d", page.Total)
	}
	c.do("GET", "/v1/clientes?q=99104", nil).JSON(&page)
	if page.Total != 1 || page.Items[0]["nome"] != "Ana Paula Ribeiro" {
		t.Fatalf("busca por telefone: %+v", page)
	}
	c.do("GET", "/v1/clientes?tipo_pessoa=PJ", nil).JSON(&page)
	if page.Total != 1 {
		t.Fatalf("filtro tipo: %d", page.Total)
	}
	c.do("GET", "/v1/clientes?cidade=Feira&uf=ba", nil).JSON(&page)
	if page.Total != 1 || page.Items[0]["cidade"] != "Feira de Santana" {
		t.Fatalf("filtro cidade: %+v", page)
	}
	c.do("GET", "/v1/clientes?sort=nome&order=desc&per_page=1", nil).JSON(&page)
	if page.Items[0]["nome"] != "John Smith" {
		t.Fatalf("ordenação: %v", page.Items[0]["nome"])
	}
	c.do("GET", "/v1/clientes?situacao=atrasado", nil).JSON(&page)
	if page.Total != 0 {
		t.Fatal("ninguém deveria estar atrasado ainda")
	}
	var resumo map[string]int
	c.do("GET", "/v1/clientes/resumo", nil).JSON(&resumo)
	if resumo["total"] != 33 || resumo["novo"] != 33 {
		t.Fatalf("resumo: %v", resumo)
	}

	// ver e atualizar
	r = c.do("GET", "/v1/clientes/"+id, nil)
	expect(t, r, 200)
	in := clientePJ("04221987000125", "Bom Preco Atualizado")
	in["ie_isento"] = true
	in["enderecos"] = append(in["enderecos"].([]map[string]any), map[string]any{"cep": "40000000", "cidade": "Salvador", "uf": "BA", "principal": false})
	r = c.do("PUT", "/v1/clientes/"+id, in)
	expect(t, r, 200)
	if r.M()["nome"] != "Bom Preco Atualizado" || r.M()["ie"] != nil || len(r.M()["enderecos"].([]any)) != 2 {
		t.Fatalf("atualização: %s", r.Body)
	}
	// eventos (auditoria)
	var ev []map[string]any
	c.do("GET", "/v1/clientes/"+id+"/eventos", nil).JSON(&ev)
	if len(ev) != 2 || ev[0]["acao"] != "atualizado" || ev[1]["acao"] != "criado" {
		t.Fatalf("eventos: %v", ev)
	}

	// ações em massa
	c.do("GET", "/v1/clientes?q=cliente&per_page=3", nil).JSON(&page)
	ids := []string{page.Items[0]["id"].(string), page.Items[1]["id"].(string)}
	r = c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": ids, "acao": "inativar"})
	expect(t, r, 200)
	if r.M()["afetados"].(float64) != 2 {
		t.Fatalf("em massa: %s", r.Body)
	}
	c.do("GET", "/v1/clientes?ativo=false", nil).JSON(&page)
	if page.Total != 2 {
		t.Fatalf("inativos: %d", page.Total)
	}
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	r = c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": ids, "acao": "trocar_vendedor", "vendedor_id": me["funcionario_id"]})
	expect(t, r, 200)
	c.do("GET", "/v1/clientes?vendedor_id="+me["funcionario_id"].(string), nil).JSON(&page)
	if page.Total != 2 || page.Items[0]["vendedor_nome"] != "Admin Loja CRUD" {
		t.Fatalf("trocar vendedor: %+v", page)
	}

	// exportações
	r = c.do("GET", "/v1/clientes/exportar?formato=xlsx", nil)
	expect(t, r, 200)
	x, err := excelize.OpenReader(bytes.NewReader(r.Body))
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := x.GetRows(x.GetSheetName(0))
	if len(rows) != 34 || rows[0][2] != "Nome / fantasia" {
		t.Fatalf("xlsx: %d linhas", len(rows))
	}
	r = c.do("GET", "/v1/clientes/exportar?formato=csv&tipo_pessoa=PJ", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "04.221.987/0001-25") || strings.Count(string(r.Body), "\n") != 2 {
		t.Fatalf("csv: %s", r.Body)
	}
	r = c.do("GET", "/v1/clientes/exportar-emails", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "ana@email.com") {
		t.Fatalf("emails: %s", r.Body)
	}

	// excluir
	expect(t, c.do("DELETE", "/v1/clientes/"+id, nil), 204)
	expect(t, c.do("GET", "/v1/clientes/"+id, nil), 404)
	// depois de excluído, o documento pode ser usado de novo
	expect(t, c.do("POST", "/v1/clientes", clientePJ("04221987000125", "Bom Preco Novo")), 201)
}

func TestIsolamentoEntreEmpresas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Empresa A")
	b, _ := h.empresa("Empresa B")

	r := a.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente da A"))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	var page struct{ Total int }
	b.do("GET", "/v1/clientes", nil).JSON(&page)
	if page.Total != 0 {
		t.Fatal("empresa B viu clientes da A")
	}
	expect(t, b.do("GET", "/v1/clientes/"+id, nil), 404)
	expect(t, b.do("PUT", "/v1/clientes/"+id, clientePJ("11222333000181", "Invasão")), 404)
	expect(t, b.do("DELETE", "/v1/clientes/"+id, nil), 404)
	b.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{id}, "acao": "excluir"})
	expect(t, a.do("GET", "/v1/clientes/"+id, nil), 200)
	// B pode cadastrar o mesmo CNPJ na empresa dela
	expect(t, b.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente da B")), 201)

	// no banco: o papel da aplicação sem tenant não enxerga nada (RLS)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM pessoas`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS falhou: %d linhas visíveis sem tenant", n)
	}
	// e não consegue inserir dados em outro tenant
	var tenantA string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = 'Empresa A'`).Scan(&tenantA); err != nil {
		t.Fatal(err)
	}
	_, err := h.db.App.Exec(context.Background(), `INSERT INTO tipos_contato (id, tenant_id, nome) VALUES (gen_random_uuid(), $1, 'x')`, tenantA)
	if err == nil {
		t.Fatal("RLS deveria bloquear insert sem tenant")
	}
}

func TestAuxiliaresECamposExtras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Aux")

	var tipos []map[string]any
	c.do("GET", "/v1/tipos-contato", nil).JSON(&tipos)
	if len(tipos) != 5 {
		t.Fatalf("tipos de contato padrão: %d", len(tipos))
	}
	r := c.do("POST", "/v1/tipos-contato", map[string]any{"nome": "Telegram"})
	expect(t, r, 201)
	tid := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/tipos-contato", map[string]any{"nome": "Telegram"}), 422)
	expect(t, c.do("PUT", "/v1/tipos-contato/"+tid, map[string]any{"nome": "Telegram Business"}), 200)
	var ends []map[string]any
	c.do("GET", "/v1/tipos-endereco", nil).JSON(&ends)
	if len(ends) != 4 {
		t.Fatalf("tipos de endereço padrão: %d", len(ends))
	}

	r = c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "Ramo", "tipo": "lista", "opcoes": []string{"Mercado", "Padaria"}, "obrigatorio": true})
	expect(t, r, 201)
	ramo := r.M()["id"].(string)
	r = c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "Funcionários", "tipo": "numero"})
	expect(t, r, 201)
	num := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "Sem opções", "tipo": "lista"}), 422)

	// obrigatório e tipos validados no cadastro do cliente
	base := map[string]any{"tipo_pessoa": "PF", "nome": "Com extras"}
	r = c.do("POST", "/v1/clientes", base)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Preencha Ramo") {
		t.Fatalf("obrigatório: %s", r.Body)
	}
	base["campos_extras"] = map[string]any{ramo: "Açougue", num: "abc"}
	expect(t, c.do("POST", "/v1/clientes", base), 422)
	base["campos_extras"] = map[string]any{ramo: "Padaria", num: "12", "desconhecido": "x"}
	r = c.do("POST", "/v1/clientes", base)
	expect(t, r, 201)
	extras := r.M()["campos_extras"].(map[string]any)
	if extras[ramo] != "Padaria" || extras[num].(float64) != 12 || extras["desconhecido"] != nil {
		t.Fatalf("extras gravados: %v", extras)
	}
	// contato com tipo
	r = c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor X", "contatos": []map[string]any{{"tipo_contato_id": tid, "valor": "@fornx"}}})
	expect(t, r, 201)
	if r.M()["contatos"].([]any)[0].(map[string]any)["tipo_nome"] != "Telegram Business" {
		t.Fatalf("tipo do contato: %s", r.Body)
	}
	expect(t, c.do("DELETE", "/v1/campos-extras/"+ramo, nil), 204)
	expect(t, c.do("DELETE", "/v1/tipos-contato/"+tid, nil), 204)
}

func TestFuncionariosEAcesso(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Func")
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vendedor := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vendedor = g["id"].(string)
		}
	}

	// validações
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "", "lojas": []string{}, "acesso": map[string]any{"permitir": true}})
	expect(t, r, 422)
	for _, msg := range []string{"Informe o nome", "pelo menos uma loja", "grupo de acesso", "e-mail é obrigatório"} {
		if !strings.Contains(string(r.Body), msg) {
			t.Fatalf("faltou %q em %s", msg, r.Body)
		}
	}

	in := map[string]any{"nome": "Juliana Matos", "cpf": "295.823.265-49", "email": "juliana@loja.com", "lojas": []string{loja},
		"comissao_pct": "3,5", "comissao_liberacao": "integral", "desconto_max_pct": "10", "codigo_gerente": "4321",
		"horario":  map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"endereco": map[string]any{"cep": "44001-000", "cidade": "Feira de Santana", "uf": "ba"},
		"acesso":   map[string]any{"permitir": true, "grupo_id": vendedor, "senha": "vendedora-123"}}
	r = c.do("POST", "/v1/funcionarios", in)
	expect(t, r, 201)
	f := r.M()
	fid := f["id"].(string)
	if f["comissao_pct"] != "3.50" || f["codigo_gerente_definido"] != true || f["acesso"].(map[string]any)["grupo_nome"] != "Vendedor" || f["codigo_gerente"] != nil {
		t.Fatalf("funcionário: %s", r.Body)
	}

	// a vendedora entra e tem permissões limitadas
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "juliana@loja.com", "senha": "vendedora-123"})
	expect(t, r, 200)
	v := &client{h: h, token: r.M()["access_token"].(string)}
	r = v.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da vendedora"})
	expect(t, r, 201)
	expect(t, v.do("DELETE", "/v1/clientes/"+r.M()["id"].(string), nil), 403)
	expect(t, v.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PF", "nome": "x"}), 403)
	expect(t, v.do("POST", "/v1/funcionarios", in), 403)
	expect(t, v.do("GET", "/v1/clientes/exportar", nil), 403)

	// lista com filtros
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	c.do("GET", "/v1/funcionarios?acesso=sim&loja_id="+loja, nil).JSON(&page)
	if page.Total != 2 {
		t.Fatalf("funcionários com acesso: %d", page.Total)
	}

	// horário: bloqueia o dia de hoje
	hoje := int(time.Now().In(time.FixedZone("BRT", -3*3600)).Weekday())
	dias := []int{}
	for d := 0; d < 7; d++ {
		if d != hoje {
			dias = append(dias, d)
		}
	}
	in["horario"] = map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": dias}
	in["acesso"] = map[string]any{"permitir": true, "grupo_id": vendedor}
	in["codigo_gerente"] = ""
	expect(t, c.do("PUT", "/v1/funcionarios/"+fid, in), 200)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "juliana@loja.com", "senha": "vendedora-123"})
	expect(t, r, 401)
	if !strings.Contains(string(r.Body), "dia ou horário") {
		t.Fatalf("mensagem de horário: %s", r.Body)
	}

	// tirar o acesso
	in["horario"] = nil
	in["acesso"] = map[string]any{"permitir": false}
	r = c.do("PUT", "/v1/funcionarios/"+fid, in)
	expect(t, r, 200)
	if r.M()["acesso"].(map[string]any)["permitir"] != false {
		t.Fatalf("acesso deveria estar desligado: %s", r.Body)
	}
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "juliana@loja.com", "senha": "vendedora-123"}), 401)

	// o admin não pode tirar o próprio acesso
	var meu map[string]any
	c.do("GET", "/v1/funcionarios/"+me["funcionario_id"].(string), nil).JSON(&meu)
	meu["acesso"] = map[string]any{"permitir": false}
	expect(t, c.do("PUT", "/v1/funcionarios/"+me["funcionario_id"].(string), meu), 422)

	expect(t, c.do("DELETE", "/v1/funcionarios/"+fid, nil), 204)
	expect(t, c.do("GET", "/v1/funcionarios/"+fid, nil), 404)
}

func TestImportacaoPlanilha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Import")
	expect(t, c.do("POST", "/v1/clientes", clientePJ("53369174000192", "Ja Existe")), 201)

	csv := "Nome;CPF/CNPJ;E-mail;Telefone;Cidade;UF;Coluna estranha\n" +
		"Padaria Pão Dourado;53.369.174/0001-92;a@a.com;7532210012;Feira de Santana;BA;x\n" + // duplicado no banco
		"Supermercado Bela Vista;23.033.425/0001-00;sac@bv.com;;Santo Amaro;BA;x\n" +
		"Beatriz Nogueira;028.629.636-58;bia@email.com;;Feira de Santana;BA;x\n" +
		"CPF ruim;111.111.111-11;;;;;x\n" +
		"Repetido;23033425000100;;;;;x\n"
	r := c.upload("/v1/clientes/importacoes", "clientes.csv", []byte(csv))
	expect(t, r, 201)
	imp := r.M()
	id := imp["id"].(string)
	mapa := imp["mapeamento"].(map[string]any)
	if mapa["Nome"] != "nome" || mapa["CPF/CNPJ"] != "documento" || mapa["E-mail"] != "email" || mapa["Coluna estranha"] != nil || imp["total"].(float64) != 5 {
		t.Fatalf("mapeamento automático: %s", r.Body)
	}

	r = c.do("PUT", "/v1/importacoes/"+id+"/mapeamento", map[string]any{"mapeamento": mapa})
	expect(t, r, 200)
	var prev struct {
		Validas   int `json:"validas"`
		Invalidas int `json:"invalidas"`
		Linhas    []struct {
			Linha  int
			Valida bool
			Erros  []string
			Tipo   string
		} `json:"linhas"`
	}
	r.JSON(&prev)
	if prev.Validas != 2 || prev.Invalidas != 3 || prev.Linhas[2].Tipo != "PF" {
		t.Fatalf("prévia: %s", r.Body)
	}

	r = c.do("POST", "/v1/importacoes/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if r.M()["importados"].(float64) != 2 || r.M()["status"] != "concluida" || len(r.M()["erros"].([]any)) != 3 {
		t.Fatalf("confirmação: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/importacoes/"+id+"/confirmar", nil), 409)

	var page struct{ Total int }
	c.do("GET", "/v1/clientes", nil).JSON(&page)
	if page.Total != 3 {
		t.Fatalf("clientes após importação: %d", page.Total)
	}
	var hist []map[string]any
	c.do("GET", "/v1/clientes/importacoes", nil).JSON(&hist)
	if len(hist) != 1 || hist[0]["importados"].(float64) != 2 {
		t.Fatalf("histórico: %v", hist)
	}
	// modelo xlsx
	r = c.do("GET", "/v1/clientes/importacoes/modelo", nil)
	expect(t, r, 200)
	// o modelo pode ser importado de volta sem erros
	r = c.upload("/v1/clientes/importacoes", "modelo.xlsx", r.Body)
	expect(t, r, 201)
	id = r.M()["id"].(string)
	r = c.do("PUT", "/v1/importacoes/"+id+"/mapeamento", map[string]any{"mapeamento": r.M()["mapeamento"]})
	expect(t, r, 200)
	r.JSON(&prev)
	if prev.Validas != 3 {
		t.Fatalf("modelo deveria ser 100%% válido: %s", r.Body)
	}
	// arquivo inválido
	expect(t, c.upload("/v1/clientes/importacoes", "x.xlsx", []byte("não é planilha")), 422)
}

func TestAnexosEConsultas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Anexos")
	r := c.do("POST", "/v1/clientes", clientePJ("38392730000158", "Com Anexo"))
	id := r.M()["id"].(string)

	r = c.upload("/v1/anexos?entidade=cliente&entidade_id="+id, "contrato.txt", []byte("conteudo do contrato"))
	expect(t, r, 201)
	aid := r.M()["id"].(string)
	var lista []map[string]any
	c.do("GET", "/v1/anexos?entidade=cliente&entidade_id="+id, nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("anexos: %v", lista)
	}
	r = c.do("GET", "/v1/anexos/"+aid, nil)
	expect(t, r, 200)
	if string(r.Body) != "conteudo do contrato" {
		t.Fatalf("download: %s", r.Body)
	}
	// foto precisa ser imagem
	expect(t, c.upload("/v1/clientes/"+id+"/foto", "foto.txt", []byte("texto")), 422)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	r = c.upload("/v1/clientes/"+id+"/foto", "foto.png", png)
	expect(t, r, 200)
	var p map[string]any
	c.do("GET", "/v1/clientes/"+id, nil).JSON(&p)
	if p["foto_id"] != r.M()["id"] {
		t.Fatalf("foto: %v", p["foto_id"])
	}
	// outra empresa não baixa
	b, _ := h.empresa("Outra Anexos")
	expect(t, b.do("GET", "/v1/anexos/"+aid, nil), 404)
	expect(t, c.do("DELETE", "/v1/anexos/"+aid, nil), 204)

	// consultas (modo fake nos testes)
	r = c.do("GET", "/v1/consultas/cnpj/04.221.987/0001-25", nil)
	expect(t, r, 404) // a barra no meio quebra o caminho: o cliente deve enviar só números
	r = c.do("GET", "/v1/consultas/cnpj/04221987000125", nil)
	expect(t, r, 200)
	if r.M()["razao_social"] == "" {
		t.Fatalf("cnpj: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/consultas/cnpj/11111111111111", nil), 422)
	expect(t, c.do("GET", "/v1/consultas/cep/44001000", nil), 200)
}

func TestOpenAPI(t *testing.T) {
	h := setup(t)
	r := h.anon().do("GET", "/v1/openapi.json", nil)
	expect(t, r, 200)
	for _, op := range []string{"listar-clientes", "criar-fornecedores", "listar-funcionarios", "confirmar-importacao", "criar-chave-api", "consultar-cnpj"} {
		if !strings.Contains(string(r.Body), `"operationId": "`+op+`"`) && !strings.Contains(string(r.Body), `"operationId":"`+op+`"`) {
			t.Errorf("OpenAPI sem a operação %s", op)
		}
	}
}

// ---------- MCP ----------

type bearerRT struct{ token string }

func (b bearerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func mcpSession(t *testing.T, h *harness, chave string) (*mcp.ClientSession, error) {
	cl := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil)
	return cl.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: h.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerRT{chave}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
}

func TestMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP")
	expect(t, c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Estilo e Cia")), 201)

	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente leitura", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	leitura := r.M()["chave"].(string)
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente escrita", "escopos": []string{"mcp:read", "mcp:write"}})
	escrita := r.M()["chave"].(string)
	escritaID := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/chaves-api", map[string]any{"nome": "x", "escopos": []string{"admin"}}), 422)
	var chaves []map[string]any
	c.do("GET", "/v1/chaves-api", nil).JSON(&chaves)
	if len(chaves) != 2 || chaves[0]["chave"] != nil {
		t.Fatal("a chave completa não pode aparecer na listagem")
	}

	// chave inválida
	if _, err := mcpSession(t, h, "nk_xxx_yyy"); err == nil {
		t.Fatal("chave inválida deveria falhar")
	}

	ctx := context.Background()
	s, err := mcpSession(t, h, leitura)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tools, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	nomes := map[string]bool{}
	for _, tl := range tools.Tools {
		nomes[tl.Name] = true
	}
	for _, n := range []string{"buscar_clientes", "ver_cliente", "criar_cliente", "atualizar_cliente", "buscar_fornecedores", "criar_transportadora", "listar_funcionarios", "consultar_cnpj"} {
		if !nomes[n] {
			t.Errorf("tool ausente: %s", n)
		}
	}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "buscar_clientes", Arguments: map[string]any{"busca": "estilo"}})
	if err != nil || res.IsError {
		t.Fatalf("buscar: %v %+v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, "Estilo e Cia") || !strings.Contains(txt, `"total":1`) {
		t.Fatalf("resultado da busca: %s", txt)
	}
	// leitura não pode criar
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cliente", Arguments: map[string]any{"tipo_pessoa": "PF", "nome": "Via agente"}})
	if err != nil || !res.IsError || !strings.Contains(textoMCP(res), "permissão") {
		t.Fatalf("criação com chave de leitura deveria falhar: %v %+v", err, res)
	}

	w, err := mcpSession(t, h, escrita)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	res, err = w.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cliente", Arguments: map[string]any{"tipo_pessoa": "PJ", "nome": "Criado pelo agente", "documento": "62111444000151"}})
	if err != nil || res.IsError {
		t.Fatalf("criar via MCP: %v %+v", err, res)
	}
	// validação chega como erro legível para o agente
	res, _ = w.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cliente", Arguments: map[string]any{"tipo_pessoa": "PJ", "nome": "Duplicado", "documento": "62111444000151"}})
	if !res.IsError || !strings.Contains(textoMCP(res), "Já existe cliente") {
		t.Fatalf("erro de duplicado via MCP: %+v", res)
	}
	// auditoria registra o canal MCP
	var page struct{ Items []map[string]any }
	c.do("GET", "/v1/clientes?q=agente", nil).JSON(&page)
	var ev []map[string]any
	c.do("GET", "/v1/clientes/"+page.Items[0]["id"].(string)+"/eventos", nil).JSON(&ev)
	if ev[0]["canal"] != "mcp" || !strings.Contains(ev[0]["ator_nome"].(string), "Agente escrita") {
		t.Fatalf("auditoria MCP: %v", ev)
	}

	// isolamento: chave da empresa B não vê dados da A
	b, _ := h.empresa("Outra MCP")
	sb := h.sessaoMCP(t, b)
	res, _ = sb.CallTool(ctx, &mcp.CallToolParams{Name: "buscar_clientes", Arguments: map[string]any{}})
	if !strings.Contains(textoMCP(res), `"total":0`) {
		t.Fatalf("MCP vazou dados entre empresas: %s", textoMCP(res))
	}

	// chave revogada para de funcionar
	expect(t, c.do("DELETE", "/v1/chaves-api/"+escritaID, nil), 204)
	if _, err := mcpSession(t, h, escrita); err == nil {
		t.Fatal("chave revogada deveria falhar")
	}
}
