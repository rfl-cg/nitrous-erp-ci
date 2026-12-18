package financeiro

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
)

// TEST-106: o casamento do extrato por texto liga a linha do banco a um lançamento. Um erro aqui liga o extrato ao
// lançamento errado sem aviso, por isso cada regra e cada fronteira de `pontuar` é fixada aqui, sem banco.

func TestLevenshtein(t *testing.T) {
	casos := []struct {
		nome, a, b string
		quer       int
	}{
		{"os dois vazios", "", "", 0},
		{"a vazio", "", "abc", 3},
		{"b vazio", "abc", "", 3},
		{"iguais", "mercado", "mercado", 0},
		{"uma troca", "silva", "silvo", 1},
		{"uma inserção", "silva", "silvas", 1},
		{"uma remoção", "silvas", "silva", 1},
		{"tudo diferente do mesmo tamanho", "abc", "xyz", 3},
		{"clássico kitten/sitting", "kitten", "sitting", 3},
		// runas, não bytes: «ç» e «ã» têm 2 bytes cada e contam como 1 troca (por bytes seriam mais)
		{"acento é uma runa", "açai", "acai", 1},
		{"dois acentos são duas runas", "ação", "acao", 2},
		{"emoji é uma runa", "pix🙂", "pix", 1},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ra, rb := []rune(c.a), []rune(c.b)
			if got := br.Levenshtein(ra, rb); got != c.quer {
				t.Errorf("br.Levenshtein(%q, %q) = %d, quer %d", c.a, c.b, got, c.quer)
			}
			if got := br.Levenshtein(rb, ra); got != c.quer {
				t.Errorf("br.Levenshtein(%q, %q) = %d, quer %d (simétrica)", c.b, c.a, got, c.quer)
			}
		})
	}
}

// Quem chama passa sempre ao menos o tamanho do maior texto como divisor: a distância nunca passa dele.
func TestLevenshteinNuncaPassaDoMaior(t *testing.T) {
	pares := [][2]string{{"", "x"}, {"abcdef", "uvwxyz"}, {"a", "abcdefgh"}, {"mercado silva", "silva mercado"}}
	for _, p := range pares {
		a, b := []rune(p[0]), []rune(p[1])
		d := br.Levenshtein(a, b)
		if d < 0 || d > max(len(a), len(b)) {
			t.Errorf("br.Levenshtein(%q, %q) = %d, fora de 0..%d", p[0], p[1], d, max(len(a), len(b)))
		}
		if d < max(len(a), len(b))-min(len(a), len(b)) {
			t.Errorf("br.Levenshtein(%q, %q) = %d, menor que a diferença de tamanho", p[0], p[1], d)
		}
	}
}

func TestPalavras(t *testing.T) {
	casos := []struct {
		nome, texto string
		quer        []string
	}{
		{"vazio", "", nil},
		{"só espaços", "   ", nil},
		{"só pontuação", "-./,;:", nil},
		{"maiúsculas viram minúsculas", "PIX RECEBIDO LTDA", []string{"pix", "recebido", "ltda"}},
		{"acento sai", "AÇAÍ da Conceição", []string{"acai", "da", "conceicao"}},
		{"pontuação separa", "Mercado-Silva, LTDA.", []string{"mercado", "silva", "ltda"}},
		{"dígitos ficam", "NF 1234/5 - Silva", []string{"nf", "1234", "5", "silva"}},
		{"CNPJ pontuado vira pedaços", "12.345.678/0001-90", []string{"12", "345", "678", "0001", "90"}},
		{"espaços repetidos", "a    b   c", []string{"a", "b", "c"}},
		// ROB-115: tab, quebra de linha e espaços do Unicode separam palavras (o br.Normalize os descartaria e colaria as vizinhas).
		{"tab separa as palavras", "PIX\tMERCADO\tSILVA", []string{"pix", "mercado", "silva"}},
		{"quebra de linha separa as palavras", "MERCADO\nSILVA", []string{"mercado", "silva"}},
		{"CRLF separa as palavras", "MERCADO\r\nSILVA", []string{"mercado", "silva"}},
		{"espaço sem quebra separa as palavras", "MERCADO\u00a0SILVA", []string{"mercado", "silva"}},
		{"espaço largo separa as palavras", "MERCADO\u2003SILVA", []string{"mercado", "silva"}},
		{"sublinhado separa", "pix_recebido", []string{"pix", "recebido"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := palavras(c.texto)
			if len(got) == 0 && len(c.quer) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.quer) {
				t.Errorf("palavras(%q) = %q, quer %q", c.texto, got, c.quer)
			}
		})
	}
}

