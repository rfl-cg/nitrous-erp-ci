package busca

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Som parecido (motor-63): «ipe» e «hipe» acham «Ypê», «cocacola» acha «Coca-Cola», «xampu» acha «Shampoo», «assucar» acha «Açúcar».
//
// As regras são só de grafia e valem dos dois lados (texto guardado e texto digitado): y=i, w=v (e, no texto guardado, também u),
// k=c/qu, ph=f, sh=x, th=t, h mudo (ch, lh e nh ficam), oo=u, z=s, ç=ss=s e letra dobrada. Só a forma falada é comparada: o
// resultado por som fica sempre abaixo do exato, do começo e do trecho (RankCom).
//
// A função app_som da migration 2330 faz o mesmo no banco (TestSomIgualNoBancoENoGo); mude as duas juntas.

const (
	// MinSom é o tamanho mínimo, em letras, da palavra digitada e da forma falada: curtas demais casariam com quase tudo.
	MinSom = 3
	// MinJunto: a partir desta forma falada a palavra também casa atravessando o espaço («cocacola» acha «coca cola»).
	MinJunto = 6
)

// acentos do som: os mesmos do app_norm, mas o ç vira s antes de perder a cedilha.
var trocaSom = func() *strings.Replacer {
	de, para := []rune(AcentosDe), []rune(AcentosPara)
	var kv []string
	for i := range de {
		p := string(para[i])
		if de[i] == 'ç' || de[i] == 'Ç' {
			p = "s"
		}
		kv = append(kv, string(de[i]), p)
	}
	return strings.NewReplacer(kv...)
}()

// pontuacaoSom vira espaço. A mesma lista está no translate da migration 2330.
const pontuacaoSom = "-_./\\,;:()[]{}+*&%$#@!?\"'|<>=^~`\t\r\n"

var espacoSom = func() *strings.Replacer {
	var kv []string
	for _, r := range pontuacaoSom {
		kv = append(kv, string(r), " ")
	}
	return strings.NewReplacer(kv...)
}()

// passos da forma falada, na ordem. \x01, \x02 e \x03 guardam ch, lh e nh enquanto o h mudo sai.
var passosSom = [][2]string{
	{"ph", "f"}, {"sh", "x"}, {"th", "t"},
	{"ch", "\x01"}, {"lh", "\x02"}, {"nh", "\x03"}, {"h", ""},
	{"y", "i"}, {"oo", "u"},
	{"ce", "se"}, {"ci", "si"}, {"que", "ke"}, {"qui", "ki"}, {"q", "k"}, {"ck", "k"}, {"c", "k"},
}

var voltaSom = strings.NewReplacer("\x01", "ch", "\x02", "lh", "\x03", "nh")

func somDe(t, w string) string {
	x := espacoSom.Replace(strings.ToLower(trocaSom.Replace(t)))
	for _, p := range passosSom {
		x = strings.ReplaceAll(x, p[0], p[1])
	}
	x = strings.ReplaceAll(strings.ReplaceAll(x, "w", w), "z", "s")
	var b strings.Builder
	var ant rune
	for _, r := range x { // letra ou espaço repetido vira um só; dígito (código) não
		if r == ant && (r == ' ' || (r >= 'a' && r <= 'z')) {
			continue
		}
		ant = r
		b.WriteRune(r)
	}
	return strings.Trim(voltaSom.Replace(b.String()), " ")
}

// Som é a forma falada de um texto, como o app_som do banco a guarda: começa com espaço (para casar início de palavra) e, se há
// w, traz também a leitura com u («Walter» é «valter» e «ualter»).
func Som(t string) string {
	s := " " + somDe(t, "v")
	if strings.ContainsAny(t, "wW") {
		s += " " + somDe(t, "u")
	}
	return s
}

// falado devolve a forma falada da palavra digitada, ou false quando ela não entra no som: tem dígito ou outro símbolo (código,
// documento, «50%»), ou é curta demais.
func falado(termo string) (string, bool) {
	letras := 0
	for _, r := range termo {
		switch {
		case r >= 'a' && r <= 'z':
			letras++
		case r == '-' || r == '\'' || r == '.':
		default:
			return "", false
		}
	}
	if letras < MinSom {
		return "", false
	}
	s := somDe(termo, "v")
	if utf8.RuneCountInString(strings.ReplaceAll(s, " ", "")) < MinSom {
		return "", false
	}
	return s, true
}

// TemSom diz se alguma palavra entra no som parecido.
func TemSom(termos []string) bool {
	for _, t := range termos {
		if _, ok := falado(t); ok {
			return true
		}
	}
	return false
}

