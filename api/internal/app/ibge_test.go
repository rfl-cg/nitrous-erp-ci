package app_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/ibge"
	"nitrous/api/migrations"
)

func clienteEnd(doc, nome string, end map[string]any) map[string]any {
	end["principal"] = true
	return map[string]any{"tipo_pessoa": "PJ", "nome": nome, "documento": doc, "enderecos": []map[string]any{end}}
}

// IBGE-01: o código do município é preenchido ao gravar o endereço, pela cidade e UF.
func TestIBGEEnderecoPreencheCodigo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Empresa IBGE Endereco")
	codigoDe := func(r resp) string {
		es, _ := r.M()["enderecos"].([]any)
		if len(es) == 0 {
			return "?"
		}
		s, _ := es[0].(map[string]any)["codigo_ibge"].(string)
		return s
	}
	casos := []struct{ doc, cidade, uf, cod string }{
		{"11222333000181", "São Paulo", "SP", "3550308"},
		{"04221987000125", "Sao Paulo", "sp", "3550308"},
		{"11444777000161", "  FEIRA   de santana ", "BA", "2910800"},
		{"07526557000100", "Santa Bárbara d'Oeste", "SP", "3545803"},
		{"60701190000104", "Cidade Que Nao Existe", "SP", ""}, // sem casar: grava sem código e sem erro (importações antigas)
	}
	for _, k := range casos {
		r := c.do("POST", "/v1/clientes", clienteEnd(k.doc, "Cliente "+k.cidade, map[string]any{"cidade": k.cidade, "uf": k.uf}))
		expect(t, r, 201)
		if got := codigoDe(r); got != k.cod {
			t.Errorf("%q/%s: código %q, esperava %q", k.cidade, k.uf, got, k.cod)
		}
		id := r.M()["id"].(string)
		r = c.do("GET", "/v1/clientes/"+id, nil)
		if got := codigoDe(r); got != k.cod {
			t.Errorf("GET %q/%s: código %q, esperava %q", k.cidade, k.uf, got, k.cod)
		}
	}

	// código informado de outro estado: erro no campo
	r := c.do("POST", "/v1/clientes", clienteEnd("12345678000195", "Cliente errado", map[string]any{"cidade": "Salvador", "uf": "SP", "codigo_ibge": "2927408"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "enderecos[0].codigo_ibge") {
		t.Errorf("deveria apontar o campo: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/clientes", clienteEnd("12345678000195", "Cliente errado", map[string]any{"cidade": "X", "uf": "BA", "codigo_ibge": "9999999"})), 422)

	// código escolhido na lista, sem cidade: traz o nome oficial e a UF
	r = c.do("POST", "/v1/clientes", clienteEnd("12345678000195", "Cliente da lista", map[string]any{"codigo_ibge": "2927408"}))
	expect(t, r, 201)
	e := r.M()["enderecos"].([]any)[0].(map[string]any)
	if e["cidade"] != "Salvador" || e["uf"] != "BA" || e["codigo_ibge"] != "2927408" {
		t.Errorf("endereço pelo código: %v", e)
	}
	id := r.M()["id"].(string)
	// trocar a cidade à mão descarta o código antigo e acha o novo
	body := clienteEnd("12345678000195", "Cliente da lista", map[string]any{"cidade": "Feira de Santana", "uf": "BA", "codigo_ibge": "2927408"})
	r = c.do("PUT", "/v1/clientes/"+id, body)
	expect(t, r, 200)
	if got := codigoDe(r); got != "2910800" {
		t.Errorf("cidade trocada: código %q", got)
	}
	// fornecedor e transportadora usam o mesmo caminho
	r = c.do("POST", "/v1/fornecedores", clienteEnd("33000167000101", "Forn", map[string]any{"cidade": "Recife", "uf": "PE"}))
	expect(t, r, 201)
	if got := codigoDe(r); got != "2611606" {
		t.Errorf("fornecedor Recife: %q", got)
	}
}

// A busca de municípios (autocompletar) e a ferramenta MCP.
func TestIBGEBuscaDeMunicipios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Empresa IBGE Busca")
	var l []map[string]any
	r := c.do("GET", "/v1/consultas/municipios?uf=BA&q=feira%20de", nil)
	expect(t, r, 200)
	r.JSON(&l)
	if len(l) == 0 || l[0]["nome"] != "Feira de Santana" || l[0]["codigo"] != "2910800" || l[0]["uf"] != "BA" {
		t.Fatalf("busca: %s", r.Body)
	}
	r = c.do("GET", "/v1/consultas/municipios?q=sao%20paulo&limite=3", nil)
	expect(t, r, 200)
	var l2 []map[string]any
	r.JSON(&l2)
	if len(l2) != 3 {
		t.Fatalf("limite: %s", r.Body)
	}
	// sem credencial, não responde
	expect(t, (&client{h: h}).do("GET", "/v1/consultas/municipios?q=salvador", nil), 401)

	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_municipio", Arguments: map[string]any{"uf": "BA", "busca": "salvador"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "2927408") {
		t.Fatalf("consultar_municipio: %v %+v", err, res)
	}
}