func TestSemelhanca(t *testing.T) {
	longo := strings.Repeat("transferencia mercado silva ", 20) // bem mais de 200 runas
	casos := []struct {
		nome, banco, lanc string
		min, max          float64 // faixa aceita (inclusive)
	}{
		{"banco vazio", "", "Mercado Silva", 0, 0},
		{"lançamento vazio", "PIX MERCADO SILVA", "", 0, 0},
		{"os dois vazios", "", "", 0, 0},
		{"só pontuação num lado", "---", "Mercado Silva", 0, 0},
		{"só pontuação no outro", "Mercado Silva", "...", 0, 0},
		{"texto igual", "Mercado Silva", "Mercado Silva", 1, 1},
		{"igual com caixa e acento", "MERCADO SILVA", "mercado silva", 1, 1},
		{"igual sem acento", "AÇOUGUE SÃO JOÃO", "acougue sao joao", 1, 1},
		// o lançamento é «Mercado Silva» e o banco traz «PIX MERCADO SILVA LTDA»: as duas palavras do lançamento estão no banco
		{"lançamento dentro do texto do banco", "PIX MERCADO SILVA LTDA", "Mercado Silva", 0.8, 1},
		{"palavras do lançamento fora de ordem", "SILVA MERCADO", "Mercado Silva", 1, 1},
		{"só metade das palavras", "PIX MERCADO LTDA", "Mercado Silva", 0.5, 0.5},
		{"nenhuma palavra em comum", "PIX PADARIA OURO", "Mercado Silva", 0, 0.5},
		// o banco só traz palavra vazia («PIX RECEBIDO LTDA») e o lançamento tem nome: nenhuma palavra do lançamento aparece e a
		// edição é baixa, então não chega perto de 0,8
		{"banco só com palavra vazia não casa com nome", "PIX RECEBIDO LTDA", "Mercado Silva", 0, 0.5},
		// «ltda» e «pix» não contam como palavra do lançamento: só «silva» vale, e ela está no banco
		{"palavra vazia do lançamento é ignorada", "SILVA ME", "Silva LTDA PIX", 1, 1},
		{"uma troca de letra no nome", "Mercado Silvo", "Mercado Silva", 0.9, 0.95},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := semelhanca(c.banco, c.lanc)
			if got < c.min-1e-9 || got > c.max+1e-9 {
				t.Errorf("semelhanca(%q, %q) = %v, quer entre %v e %v", c.banco, c.lanc, got, c.min, c.max)
			}
			if got < 0 || got > 1 {
				t.Errorf("semelhanca(%q, %q) = %v, fora de 0..1", c.banco, c.lanc, got)
			}
		})
	}

	t.Run("texto do banco com mais de 200 runas não estoura e fica de 0 a 1", func(t *testing.T) {
		if n := len([]rune(strings.Join(palavras(longo), " "))); n <= 200 {
			t.Fatalf("o texto do teste devia passar de 200 runas, tem %d", n)
		}
		got := semelhanca(longo, "Mercado Silva")
		if got < 0 || got > 1 || math.IsNaN(got) {
			t.Errorf("semelhanca(longo, ...) = %v, fora de 0..1", got)
		}
		// as palavras do lançamento aparecem no banco, e a contagem de palavras não é cortada em 200 runas
		if got != 1 {
			t.Errorf("semelhanca(longo, Mercado Silva) = %v, quer 1 (as duas palavras estão no banco)", got)
		}
	})
	t.Run("lançamento com mais de 200 runas também não estoura", func(t *testing.T) {
		got := semelhanca("Mercado Silva", longo)
		if got < 0 || got > 1 || math.IsNaN(got) {
			t.Errorf("semelhanca(..., longo) = %v, fora de 0..1", got)
		}
	})
	t.Run("só a distância de edição vale quando o lançamento só tem palavra vazia", func(t *testing.T) {
		// «PIX RECEBIDO LTDA» é só palavra vazia: a fração das palavras não existe (total 0) e sobra a distância de edição.
		// Texto igual dá 1 (fixa o comportamento atual: a descrição «PIX RECEBIDO LTDA» casa 100 % com outra igual).
		if got := semelhanca("PIX RECEBIDO LTDA", "PIX RECEBIDO LTDA"); got != 1 {
			t.Errorf("texto igual de palavra vazia = %v, quer 1", got)
		}
		// Com texto diferente, a palavra do banco não puxa o lançamento: só a edição conta, e é baixa.
		if got := semelhanca("PIX MERCADO SILVA LTDA", "PIX RECEBIDO LTDA"); got >= 0.8 {
			t.Errorf("palavra vazia do lançamento não pode casar com outro nome: %v", got)
		}
	})
	t.Run("é simétrica na distância de edição quando não há palavra a contar", func(t *testing.T) {
		a, b := semelhanca("PIX RECEBIDO LTDA", "pix enviado ltda"), semelhanca("pix enviado ltda", "PIX RECEBIDO LTDA")
		if math.Abs(a-b) > 1e-9 {
			t.Errorf("assimétrica: %v × %v", a, b)
		}
	})
}

