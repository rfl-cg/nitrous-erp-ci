// Package busca é o motor único de busca por texto das listas e dos seletores (BUSCA-01).
//
// Regras:
//   - O que a busca antiga achava continua achado: cada palavra ainda casa por trecho (`LIKE '%palavra%'`) no texto normalizado.
//   - A tolerância a erro de digitação (pg_trgm, word_similarity) entra só como segunda rodada, quando a busca exata devolve poucos
//     resultados (Poucos). Assim lista grande e filtro já preciso não ganham ruído.
//   - A relevância (Rank) só ordena quando há texto e quem chama não pediu ordenação própria.
//   - O som parecido (som.go) soma resultados que soam como o digitado, sempre abaixo dos que têm o texto. Vale só onde a forma
//     falada está guardada (produtos, serviços e cadastros de pessoas): calcular na hora custava segundos em listas grandes.
package busca

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// LimiarPoucos: abaixo disto a busca exata é considerada fraca e a rodada tolerante a erro de digitação roda.
const LimiarPoucos = 5

// MinFuzzy é o tamanho mínimo (em letras) de uma palavra para ela aceitar erro de digitação.
const MinFuzzy = 3

// LimiarBase é o valor de pg_trgm.word_similarity_threshold que a transação usa (filtro grosso do índice). O corte fino de cada
// palavra vem de limiar(). Fica em db.tenantTx; mantenha os dois iguais.
const LimiarBase = "0.25"

// Acentos para translate() no banco, que não tem a extensão unaccent. Espelham a função SQL app_norm (migration 0380).
const (
	AcentosDe   = "ÁÀÂÃÄÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑáàâãäéèêëíìîïóòôõöúùûüçñ"
	AcentosPara = "AAAAAEEEEIIIIOOOOOUUUUCNaaaaaeeeeiiiiooooouuuucn"
)

// Limites da consulta digitada: só as primeiras MaxPalavras palavras, cada uma com até MaxTamanhoPalavra letras.
const (
	MaxPalavras       = 8
	MaxTamanhoPalavra = 64
)

// Termos separa o texto digitado em palavras normalizadas (minúsculas, sem acento), limitadas a MaxPalavras palavras de
// MaxTamanhoPalavra letras (texto gigante não vira consulta gigante).
func Termos(q string) []string {
	ws := strings.Fields(br.Normalize(q))
	if len(ws) > MaxPalavras {
		ws = ws[:MaxPalavras]
	}
	for i, w := range ws {
		if r := []rune(w); len(r) > MaxTamanhoPalavra {
			ws[i] = string(r[:MaxTamanhoPalavra])
		}
	}
	return ws
}

var trocaAcentos = func() *strings.Replacer {
	de, para := []rune(AcentosDe), []rune(AcentosPara)
	var kv []string
	for i := range de {
		kv = append(kv, string(de[i]), string(para[i]))
	}
	return strings.NewReplacer(kv...)
}()

// Norm normaliza como br.Normalize e ainda tira todos os acentos que app_norm tira (ë ì ï ò ù û também). Use só em termos
// comparados com colunas app_norm(...)/SemAcento(...); as colunas `busca` guardadas usam br.Normalize puro.
func Norm(s string) string { return trocaAcentos.Replace(br.Normalize(s)) }

// Literal diz se o achado veio do que foi escrito: cada palavra digitada está, sem acento, em algum dos campos (nome, código,
// código de barras…). O que só casou pelo som ou por erro de digitação não é literal, e por isso ninguém o escolhe sozinho.
// Palavra só de dígitos conta como escrita: o motor nunca a casa por semelhança (ela está no texto do cadastro, como o código
// de barras da embalagem).
func Literal(q string, campos ...string) bool {
	texto := Norm(strings.Join(campos, " "))
	palavras := strings.Fields(Norm(q))
	for _, p := range palavras {
		if !br.SoDigitos(p) && !strings.Contains(texto, p) {
			return false
		}
	}
	return len(palavras) > 0
}

// Poucos diz se a busca exata achou pouco (total < LimiarPoucos) e vale tentar a rodada tolerante.
func Poucos(total int) bool { return total < LimiarPoucos }

// Tolera diz se alguma palavra aceita erro de digitação: pelo menos MinFuzzy letras e não só dígitos
// (números, documentos e códigos têm que casar por inteiro ou por trecho).
func Tolera(termos []string) bool {
	for _, t := range termos {
		if toleravel(t) {
			return true
		}
	}
	return false
}

func toleravel(t string) bool {
	if utf8.RuneCountInString(t) < MinFuzzy {
		return false
	}
	for _, r := range t {
		if (r < '0' || r > '9') && r != '%' && r != '_' && r != '\\' { // curinga digitado não é letra: «50%» não é palavra para tolerar
			return true
		}
	}
	return false
}

