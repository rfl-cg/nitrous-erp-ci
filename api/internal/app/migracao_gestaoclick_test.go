package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Planilhas fictícias no formato que o GestãoClick costuma exportar: CSV com ";" e acentos em Latin-1.

func latin1(s string) []byte {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xFF {
			b = append(b, '?')
		} else {
			b = append(b, byte(r))
		}
	}
	return b
}

const planilhaClientes = `Nome/Razão Social;CPF/CNPJ;E-mail;Telefone;Cidade;UF;Limite de Crédito
Mercadinho Bom Preço Ltda;04.221.987/0001-25;compras@bompreco.nitrous.test;(75) 3221-6181;Feira de Santana;BA;"1.500,00"
Ana Paula Ribeiro;529.982.247-25;ana@nitrous.test;(75) 99104-9960;Salvador;BA;
Cliente com CPF errado;111.111.111-11;;;;;
`

func lancaMigracao(t *testing.T, c *client, query, arquivo string, dados []byte) map[string]any {
	t.Helper()
	r := c.upload("/v1/migracao-gestaoclick/lotes?"+query, arquivo, dados)
	expect(t, r, 201)
	return r.M()
}

func previaMigracao(t *testing.T, c *client, id string, corpo map[string]any) map[string]any {
	t.Helper()
	if corpo == nil {
		corpo = map[string]any{}
	}
	r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/previa", corpo)
	expect(t, r, 200)
	return r.M()
}

func num(m map[string]any, k string) int { return int(m[k].(float64)) }

func totalLista(t *testing.T, c *client, rota string) int {
	t.Helper()
	var l struct{ Total int }
	c.do("GET", rota, nil).JSON(&l)
	return l.Total
}

func TestMigracaoPessoasPreviaImportacaoEIdempotencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Pessoas")

	lote := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "clientes.csv", latin1(planilhaClientes))
	id := lote["id"].(string)
	mapa := lote["mapeamento"].(map[string]any)
	if mapa["CPF/CNPJ"] != "documento" || mapa["Nome/Razão Social"] != "razao_social" || mapa["Limite de Crédito"] != "limite_credito" {
		t.Fatalf("mapeamento sugerido: %v", mapa)
	}
	if num(lote, "total") != 3 || lote["colunas"].([]any)[0] != "Nome/Razão Social" {
		t.Fatalf("lote: %v", lote)
	}

	// prévia: não grava nada
	p := previaMigracao(t, c, id, nil)
	if num(p, "criar") != 2 || num(p, "atualizar") != 0 || num(p, "com_erro") != 1 {
		t.Fatalf("prévia: %v", p)
	}
	e := p["erros"].([]any)[0].(map[string]any)
	if num(e, "linha") != 4 || e["coluna"] != "CPF/CNPJ" || !strings.Contains(e["mensagem"].(string), "CPF inválido") {
		t.Fatalf("erro deveria apontar linha 4 e a coluna CPF/CNPJ: %v", e)
	}
	if n := totalLista(t, c, "/v1/clientes"); n != 0 {
		t.Fatalf("a prévia gravou %d clientes", n)
	}

	// confirmar
	r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil)
	expect(t, r, 200)
	l := r.M()
	if l["status"] != "concluida" || num(l, "criados") != 2 || num(l, "atualizados") != 0 || num(l, "com_erro") != 1 {
		t.Fatalf("lote concluído: %v", l)
	}
	if n := totalLista(t, c, "/v1/clientes"); n != 2 {
		t.Fatalf("clientes após a migração: %d", n)
	}
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/clientes?q=Bom+Pre%C3%A7o", nil).JSON(&lista)
	if len(lista.Items) != 1 {
		t.Fatalf("busca: %v", lista)
	}
	var f map[string]any
	c.do("GET", "/v1/clientes/"+lista.Items[0]["id"].(string), nil).JSON(&f)
	if f["documento"] != "04221987000125" || f["limite_credito"] != "1500.00" || f["nome"] != "Mercadinho Bom Preço Ltda" {
		t.Fatalf("cliente migrado: %v", f)
	}

	// relatório dos erros
	rel := c.do("GET", "/v1/migracao-gestaoclick/lotes/"+id+"/relatorio", nil)
	expect(t, rel, 200)
	if !strings.Contains(string(rel.Body), "CPF inválido") || !strings.Contains(string(rel.Body), "Linha;Coluna") {
		t.Fatalf("relatório: %s", rel.Body)
	}
	// lote concluído não roda de novo
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil), 409)

	// a mesma planilha de novo: atualiza, não duplica (a chave é o CPF/CNPJ)
	lote2 := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "clientes.csv", latin1(planilhaClientes))
	p = previaMigracao(t, c, lote2["id"].(string), nil)
	if num(p, "criar") != 0 || num(p, "atualizar") != 2 {
		t.Fatalf("reimportação deveria só atualizar: %v", p)
	}
	l = c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote2["id"].(string)+"/confirmar", nil).M()
	if num(l, "criados") != 0 || num(l, "atualizados") != 2 {
		t.Fatalf("reimportação: %v", l)
	}
	if n := totalLista(t, c, "/v1/clientes"); n != 2 {
		t.Fatalf("a reimportação duplicou clientes: %d", n)
	}
	var hist []map[string]any
	c.do("GET", "/v1/migracao-gestaoclick/lotes", nil).JSON(&hist)
	if len(hist) != 2 {
		t.Fatalf("histórico: %d lotes", len(hist))
	}
}