// ---------- pontuar ----------

var (
	diaBase = time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	contaTd = ContaBancaria{RegraCPFCNPJ: true, RegraExata: true, RegraAproximada: true, RegraDescricao: true}
)

func linhaTeste(dias int, doc, desc string) *ExtratoLinhaBancaria {
	return &ExtratoLinhaBancaria{data: diaBase.AddDate(0, 0, dias), ContraparteDoc: doc, Descricao: desc}
}

func candTeste(doc, desc, entidade, fantasia string) candRaw {
	return candRaw{
		CandidatoConciliacao: CandidatoConciliacao{LancamentoID: uuid.New(), Descricao: desc, EntidadeNome: entidade},
		fantasia:             fantasia,
		doc:                  doc,
		dataRef:              diaBase,
	}
}

func contaSo(regra string) ContaBancaria {
	return ContaBancaria{
		RegraCPFCNPJ:    regra == "cpf_cnpj",
		RegraExata:      regra == "exata",
		RegraAproximada: regra == "aproximada",
		RegraDescricao:  regra == "descricao",
	}
}

func TestPontuarUmaRegraPorVez(t *testing.T) {
	// A linha e o candidato batem em tudo: mesmo documento, mesma data, mesma descrição.
	l := linhaTeste(0, "12345678000190", "Mercado Silva")
	k := candTeste("12345678000190", "Mercado Silva", "", "")
	casos := []struct {
		regra  string
		pontos int
	}{
		{"cpf_cnpj", 98},
		{"exata", 95},
		{"aproximada", 90},
		{"descricao", 90}, // 60 + 1,0 × 30
	}
	for _, c := range casos {
		t.Run(c.regra, func(t *testing.T) {
			regra, pontos := pontuar(contaSo(c.regra), l, k)
			if regra != c.regra || pontos != c.pontos {
				t.Errorf("pontuar só com %s = (%q, %d), quer (%q, %d)", c.regra, regra, pontos, c.regra, c.pontos)
			}
		})
	}
	t.Run("nenhuma regra ligada não casa", func(t *testing.T) {
		if regra, pontos := pontuar(ContaBancaria{}, l, k); regra != "" || pontos != 0 {
			t.Errorf("sem regra ligada = (%q, %d), quer vazio", regra, pontos)
		}
	})
	t.Run("regra desligada não pontua mesmo que o dado bata", func(t *testing.T) {
		c := contaTd
		c.RegraCPFCNPJ = false
		if regra, pontos := pontuar(c, l, k); regra != "exata" || pontos != 95 {
			t.Errorf("sem cpf_cnpj = (%q, %d), quer (exata, 95)", regra, pontos)
		}
	})
}