// limiar é o corte de word_similarity por tamanho da palavra: palavras curtas têm poucos trigramas e valem menos pontos
// ("jao" para "joao" dá 0,29); as longas toleram mais erro e exigem mais semelhança.
func limiar(t string) string {
	switch n := utf8.RuneCountInString(t); {
	case n <= 3:
		return "0.28"
	case n == 4:
		return "0.4"
	case n == 5:
		return "0.45"
	}
	return "0.5"
}

// ph guarda o argumento e devolve o `$n` dele, como db.Condicoes.Param (o número sai do argumento que entrou, não de um len calculado à parte).
func ph(args []any, v any) ([]any, string) {
	args = append(args, v)
	return args, "$" + strconv.Itoa(len(args)) //posicional:ok busca está abaixo de platform/db (db importa busca): ph é o Param de quem monta []any sem db.Condicoes
}

var escapaLike = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscaparLike protege %, _ e \ de um texto digitado, para usar em LIKE/ILIKE (o escape padrão do Postgres é a barra invertida).
// É a única implementação; db.EscaparLike delega para cá (busca não pode importar db).
func EscaparLike(s string) string { return escapaLike.Replace(s) }

// Contem monta o padrão `%texto%` de um LIKE com o texto digitado tratado como literal.
func Contem(s string) string { return "%" + EscaparLike(s) + "%" }

// Palavra devolve a condição de uma palavra (já normalizada) sobre col, uma expressão de texto normalizado (coluna `busca` ou
// app_norm(coluna)). Sem fuzzy é idêntica à busca antiga: `col LIKE '%palavra%'`.
func Palavra(col, termo string, fuzzy bool, args []any) (string, []any) {
	if strings.Contains(col, "app_norm(") {
		termo = Norm(termo) // o banco tira mais acentos que br.Normalize
	}
	args, like := ph(args, Contem(termo))
	c := col + " LIKE " + like
	if !fuzzy || !toleravel(termo) {
		return c, args
	}
	args, raw := ph(args, termo)
	return "(" + c + " OR (" + raw + "::text <% " + col + " AND word_similarity(" + raw + "::text, " + col + ") >= " + limiar(termo) + "))", args
}

// PalavraCom é a Palavra com uma segunda maneira de casar (nil = só a coluna).
func PalavraCom(col, termo string, fuzzy bool, outra Outra, args []any) (string, []any) {
	c, args := Palavra(col, termo, fuzzy, args)
	if outra != nil {
		var o string
		if o, args = outra(termo, args); o != "" {
			c = "(" + c + " OR " + o + ")"
		}
	}
	return c, args
}

// Todas devolve as palavras ligadas por AND (ou OR, com ou=true) sobre col. Sem palavras devolve "".
func Todas(col string, termos []string, fuzzy, ou bool, args []any) (string, []any) {
	return TodasCom(col, termos, fuzzy, ou, nil, args)
}

// TodasCom é o Todas com uma segunda maneira de cada palavra casar (nil = só a coluna).
func TodasCom(col string, termos []string, fuzzy, ou bool, outra Outra, args []any) (string, []any) {
	var cs []string
	for _, t := range termos {
		var c string
		c, args = PalavraCom(col, t, fuzzy, outra, args)
		cs = append(cs, c)
	}
	if len(cs) == 0 {
		return "", args
	}
	sep := " AND "
	if ou {
		sep = " OR "
	}
	return "(" + strings.Join(cs, sep) + ")", args
}

// Rank devolve a expressão inteira de relevância (menor = mais relevante) sobre col (texto normalizado cujo início é o nome):
//
//	0 exato   — a condição `exato` de quem chama (código, código de barras, dígitos do documento); "" desliga
//	1 prefixo — col começa com o texto digitado
//	2 palavra — alguma palavra de col começa com a primeira palavra digitada
//	3 trecho  — todas as palavras aparecem em col
//	4 som     — cada palavra está em col ou soa como o cadastro (RankCom)
//	5 aproximado (só pela rodada tolerante)
//
// Os argumentos entram em args depois dos do WHERE; quem chama usa o count só com os do WHERE.
func Rank(col, exato string, termos []string, args []any) (string, []any) {
	return RankCom(col, exato, termos, nil, args)
}