func TestMigracaoMapeamentoAjustadoEValidacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Mapa")
	// colunas com nomes que o sistema não reconhece: o usuário liga à mão
	csv := "Parceiro;Registro Federal\nLoja do Zé;11.222.333/0001-81\n"
	lote := lancaMigracao(t, c, "tipo=pessoas&papel=fornecedor", "fornecedores.csv", []byte(csv))
	id := lote["id"].(string)
	if len(lote["mapeamento"].(map[string]any)) != 0 {
		t.Fatalf("não deveria sugerir nada: %v", lote["mapeamento"])
	}
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/previa", map[string]any{}), 422) // sem nome ligado
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/previa", map[string]any{"mapeamento": map[string]string{"Parceiro": "nome", "Registro Federal": "nome"}}), 422)
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/previa", map[string]any{"mapeamento": map[string]string{"Inexistente": "nome"}}), 422)
	p := previaMigracao(t, c, id, map[string]any{"mapeamento": map[string]string{"Parceiro": "nome", "Registro Federal": "documento"}})
	if num(p, "criar") != 1 || num(p, "com_erro") != 0 {
		t.Fatalf("prévia com mapeamento manual: %v", p)
	}
	r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil) // usa o mapeamento guardado pela prévia
	expect(t, r, 200)
	if num(r.M(), "criados") != 1 || totalLista(t, c, "/v1/fornecedores") != 1 {
		t.Fatalf("confirmação: %v", r.M())
	}

	// arquivos que não são planilha, parâmetros faltando, lote de outra empresa
	expect(t, c.upload("/v1/migracao-gestaoclick/lotes?tipo=pessoas&papel=cliente", "foto.png", []byte("\x89PNG\r\n")), 422)
	expect(t, c.upload("/v1/migracao-gestaoclick/lotes?tipo=pessoas&papel=cliente", "falso.xlsx", []byte("isto não é um xlsx")), 422)
	expect(t, c.upload("/v1/migracao-gestaoclick/lotes?tipo=pessoas&papel=cliente", "bin.csv", []byte("a;b\n1;\x00\x01\n")), 422)
	expect(t, c.upload("/v1/migracao-gestaoclick/lotes?tipo=pessoas", "x.csv", []byte("Nome\nA\n")), 422)
	expect(t, c.upload("/v1/migracao-gestaoclick/lotes?tipo=itens", "x.csv", []byte("Nome\nA\n")), 422)
	expect(t, c.upload("/v1/migracao-gestaoclick/lotes?tipo=contas", "x.csv", []byte("Nome\nA\n")), 422)
	expect(t, c.upload("/v1/migracao-gestaoclick/lotes?tipo=pessoas&papel=cliente", "so-cabecalho.csv", []byte("Nome\n")), 422)
	outra, _ := h.empresa("Migracao Outra")
	expect(t, outra.do("GET", "/v1/migracao-gestaoclick/lotes/"+id, nil), 404)
	expect(t, outra.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/previa", map[string]any{}), 404)
	expect(t, outra.do("GET", "/v1/migracao-gestaoclick/lotes/"+id+"/relatorio", nil), 404)
	expect(t, h.anon().do("GET", "/v1/migracao-gestaoclick/lotes", nil), 401)
}

