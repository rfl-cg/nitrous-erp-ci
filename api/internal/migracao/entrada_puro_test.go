package migracao

// TEST-127: o que decide o que é gravado na migração por planilha (mapeamento, linha de pessoa e erros do relatório). Sem banco.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

func TestValidarMapa(t *testing.T) {
	const faltaContas = "Vincule colunas aos campos Vencimento e Valor."
	const faltaChave = "Vincule uma coluna ao código interno ou ao código de barras do produto."
	colunas := []string{"A", "B", "C"}
	casos := []struct {
		nome    string
		tipo    Tipo
		mapa    map[string]string
		quer    map[string]string
		querErr string
	}{
		{"pessoas por nome", Pessoas, map[string]string{"A": "nome", "B": "documento", "C": ""}, map[string]string{"A": "nome", "B": "documento"}, ""},
		{"pessoas por razão social", Pessoas, map[string]string{"A": "razao_social"}, map[string]string{"A": "razao_social"}, ""},
		{"pessoas sem nome", Pessoas, map[string]string{"A": "documento"}, nil, "Vincule uma coluna ao campo Nome ou Razão social."},
		{"itens", Itens, map[string]string{"A": "nome"}, map[string]string{"A": "nome"}, ""},
		{"itens sem nome", Itens, map[string]string{"A": "codigo"}, nil, "Vincule uma coluna ao campo Nome."},
		{"saldos por código", Saldos, map[string]string{"A": "quantidade", "B": "codigo"}, map[string]string{"A": "quantidade", "B": "codigo"}, ""},
		{"saldos por EAN", Saldos, map[string]string{"A": "quantidade", "B": "codigo_barras"}, map[string]string{"A": "quantidade", "B": "codigo_barras"}, ""},
		{"saldos sem quantidade", Saldos, map[string]string{"B": "codigo"}, nil, "Vincule uma coluna ao campo Quantidade em estoque."},
		{"saldos sem chave do produto", Saldos, map[string]string{"A": "quantidade", "B": "nome"}, nil, faltaChave},
		{"contas", Contas, map[string]string{"A": "vencimento", "B": "valor"}, map[string]string{"A": "vencimento", "B": "valor"}, ""},
		{"contas sem valor", Contas, map[string]string{"A": "vencimento"}, nil, faltaContas},
		{"contas sem vencimento", Contas, map[string]string{"B": "valor"}, nil, faltaContas},
		{"coluna que não existe", Itens, map[string]string{"Z": "nome"}, nil, `A coluna "Z" não está na planilha.`},
		{"campo de outro tipo", Itens, map[string]string{"A": "nome", "B": "vencimento"}, nil, `O campo "vencimento" não existe para este tipo de planilha.`},
		{"campo lixo", Pessoas, map[string]string{"A": "nome", "B": "'; drop"}, nil, `O campo "'; drop" não existe para este tipo de planilha.`},
		{"campo repetido", Itens, map[string]string{"A": "nome", "B": "nome"}, nil, "Cada campo pode ser vinculado a apenas uma coluna."},
		{"mapa vazio", Contas, nil, nil, faltaContas},
		{"tipo desconhecido", Tipo("outro"), map[string]string{"A": "nome"}, nil, `O campo "nome" não existe para este tipo de planilha.`},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got, err := validarMapa(c.tipo, colunas, c.mapa)
			if c.querErr == "" {
				if err != nil || !reflect.DeepEqual(got, c.quer) {
					t.Fatalf("got=%v err=%v, queria %v", got, err, c.quer)
				}
				return
			}
			ae, ok := apperr.As(err)
			if !ok || ae.Kind != apperr.KindInvalid || ae.Fields["mapeamento"] != c.querErr || got != nil {
				t.Fatalf("got=%v err=%v, queria «%s» em mapeamento", got, err, c.querErr)
			}
		})
	}
}

