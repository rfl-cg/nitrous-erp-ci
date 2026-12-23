package db

import (
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Condicoes monta o WHERE de uma consulta com parâmetros posicionais (DUP-196). Cada `?` da condição vira o `$n` do argumento que
// acabou de entrar, então quem acrescenta um filtro no meio não erra o número do parâmetro. Era o `argBuilder` privado de relatorios,
// escrito à mão em mais 36 lugares (`add := func(cond string, v any)`).
//
//	c := db.NovasCondicoes("l.deleted_at IS NULL")
//	c.Add("l.loja_id = ANY(?)", lojas) // l.loja_id = ANY($1)
//	rows, err := tx.Query(ctx, "SELECT … FROM lancamentos l "+c.Clausula(), c.Args...)
//
// O valor zero serve (`&db.Condicoes{}`). Os campos são exportados para quem ainda monta um `$n` à mão: use Proximo() em vez de len(Args).
type Condicoes struct {
	Onde []string
	Args []any
}

// NovasCondicoes parte das condições fixas (sem argumento), como "f.deleted_at IS NULL".
func NovasCondicoes(base ...string) *Condicoes {
	return &Condicoes{Onde: append([]string(nil), base...)}
}

// ComArgs parte de argumentos já usados por condições escritas à mão (`l.tipo = $1` com `ComArgs(tipo)`). Devolve o próprio c.
func (c *Condicoes) ComArgs(args ...any) *Condicoes {
	c.Args = append(c.Args, args...)
	return c
}

// Add guarda o argumento e a condição, trocando cada `?` por `$n`. A assinatura func(string, any) é de propósito: `c.Add` passa
// onde o código recebe um `add` (CondicoesPedido(fl, c.Add)).
func (c *Condicoes) Add(cond string, v any) {
	c.Args = append(c.Args, v)
	c.Onde = append(c.Onde, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(c.Args))))
}

// Dias filtra a coluna timestamptz col pelos dias de «de» até «ate» (datas civis, os dois inclusive; nil não limita aquele lado).
// Com «?::date» o parâmetro vai como o dia civil e o banco começa o dia no fuso da sessão (Brasília, ver abrir): mandado como
// timestamptz, o dia viraria às 21h. col é um literal do código, nunca texto de fora.
func (c *Condicoes) Dias(col string, de, ate *time.Time) {
	if de != nil {
		c.Add(col+" >= ?::date", *de)
	}
	if ate != nil {
		c.Add(col+" < ?::date", ate.AddDate(0, 0, 1))
	}
}

// AddArgs guarda vários argumentos de uma vez e a condição que os usa: `?1` é o primeiro argumento desta chamada, `?2` o segundo, e assim
// por diante (cada um vira o `$n` que ele recebeu). Serve às condições que usam o mesmo argumento em mais de um lugar ou que misturam
// argumentos (busca com `ILIKE` e igualdade), no lugar do `$%d` montado à mão com len(Args), que erra o número quando o filtro muda.
func (c *Condicoes) AddArgs(cond string, args ...any) {
	base := len(c.Args)
	c.Args = append(c.Args, args...)
	for i := len(args); i >= 1; i-- { // do maior para o menor: `?1` não pode comer o começo de `?10`
		cond = strings.ReplaceAll(cond, "?"+strconv.Itoa(i), "$"+strconv.Itoa(base+i))
	}
	c.Onde = append(c.Onde, cond)
}

// Param guarda o argumento e devolve o `$n` dele, para quem monta o trecho do SQL à mão (`" AND l.id <> " + c.Param(id)`, ou um
// fmt.Sprintf com `%s`). Substitui o par `args = append(args, v)` + `fmt.Sprintf("$%d", len(args))` (DUP-199): o número sai do próprio
// argumento que entrou, então não erra quando um filtro é acrescentado no meio. Param não acrescenta condição; quem a quiser pronta usa Add.
func (c *Condicoes) Param(v any) string {
	c.Args = append(c.Args, v)
	return "$" + strconv.Itoa(len(c.Args))
}

// Raw guarda uma condição que não leva argumento (ou que já traz o `$n` escrito).
func (c *Condicoes) Raw(cond string) { c.Onde = append(c.Onde, cond) }

// Proximo é o número do próximo `$n` (1 quando não há argumento): para quem acrescenta um parâmetro à mão com `c.Args = append(…)`.
func (c *Condicoes) Proximo() int { return len(c.Args) + 1 }

// DiaBrasilia é a expressão que leva uma coluna de instante (timestamptz, guardada em UTC) ao dia de Brasília (DUP-256): o banco
// roda em UTC, e a lista filtra pelo dia que o usuário vê. Quem filtra por dia usa AddPeriodoDia; o `br.Fuso` é o mesmo fuso em Go.
func DiaBrasilia(coluna string) string {
	return "(" + coluna + " AT TIME ZONE 'America/Sao_Paulo')::date"
}

// DocumentoSQL é a expressão que leva um CPF/CNPJ guardado (com ou sem pontuação) à forma do `br.Doc`: só letras e números, em
// maiúsculas, para o CNPJ alfanumérico não perder as letras (ROB-136). Coluna nula vira texto vazio. O texto que vem de quem chamou se
// normaliza em Go, com `br.Doc`; `coluna` é um identificador fixo do código, nunca texto recebido.
func DocumentoSQL(coluna string) string {
	return "upper(regexp_replace(coalesce(" + coluna + ", ''), '[^0-9A-Za-z]', '', 'g'))"
}

// AddPeriodoDia acrescenta o filtro «de/até» pelo **dia de Brasília** de uma coluna de instante: `de` vira `>= ?::date` e `ate` vira
// `<= ?::date` (os dois incluem o dia), cada um com o seu `$n`, nessa ordem. Texto vazio não filtra. O método **não valida** a data
// (o db não importa `br`): quem recebe texto do usuário valida antes com `br.ParseData` e passa vazio o que for inválido.
func (c *Condicoes) AddPeriodoDia(coluna, de, ate string) {
	if de != "" {
		c.Add(DiaBrasilia(coluna)+" >= ?::date", de)
	}
	if ate != "" {
		c.Add(DiaBrasilia(coluna)+" <= ?::date", ate)
	}
}

// Clausula devolve `WHERE a AND b`, ou vazio quando não há condição.
func (c *Condicoes) Clausula() string {
	if len(c.Onde) == 0 {
		return ""
	}
	return "WHERE " + strings.Join(c.Onde, " AND ")
}

// ColID é uma coluna e o id (texto) do filtro que a restringe: `{"l.pessoa_id", fl.PessoaID}`.
type ColID struct{ Col, ID string }

// AddIDs acrescenta `coluna = ?` para cada par cujo id é um UUID válido (texto vazio ou inválido não filtra), **na ordem dada**: o texto do
// SQL e a ordem dos `$n` são sempre os mesmos, e o plano preparado também (ROB-78; um `range` sobre `map` os sorteava a cada chamada).
func (c *Condicoes) AddIDs(pares ...ColID) { AddIDs(c.Add, pares...) }

// AddIDs é o mesmo para quem recebe só a função `add` (vendas.CondicoesPedido(fl, c.Add)).
func AddIDs(add func(string, any), pares ...ColID) {
	for _, p := range pares {
		if id, err := uuid.Parse(p.ID); err == nil {
			add(p.Col+" = ?", id)
		}
	}
}