const planilhaItens = `Código;Código de Barras;Nome;Grupo;Unidade;Preço de Custo;Valor de Venda;NCM;CEST;Origem
CAFE500;7891000100103;Café torrado 500 g;Mercearia;PCT;"12,50";"19,90";0901.21.00;;0
AGUA500;7894900011517;Água mineral 500 ml;Bebidas;GFA;"1,20";"2,50";22011000;;0
BISC130;;Biscoito recheado 130 g;Mercearia;PCT;"1,80";"3,49";19053100;;0
RUIM01;7891000100104;Produto com EAN errado;Mercearia;UN;"1,00";"2,00";;;0
`

func TestMigracaoItensGruposUnidadesEIdempotencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Itens")

	lote := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "produtos.csv", []byte(planilhaItens))
	id := lote["id"].(string)
	mapa := lote["mapeamento"].(map[string]any)
	if mapa["Código de Barras"] != "codigo_barras" || mapa["Preço de Custo"] != "custo" || mapa["Valor de Venda"] != "valor_venda" || mapa["Grupo"] != "grupo" {
		t.Fatalf("mapeamento sugerido: %v", mapa)
	}
	p := previaMigracao(t, c, id, nil)
	if num(p, "criar") != 3 || num(p, "com_erro") != 1 {
		t.Fatalf("prévia: %v", p)
	}
	e := p["erros"].([]any)[0].(map[string]any)
	if num(e, "linha") != 5 || e["coluna"] != "Código de Barras" || e["campo"] != "codigo_barras" {
		t.Fatalf("erro do EAN: %v", e)
	}
	// a prévia desfaz tudo, inclusive o grupo e a unidade criados no caminho
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-produtos", nil).JSON(&grupos)
	n0 := len(grupos)
	var unid []map[string]any
	c.do("GET", "/v1/unidades", nil).JSON(&unid)
	u0 := len(unid)
	if totalLista(t, c, "/v1/produtos") != 0 {
		t.Fatal("a prévia gravou produtos")
	}

	r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if num(r.M(), "criados") != 3 || num(r.M(), "atualizados") != 0 {
		t.Fatalf("lote: %v", r.M())
	}
	c.do("GET", "/v1/grupos-produtos", nil).JSON(&grupos)
	c.do("GET", "/v1/unidades", nil).JSON(&unid)
	if len(grupos) != n0+2 || len(unid) < u0+1 {
		t.Fatalf("grupos %d→%d, unidades %d→%d", n0, len(grupos), u0, len(unid))
	}
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/produtos?q=CAFE500", nil).JSON(&lista)
	if len(lista.Items) != 1 {
		t.Fatalf("café: %v", lista)
	}
	var cafe map[string]any
	c.do("GET", "/v1/produtos/"+lista.Items[0]["id"].(string), nil).JSON(&cafe)
	if cafe["codigo"] != "CAFE500" || cafe["codigo_barras"] != "7891000100103" || cafe["ncm"] != "09012100" || cafe["unidade_sigla"] != "PCT" || cafe["grupo_nome"] != "Mercearia" {
		t.Fatalf("produto migrado: %v", cafe)
	}
	precos := cafe["precos"].([]any)
	if len(precos) == 0 || precos[0].(map[string]any)["valor"] != "19.90" {
		t.Fatalf("preço de venda: %v", precos)
	}

	// sem a coluna Nome a planilha não roda
	lote2 := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "precos.csv", []byte("Código;Preço de Venda\nCAFE500;\"21,00\"\n"))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote2["id"].(string)+"/previa", map[string]any{"mapeamento": map[string]string{"Código": "codigo", "Preço de Venda": "valor_venda"}}), 422)

	// reimportar com o preço mudado: atualiza o que existe, sem duplicar e sem trocar os outros dados
	lote3 := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "completo.csv", []byte("Código;Nome;Valor de Venda\nCAFE500;Café torrado 500 g;\"21,00\"\nNOVO001;Produto novo;\"5,00\"\n"))
	p = previaMigracao(t, c, lote3["id"].(string), nil)
	if num(p, "criar") != 1 || num(p, "atualizar") != 1 || num(p, "com_erro") != 0 {
		t.Fatalf("prévia da atualização: %v", p)
	}
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote3["id"].(string)+"/confirmar", nil), 200)
	c.do("GET", "/v1/produtos/"+lista.Items[0]["id"].(string), nil).JSON(&cafe)
	if cafe["precos"].([]any)[0].(map[string]any)["valor"] != "21.00" || cafe["ncm"] != "09012100" || cafe["codigo_barras"] != "7891000100103" || cafe["grupo_nome"] != "Mercearia" {
		t.Fatalf("a atualização apagou dados que a planilha não trazia: %v", cafe)
	}
	if n := totalLista(t, c, "/v1/produtos"); n != 4 {
		t.Fatalf("produtos: %d (esperava 3 da primeira planilha + 1 novo)", n)
	}
}