// Falada devolve a condição «soa como» de uma palavra sobre som, uma expressão que já está na forma falada (coluna `som` das
// tabelas itens_som e pessoas_som). Não a use sobre app_som(coluna) numa lista: calcular linha a linha custa segundos. A forma falada casa no começo de uma palavra; a partir de MinJunto letras,
// também atravessando o espaço. Devolve "" quando a palavra não entra no som.
func Falada(som, termo string, args []any) (string, []any) {
	s, ok := falado(termo)
	if !ok {
		return "", args
	}
	args, p := ph(args, Contem(" "+s))
	c := som + " LIKE " + p
	if j := strings.ReplaceAll(s, " ", ""); utf8.RuneCountInString(j) >= MinJunto {
		var q string
		args, q = ph(args, Contem(j))
		c = "(" + c + " OR replace(" + som + ", ' ', '') LIKE " + q + ")"
	}
	return c, args
}

// Outra é uma segunda maneira de a palavra casar, somada (OR) à condição da coluna: o som guardado de um cadastro ligado.
// Devolve "" quando não se aplica.
type Outra func(termo string, args []any) (string, []any)

// SomGuardado é o Outra das tabelas de som: a linha casa quando o cadastro id (itens ou pessoas) soa como a palavra.
// id é a coluna do cadastro na consulta de quem chama, tabela e chave são constantes do código.
func SomGuardado(id, tabela, chave string) Outra {
	return func(termo string, args []any) (string, []any) {
		c, args := Falada("s.som", termo, args)
		if c == "" {
			return "", args
		}
		return id + " IN (SELECT s." + chave + " FROM " + tabela + " s WHERE " + c + ")", args
	}
}

// SomDoItem e SomDaPessoa são o som guardado do produto/serviço e do cliente/fornecedor (migration 2330).
func SomDoItem(id string) Outra   { return SomGuardado(id, "itens_som", "item_id") }
func SomDaPessoa(id string) Outra { return SomGuardado(id, "pessoas_som", "pessoa_id") }

// ContaDoTexto é a primeira contagem de uma lista, só pelo texto (from começa em « FROM »). Sem som ela é o total. Com som o total
// sai da contagem seguinte, e esta serve só para decidir se o erro de digitação entra: para em LimiarPoucos, para a lista não
// percorrer o cadastro uma vez a mais.
func ContaDoTexto(from string, som Outra) string {
	if som == nil {
		return "SELECT count(*)" + from
	}
	return "SELECT count(*) FROM (SELECT 1" + from + " LIMIT " + strconv.Itoa(LimiarPoucos) + ") x"
}

// Colunas diz onde uma busca de lista procura. Texto é nome ou texto livre (aceita erro de digitação na rodada tolerante);
// Codigo é número, código ou documento (só o trecho); Exato é identificador que só vale por inteiro, como foi digitado.
type Colunas struct {
	Texto, Codigo, Exato []string
}

// Em é a condição das listas: cada palavra tem que casar, por trecho e sem acento, em alguma das colunas; a frase inteira continua
// casando como antes (é superconjunto do `col ILIKE '%frase%'`). As colunas Exato casam o texto digitado inteiro. digitado é o
// texto sem tratamento; sem palavra alguma a condição é falsa (nunca «lista inteira»).
func Em(c Colunas, digitado string, termos []string, fuzzy bool, args []any) (string, []any) {
	var palavras []string
	for _, t := range termos {
		var ou []string
		for _, col := range c.Texto {
			var p string
			p, args = Palavra(SemAcento(col), t, fuzzy && !ComNumero(t), args)
			ou = append(ou, p)
		}
		for _, col := range c.Codigo {
			var p string
			p, args = Palavra(SemAcento(col), t, false, args)
			ou = append(ou, p)
		}
		if len(ou) > 0 {
			palavras = append(palavras, "("+strings.Join(ou, " OR ")+")")
		}
	}
	var alt []string
	if len(palavras) > 0 {
		alt = append(alt, "("+strings.Join(palavras, " AND ")+")")
	}
	if len(c.Exato) > 0 {
		var p string
		args, p = ph(args, digitado)
		for _, col := range c.Exato {
			alt = append(alt, col+" = "+p)
		}
	}
	if len(alt) == 0 {
		return "false", args
	}
	return "(" + strings.Join(alt, " OR ") + ")", args
}

// ComNumero diz se alguma palavra tem dígito. Nas listas de várias colunas ela não aceita erro de digitação: data, número e código
// («2026-12-10», «MLB-123») casam como foram escritos, ou trariam o vizinho.
func ComNumero(palavras ...string) bool {
	for _, p := range palavras {
		if strings.ContainsAny(p, "0123456789") {
			return true
		}
	}
	return false
}

// SondaEm é a Sonda das listas de várias colunas: true quando há palavra tolerável e a busca exata acha menos de LimiarPoucos.
// de é o FROM (com os JOINs) e é constante do código.
func SondaEm(ctx context.Context, tx pgx.Tx, de string, c Colunas, digitado string, termos []string) (bool, error) {
	if !Tolera(termos) || len(c.Texto) == 0 {
		return false, nil
	}
	cond, args := Em(c, digitado, termos, false, nil)
	return poucosEm(ctx, tx, de, cond, args)
}