func TestErrosDeCamposDoService(t *testing.T) {
	e := &execucao{porCampo: map[string]string{"nome": "Nome", "unidade": "Un", "grupo": "Grupo", "comissao": "Comissão", "pessoa_nome": "Cliente", "cep": "CEP", "descricao": "Histórico"}}
	err := fmt.Errorf("gravar: %w", apperr.Invalid(map[string]string{ // embrulhado continua sendo lido
		"unidade_id": "u", "comissao_pct": "c", "grupo_id": "g", "pessoa_id": "p", "enderecos[0].cep": "e", "plano_conta_id": "pl",
		"contatos[3]": "ct", "sem_coluna": "s",
	}))
	// na ordem alfabética das chaves que vieram do service
	quer := []ErroMigracao{
		{Linha: 7, Coluna: "Comissão", Campo: "comissao", Mensagem: "c", Ref: "r"},
		{Linha: 7, Coluna: "", Campo: "contatos", Mensagem: "ct", Ref: "r"},
		{Linha: 7, Coluna: "CEP", Campo: "cep", Mensagem: "e", Ref: "r"},
		{Linha: 7, Coluna: "Grupo", Campo: "grupo", Mensagem: "g", Ref: "r"},
		{Linha: 7, Coluna: "Cliente", Campo: "pessoa_nome", Mensagem: "p", Ref: "r"},
		{Linha: 7, Coluna: "Histórico", Campo: "descricao", Mensagem: "pl", Ref: "r"},
		{Linha: 7, Coluna: "", Campo: "sem_coluna", Mensagem: "s", Ref: "r"},
		{Linha: 7, Coluna: "Un", Campo: "unidade", Mensagem: "u", Ref: "r"},
	}
	if got := e.errosDe(context.Background(), 7, "r", err); !reflect.DeepEqual(got, quer) {
		t.Fatalf("got  %+v\nquer %+v", got, quer)
	}
}

func TestErrosDeSemCampoEInesperado(t *testing.T) {
	e := &execucao{}
	got := e.errosDe(context.Background(), 2, "r", apperr.Conflict("Já existe."))
	if quer := []ErroMigracao{{Linha: 2, Mensagem: "Já existe.", Ref: "r"}}; !reflect.DeepEqual(got, quer) {
		t.Fatalf("regra sem campo: %+v", got)
	}
	// o detalhe de um erro de infraestrutura não vai para o relatório que a pessoa baixa
	got = e.errosDe(context.Background(), 3, "r", errors.New(`pq: duplicate key value violates constraint "x" (segredo-interno)`))
	quer := []ErroMigracao{{Linha: 3, Mensagem: "Não foi possível salvar esta linha (erro inesperado). Tente novamente; se o erro persistir, avise o suporte.", Ref: "r"}}
	if !reflect.DeepEqual(got, quer) {
		t.Fatalf("erro inesperado: %+v", got)
	}
}

// O erro de um item de lista aponta a coluna que o preencheu: o preço da tabela é o «valor_venda» e o contato tem as colunas
// próprias, não a do nome da pessoa (ROB-142).
func TestErrosDeItemDeListaApontamAColuna(t *testing.T) {
	e := &execucao{porCampo: map[string]string{"valor_venda": "Preço de venda", "nome": "Nome do cliente", "contato_nome": "Contato", "contato_valor": "Telefone do contato"}}
	got := e.errosDe(context.Background(), 2, "r", apperr.Invalid(map[string]string{"contatos[0].nome": "n", "contatos[0].valor": "v", "precos[0].valor": "p"}))
	quer := []ErroMigracao{
		{Linha: 2, Coluna: "Contato", Campo: "contato_nome", Mensagem: "n", Ref: "r"},
		{Linha: 2, Coluna: "Telefone do contato", Campo: "contato_valor", Mensagem: "v", Ref: "r"},
		{Linha: 2, Coluna: "Preço de venda", Campo: "valor_venda", Mensagem: "p", Ref: "r"},
	}
	if !reflect.DeepEqual(got, quer) {
		t.Fatalf("got %+v", got)
	}
}

