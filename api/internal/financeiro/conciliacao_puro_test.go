package financeiro

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

// TEST-124: regras puras da conciliação (tolerância, documento no texto do banco, motivo do lote e a consulta dos candidatos).

func TestNaTolerancia(t *testing.T) {
	baixa := uuid.New()
	cand := func(valor string, b *uuid.UUID) candRaw {
		return candRaw{CandidatoConciliacao: CandidatoConciliacao{BaixaID: b}, valorCmp: dec(valor)}
	}
	entrada := []candRaw{
		cand("94.99", nil), cand("95.00", nil), cand("99.99", nil), cand("100", nil), cand("100.01", nil), cand("105.00", nil), cand("105.01", nil),
		cand("100.00", &baixa), cand("100.01", &baixa), cand("0", nil), cand("-100.00", nil),
	}
	copia := slices.Clone(entrada)
	for _, c := range []struct {
		nome, alvo, tol string
		quer            []string // «b» marca a baixa já dada
	}{
		{"bordas inclusivas; a baixa só com o valor exato", "100.00", "5.00", []string{"95.00", "99.99", "100.00", "100.01", "105.00", "100.00b"}},
		{"um centavo de tolerância", "100", "0.01", []string{"99.99", "100.00", "100.01", "100.00b"}},
		{"sem tolerância", "100.00", "0", []string{"100.00", "100.00b"}},
		{"alvo zero", "0", "0", []string{"0.00"}},
		{"nada na faixa", "500.00", "1.00", nil},
		{"tolerância negativa não acha nada", "100.00", "-0.01", nil},
	} {
		var got []string
		for _, k := range naTolerancia(entrada, dec(c.alvo), dec(c.tol)) {
			s := k.valorCmp.StringFixed(2)
			if k.BaixaID != nil {
				s += "b"
			}
			got = append(got, s)
		}
		if !slices.Equal(got, c.quer) {
			t.Errorf("%s: %v, esperava %v", c.nome, got, c.quer)
		}
	}
	for i := range entrada { // a lista é compartilhada entre as linhas do extrato
		if !entrada[i].valorCmp.Equal(copia[i].valorCmp) || entrada[i].BaixaID != copia[i].BaixaID {
			t.Fatalf("a entrada mudou na posição %d", i)
		}
	}
	if got := naTolerancia(nil, dec("1"), dec("1")); len(got) != 0 {
		t.Errorf("lista vazia = %v", got)
	}
}

func TestDocumentoNoTexto(t *testing.T) {
	for _, c := range []struct{ nome, texto, quer string }{
		{"vazio", "", ""},
		{"só texto com acento", "Transferência recebida de João", ""},
		{"CPF com máscara", "PIX recebido 529.982.247-25 José", "52998224725"},
		{"CPF corrido", "PIX 52998224725", "52998224725"},
		{"CNPJ com máscara", "Pagamento a 11.222.333/0001-81.", "11222333000181"},
		{"CNPJ corrido", "TED11222333000181", "11222333000181"},
		{"dígito verificador errado", "CPF 529.982.247-24", ""},
		{"CNPJ com um dígito trocado", "11.222.333/0001-82", ""},
		{"todos iguais", "111.111.111-11", ""},
		{"curto demais", "doc 5299822472", ""},
		{"pula o inválido e acha o próximo", "agência 12345678900 CPF 529.982.247-25", "52998224725"},
		{"o primeiro válido vence", "111.444.777-35 e 529.982.247-25", "11144477735"},
		{"CNPJ alfanumérico", "PIX 12.ABC.345/01DE-35 Loja", "12ABC34501DE35"},
		{"CNPJ alfanumérico em minúsculas e corrido", "pix 12abc34501de35", "12ABC34501DE35"},
		{"alfanumérico inválido", "12.ABC.345/01DE-36", ""},
		{"o numérico vem antes do alfanumérico", "12.ABC.345/01DE-35 529.982.247-25", "52998224725"},
	} {
		if got := documentoNoTexto(c.texto); got != c.quer {
			t.Errorf("%s: documentoNoTexto(%q) = %q, esperava %q", c.nome, c.texto, got, c.quer)
		}
	}
}

// Um número grudado em mais dígitos (autenticação, protocolo) não é documento: o fim dele não vira «CPF» da contraparte.
func TestDocumentoNoTextoNumeroLongoNaoEDocumento(t *testing.T) {
	for _, texto := range []string{
		"autenticacao " + "1111111111111111111" + "52998224725",
		"autenticacao 1111111111111111111.529.982.247-25",
		"protocolo " + "11111111111111111111" + "11222333000181",
		"529.982.247-25" + "11111111111111111111",
	} {
		if got := documentoNoTexto(texto); got != "" {
			t.Errorf("documentoNoTexto(%q) = %q, esperava vazio", texto, got)
		}
	}
	// o documento separado do número longo continua achado
	if got := documentoNoTexto("autenticacao 11111111111111111111111 CPF 529.982.247-25"); got != "52998224725" {
		t.Errorf("documento depois do número longo = %q", got)
	}
}