func TestPontuarTodasAsRegrasAMelhorVence(t *testing.T) {
	t.Run("cpf_cnpj (98) vence exata (95), aproximada (90) e descrição (90)", func(t *testing.T) {
		regra, pontos := pontuar(contaTd, linhaTeste(0, "123", "Mercado Silva"), candTeste("123", "Mercado Silva", "", ""))
		if regra != "cpf_cnpj" || pontos != 98 {
			t.Errorf("= (%q, %d), quer (cpf_cnpj, 98)", regra, pontos)
		}
	})
	t.Run("sem documento igual, exata (95) vence", func(t *testing.T) {
		regra, pontos := pontuar(contaTd, linhaTeste(0, "123", "Mercado Silva"), candTeste("999", "Mercado Silva", "", ""))
		if regra != "exata" || pontos != 95 {
			t.Errorf("= (%q, %d), quer (exata, 95)", regra, pontos)
		}
	})
	t.Run("a 3 dias só a aproximada (84) e a descrição (90) pontuam: a descrição vence", func(t *testing.T) {
		regra, pontos := pontuar(contaTd, linhaTeste(3, "", "Mercado Silva"), candTeste("999", "Mercado Silva", "", ""))
		if regra != "descricao" || pontos != 90 {
			t.Errorf("= (%q, %d), quer (descricao, 90)", regra, pontos)
		}
	})
	t.Run("a 3 dias com descrição diferente fica com a aproximada (84)", func(t *testing.T) {
		regra, pontos := pontuar(contaTd, linhaTeste(3, "", "Padaria Ouro"), candTeste("999", "Mercado Silva", "", ""))
		if regra != "aproximada" || pontos != 84 {
			t.Errorf("= (%q, %d), quer (aproximada, 84)", regra, pontos)
		}
	})
	t.Run("nada bate: sem regra e zero ponto", func(t *testing.T) {
		regra, pontos := pontuar(contaTd, linhaTeste(30, "123", "Padaria Ouro"), candTeste("999", "Mercado Silva", "", ""))
		if regra != "" || pontos != 0 {
			t.Errorf("= (%q, %d), quer vazio", regra, pontos)
		}
	})
}

// Empate de pontos: fica com a primeira regra na ordem do código (cpf_cnpj, exata, aproximada, descrição), porque
// `melhor` só troca com pontos estritamente maiores.
func TestPontuarEmpateFicaComAPrimeiraRegra(t *testing.T) {
	// a 0 dia, aproximada vale 90 e descrição igual vale 90: a aproximada vem antes no código
	c := ContaBancaria{RegraAproximada: true, RegraDescricao: true}
	regra, pontos := pontuar(c, linhaTeste(0, "", "Mercado Silva"), candTeste("", "Mercado Silva", "", ""))
	if regra != "aproximada" || pontos != 90 {
		t.Errorf("empate 90 = (%q, %d), quer (aproximada, 90)", regra, pontos)
	}
	// a 3 dias, aproximada vale 84 e descrição com semelhança 0,8 vale 84 (60 + 24): continua a aproximada
	l := linhaTeste(3, "", palavrasQuatroDeCinco)
	k := candTeste("", "um dois tres quatro cinco", "", "")
	regra, pontos = pontuar(c, l, k)
	if regra != "aproximada" || pontos != 84 {
		t.Errorf("empate 84 = (%q, %d), quer (aproximada, 84)", regra, pontos)
	}
	// sem a aproximada, a descrição fica com os 84 dela
	regra, pontos = pontuar(contaSo("descricao"), l, k)
	if regra != "descricao" || pontos != 84 {
		t.Errorf("só descrição = (%q, %d), quer (descricao, 84)", regra, pontos)
	}
}

