// Package flex é o saldo flex do vendedor (CRM-G11): uma verba do mês, num livro-razão imutável (flex_movimentos).
//
//   - entra: uma % do que o vendedor faturou no mês (verba_faturamento) e a diferença de vender acima do preço da tabela
//     (credito_acima_tabela);
//   - sai: o desconto que passa do teto do vendedor consome o saldo, sem pedir o código de gerente enquanto houver saldo
//     (consumo_desconto);
//   - o gestor ajusta com motivo (ajuste_gestor), e tudo fica no extrato e na auditoria.
//
// O saldo é a soma dos movimentos do mês corrente (America/Sao_Paulo): na virada do mês o saldo recomeça do zero, sem rotina que
// mexa no livro (a varredura diária só avisa o que foi zerado). O pedido pede ao pacote o que quer que valha (Alvo) e o pacote
// grava só a diferença para o que já foi lançado, então regravar, reduzir ou excluir o pedido nunca duplica nem some com saldo.
// Cada vendedor tem uma trava (advisory lock) por transação: dois pedidos que gastam o mesmo saldo andam um depois do outro.
// Desligado por padrão: sem configuração ativa, nada muda no pedido. A comissão não é afetada pelo flex (decisão em PENDENCIAS.md).
package flex

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/livro"
	"nitrous/api/internal/platform/num"
)

const (
	TipoVerba   = "verba_faturamento"
	TipoCredito = "credito_acima_tabela"
	TipoConsumo = "consumo_desconto"
	TipoAjuste  = "ajuste_gestor"
	// TipoAutorizacao: linha de valor zero que guarda o excesso (R$) que um código de gerente autorizou no pedido.
	TipoAutorizacao = "autorizacao_gerente"
)

// PeriodoSQL é o mês corrente do saldo (America/Sao_Paulo), a função flex_periodo() da migration 1491.
const PeriodoSQL = `flex_periodo()`

// Livro é o descritor do livro do flex para o núcleo comum (LIV-01, platform/livro): trava por vendedor e saldo como soma de
// flex_movimentos do mês corrente (o saldo zera na virada do mês). A trava (domínio «flex») tem a mesma chave da varredura de
// tempo (eventos/tempo_flex.go), que a pede em SQL.
var Livro = livro.Novo(livro.Livro{Dominio: "flex", Tabela: "flex_movimentos", ColDono: "funcionario_id", ColValor: "valor", ColPeriodo: "periodo", PeriodoAtual: PeriodoSQL})

// FlexConfig é a configuração da empresa. Sem linha, vale o padrão: desligado.
type FlexConfig struct {
	Ativo              bool   `json:"ativo" doc:"Liga o saldo flex. Desligado, o desconto acima do teto pede o código de gerente, como sempre"`
	VerbaPct           string `json:"verba_pct" doc:"% do faturado do vendedor no mês que entra na verba (0 a 100)"`
	CreditaAcimaTabela bool   `json:"credita_acima_tabela" doc:"Vender acima do preço da tabela credita a diferença na verba"`
	AjusteMax          string `json:"ajuste_max" required:"false" doc:"Teto, em R$, de cada ajuste manual do gestor (padrão 10.000,00; omitido, vale o padrão)"`
}