func TestEntradaPessoaCompleta(t *testing.T) {
	v := map[string]string{
		"nome": "Cliente Teste", "documento": "529.982.247-25", "data_nascimento": "05/03/1990", "email": "cliente@nitrous.test",
		"limite_credito": "R$ 1.234,50", "ativo": "Não", "contato_nome": "Contato Teste", "contato_valor": "contato@nitrous.test",
		"cep": "01001-000", "logradouro": "Rua de Teste", "numero": "10", "cidade": "São Paulo", "uf": "SP",
	}
	got, err := (&execucao{}).entradaPessoa(v)
	if err != nil {
		t.Fatal(err)
	}
	quer := cadastros.PessoaInput{
		TipoPessoa: "PF", Nome: "Cliente Teste", Documento: "529.982.247-25", DataNascimento: "1990-03-05", Email: "cliente@nitrous.test",
		LimiteCredito: num.Ptr("1234.50"), Ativo: num.Ptr(false),
		Contatos:  []cadastros.Contato{{Nome: "Contato Teste", Valor: "contato@nitrous.test"}},
		Enderecos: []cadastros.Endereco{{Principal: true, CEP: "01001-000", Logradouro: "Rua de Teste", Numero: "10", Cidade: "São Paulo", UF: "SP"}},
	}
	if !reflect.DeepEqual(got, quer) {
		t.Fatalf("got  %+v\nquer %+v", got, quer)
	}
}

func TestEntradaPessoaFaltasELixo(t *testing.T) {
	// sem nome vale a razão social; ativo ilegível não muda o cadastro; contato sem valor não entra
	got, err := (&execucao{}).entradaPessoa(map[string]string{"razao_social": "Empresa Teste Ltda", "documento": "11.222.333/0001-81", "ativo": "talvez", "contato_nome": "Sem telefone"})
	if err != nil {
		t.Fatal(err)
	}
	quer := cadastros.PessoaInput{TipoPessoa: "PJ", Nome: "Empresa Teste Ltda", RazaoSocial: "Empresa Teste Ltda", Documento: "11.222.333/0001-81"}
	if !reflect.DeepEqual(got, quer) {
		t.Fatalf("got  %+v\nquer %+v", got, quer)
	}
	// data em número de série do Excel (32874 = 01/01/1990)
	if got, err = (&execucao{}).entradaPessoa(map[string]string{"nome": "x", "data_nascimento": "32874"}); err != nil || got.DataNascimento != "1990-01-01" {
		t.Fatalf("data em série: %q %v", got.DataNascimento, err)
	}
	for _, ruim := range []string{"31/02/2026", "ontem", "99999999"} {
		got, err := (&execucao{}).entradaPessoa(map[string]string{"nome": "x", "data_nascimento": ruim})
		ae, ok := apperr.As(err)
		if !ok || !strings.Contains(ae.Fields["data_nascimento"], ruim) || got.Nome != "" {
			t.Errorf("%q: got=%+v err=%v", ruim, got, err)
		}
	}
}

// ROB-142: o limite com ponto decimal não perde o ponto (o XLSX é lido pelo valor cru da célula), e «1.500» sem vírgula é milhar.
func TestEntradaPessoaLimiteDeCredito(t *testing.T) {
	for celula, gravado := range map[string]string{"1500.5": "1500.5", "0.75": "0.75", "1500.00": "1500.00", "1.500": "1500", "1.500,50": "1500.50", "R$ 1.234.567": "1234567", "1.5": "1.5"} {
		got, err := (&execucao{}).entradaPessoa(map[string]string{"nome": "x", "limite_credito": celula})
		if err != nil || got.LimiteCredito == nil || *got.LimiteCredito != gravado {
			t.Errorf("%q: limite=%q err=%v (queria %s)", celula, num.Str(got.LimiteCredito), err, gravado)
		}
	}
}