func TestChaveDocumento(t *testing.T) {
	for _, c := range []struct{ nome, entrada, quer string }{
		{"vazio", "", ""},
		{"CPF com máscara", "529.982.247-25", "52998224725"},
		{"CPF rotulado", "CPF: 529.982.247-25", "52998224725"},
		{"rótulo em minúsculas e sem dois-pontos", "cpf 52998224725", "52998224725"},
		{"só dois-pontos", " : 52998224725 ", "52998224725"},
		{"rótulo duplo", "CPF/CNPJ: 529.982.247-25", "52998224725"},
		{"rótulo duplo invertido", "cnpj / cpf 11.222.333/0001-81", "11222333000181"},
		{"espaço não separável depois do rótulo", "CPF:\u00a0529.982.247-25", "52998224725"},
		{"CNPJ numérico", "11.222.333/0001-81", "11222333000181"},
		{"CNPJ rotulado", "CNPJ:11222333000181", "11222333000181"},
		{"CNPJ com dígito errado", "11.222.333/0001-82", ""},
		{"CNPJ alfanumérico em minúsculas", "cnpj 12.abc.345/01de-35", "12ABC34501DE35"},
		{"CNPJ alfanumérico inválido", "12.ABC.345/01DE-36", ""},
		{"nome e número", "Fulano 529.982.247-25", ""},
		{"nome de 11 letras", "Maria Souza", ""},
		{"passaporte", "AB123456789", ""},
		{"passaporte com 11 dígitos", "X52998224725", ""},
		{"CPF mascarado pelo banco", "***.982.247-**", ""},
	} {
		if got := chaveDocumento(c.entrada); got != c.quer {
			t.Errorf("%s: chaveDocumento(%q) = %q, esperava %q", c.nome, c.entrada, got, c.quer)
		}
	}
}

func TestMotivoDe(t *testing.T) {
	const padrao = "Não foi possível conciliar esta linha."
	for _, c := range []struct {
		nome string
		err  error
		quer string
	}{
		{"nil", nil, padrao},
		{"erro comum não vaza o texto interno", errors.New("pq: deadlock detected"), padrao},
		{"só mensagem", apperr.Conflict("A linha já foi conciliada."), "A linha já foi conciliada."},
		{"embrulhado", fmt.Errorf("lote: %w", apperr.InvalidMsg("Valor maior que o saldo.")), "Valor maior que o saldo."},
		{"campos vencem a mensagem geral, na ordem do texto e não da chave", apperr.Invalid(map[string]string{"a": "Última.", "b": "Beta.", "c": "Alfa."}), "Alfa. Beta. Última."},
		{"um campo", apperr.Invalid(map[string]string{"valor": "Informe o valor."}), "Informe o valor."},
		{"campos vazios caem na mensagem", apperr.Invalid(map[string]string{}), "Alguns campos precisam de correção."},
	} {
		if got := motivoDe(c.err); got != c.quer {
			t.Errorf("%s: %q, esperava %q", c.nome, got, c.quer)
		}
	}
}

// colunasSQL corta a lista do SELECT nas vírgulas fora de parênteses.
func colunasSQL(lista string) []string {
	var out []string
	nivel, ini := 0, 0
	for i, r := range lista {
		switch r {
		case '(':
			nivel++
		case ')':
			nivel--
		case ',':
			if nivel == 0 {
				out, ini = append(out, strings.TrimSpace(lista[ini:i])), i+1
			}
		}
	}
	return append(out, strings.TrimSpace(lista[ini:]))
}

func TestCandSQL(t *testing.T) {
	q := candSQL()
	ramos := strings.Split(q, "UNION ALL")
	if len(ramos) != 2 {
		t.Fatalf("esperava abertos UNION ALL baixas: %s", q)
	}
	lista := func(ramo, from string) []string {
		ini := strings.LastIndex(ramo[:strings.Index(ramo, from)], "SELECT ")
		return colunasSQL(ramo[ini+len("SELECT ") : strings.Index(ramo, from)])
	}
	abertos, baixas := lista(ramos[0], "FROM lancamentos l "), lista(ramos[1], "FROM lancamento_baixas b ")
	// lerCand lê 16 colunas, nesta ordem; o ramo das abertas dá os nomes, o das baixas só precisa casar em número
	querNomes := []string{"id", "numero", "tipo", "descricao", "entidade", "fantasia", "parcela", "parcelas", "vencimento", "total", "saldo",
		"baixa_id", "baixa_data", "valor_cmp", "data_ref", "doc"}
	var nomes []string
	for _, c := range abertos {
		partes := strings.FieldsFunc(c, func(r rune) bool { return r == ' ' || r == '.' || r == '\n' || r == '\t' })
		nomes = append(nomes, partes[len(partes)-1])
	}
	if !slices.Equal(nomes, querNomes) {
		t.Errorf("colunas das abertas = %v", nomes)
	}
	if len(baixas) != len(querNomes) {
		t.Errorf("colunas das baixas = %d: %v", len(baixas), baixas)
	}
	params := regexp.MustCompile(`\$\d+`).FindAllString(q, -1)
	slices.Sort(params)
	if got := slices.Compact(params); !slices.Equal(got, []string{"$1", "$2", "$3"}) { // $4 e $5 são de quem completa a consulta
		t.Errorf("parâmetros = %v", got)
	}
	for _, f := range []string{"l.deleted_at IS NULL", "l.cancelado_em IS NULL", "l.tipo = $1"} {
		if !strings.Contains(ramos[0], f) || !strings.Contains(ramos[1], f) {
			t.Errorf("os dois ramos precisam de %q", f)
		}
	}
	for _, f := range []string{"l.transferencia_id IS NULL", "l.loja_id = ANY($2)", "l.valor_pago > 0"} {
		if !strings.Contains(ramos[0], f) {
			t.Errorf("abertas sem %q", f)
		}
	}
	for _, f := range []string{"b.estornada_em IS NULL", "b.conta_id = $3", "extrato_linhas x WHERE x.baixa_id = b.id", "extrato_linha_itens i WHERE i.baixa_id = b.id"} {
		if !strings.Contains(ramos[1], f) {
			t.Errorf("baixas sem %q", f)
		}
	}
}