// LerConfig devolve a configuração da empresa (padrão desligado).
func LerConfig(ctx context.Context, tx pgx.Tx) (FlexConfig, error) {
	c := FlexConfig{VerbaPct: "0.00", CreditaAcimaTabela: true, AjusteMax: "10000.00"}
	var v, teto decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT ativo, verba_pct, credita_acima_tabela, ajuste_max FROM flex_config`).Scan(&c.Ativo, &v, &c.CreditaAcimaTabela, &teto)
	if err == pgx.ErrNoRows {
		return c, nil
	}
	c.VerbaPct, c.AjusteMax = num.S2(v), num.S2(teto)
	return c, err
}

// Travar serializa quem mexe no saldo do vendedor até o fim da transação.
func Travar(ctx context.Context, tx pgx.Tx, funcionario uuid.UUID) error {
	return Livro.Travar(ctx, tx, funcionario)
}

// Saldo é o saldo do mês corrente do vendedor.
func Saldo(ctx context.Context, tx pgx.Tx, funcionario uuid.UUID) (decimal.Decimal, error) {
	return Livro.Saldo(ctx, tx, funcionario)
}

// Alvo é o que o pedido quer que valha (valores positivos, em reais): quanto de verba e de crédito ele gera e quanto de saldo
// ele consome.
type Alvo struct{ Verba, Credito, Consumo decimal.Decimal }

// FlexEfeito é o resultado, para o pedido, do que foi (ou seria) lançado: o total que o pedido gera ou consome e o saldo depois.
type FlexEfeito struct {
	Verba     string `json:"verba" doc:"Verba do faturamento que este pedido gera, em R$"`
	Credito   string `json:"credito" doc:"Crédito por vender acima da tabela, em R$"`
	Consumo   string `json:"consumo" doc:"Saldo que o desconto acima do teto consome, em R$"`
	SaldoApos string `json:"saldo_apos" doc:"Saldo flex do mês depois deste pedido, em R$"`
}

// Avaliacao é o que mudaria no livro para o pedido chegar ao Alvo.
type Avaliacao struct {
	Funcionario  uuid.UUID
	Saldo        decimal.Decimal // antes
	SaldoApos    decimal.Decimal
	Existente    Alvo // o que o pedido já tem lançado
	Alvo         Alvo // o que passará a valer (igual ao Existente nos tipos Congelados)
	Congelado    bool // algum tipo tem saldo líquido de mês já encerrado: esse tipo não muda mais
	Insuficiente bool // o consumo cresceria e o saldo não cobre
}

func (a Avaliacao) Efeito() FlexEfeito {
	return FlexEfeito{Verba: num.S2(a.Alvo.Verba), Credito: num.S2(a.Alvo.Credito), Consumo: num.S2(a.Alvo.Consumo), SaldoApos: num.S2(a.SaldoApos)}
}

// Falta é quanto o saldo não cobre.
func (a Avaliacao) Falta() decimal.Decimal {
	if !a.Insuficiente {
		return decimal.Zero
	}
	return a.SaldoApos.Neg()
}

func arredonda(a Alvo) Alvo {
	return Alvo{Verba: a.Verba.Round(2), Credito: a.Credito.Round(2), Consumo: a.Consumo.Round(2)}
}

// Congelado, por tipo (verba, crédito, consumo): o que o pedido ainda tem lançado de um mês já encerrado não muda mais o saldo,
// nem para devolver nem para cobrar (o mês fechado não é reaberto); o Alvo desse tipo passa a ser o que já está lançado e
// Aplicar não grava a diferença. O que foi lançado e devolvido dentro de meses antigos (soma zero) não congela. Quem chama
// vê av.Congelado (ou compara Alvo e Existente) se precisa avisar.
//
// Avaliar trava o vendedor, lê o que o pedido já tem lançado (pedido = uuid.Nil: pedido novo) e calcula o que mudaria para ele
// chegar ao alvo. Não grava nada: quem decide chama Aplicar (na mesma transação, com a trava ainda de pé).
func Avaliar(ctx context.Context, tx pgx.Tx, funcionario, pedido uuid.UUID, alvo Alvo) (Avaliacao, error) {
	av := Avaliacao{Funcionario: funcionario, Alvo: arredonda(alvo)}
	if err := Travar(ctx, tx, funcionario); err != nil {
		return av, err
	}
	var err error
	if av.Saldo, err = Saldo(ctx, tx, funcionario); err != nil {
		return av, err
	}
	if pedido != uuid.Nil {
		// Congelado por tipo: só o que sobrou de meses já encerrados (soma líquida diferente de zero) fica como está. Consumo
		// criado e devolvido no mesmo mês antigo soma zero e não congela: reabrir o orçamento num mês novo cobra de novo.
		rows, err := tx.Query(ctx, `SELECT tipo, coalesce(sum(valor), 0), coalesce(sum(valor) FILTER (WHERE periodo < `+PeriodoSQL+`), 0)
			FROM flex_movimentos WHERE pedido_id = $1 AND funcionario_id = $2 AND tipo <> '`+TipoAutorizacao+`' GROUP BY tipo`, pedido, funcionario)
		if err != nil {
			return av, err
		}
		for rows.Next() {
			var tipo string
			var soma, antiga decimal.Decimal
			if err := rows.Scan(&tipo, &soma, &antiga); err != nil {
				rows.Close()
				return av, err
			}
			congela := !antiga.IsZero()
			av.Congelado = av.Congelado || congela
			switch tipo {
			case TipoVerba:
				av.Existente.Verba = soma
				if congela {
					av.Alvo.Verba = soma
				}
			case TipoCredito:
				av.Existente.Credito = soma
				if congela {
					av.Alvo.Credito = soma
				}
			case TipoConsumo:
				av.Existente.Consumo = soma.Neg()
				if congela {
					av.Alvo.Consumo = soma.Neg()
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return av, err
		}
	}
	verba, credito, consumo := deltas(av)
	av.SaldoApos = av.Saldo.Add(verba).Add(credito).Sub(consumo)
	av.Insuficiente = insuficiente(av.Saldo, verba, credito, consumo)
	return av, nil
}

// deltas é o que falta lançar de verba, crédito e consumo (positivos) para o pedido chegar ao alvo: livro.Diferenca de cada tipo.
func deltas(av Avaliacao) (verba, credito, consumo decimal.Decimal) {
	return livro.Diferenca(av.Alvo.Verba, av.Existente.Verba), livro.Diferenca(av.Alvo.Credito, av.Existente.Credito), livro.Diferenca(av.Alvo.Consumo, av.Existente.Consumo)
}

// insuficiente é a regra do gasto: só um consumo que cresce é barrado, e só se o saldo não cobrir o gasto líquido (consumo novo
// menos a verba e o crédito que o mesmo pedido gera). O saldo que já estava negativo por ajuste do gestor não barra, por si só,
// um pedido que não gasta mais (livro.Cobre; o flex não usa livro.Negativo).
func insuficiente(saldo, verba, credito, consumo decimal.Decimal) bool {
	return consumo.IsPositive() && !livro.Cobre(saldo, consumo.Sub(verba).Sub(credito))
}

// Aplicar grava no livro a diferença da avaliação (movimentos novos; nada é alterado ou apagado). rotulo identifica o pedido
// no extrato (ex.: «Venda 123»). Uma avaliação Insuficiente não deve ser aplicada.
func Aplicar(ctx context.Context, tx pgx.Tx, av Avaliacao, pedido uuid.UUID, rotulo, ator string, atorID uuid.UUID) error {
	if av.Insuficiente {
		return fmt.Errorf("flex: saldo insuficiente")
	}
	verba, credito, consumo := deltas(av)
	linhas := []struct {
		tipo  string
		valor decimal.Decimal
	}{{TipoVerba, verba}, {TipoCredito, credito}, {TipoConsumo, consumo.Neg()}}
	for _, l := range linhas {
		if l.valor.IsZero() {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO flex_movimentos (tenant_id, funcionario_id, tipo, valor, pedido_id, motivo, ator_id, ator_nome)
			VALUES (app_tenant(), $1, $2, $3::numeric, $4, $5, $6, $7)`, av.Funcionario, l.tipo, l.valor.String(), pedido, rotulo, nilUUID(atorID), ator); err != nil {
			return err
		}
	}
	return nil
}

func nilUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// EstornarPedido devolve ao saldo tudo o que o pedido lançou (pedido excluído): verba e crédito saem, o consumo volta.
// Lançamento de mês já encerrado fica como está.
func EstornarPedido(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, rotulo, ator string, atorID uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT funcionario_id FROM flex_movimentos WHERE pedido_id = $1`, pedido)
	if err != nil {
		return err
	}
	donos, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, f := range donos {
		av, err := Avaliar(ctx, tx, f, pedido, Alvo{})
		if err != nil {
			return err
		}
		if err := Aplicar(ctx, tx, av, pedido, rotulo, ator, atorID); err != nil {
			return err
		}
	}
	return nil
}

// DonoDoPedido é o vendedor cujo saldo o pedido já mexeu (uuid.Nil: o pedido ainda não lançou nada). Quem edita, converte ou exclui
// o pedido depois mexe no saldo desse dono, não no de quem apertou o botão.
func DonoDoPedido(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT funcionario_id FROM flex_movimentos WHERE pedido_id = $1 ORDER BY criado_em, id LIMIT 1`, pedido).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, nil
	}
	return id, err
}

// DevolverConsumo devolve ao dono todo o saldo que o desconto do pedido consumiu (orçamento perdido, vencido ou excluído) e
// mantém a verba e o crédito como estão. Mês encerrado não é devolvido (Congelado). Devolve o valor devolvido.
func DevolverConsumo(ctx context.Context, tx pgx.Tx, dono, pedido uuid.UUID, rotulo, ator string, atorID uuid.UUID) (decimal.Decimal, error) {
	base, err := Avaliar(ctx, tx, dono, pedido, Alvo{})
	if err != nil {
		return decimal.Zero, err
	}
	av, err := Avaliar(ctx, tx, dono, pedido, Alvo{Verba: base.Existente.Verba, Credito: base.Existente.Credito})
	if err != nil {
		return decimal.Zero, err
	}
	// consumo de mês encerrado (Congelado) continua como está: devolve só o que sobrou de fora dele
	return base.Existente.Consumo.Sub(av.Alvo.Consumo), Aplicar(ctx, tx, av, pedido, rotulo, ator, atorID)
}

