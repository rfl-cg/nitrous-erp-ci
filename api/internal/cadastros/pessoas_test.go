package cadastros

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/num"
)

// TEST-102: colunasPessoa, comandosGravar e comandosNova. O SQL só leva nome de coluna do conjunto fechado do pacote; todo valor
// do usuário vai em argumento ($n), na mesma ordem das colunas.

// colunasForaDaTabela: campos do PessoaInput que NÃO são coluna de pessoas escrita por colunasPessoa (têm comando próprio, tabela
// filha ou nunca são gravados). Um campo novo do PessoaInput que não esteja aqui nem em colunasPessoa reprova o teste:
// quem o cria decide para onde ele vai.
var colunasForaDaTabela = map[string]string{
	"aviso_venda": "comandoAviso", "venda_situacao": "comandoRestricaoDe", "venda_motivo": "comandoRestricaoDe", "venda_libera_em": "comandoRestricaoDe",
	"venda_codigo_gerente": "só confere o gerente", "condicao_pagamento_id": "comandoCondicao", "compra_situacao": "comandoCompraSituacao",
	"compra_motivo": "comandoCompraSituacao", "compra_libera_em": "comandoCompraSituacao", "matriz_id": "comandoMatriz",
	"enderecos": "pessoa_enderecos", "contatos": "pessoa_contatos",
}

// tagsDoPessoaInput lê os nomes json do PessoaInput por reflexão.
func tagsDoPessoaInput(t *testing.T) map[string]bool {
	t.Helper()
	tags := map[string]bool{}
	rt := reflect.TypeOf(PessoaInput{})
	for i := 0; i < rt.NumField(); i++ {
		nome := strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]
		if nome == "" || nome == "-" {
			t.Fatalf("campo %s sem tag json", rt.Field(i).Name)
		}
		tags[nome] = true
	}
	return tags
}

func pessoaPreenchida() PessoaInput {
	return PessoaInput{
		TipoPessoa: "PJ", Ativo: pbool(false), Nome: "Nome N", RazaoSocial: "Razão R", Documento: "11222333000181", RG: "RG1",
		DataNascimento: "1990-02-03", IE: "IE1", IEIsento: true, OrgaoPublico: pbool(true), TipoContribuinte: pint(2), IM: "IM1", Suframa: "SU1",
		Responsavel: "Resp", Email: "e@nitrous.test", Telefone: "(11) 1111-1111", Celular: "(11) 22222-2222", Fax: "FX", Site: "s.nitrous.test", Pais: "BR",
		LimiteCredito: num.Ptr("1500.00"), PermiteExcederLimite: true, Observacoes: "Obs", CamposExtras: map[string]any{"k": "v"},
	}
}

func TestColunasPessoaSoColunasDoConjunto(t *testing.T) {
	tags := tagsDoPessoaInput(t)
	cols, vals := colunasPessoa(7, pessoaPreenchida())
	if len(cols) != len(vals) {
		t.Fatalf("colunas (%d) e valores (%d) têm de andar juntos", len(cols), len(vals))
	}
	visto := map[string]bool{}
	for _, c := range cols {
		if visto[c] {
			t.Errorf("coluna repetida: %q (o UPDATE e o INSERT falhariam)", c)
		}
		visto[c] = true
		if c != "busca" && !tags[c] {
			t.Errorf("coluna %q não vem do PessoaInput nem é «busca»", c)
		}
		if _, fora := colunasForaDaTabela[c]; fora {
			t.Errorf("coluna %q é de outro comando", c)
		}
		if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(c) {
			t.Errorf("nome de coluna fora do padrão: %q", c)
		}
	}
	// o contrário: todo campo do PessoaInput ou é coluna ou está justificado em colunasForaDaTabela
	for tag := range tags {
		_, fora := colunasForaDaTabela[tag]
		if visto[tag] == fora {
			t.Errorf("campo %q: coluna=%v, justificado fora=%v (deve ser exatamente um dos dois)", tag, visto[tag], fora)
		}
	}
	if !visto["busca"] {
		t.Error("o índice de busca («busca») tem de ser gravado junto")
	}
	if len(cols) != len(tags)-len(colunasForaDaTabela)+1 {
		t.Errorf("%d colunas; esperava %d campos de tabela + busca", len(cols), len(tags)-len(colunasForaDaTabela))
	}
}