// O arquivo de verdade: célula numérica e texto do mesmo XLSX, e o mesmo limite em CSV (ROB-142).
func TestLimiteDeCreditoDoArquivo(t *testing.T) {
	x := excelize.NewFile()
	defer x.Close()
	celulas := []struct {
		valor any
		quer  string
	}{{1500.5, "1500.5"}, {0.75, "0.75"}, {1500, "1500"}, {1.125, "1.125"}, {150000.25, "150000.25"}, {"1.500,50", "1500.50"}, {"1500.50", "1500.50"}, {"1.500", "1500"}}
	_ = x.SetSheetRow("Sheet1", "A1", &[]any{"Nome", "Limite de crédito"})
	csv := "Nome;Limite de crédito\n"
	for i, c := range celulas {
		_ = x.SetSheetRow("Sheet1", fmt.Sprintf("A%d", i+2), &[]any{"Cliente", c.valor})
	}
	var buf bytes.Buffer
	if err := x.Write(&buf); err != nil {
		t.Fatal(err)
	}
	ler := func(arquivo string, data []byte) []string {
		rows, err := lerArquivo(arquivo, data)
		if err != nil {
			t.Fatal(err)
		}
		e := &execucao{l: lote{LoteMigracao: LoteMigracao{Colunas: rows[0], Mapeamento: sugerir(Pessoas, rows[0])}}}
		var out []string
		for _, row := range rows[1:] {
			in, err := e.entradaPessoa(e.valores(row))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, num.Str(in.LimiteCredito))
		}
		return out
	}
	var quer []string
	for _, c := range celulas {
		quer = append(quer, c.quer)
	}
	if got := ler("p.xlsx", buf.Bytes()); !reflect.DeepEqual(got, quer) {
		// a célula numérica de três casas volta com vírgula do leitor e é lida como decimal
		t.Errorf("xlsx: %v, queria %v", got, quer)
	}
	for _, c := range []string{"1500.00", "0.75", "1.500,00"} {
		csv += "Cliente;" + c + "\n"
	}
	if got := ler("p.csv", []byte(csv)); !reflect.DeepEqual(got, []string{"1500.00", "0.75", "1500.00"}) {
		t.Errorf("csv: %v", got)
	}
}

// A coluna «Inativo» pergunta o contrário do campo «ativo»: «Sim» importa inativo (ROB-142).
func TestEntradaPessoaColunaAtivoEInativo(t *testing.T) {
	sim, nao := num.Ptr(true), num.Ptr(false)
	casos := []struct {
		coluna, celula string
		ativo          *bool
	}{
		{"Inativo", "Sim", nao}, {"Inativo", "Não", sim}, {"Inativo", "S", nao}, {"Inativo", "0", sim}, {"Cliente inativo?", "1", nao},
		{"Inativo", "Ativo", sim}, {"Inativo", "Inativo", nao}, {"Inativo", "", nil}, {"Inativo", "talvez", nil},
		{"Ativo", "Sim", sim}, {"Ativo", "Não", nao}, {"Situação", "Inativo", nao}, {"Ativo/Inativo", "Sim", sim},
	}
	for _, c := range casos {
		colunas := []string{"Nome", c.coluna}
		e := &execucao{l: lote{LoteMigracao: LoteMigracao{Colunas: colunas, Mapeamento: map[string]string{"Nome": "nome", c.coluna: "ativo"}}}}
		got, err := e.entradaPessoa(e.valores([]string{"x", c.celula}))
		if err != nil || !num.IgualPtr(got.Ativo, c.ativo) {
			t.Errorf("%s=%q: ativo=%v err=%v", c.coluna, c.celula, got.Ativo, err)
		}
	}
	if m := sugerir(Pessoas, []string{"Nome", "Inativo"}); m["Inativo"] != "ativo" {
		t.Errorf("a coluna «Inativo» continua sugerida para o campo ativo: %v", m)
	}
}