// TravarDosPedidos trava, em ordem crescente de vendedor, os donos de saldo dos pedidos. Quem exclui vários pedidos de uma vez
// chama antes do laço: duas exclusões em lote que tocam os mesmos vendedores pedem as travas na mesma ordem e não se prendem.
func TravarDosPedidos(ctx context.Context, tx pgx.Tx, pedidos []uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT funcionario_id FROM flex_movimentos WHERE pedido_id = ANY($1)`, pedidos)
	if err != nil {
		return err
	}
	donos, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	return Livro.TravarVarios(ctx, tx, donos)
}

// ExcessoAutorizado é o excesso (R$) que o último código de gerente autorizou neste pedido (zero: nenhum).
func ExcessoAutorizado(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (decimal.Decimal, error) {
	if pedido == uuid.Nil {
		return decimal.Zero, nil
	}
	var v decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT excesso_autorizado FROM flex_movimentos WHERE pedido_id = $1 AND tipo = $2
		ORDER BY criado_em DESC, id DESC LIMIT 1), 0)`, pedido, TipoAutorizacao).Scan(&v)
	return v, err
}

// MarcarAutorizacao registra no livro (linha de valor zero) o excesso que o código de gerente autorizou, ou o novo nível mais baixo
// quando o desconto diminui. Assim um excesso autorizado não é cobrado do dono numa edição seguinte, e um código usado uma vez não
// vale para um desconto maior depois.
func MarcarAutorizacao(ctx context.Context, tx pgx.Tx, funcionario, pedido uuid.UUID, excesso decimal.Decimal, rotulo, ator string, atorID uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO flex_movimentos (tenant_id, funcionario_id, tipo, valor, excesso_autorizado, pedido_id, motivo, ator_id, ator_nome, criado_em)
		VALUES (app_tenant(), $1, $2, 0, $3::numeric, $4, $5, $6, $7, clock_timestamp())`, funcionario, TipoAutorizacao, excesso.Round(2).String(), pedido, rotulo, nilUUID(atorID), ator)
	return err
}