func TestPontuarDias(t *testing.T) {
	casos := []struct {
		dias       int
		exata      string
		aproximada string
		pontos     int // da aproximada
	}{
		{0, "exata", "aproximada", 90},
		{1, "", "aproximada", 88},
		{2, "", "aproximada", 86},
		{3, "", "aproximada", 84},
		{4, "", "aproximada", 82},
		{5, "", "aproximada", 80},
		{6, "", "", 0},
		{-1, "", "aproximada", 88}, // o banco antes do vencimento vale igual ao depois
		{-5, "", "aproximada", 80},
		{-6, "", "", 0},
	}
	for _, c := range casos {
		l, k := linhaTeste(c.dias, "", "x"), candTeste("", "y", "", "")
		regra, pontos := pontuar(contaSo("aproximada"), l, k)
		if regra != c.aproximada || pontos != c.pontos {
			t.Errorf("aproximada a %d dias = (%q, %d), quer (%q, %d)", c.dias, regra, pontos, c.aproximada, c.pontos)
		}
		regra, pontos = pontuar(contaSo("exata"), l, k)
		quer := 0
		if c.exata != "" {
			quer = 95
		}
		if regra != c.exata || pontos != quer {
			t.Errorf("exata a %d dias = (%q, %d), quer (%q, %d)", c.dias, regra, pontos, c.exata, quer)
		}
	}
}

// A distância é em dias inteiros (trunca): 5 dias e 23 h ainda é «5 dias». Os dois lados vêm à meia-noite, então isto só
// fixa o comportamento de `int(Abs(horas/24))`.
func TestPontuarDiasTruncaAsHoras(t *testing.T) {
	l := &ExtratoLinhaBancaria{data: diaBase.Add(5*24*time.Hour + 23*time.Hour)}
	if regra, pontos := pontuar(contaSo("aproximada"), l, candTeste("", "", "", "")); regra != "aproximada" || pontos != 80 {
		t.Errorf("5 dias e 23 h = (%q, %d), quer (aproximada, 80): o resto de horas é descartado", regra, pontos)
	}
	l = &ExtratoLinhaBancaria{data: diaBase.Add(23 * time.Hour)}
	if regra, pontos := pontuar(contaSo("exata"), l, candTeste("", "", "", "")); regra != "exata" || pontos != 95 {
		t.Errorf("23 h = (%q, %d), quer (exata, 95): menos de um dia conta como o mesmo dia", regra, pontos)
	}
}

func TestPontuarDocumentoVazioNuncaCasaPorCPFCNPJ(t *testing.T) {
	casos := []struct {
		nome, docLinha, docCand string
		quer                    string
	}{
		{"os dois vazios", "", "", ""},
		{"só a linha vazia", "", "12345678000190", ""},
		{"só o lançamento vazio", "12345678000190", "", ""},
		{"documentos diferentes", "12345678000190", "99999999000191", ""},
		{"documentos iguais", "12345678000190", "12345678000190", "cpf_cnpj"},
		{"iguais mas caixa diferente não casa (o SQL já põe em caixa alta)", "abc", "ABC", ""},
	}
	for _, c := range casos {
		l, k := linhaTeste(30, c.docLinha, ""), candTeste(c.docCand, "", "", "")
		regra, _ := pontuar(contaSo("cpf_cnpj"), l, k)
		if regra != c.quer {
			t.Errorf("%s: regra = %q, quer %q", c.nome, regra, c.quer)
		}
	}
}