// A tabela do banco (usada no preenchimento em lote) é a mesma do arquivo embutido.
func TestMunicipiosIBGETabelaIgualEmbutida(t *testing.T) {
	h := setup(t)
	rows, err := h.db.Sys.Query(context.Background(), `SELECT codigo, uf, nome, nome_norm FROM municipios_ibge ORDER BY codigo`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	todos := ibge.Todos()
	i := 0
	for rows.Next() {
		var cod, uf, nome, norm string
		if err := rows.Scan(&cod, &uf, &nome, &norm); err != nil {
			t.Fatal(err)
		}
		if i >= len(todos) || todos[i].Codigo != cod || todos[i].UF != uf || todos[i].Nome != nome || ibge.Normalizar(nome) != norm {
			t.Fatalf("linha %d diverge: banco %s/%s/%s/%s, arquivo %+v (norm %q)", i, cod, uf, nome, norm, todos[min(i, len(todos)-1)], ibge.Normalizar(nome))
		}
		i++
	}
	if i != len(todos) {
		t.Fatalf("banco %d linhas, arquivo %d", i, len(todos))
	}
	// o papel da aplicação lê, mas não escreve
	if _, err := h.db.App.Exec(context.Background(), `DELETE FROM municipios_ibge`); err == nil {
		t.Fatal("o papel da aplicação não deveria apagar a tabela de referência")
	}
}

var reGooseUp = regexp.MustCompile(`(?s)-- \+goose Up(.*)-- \+goose Down`)

// A migration 0246 preenche os endereços e as lojas que já existiam (rodada de novo no banco de teste, depois de zerar o código).
func TestIBGEMigracaoPreencheExistentes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Empresa IBGE Backfill")
	x := montarFiscal(t, c)
	ctx := context.Background()

	var tenant string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM pessoas WHERE id = $1`, x.cliente).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	ins := func(cidade, uf any) string {
		var id string
		err := h.db.Sys.QueryRow(ctx, `INSERT INTO pessoa_enderecos (id, tenant_id, pessoa_id, principal, cidade, uf, ordem) VALUES (gen_random_uuid(), $1, $2, false, $3, $4, 9) RETURNING id::text`, tenant, x.cliente, cidade, uf).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	salvador, sp, feira := ins("SALVADOR", "ba"), ins("Sao Paulo", "SP"), ins("feira de santana", "BA")
	semUF, desconhecida, nula := ins("Bom Jesus", nil), ins("Lugar Nenhum", "BA"), ins(nil, nil)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pessoa_enderecos SET codigo_ibge = NULL WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	// a loja já com cidade e UF, mas sem o código
	if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_lojas SET cidade = 'Feira de Santana', uf = 'BA', codigo_municipio = '' WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}

	sql, err := migrations.FS.ReadFile("0246_codigo_ibge_enderecos.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := reGooseUp.FindSubmatch(sql)
	if m == nil {
		t.Fatal("migration sem Up")
	}
	if _, err := h.db.Sys.Exec(ctx, string(m[1])); err != nil {
		t.Fatal(err)
	}
	cod := func(id string) string {
		var s *string
		if err := h.db.Sys.QueryRow(ctx, `SELECT codigo_ibge FROM pessoa_enderecos WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		if s == nil {
			return ""
		}
		return *s
	}
	for nome, esp := range map[string][3]string{"salvador": {salvador, "2927408"}, "sp": {sp, "3550308"}, "feira": {feira, "2910800"}} {
		if got := cod(esp[0]); got != esp[1] {
			t.Errorf("%s: %q, esperava %s", nome, got, esp[1])
		}
	}
	for nome, id := range map[string]string{"sem UF (ambíguo)": semUF, "desconhecida": desconhecida, "nula": nula} {
		if got := cod(id); got != "" {
			t.Errorf("%s deveria ficar sem código, veio %q", nome, got)
		}
	}
	var loja string
	if err := h.db.Sys.QueryRow(ctx, `SELECT codigo_municipio FROM fiscal_lojas WHERE tenant_id = $1 LIMIT 1`, tenant).Scan(&loja); err != nil || loja != "2910800" {
		t.Errorf("loja: %q %v", loja, err)
	}
	// repetir não muda nada (idempotente)
	if _, err := h.db.Sys.Exec(ctx, string(m[1])); err != nil {
		t.Fatal(err)
	}
}