func TestColunasPessoaValores(t *testing.T) {
	in := pessoaPreenchida()
	cols, vals := colunasPessoa(7, in)
	mp := map[string]any{}
	for i, c := range cols {
		mp[c] = vals[i]
	}
	str := func(v any) string {
		p, ok := v.(*string)
		if !ok {
			t.Fatalf("valor %#v não é *string", v)
		}
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	for col, want := range map[string]string{
		"razao_social": "Razão R", "documento": "11222333000181", "rg": "RG1", "data_nascimento": "1990-02-03", "ie": "IE1", "im": "IM1",
		"suframa": "SU1", "responsavel": "Resp", "email": "e@nitrous.test", "telefone": "(11) 1111-1111", "celular": "(11) 22222-2222",
		"fax": "FX", "site": "s.nitrous.test", "observacoes": "Obs",
	} {
		if got := str(mp[col]); got != want {
			t.Errorf("%s = %q, quer %q", col, got, want)
		}
	}
	if mp["tipo_pessoa"] != "PJ" || mp["nome"] != "Nome N" || mp["pais"] != "BR" || mp["ie_isento"] != true || mp["permite_exceder_limite"] != true {
		t.Errorf("campos simples errados: %v", mp)
	}
	if mp["ativo"] != false {
		t.Errorf("ativo = %v, quer false", mp["ativo"])
	}
	if p, ok := mp["tipo_contribuinte"].(*int); !ok || *p != 2 {
		t.Errorf("tipo_contribuinte = %#v", mp["tipo_contribuinte"])
	}
	if p, ok := mp["limite_credito"].(*string); !ok || *p != "1500.00" {
		t.Errorf("limite_credito = %#v", mp["limite_credito"])
	}
	if b, ok := mp["campos_extras"].([]byte); !ok || string(b) != `{"k":"v"}` {
		t.Errorf("campos_extras = %#v", mp["campos_extras"])
	}
	if b, ok := mp["busca"].(string); !ok || !strings.Contains(b, "nome n") || !strings.Contains(b, "razao r") || !strings.HasSuffix(b, " 7") {
		t.Errorf("busca = %#v (esperava nome e razão normalizados e o código 7 no fim)", mp["busca"])
	}
}

func TestColunasPessoaVaziosViramNulo(t *testing.T) {
	cols, vals := colunasPessoa(1, PessoaInput{TipoPessoa: "PF", Nome: "N", RazaoSocial: "  ", Documento: " ", Email: "\t"})
	mp := map[string]any{}
	for i, c := range cols {
		mp[c] = vals[i]
	}
	for _, c := range []string{"razao_social", "documento", "rg", "ie", "im", "suframa", "responsavel", "email", "telefone", "celular", "fax", "site", "observacoes"} {
		if p, ok := mp[c].(*string); !ok || p != nil {
			t.Errorf("%s vazio deveria gravar NULL, veio %#v", c, mp[c])
		}
	}
	if p, ok := mp["data_nascimento"].(*string); !ok || p != nil {
		t.Errorf("data_nascimento vazia deveria gravar NULL, veio %#v", mp["data_nascimento"])
	}
	if mp["ativo"] != true {
		t.Errorf("ativo omitido vale true, veio %v", mp["ativo"])
	}
	if b, _ := mp["campos_extras"].([]byte); string(b) != "{}" {
		t.Errorf("campos_extras nulo grava {}, veio %q", b)
	}
	if _, ok := mp["orgao_publico"]; ok {
		t.Error("orgao_publico omitido mantém o atual: a coluna nem entra")
	}
	// sem orgao_publico: todo campo de coluna do PessoaInput menos ele, mais a «busca» (o número não é fixo: acompanha o PessoaInput)
	if got, want := len(cols), len(tagsDoPessoaInput(t))-len(colunasForaDaTabela); got != want {
		t.Errorf("sem orgao_publico são %d colunas, vieram %d", want, got)
	}
	cols, vals = colunasPessoa(1, PessoaInput{OrgaoPublico: pbool(false)})
	if n := len(cols); cols[n-1] != "orgao_publico" || vals[n-1] != false {
		t.Errorf("orgao_publico=false entra no fim com o valor false: %v %v", cols[n-1], vals[n-1])
	}
}

var (
	reAtrib    = regexp.MustCompile(`([a-z_]+)=(\$\d+)(::numeric)?`)
	reMarcador = regexp.MustCompile(`\$(\d+)`)
)

func TestComandosGravarSQLNaOrdemDosArgumentos(t *testing.T) {
	id := uuid.MustParse("00000000-0000-7000-8000-0000000000a1")
	in := pessoaPreenchida()
	cols, vals := colunasPessoa(9, in)
	cs := comandosGravar(id, 9, in)
	if len(cs) != 3 {
		t.Fatalf("sem avisos, condição, compra, matriz, restrição, endereços e contatos: UPDATE + 2 DELETE; vieram %d comandos", len(cs))
	}
	up := cs[0]
	if !strings.HasPrefix(up.sql, "UPDATE pessoas SET ") || !strings.HasSuffix(up.sql, ", updated_at=now() WHERE id=$1") {
		t.Fatalf("sql = %q", up.sql)
	}
	conjunto := up.sql[len("UPDATE pessoas SET "):strings.Index(up.sql, ", updated_at=now()")]
	atribs := reAtrib.FindAllStringSubmatch(conjunto, -1)
	if len(atribs) != len(cols) || strings.Count(conjunto, "=") != len(cols) {
		t.Fatalf("%d atribuições para %d colunas: %s", len(atribs), len(cols), conjunto)
	}
	if len(up.args) != len(cols)+1 || up.args[0] != id {
		t.Fatalf("args = %d, quer %d com o id primeiro", len(up.args), len(cols)+1)
	}
	for i, a := range atribs {
		if a[1] != cols[i] {
			t.Errorf("atribuição %d é da coluna %q, quer %q", i, a[1], cols[i])
		}
		if a[2] != "$"+strconv.Itoa(i+2) {
			t.Errorf("coluna %s usa %s, quer $%d (o $1 é o id)", a[1], a[2], i+2)
		}
		if (a[3] == "::numeric") != (a[1] == "limite_credito") {
			t.Errorf("coluna %s: cast %q (só limite_credito leva ::numeric)", a[1], a[3])
		}
		if !reflect.DeepEqual(up.args[i+1], vals[i]) {
			t.Errorf("args[%d] = %#v não é o valor de %s (%#v)", i+1, up.args[i+1], a[1], vals[i])
		}
	}
	if cs[1].sql != `DELETE FROM pessoa_enderecos WHERE pessoa_id = $1` || cs[2].sql != `DELETE FROM pessoa_contatos WHERE pessoa_id = $1` {
		t.Errorf("os dois últimos comandos trocam endereços e contatos: %q / %q", cs[1].sql, cs[2].sql)
	}
	for _, c := range cs[1:] {
		if len(c.args) != 1 || c.args[0] != id {
			t.Errorf("args do DELETE = %v", c.args)
		}
	}
}

func TestComandosNovaSQLNaOrdemDosArgumentos(t *testing.T) {
	id := uuid.MustParse("00000000-0000-7000-8000-0000000000a2")
	criador := uuid.MustParse("00000000-0000-7000-8000-0000000000a3")
	in := pessoaPreenchida()
	cols, vals := colunasPessoa(11, in)
	cs := comandosNova(id, Fornecedor, 11, &criador, in)
	if len(cs) != 1 {
		t.Fatalf("sem avisos, condição, compra, matriz, endereços e contatos é só o INSERT; vieram %d", len(cs))
	}
	c := cs[0]
	const ini = "INSERT INTO pessoas (id, tenant_id, papel, codigo, created_by, "
	const meio = ") VALUES ($1, app_tenant(), $2, $3, $4, "
	if !strings.HasPrefix(c.sql, ini) || !strings.HasSuffix(c.sql, ")") || strings.Count(c.sql, meio) != 1 {
		t.Fatalf("sql = %q", c.sql)
	}
	partes := strings.SplitN(strings.TrimSuffix(strings.TrimPrefix(c.sql, ini), ")"), meio, 2)
	nomes := strings.Split(partes[0], ", ")
	marcs := strings.Split(partes[1], ", ")
	if !reflect.DeepEqual(nomes, cols) {
		t.Fatalf("colunas do INSERT = %v, quer %v", nomes, cols)
	}
	if len(marcs) != len(cols) {
		t.Fatalf("%d valores para %d colunas", len(marcs), len(cols))
	}
	if len(c.args) != 4+len(cols) {
		t.Fatalf("args = %d, quer %d ($1..$4 fixos + uma por coluna)", len(c.args), 4+len(cols))
	}
	if c.args[0] != id || c.args[1] != "fornecedor" || c.args[2] != int64(11) {
		t.Errorf("$1..$3 = %v %v %v", c.args[0], c.args[1], c.args[2])
	}
	if p, ok := c.args[3].(*uuid.UUID); !ok || p == nil || *p != criador {
		t.Errorf("$4 deveria ser o criador, veio %#v", c.args[3])
	}
	for i, col := range cols {
		want := "$" + strconv.Itoa(i+5)
		if col == "limite_credito" {
			want += "::numeric"
		}
		if marcs[i] != want {
			t.Errorf("coluna %s usa %q, quer %q", col, marcs[i], want)
		}
		if !reflect.DeepEqual(c.args[4+i], vals[i]) {
			t.Errorf("args[%d] = %#v não é o valor de %s", 4+i, c.args[4+i], col)
		}
	}
	// sem criador (importação por API sem usuário): $4 é um ponteiro nulo, não some da lista
	cs = comandosNova(id, Cliente, 1, nil, PessoaInput{TipoPessoa: "PF", Nome: "N"})
	if p, ok := cs[0].args[3].(*uuid.UUID); !ok || p != nil || cs[0].args[1] != "cliente" {
		t.Errorf("sem criador: $2=%v $4=%#v", cs[0].args[1], cs[0].args[3])
	}
}

// Valor hostil só pode aparecer nos argumentos; o texto do SQL é o mesmo para qualquer entrada (o plano preparado também).
func TestComandosPessoaValorDoUsuarioNuncaViraSQL(t *testing.T) {
	const hostil = "x'; DROP TABLE pessoas;--"
	id := uuid.MustParse("00000000-0000-7000-8000-0000000000a4")
	in := PessoaInput{
		TipoPessoa: "PF", Nome: hostil, RazaoSocial: hostil, Documento: hostil, RG: hostil, DataNascimento: hostil, IE: hostil, IM: hostil, Suframa: hostil,
		Responsavel: hostil, Email: hostil, Telefone: hostil, Celular: hostil, Fax: hostil, Site: hostil, Pais: hostil, Observacoes: hostil,
		LimiteCredito: num.Ptr(hostil), CamposExtras: map[string]any{hostil: hostil}, AvisoVenda: num.Ptr(hostil), VendaSituacao: num.Ptr(hostil),
		VendaMotivo: num.Ptr(hostil), VendaLiberaEm: num.Ptr(hostil), CompraSituacao: num.Ptr(hostil), CompraMotivo: num.Ptr(hostil), CompraLiberaEm: num.Ptr(hostil),
		CondicaoPagamentoID: num.Ptr(hostil), MatrizID: num.Ptr(hostil),
		Enderecos: []Endereco{{Logradouro: hostil, Cidade: hostil, UF: hostil, CEP: hostil, Bairro: hostil}},
		Contatos:  []Contato{{Nome: hostil, Valor: hostil, Observacao: hostil}},
	}
	limpo := PessoaInput{TipoPessoa: "PF", Nome: "N"}
	todos := map[string][]comando{
		"gravar": comandosGravar(id, 1, in),
		"nova":   comandosNova(id, Cliente, 1, nil, in),
	}
	for nome, cs := range todos {
		for i, c := range cs {
			if strings.Contains(c.sql, hostil) || strings.Contains(c.sql, "DROP") || strings.Contains(c.sql, ";") {
				t.Errorf("%s[%d]: valor do usuário foi parar no SQL: %s", nome, i, c.sql)
			}
			// todo $n do SQL tem argumento, e todo argumento (além do $1) é usado
			usados := map[int]bool{}
			for _, m := range reMarcador.FindAllStringSubmatch(c.sql, -1) {
				n, _ := strconv.Atoi(m[1])
				usados[n] = true
				if n < 1 || n > len(c.args) {
					t.Errorf("%s[%d]: $%d sem argumento (%d args)", nome, i, n, len(c.args))
				}
			}
			for n := 1; n <= len(c.args); n++ {
				if !usados[n] {
					t.Errorf("%s[%d]: argumento $%d não é usado no SQL: %s", nome, i, n, c.sql)
				}
			}
		}
	}
	// o texto do SQL das duas gravações principais não depende do conteúdo
	a, b := comandosGravar(id, 1, limpo), comandosGravar(id, 1, PessoaInput{TipoPessoa: "PF", Nome: hostil})
	if a[0].sql != b[0].sql {
		t.Errorf("o UPDATE mudou conforme o valor:\n%s\n%s", a[0].sql, b[0].sql)
	}
	// a chave hostil de campos_extras só existe dentro do JSON (argumento)
	_, vals := colunasPessoa(1, in)
	var extras map[string]any
	for _, v := range vals {
		if b, ok := v.([]byte); ok {
			if err := json.Unmarshal(b, &extras); err != nil {
				t.Fatal(err)
			}
		}
	}
	if extras[hostil] != hostil {
		t.Errorf("campos_extras = %v", extras)
	}
}

// Comandos opcionais entram só quando a entrada os traz, na ordem do código: aviso, condição, compra, matriz, restrição (só na
// edição), endereços, contatos.
func TestComandosGravarOpcionaisNaOrdem(t *testing.T) {
	id := uuid.MustParse("00000000-0000-7000-8000-0000000000a5")
	in := PessoaInput{TipoPessoa: "PJ", Nome: "N", AvisoVenda: num.Ptr("a"), CondicaoPagamentoID: num.Ptr(""), CompraSituacao: num.Ptr("liberado"), MatrizID: num.Ptr(""),
		VendaSituacao: num.Ptr("liberado"), Enderecos: []Endereco{{Logradouro: "R"}, {Logradouro: "S"}}, Contatos: []Contato{{Nome: "C", Valor: " v "}}}
	prefixos := func(cs []comando) []string {
		var out []string
		for _, c := range cs {
			out = append(out, strings.Join(strings.Fields(c.sql)[:3], " "))
		}
		return out
	}
	gravar := prefixos(comandosGravar(id, 1, in))
	wantG := []string{"UPDATE pessoas SET", "UPDATE pessoas SET", "UPDATE pessoas SET", "UPDATE pessoas SET", "UPDATE pessoas SET", "UPDATE pessoas SET",
		"DELETE FROM pessoa_enderecos", "INSERT INTO pessoa_enderecos", "INSERT INTO pessoa_enderecos", "DELETE FROM pessoa_contatos", "INSERT INTO pessoa_contatos"}
	if !reflect.DeepEqual(gravar, wantG) {
		t.Errorf("gravar = %v\n quer %v", gravar, wantG)
	}
	nova := prefixos(comandosNova(id, Cliente, 1, nil, in))
	wantN := []string{"INSERT INTO pessoas", "UPDATE pessoas SET", "UPDATE pessoas SET", "UPDATE pessoas SET", "UPDATE pessoas SET",
		"INSERT INTO pessoa_enderecos", "INSERT INTO pessoa_enderecos", "INSERT INTO pessoa_contatos"}
	if !reflect.DeepEqual(nova, wantN) {
		t.Errorf("nova = %v\n quer %v", nova, wantN)
	}
	// o valor do contato é aparado e a ordem é o índice na lista
	c := comandosGravar(id, 1, in)
	ult := c[len(c)-1]
	if ult.args[4] != "v" || ult.args[6] != 0 {
		t.Errorf("contato: valor=%v ordem=%v", ult.args[4], ult.args[6])
	}
	if e := c[len(c)-3]; e.args[len(e.args)-1] != 1 {
		t.Errorf("a ordem do segundo endereço é 1, veio %v", e.args[len(e.args)-1])
	}
}