// palavrasQuatroDeCinco tem quatro das cinco palavras do lançamento «um dois tres quatro cinco» (semelhança 4/5 = 0,8).
const palavrasQuatroDeCinco = "um dois tres quatro xxxxxxxxxxxxxxxxxxxx"

func TestPontuarDescricaoNoLimiteDeOitentaPorCento(t *testing.T) {
	t.Run("0,79 não vale", func(t *testing.T) {
		// 100 runas iguais e 21 trocadas: edição 21/100 → 0,79 (e uma palavra só, sem fração de palavras)
		banco := strings.Repeat("a", 79) + strings.Repeat("b", 21)
		lanc := strings.Repeat("a", 100)
		if s := semelhanca(banco, lanc); s >= 0.8 || s < 0.78 {
			t.Fatalf("a semelhança do caso devia ser ~0,79, foi %v", s)
		}
		if regra, pontos := pontuar(contaSo("descricao"), linhaTeste(0, "", banco), candTeste("", lanc, "", "")); regra != "" || pontos != 0 {
			t.Errorf("0,79 = (%q, %d), quer vazio", regra, pontos)
		}
	})
	t.Run("0,80 vale e dá 84 pontos", func(t *testing.T) {
		banco := strings.Repeat("a", 80) + strings.Repeat("b", 20)
		lanc := strings.Repeat("a", 100)
		if s := semelhanca(banco, lanc); math.Abs(s-0.8) > 1e-9 {
			t.Fatalf("a semelhança do caso devia ser 0,8, foi %v", s)
		}
		if regra, pontos := pontuar(contaSo("descricao"), linhaTeste(0, "", banco), candTeste("", lanc, "", "")); regra != "descricao" || pontos != 84 {
			t.Errorf("0,80 = (%q, %d), quer (descricao, 84)", regra, pontos)
		}
	})
	t.Run("4 das 5 palavras é 0,80 e vale", func(t *testing.T) {
		if regra, pontos := pontuar(contaSo("descricao"), linhaTeste(0, "", palavrasQuatroDeCinco), candTeste("", "um dois tres quatro cinco", "", "")); regra != "descricao" || pontos != 84 {
			t.Errorf("4/5 = (%q, %d), quer (descricao, 84)", regra, pontos)
		}
	})
	t.Run("3 das 5 palavras é 0,60 e não vale", func(t *testing.T) {
		if regra, pontos := pontuar(contaSo("descricao"), linhaTeste(0, "", "um dois tres xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"), candTeste("", "um dois tres quatro cinco", "", "")); regra != "" || pontos != 0 {
			t.Errorf("3/5 = (%q, %d), quer vazio", regra, pontos)
		}
	})
	t.Run("os pontos crescem com a semelhança, de 84 a 90", func(t *testing.T) {
		_, p100 := pontuar(contaSo("descricao"), linhaTeste(0, "", "Mercado Silva"), candTeste("", "Mercado Silva", "", ""))
		if p100 != 90 {
			t.Errorf("semelhança 1,0 = %d pontos, quer 90", p100)
		}
	})
}

// A descrição também casa pelo nome da entidade (razão social ou nome) e pelo nome fantasia do cadastro.
func TestPontuarDescricaoUsaEntidadeEFantasia(t *testing.T) {
	banco := "PIX MERCADO SILVA LTDA"
	casos := []struct {
		nome string
		k    candRaw
		quer string
	}{
		{"pela descrição do lançamento", candTeste("", "Mercado Silva", "", ""), "descricao"},
		{"pelo nome da entidade", candTeste("", "Compra 123", "Mercado Silva", ""), "descricao"},
		{"pelo nome fantasia", candTeste("", "Compra 123", "Razão Social Diferente", "Mercado Silva"), "descricao"},
		{"por nenhum dos três", candTeste("", "Compra 123", "Padaria Ouro", "Ouro"), ""},
	}
	for _, c := range casos {
		regra, _ := pontuar(contaSo("descricao"), linhaTeste(0, "", banco), c.k)
		if regra != c.quer {
			t.Errorf("%s: regra = %q, quer %q", c.nome, regra, c.quer)
		}
	}
}