const planilhaSaldos = `Código;Nome;Quantidade em Estoque;Custo
CAFE500;Café torrado 500 g;"48";"12,50"
AGUA500;Água mineral 500 ml;"1.200,5";
BISC130;Biscoito recheado 130 g;0;
FANTASMA;Produto que não existe;"3";
NEGATIVO;Saldo negativo;"-2";
`

func TestMigracaoSaldosPeloMovimentoDeEstoque(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Saldos")
	b := carregarBase(t, c)
	lote := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "produtos.csv", []byte(planilhaItens))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote["id"].(string)+"/confirmar", nil), 200)
	idDe := func(codigo string) string {
		var l struct {
			Items []map[string]any `json:"items"`
		}
		c.do("GET", "/v1/produtos?q="+codigo, nil).JSON(&l)
		if len(l.Items) != 1 {
			t.Fatalf("produto %s: %v", codigo, l)
		}
		return l.Items[0]["id"].(string)
	}
	cafe, agua := idDe("CAFE500"), idDe("AGUA500")

	l := lancaMigracao(t, c, "tipo=saldos&loja_id="+b.loja, "estoque.csv", latin1(planilhaSaldos))
	id := l["id"].(string)
	if l["mapeamento"].(map[string]any)["Quantidade em Estoque"] != "quantidade" {
		t.Fatalf("mapeamento: %v", l["mapeamento"])
	}
	p := previaMigracao(t, c, id, nil)
	if num(p, "criar") != 2 || num(p, "ignoradas") != 1 || num(p, "com_erro") != 2 {
		t.Fatalf("prévia dos saldos: %v", p)
	}
	if saldo(t, c, b.loja, cafe) != "0" {
		t.Fatalf("a prévia mexeu no estoque: %s", saldo(t, c, b.loja, cafe))
	}

	r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if num(r.M(), "criados") != 2 {
		t.Fatalf("lote: %v", r.M())
	}
	if saldo(t, c, b.loja, cafe) != "48" || saldo(t, c, b.loja, agua) != "1200.5" {
		t.Fatalf("saldos: café %s, água %s", saldo(t, c, b.loja, cafe), saldo(t, c, b.loja, agua))
	}
	// o saldo entrou como movimento de estoque com origem própria, e o custo informado foi para o histórico
	var origem string
	var custo string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT origem, app_casas(custo_unit,4)::text FROM estoque_movimentos WHERE item_id = $1::uuid`, cafe).Scan(&origem, &custo); err != nil {
		t.Fatal(err)
	}
	if origem != "migracao" || custo != "12.5000" && custo != "12.50" && custo != "12.5" {
		t.Fatalf("movimento do café: origem %q custo %q", origem, custo)
	}
	// a mesma planilha não entra duas vezes
	r = c.upload("/v1/migracao-gestaoclick/lotes?tipo=saldos&loja_id="+b.loja, "estoque.csv", latin1(planilhaSaldos))
	expect(t, r, 201) // enviar é permitido; recusa na prévia e na confirmação
	idDobro := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+idDobro+"/previa", map[string]any{}), 409)
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+idDobro+"/confirmar", nil), 409)
	// outra planilha com o mesmo produto: a linha é recusada, o saldo não dobra
	l2 := lancaMigracao(t, c, "tipo=saldos&loja_id="+b.loja, "estoque2.csv", []byte("Código;Quantidade\nCAFE500;10\n"))
	p = previaMigracao(t, c, l2["id"].(string), nil)
	if num(p, "criar") != 0 || num(p, "com_erro") != 1 || !strings.Contains(p["erros"].([]any)[0].(map[string]any)["mensagem"].(string), "já tem saldo migrado") {
		t.Fatalf("saldo em dobro: %v", p)
	}
	if saldo(t, c, b.loja, cafe) != "48" {
		t.Fatal("o saldo mudou")
	}
	// loja de outra empresa não vale
	outra, _ := h.empresa("Migracao Saldos B")
	bb := carregarBase(t, outra)
	l3 := lancaMigracao(t, c, "tipo=saldos&loja_id="+bb.loja, "estoque3.csv", []byte("Código;Quantidade\nAGUA500;1\n"))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+l3["id"].(string)+"/previa", map[string]any{}), 422)
}

// O custo da linha da planilha de saldos vira o custo próprio da loja (como na migração pela API); sem custo na linha, a loja segue no do
// cadastro. O café já custa 12,50 no cadastro: o custo da planilha (14,00) é o que a loja passa a ter.
func TestMigracaoSaldosPlanilhaDaCustoInicialDaLoja(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Saldos Custo")
	b := carregarBase(t, c)
	lote := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "produtos.csv", []byte(planilhaItens))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote["id"].(string)+"/confirmar", nil), 200)
	idDe := func(codigo string) string {
		var l struct {
			Items []map[string]any `json:"items"`
		}
		c.do("GET", "/v1/produtos?q="+codigo, nil).JSON(&l)
		if len(l.Items) != 1 {
			t.Fatalf("produto %s: %v", codigo, l)
		}
		return l.Items[0]["id"].(string)
	}
	cafe, agua := idDe("CAFE500"), idDe("AGUA500")
	l := lancaMigracao(t, c, "tipo=saldos&loja_id="+b.loja, "estoque.csv", []byte("Código;Quantidade;Custo\nCAFE500;10;\"14,00\"\nAGUA500;5;\n"))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+l["id"].(string)+"/confirmar", nil), 200)
	f := fichaDe(t, c, cafe, b.loja)
	if cu, proprio := f.custoNa(t, b.loja); cu != "14.0000" || !proprio {
		t.Fatalf("custo da loja do café: %s próprio=%v", cu, proprio)
	}
	if len(f.origens()) != 1 || f.origens()[0] != "inicial" {
		t.Fatalf("histórico do café: %v", f.origens())
	}
	if _, proprio := fichaDe(t, c, agua, b.loja).custoNa(t, b.loja); proprio {
		t.Fatal("a água, sem custo na planilha, não pode ganhar custo próprio")
	}
}

func TestMigracaoContasEmAbertoPeloFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Contas")
	lote := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "clientes.csv", latin1(planilhaClientes))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote["id"].(string)+"/confirmar", nil), 200)

	planilha := `Nº Documento;Cliente;CPF/CNPJ;Data de Emissão;Data de Vencimento;Valor Total;Descrição
