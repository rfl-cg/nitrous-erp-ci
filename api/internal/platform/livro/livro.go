// Package livro é o núcleo comum dos livros-razão do ERP (LIV-01, regra 8): pontos de fidelidade (platform/pontos), saldo flex do
// vendedor (CRM-G11) e crédito do cliente (OE-29b). Cada domínio mantém as próprias tabelas e as próprias regras; aqui fica só o que
// os três repetiam:
//
//   - a trava por dono (advisory lock da transação): quem confere o saldo e grava depois trava antes, e dois gastos ao mesmo tempo
//     esperam um pelo outro (Travar, TravarVarios);
//   - o saldo como soma de movimentos imutáveis, com período opcional, como o mês do flex (Livro.Saldo);
//   - a diferença entre o que vale agora (alvo) e o que já está lançado (Diferenca): o livro só recebe a diferença, então regravar um
//     pedido nunca duplica nem some com saldo;
//   - a política de saldo: o gasto precisa caber no saldo (Cobre) e saldo negativo bloqueia novos gastos (Negativo). O saldo pode
//     ficar negativo por estorno de algo já gasto (pontos); quem gasta é que confere, com o dono travado.
//
// O crédito do cliente não tem tabela de movimentos (o saldo é o valor do crédito menos as baixas e as devoluções ativas), então usa
// só a trava e a política.
package livro

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// ident é o formato aceito para nome de tabela, coluna e função: o descritor vem de constantes do domínio, nunca de entrada de
// usuário, e mesmo assim vai conferido (Novo entra em pânico se não bater) porque o nome é concatenado no SQL.
var ident = regexp.MustCompile(`^[a-z_][a-z0-9_]*(\(\))?$`)

// Travar serializa, até o fim da transação, quem mexe no livro de um dono (cliente, vendedor…). dominio separa os livros entre si
// ("fidelidade", "flex", "credito_cliente"): donos de livros diferentes nunca disputam a mesma trava. A chave inclui a empresa.
func Travar(ctx context.Context, tx pgx.Tx, dominio string, dono uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || ':' || $1::text || ':' || $2::text, 0))`, dominio, dono.String())
	return err
}

// TravarVarios trava vários donos em ordem crescente e sem repetir. Quem mexe em mais de um dono de uma vez (exclusão em lote) pede as
// travas na mesma ordem e duas operações que tocam os mesmos donos não se prendem uma na outra.
func TravarVarios(ctx context.Context, tx pgx.Tx, dominio string, donos []uuid.UUID) error {
	for _, d := range Ordenar(donos) {
		if err := Travar(ctx, tx, dominio, d); err != nil {
			return err
		}
	}
	return nil
}

// Ordenar devolve os donos em ordem crescente (bytes do uuid), sem repetição. Não altera o argumento.
func Ordenar(donos []uuid.UUID) []uuid.UUID {
	out := slices.Clone(donos)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	return slices.Compact(out)
}

// Livro descreve a tabela de movimentos de um domínio: uma linha por movimento, valor com sinal, imutável. O saldo de um dono é a soma
// da coluna de valor.
type Livro struct {
	// Dominio é o nome da trava do dono (veja Travar).
	Dominio string
	// Tabela, ColDono e ColValor localizam os movimentos. Tipo de ColValor: inteiro ou numeric.
	Tabela, ColDono, ColValor string
	// ColPeriodo e PeriodoAtual são opcionais: com período, o saldo só soma o período corrente (o flex recomeça do zero na virada
	// do mês). PeriodoAtual é uma expressão SQL sem parâmetro, ex.: flex_periodo().
	ColPeriodo, PeriodoAtual string
}

// Novo confere o descritor e o devolve; entra em pânico se algum nome não for um identificador simples (erro de programação).
func Novo(l Livro) Livro {
	if l.Dominio == "" {
		panic("livro: domínio vazio")
	}
	for _, n := range []string{l.Tabela, l.ColDono, l.ColValor} {
		if !ident.MatchString(n) || strings.HasSuffix(n, "()") {
			panic(fmt.Sprintf("livro: identificador inválido %q", n))
		}
	}
	if (l.ColPeriodo == "") != (l.PeriodoAtual == "") {
		panic("livro: ColPeriodo e PeriodoAtual vêm juntos")
	}
	if l.ColPeriodo != "" && (!ident.MatchString(l.ColPeriodo) || strings.HasSuffix(l.ColPeriodo, "()") || !ident.MatchString(l.PeriodoAtual)) {
		panic(fmt.Sprintf("livro: período inválido %q / %q", l.ColPeriodo, l.PeriodoAtual))
	}
	return l
}

// Travar é Travar com o domínio do livro.
func (l Livro) Travar(ctx context.Context, tx pgx.Tx, dono uuid.UUID) error {
	return Travar(ctx, tx, l.Dominio, dono)
}

// TravarVarios é TravarVarios com o domínio do livro.
func (l Livro) TravarVarios(ctx context.Context, tx pgx.Tx, donos []uuid.UUID) error {
	return TravarVarios(ctx, tx, l.Dominio, donos)
}

func (l Livro) sqlSaldo() string {
	q := `SELECT coalesce(sum(` + l.ColValor + `), 0)::numeric FROM ` + l.Tabela + ` WHERE ` + l.ColDono + ` = $1`
	if l.ColPeriodo != "" {
		q += ` AND ` + l.ColPeriodo + ` = ` + l.PeriodoAtual
	}
	return q
}

// Saldo é a soma do livro do dono (do período corrente, se o livro tem período). Para decidir um gasto, trave o dono antes.
func (l Livro) Saldo(ctx context.Context, tx pgx.Tx, dono uuid.UUID) (decimal.Decimal, error) {
	var s decimal.Decimal
	err := tx.QueryRow(ctx, l.sqlSaldo(), dono).Scan(&s)
	return s, err
}

// Diferenca é o que falta lançar para o livro chegar ao alvo: alvo menos o que já está lançado. Zero: nada a gravar.
func Diferenca(alvo, existente decimal.Decimal) decimal.Decimal { return alvo.Sub(existente) }

// DiferencaInt é Diferenca para livros em inteiros (pontos).
func DiferencaInt(alvo, existente int) int { return alvo - existente }

// Cobre diz se o saldo cobre o gasto (ambos em positivo). Saldo igual ao gasto cobre.
func Cobre(saldo, gasto decimal.Decimal) bool { return !gasto.GreaterThan(saldo) }

// CobreInt é Cobre para livros em inteiros.
func CobreInt(saldo, gasto int) bool { return gasto <= saldo }

// Negativo diz se o saldo está abaixo de zero. Livro que permite saldo negativo (pontos, por devolução de venda cujos pontos já foram
// gastos) bloqueia novos gastos enquanto Negativo for verdadeiro.
func Negativo(saldo decimal.Decimal) bool { return saldo.IsNegative() }

// NegativoInt é Negativo para livros em inteiros.
func NegativoInt(saldo int) bool { return saldo < 0 }