// ---------- destinoDe ----------

func TestDestinoDe(t *testing.T) {
	casos := []struct {
		nome string
		p    *PropostaConciliacao
		quer string
	}{
		{"proposta nula", nil, ""},
		{"proposta vazia", &PropostaConciliacao{}, ""},
		{"cartão usa o texto do repasse", &PropostaConciliacao{cartaoID: uuid.New(), cartaoDestino: "Repasse Cielo · 3 parcelas"}, "Repasse Cielo · 3 parcelas"},
		{"cartão vence o criar", &PropostaConciliacao{cartaoID: uuid.New(), cartaoDestino: "Repasse", Acao: "criar", PlanoContaNome: "Tarifas"}, "Repasse"},
		{"criar lançamento", &PropostaConciliacao{Acao: "criar", PlanoContaNome: "Tarifas bancárias"}, "Criar lançamento em Tarifas bancárias"},
		{"criar vence o candidato", &PropostaConciliacao{Acao: "criar", PlanoContaNome: "Tarifas", Candidato: &CandidatoConciliacao{Tipo: Pagar, Numero: 7}}, "Criar lançamento em Tarifas"},
		{"criar sem nome de plano", &PropostaConciliacao{Acao: "criar"}, "Criar lançamento em "},
		{"pagar com nome", &PropostaConciliacao{Acao: "baixar", Candidato: &CandidatoConciliacao{Tipo: Pagar, Numero: 12, EntidadeNome: "Mercado Silva"}}, "Pagar 12 · Mercado Silva"},
		{"pagar sem nome", &PropostaConciliacao{Acao: "baixar", Candidato: &CandidatoConciliacao{Tipo: Pagar, Numero: 12}}, "Pagar 12"},
		{"receber com nome", &PropostaConciliacao{Acao: "baixar", Candidato: &CandidatoConciliacao{Tipo: Receber, Numero: 340, EntidadeNome: "Ana Souza"}}, "Receber 340 · Ana Souza"},
		{"receber sem nome", &PropostaConciliacao{Acao: "baixar", Candidato: &CandidatoConciliacao{Tipo: Receber, Numero: 340}}, "Receber 340"},
		// fixa o comportamento atual: tipo desconhecido (vazio) cai em «Pagar»
		{"tipo vazio cai em Pagar", &PropostaConciliacao{Acao: "baixar", Candidato: &CandidatoConciliacao{Numero: 5}}, "Pagar 5"},
		{"baixar sem candidato", &PropostaConciliacao{Acao: "baixar"}, ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := destinoDe(c.p); got != c.quer {
				t.Errorf("destinoDe = %q, quer %q", got, c.quer)
			}
		})
	}
}

// ROB-115: a regra salva por texto também usa o texto do banco com tab e quebra de linha: «pix mercado» casa «PIX\tMERCADO».
func TestRegraCasaTextoComTabEQuebraDeLinha(t *testing.T) {
	r := &regraRow{textoNorm: br.NormalizeSep("pix mercado")}
	for _, desc := range []string{"PIX\tMERCADO SILVA", "PIX\r\nMERCADO SILVA", "PIX MERCADO SILVA"} {
		if !r.casa(&ExtratoLinhaBancaria{Descricao: desc}) {
			t.Errorf("regra «pix mercado» não casou %q", desc)
		}
	}
	if r.casa(&ExtratoLinhaBancaria{Descricao: "PIXMERCADO"}) {
		t.Error("regra «pix mercado» não deve casar «PIXMERCADO» (sem separador)")
	}
}