1001;Mercadinho Bom Preço Ltda;04.221.987/0001-25;01/10/2026;15/11/2026;"1.250,40";Venda a prazo
1002;Ana Paula Ribeiro;529.982.247-25;05/10/2026;20/10/2026;"300,00";
1003;Ninguém Cadastrado;999.999.999-99;05/10/2026;20/10/2026;"10,00";
1004;Ana Paula Ribeiro;529.982.247-25;05/10/2026;32/13/2026;"abc";
`
	l := lancaMigracao(t, c, "tipo=contas&tipo_conta=receber", "receber.csv", latin1(planilha))
	id := l["id"].(string)
	m := l["mapeamento"].(map[string]any)
	if m["Data de Vencimento"] != "vencimento" || m["Valor Total"] != "valor" || m["CPF/CNPJ"] != "pessoa_documento" || m["Nº Documento"] != "numero_documento" {
		t.Fatalf("mapeamento: %v", m)
	}
	p := previaMigracao(t, c, id, nil)
	if num(p, "criar") != 2 || num(p, "com_erro") != 2 {
		t.Fatalf("prévia: %v", p)
	}
	var campos []string
	for _, e := range p["erros"].([]any) {
		em := e.(map[string]any)
		campos = append(campos, fmt.Sprintf("%v:%v", em["linha"], em["campo"]))
	}
	if strings.Join(campos, ",") != "4:pessoa_documento,5:valor,5:vencimento" {
		t.Fatalf("erros por linha e campo: %v", campos)
	}
	if n := totalLista(t, c, "/v1/financeiro/contas-a-receber"); n != 0 {
		t.Fatalf("a prévia gravou %d contas", n)
	}

	r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil)
	expect(t, r, 200)
	if num(r.M(), "criados") != 2 {
		t.Fatalf("lote: %v", r.M())
	}
	var contas struct {
		Total int
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/financeiro/contas-a-receber?per_page=50", nil).JSON(&contas)
	if contas.Total != 2 {
		t.Fatalf("contas a receber: %v", contas)
	}
	var achou bool
	for _, it := range contas.Items {
		if it["valor"] == "1250.40" {
			achou = true
			if it["vencimento"] != "2026-11-15" || !strings.Contains(it["descricao"].(string), "1001") || it["situacao_quitada"] == true {
				t.Fatalf("conta migrada: %v", it)
			}
		}
	}
	if !achou {
		t.Fatalf("conta de 1.250,40 não encontrada: %v", contas.Items)
	}

	// a mesma planilha, de novo: recusada; outra planilha com as mesmas contas: linhas recusadas, sem duplicar
	r = c.upload("/v1/migracao-gestaoclick/lotes?tipo=contas&tipo_conta=receber", "receber.csv", latin1(planilha))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+r.M()["id"].(string)+"/confirmar", nil), 409)
	l2 := lancaMigracao(t, c, "tipo=contas&tipo_conta=receber", "receber2.csv", latin1("Nº Documento;CPF/CNPJ;Data de Vencimento;Valor Total;Descrição\n1002;529.982.247-25;20/10/2026;300,00;\n"))
	p = previaMigracao(t, c, l2["id"].(string), nil)
	if num(p, "criar") != 0 || num(p, "com_erro") != 1 {
		t.Fatalf("conta repetida: %v", p)
	}
	if n := totalLista(t, c, "/v1/financeiro/contas-a-receber"); n != 2 {
		t.Fatalf("contas duplicadas: %d", n)
	}

	// a pagar: o mesmo arquivo para outro tipo de conta é outro lote (e o cliente não serve de fornecedor)
	l3 := lancaMigracao(t, c, "tipo=contas&tipo_conta=pagar", "pagar.csv", latin1(planilha))
	p = previaMigracao(t, c, l3["id"].(string), nil)
	if num(p, "criar") != 0 {
		t.Fatalf("clientes não são fornecedores: %v", p)
	}
}

func TestMigracaoMCPPrevia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao MCP")
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Leitura", "escopos": []string{"mcp:read"}})
	leitura := r.M()["chave"].(string)
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Escrita", "escopos": []string{"mcp:read", "mcp:write"}})
	escrita := r.M()["chave"].(string)
	ctx := context.Background()

	args := map[string]any{"tipo": "pessoas", "papel": "cliente", "conteudo_csv": planilhaClientes}
	sl, err := mcpSession(t, h, leitura)
	if err != nil {
		t.Fatal(err)
	}
	defer sl.Close()
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "previa_migracao_gestaoclick", Arguments: args})
	if err == nil && !res.IsError {
		t.Fatal("chave só de leitura não deveria rodar a prévia da migração")
	}

	s, err := mcpSession(t, h, escrita)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "previa_migracao_gestaoclick", Arguments: args})
	if err != nil || res.IsError {
		t.Fatalf("previa_migracao_gestaoclick: %v %v", err, res)
	}
	texto := textoMCP(res)
	for _, quer := range []string{`"criar":2`, `"com_erro":1`, "CPF inválido"} {
		if !strings.Contains(texto, quer) {
			t.Fatalf("prévia pelo MCP sem %s: %s", quer, texto)
		}
	}
	if n := totalLista(t, c, "/v1/clientes"); n != 0 {
		t.Fatalf("a prévia pelo MCP gravou %d clientes", n)
	}
	var hist []map[string]any
	c.do("GET", "/v1/migracao-gestaoclick/lotes", nil).JSON(&hist)
	if len(hist) != 0 {
		t.Fatal("a prévia direta não deveria guardar lote")
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "previa_migracao_gestaoclick", Arguments: map[string]any{"tipo": "pessoas", "conteudo_csv": planilhaClientes}})
	if !res.IsError {
		t.Fatal("sem o papel deveria recusar")
	}
}

func TestIsolamentoMigracao(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Migracao Iso A")
	b, _ := h.empresa("Migracao Iso B")
	ba := carregarBase(t, a)
	bb := carregarBase(t, b)
	l := lancaMigracao(t, a, "tipo=pessoas&papel=cliente", "c.csv", latin1(planilhaClientes))
	expect(t, a.do("POST", "/v1/migracao-gestaoclick/lotes/"+l["id"].(string)+"/confirmar", nil), 200)

	var hist []map[string]any
	b.do("GET", "/v1/migracao-gestaoclick/lotes", nil).JSON(&hist)
	if len(hist) != 0 {
		t.Fatal("B viu lotes da A")
	}
	expect(t, b.do("GET", "/v1/migracao-gestaoclick/lotes/"+l["id"].(string), nil), 404)
	expect(t, b.do("POST", "/v1/migracao-gestaoclick/lotes/"+l["id"].(string)+"/confirmar", nil), 404)

	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM migracoes`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS falhou em migracoes: %d linhas sem tenant", n)
	}
	// no banco: um lote da B não pode apontar para loja da A
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Migracao Iso B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO migracoes (id, tenant_id, tipo, arquivo, chave, loja_id) VALUES (gen_random_uuid(), $1, 'saldos', 'x.csv', 'x', $2)`, tenantB, ba.loja)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO migracoes (id, tenant_id, tipo, arquivo, chave, loja_id) VALUES (gen_random_uuid(), $1, 'saldos', 'x.csv', 'x', $2)`, tenantB, bb.loja)
	if err != nil {
		t.Fatalf("a própria loja deveria valer: %v", err)
	}
}