// IBGE-01: a NF-e e a NFS-e acham o código do município sozinhas, sem o trabalho manual (e sem reaproveitar notas antigas).
func TestIBGENotaUsaCodigoDoCliente(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Empresa IBGE Nota", comFalsa(&sefazFalsa{}), false)

	// o cliente do cenário (São Paulo/SP) ganhou o código ao ser gravado
	r := c.do("GET", "/v1/clientes/"+x.cliente, nil)
	if e := r.M()["enderecos"].([]any)[0].(map[string]any); e["codigo_ibge"] != "3550308" {
		t.Fatalf("cliente sem código: %v", e)
	}
	r = c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "3", "20,00"))
	expect(t, r, 201)
	d := r.M()["destinatario"].(map[string]any)
	if d["codigo_municipio"] != "3550308" || strings.Contains(fmt.Sprint(r.M()["avisos"]), "IBGE") {
		t.Fatalf("destinatário: %v avisos=%v", d, r.M()["avisos"])
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+r.M()["id"].(string)+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" {
		t.Fatalf("emissão: %s", r.Body)
	}

	// cliente antigo (sem código gravado) e destinatário avulso só com cidade e UF: acham pelo nome
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE pessoa_enderecos SET codigo_ibge = NULL WHERE pessoa_id = $1`, x.cliente); err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "20,00"))
	expect(t, r, 201)
	if d := r.M()["destinatario"].(map[string]any); d["codigo_municipio"] != "3550308" {
		t.Fatalf("fallback pelo cadastro: %v", d)
	}
	avulso := map[string]any{"documento": "11444777000161", "nome": "Comercial Serra Ltda", "ie": "111222333", "cep": "01310100", "logradouro": "Avenida Paulista", "numero": "1000", "bairro": "Bela Vista", "cidade": "Sao Paulo", "uf": "SP"}
	r = c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", avulso, "1", "20,00"))
	expect(t, r, 201)
	if d := r.M()["destinatario"].(map[string]any); d["codigo_municipio"] != "3550308" {
		t.Fatalf("avulso: %v", d)
	}
	// cidade que não existe: continua pedindo o código (e a escolha na tela)
	avulso["cidade"] = "Povoado Sem Nome"
	r = c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", avulso, "1", "20,00"))
	expect(t, r, 201)
	if !strings.Contains(fmt.Sprint(r.M()["avisos"]), "IBGE") {
		t.Fatalf("deveria avisar do código: %v", r.M()["avisos"])
	}
}