// RankCom é o Rank com o nível do som: quem só casa porque soa parecido fica abaixo de quem tem o texto (outra = nil, sem o nível).
func RankCom(col, exato string, termos []string, outra Outra, args []any) (string, []any) {
	if len(termos) == 0 {
		return "0", args
	}
	var b strings.Builder
	b.WriteString("(CASE")
	if exato != "" {
		b.WriteString(" WHEN " + exato + " THEN 0")
	}
	var p1, p2, p3 string
	args, p1 = ph(args, EscaparLike(strings.Join(termos, " "))+"%")
	args, p2 = ph(args, EscaparLike(termos[0])+"%")
	args, p3 = ph(args, "% "+EscaparLike(termos[0])+"%")
	fmt.Fprintf(&b, " WHEN %s LIKE %s THEN 1 WHEN (%s LIKE %s OR %s LIKE %s) THEN 2", col, p1, col, p2, col, p3)
	var sub string
	sub, args = Todas(col, termos, false, false, args)
	b.WriteString(" WHEN " + sub + " THEN 3")
	if outra != nil && TemSom(termos) {
		sub, args = TodasCom(col, termos, false, false, outra, args)
		b.WriteString(" WHEN " + sub + " THEN 4")
	}
	b.WriteString(" ELSE 5 END)")
	return b.String(), args
}

// Nivel são os mesmos níveis de Rank para quem ordena em Go (a busca geral, nas listas de documentos, que vêm por data):
// 0 código igual, 1 algum campo começa com o texto, 2 uma palavra começa com a primeira digitada, 3 todas as palavras aparecem,
// 4 nenhum dos anteriores (só parecido). codigos casam por inteiro; nomes são o texto.
func Nivel(q string, codigos, nomes []string) int {
	alvo := Norm(q)
	for _, k := range codigos {
		if k != "" && Norm(k) == alvo {
			return 0
		}
	}
	termos := Termos(q)
	if len(termos) == 0 {
		return 4
	}
	for i := range termos {
		termos[i] = Norm(termos[i])
	}
	frase, tudo, melhor := strings.Join(termos, " "), "", 4
	for _, n := range slices.Concat(nomes, codigos) {
		n = Norm(n)
		if n == "" {
			continue
		}
		tudo += " " + n
		switch {
		case strings.HasPrefix(n, frase):
			return 1
		case strings.Contains(" "+n, " "+termos[0]):
			melhor = 2
		}
	}
	if melhor == 4 && !slices.ContainsFunc(termos, func(t string) bool { return !strings.Contains(tudo, t) }) {
		return 3
	}
	return melhor
}

// SemAcento devolve a expressão que normaliza uma coluna de texto no banco (minúsculas, sem acento), igual a br.Normalize
// para o que importa na busca. Usa a função app_norm (migration 0380), que também sustenta os índices por expressão.
func SemAcento(expr string) string { return "app_norm(coalesce(" + expr + ",''))" }

// NomeNoSuporte é a coluna de um nome como a busca do acesso de suporte (CD-17) pode vê-la: sem o CPF que a razão social de MEI
// traz, que um pedaço digitado confirmaria. Para as pessoas da empresa devolve a coluna como veio. col é constante do código.
func NomeNoSuporte(ctx context.Context, col string) string {
	if authctx.Atual(ctx).Suporte == nil {
		return col
	}
	// sem «?» no padrão: db.Condicoes troca «?» pelos parâmetros
	return "regexp_replace(coalesce(" + col + ",''), '[0-9]{3}[.]{0,1}[0-9]{3}[.]{0,1}[0-9]{3}-{0,1}[0-9]{2}', '', 'g')"
}

// Sonda decide, antes de montar a lista, se ela precisa da rodada tolerante: roda a busca exata só pelas palavras (sem os outros
// filtros) na tabela e devolve true quando há palavra tolerável e menos de LimiarPoucos linhas casam. Usada nas listas de documentos
// (vendas, compras, devoluções, vales), que montam muitos filtros e várias consultas sobre os mesmos argumentos.
// tabela e col são constantes do código, nunca texto digitado.
func Sonda(ctx context.Context, tx pgx.Tx, tabela, col string, termos []string) (bool, error) {
	if !Tolera(termos) {
		return false, nil
	}
	c, args := Todas(col, termos, false, false, nil)
	return poucosEm(ctx, tx, tabela, c, args)
}

// poucosEm conta, até LimiarPoucos, quantas linhas de `de` atendem cond. de e cond são montados pelo motor com constantes do código.
func poucosEm(ctx context.Context, tx pgx.Tx, de, cond string, args []any) (bool, error) {
	var n int
	// x:ok sql: de é constante de quem chama Sonda ou SondaEm; cond vem de Todas ou Em (palavras em $n); LimiarPoucos é inteiro
	err := tx.QueryRow(ctx, "SELECT count(*) FROM (SELECT 1 FROM "+de+" WHERE "+cond+" LIMIT "+strconv.Itoa(LimiarPoucos)+") x", args...).Scan(&n)
	return n < LimiarPoucos, err
}
