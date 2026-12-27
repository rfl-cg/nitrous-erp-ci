package aprovacao

// tetos-57 (L8): os tetos acumulados (pagamentos no dia e compras no mês, PERM-12) também se liberam pela alçada. O pedido nasce quando o
// documento passaria do teto de quem pede (ou do comprador), guarda qual teto e em que dia ou mês vale e fica preso ao conteúdo do
// documento (app_hash_documento). A gravação trava a aprovação depois de regravar o documento (ComTeto), conferindo o conteúdo que vai valer, e
// a regra do teto a gasta se precisar (TetoAprovado): uma aprovação, uma operação (as parcelas da mesma compra são uma só), no período
// dela, até o valor visto. O teto máximo continua sem liberação, quem aprovou não usa a própria aprovação e a de pagamento só vale para
// quem a pediu. O uso do teto não gasta a aprovação da alçada comum.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// CompraNoTeto é o que uma compra gravada ainda vai consumir dos tetos.
type CompraNoTeto struct {
	// Falta entra no teto do mês quando a compra lançar ou receber (zero se ela já conta); APagar é o que sai no ato do lançamento.
	Falta, APagar decimal.Decimal
	Comprador     uuid.UUID
}

// TetoDaCompra (preenchida pelo pacote estoque, como DescontoMedioVenda) lê o que a compra ainda vai consumir; false = não é uma compra.
var TetoDaCompra func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CompraNoTeto, bool, error)

// SaldoASair (preenchida pelo pacote financeiro) é o que ainda falta sair de uma conta a pagar ou de um crédito de cliente; false = o id
// não é nenhum dos dois.
var SaldoASair func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (decimal.Decimal, bool, error)

// tetoPedido é o teto que um pedido de aprovação libera; chave vazia = nenhum.
type tetoPedido struct {
	chave string
	// comprador, no teto de compras, é o dono da compra: ele também não aprova o próprio excesso.
	comprador *uuid.UUID
	// dono é de quem é o teto que passaria (quem grava; senão o comprador).
	dono uuid.UUID
	// negado: passa do máximo, que nada libera; é a mensagem que diz o que fazer.
	negado string
}

func tetoLigado(ctx context.Context, chave string) bool {
	return acesso.ModoDaChave(authctx.Atual(ctx).AcessoModos, chave) == acesso.ModoAtivo
}

// tetoDoPedido diz se o documento, gravado como está por «quem», passaria de um teto acumulado. desembolso é o que sairia num pagamento
// quando passa do saldo (juros, multa, tarifa); zero = o saldo.
func tetoDoPedido(ctx context.Context, tx pgx.Tx, tipo Tipo, loja, id, quem uuid.UUID, desembolso decimal.Decimal) (tetoPedido, error) {
	var chave string
	var falta decimal.Decimal
	var comprador *uuid.UUID
	switch {
	case tipo == Compra && tetoLigado(ctx, consumo.ComprasMes) && TetoDaCompra != nil:
		c, ok, err := TetoDaCompra(ctx, tx, id)
		if err != nil || !ok {
			return tetoPedido{}, err
		}
		chave, falta, comprador = consumo.ComprasMes, c.Falta, &c.Comprador
	case tipo == Pagamento && tetoLigado(ctx, consumo.PagamentosDia) && SaldoASair != nil && TetoDaCompra != nil:
		saldo, ok, err := SaldoASair(ctx, tx, id)
		if err != nil {
			return tetoPedido{}, err
		}
		if !ok {
			c, compra, err := TetoDaCompra(ctx, tx, id)
			if err != nil || !compra {
				return tetoPedido{}, err
			}
			saldo = c.APagar
		}
		chave, falta = consumo.PagamentosDia, saldo
		if falta.IsPositive() && desembolso.GreaterThan(falta) {
			falta = desembolso
		}
	default:
		return tetoPedido{}, nil
	}
	pessoas := []uuid.UUID{quem}
	if comprador != nil && *comprador != quem {
		pessoas = append(pessoas, *comprador)
	}
	out := tetoPedido{}
	for _, u := range pessoas {
		p, err := consumo.PreverTeto(ctx, tx, u, loja, chave, falta)
		if err != nil {
			return tetoPedido{}, err
		}
		switch p.Faixa {
		case acesso.FaixaNegado:
			// o máximo de outra pessoa (o comprador) não barra quem olha: a gravação de cada um gasta o próprio teto, e o recebimento,
			// que gasta o do comprador, recusa lá
			if u == quem {
				return tetoPedido{chave: chave, comprador: comprador, dono: u, negado: mensagemAcimaDoMaximo(chave, p)}, nil
			}
		case acesso.FaixaAprovacao:
			if out.chave == "" {
				out = tetoPedido{chave: chave, comprador: comprador, dono: u}
			}
		}
	}
	return out, nil
}

func mensagemAcimaDoMaximo(chave string, p consumo.Previsao) string {
	oque, teto, esperar := "A compra", "do teto mensal de compras", "aguarde o próximo mês"
	if chave == consumo.PagamentosDia {
		oque, teto, esperar = "O pagamento", "do teto de pagamentos no dia", "aguarde até amanhã"
	}
	return fmt.Sprintf("%s excede o máximo %s (ficaria em %s; máximo %s): nem aprovação nem código do gerente liberam. Diminua o valor, %s ou solicite ao responsável pelos limites para aumentar o teto.",
		oque, teto, br.Reais(p.Total), reaisOu(p.Teto, "sem máximo"), esperar)
}

func reaisOu(v *decimal.Decimal, vazio string) string {
	if v == nil {
		return vazio
	}
	return br.Reais(*v)
}

// marcarTeto grava no pedido recém-criado (já preso ao conteúdo do documento) o teto que ele libera e o prende ao período: vence no fim
// do dia ou do mês.
func marcarTeto(ctx context.Context, tx pgx.Tx, id uuid.UUID, t tetoPedido) error {
	periodo, falta := consumo.PeriodoAtual(t.chave)
	_, err := tx.Exec(ctx, `UPDATE aprovacoes SET teto_chave = $2, teto_periodo = $3::text::date, teto_fim = now() + make_interval(secs => $4),
			expira_em = least(coalesce(expira_em, 'infinity'), now() + make_interval(secs => $4)),
			fluxo = coalesce(fluxo, '{}'::jsonb),
			beneficiario_id = coalesce($5, beneficiario_id) WHERE id = $1`, id, t.chave, periodo, falta.Truncate(time.Second).Seconds(), t.comprador)
	return err
}

// sqlUsaTeto é quem pode gastar a aprovação de teto «a» ($1): nunca quem a decidiu; a de pagamento, só quem a pediu.
const sqlUsaTeto = ` AND a.teto_usada_em IS NULL AND a.decisor_id IS DISTINCT FROM $1
	AND NOT EXISTS (SELECT 1 FROM aprovacao_votos v WHERE v.aprovacao_id = a.id AND v.usuario_id = $1 AND v.aprovado)
	AND (a.tipo <> 'pagamento' OR a.beneficiario_id = $1)`

// aprovadoParaTeto diz se «quem» já tem aprovação de teto, ainda sem uso e no período de agora, para o documento nesse valor.
func aprovadoParaTeto(ctx context.Context, tx pgx.Tx, tipo Tipo, alvo uuid.UUID, chave string, valor decimal.Decimal, quem uuid.UUID) (ok bool, err error) {
	periodo, _ := consumo.PeriodoAtual(chave)
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM aprovacoes a WHERE a.tipo = $2 AND a.alvo_id = $3 AND a.estado = 'aprovada' AND a.teto_chave = $4
			AND a.teto_periodo = $5::text::date AND a.consumida_em IS NULL AND a.expira_em > now() AND app_hash_confere(a.hash_alvo, a.tipo, a.alvo_id)
			AND a.valor >= $6::numeric`+sqlUsaTeto+`)`, quem, string(tipo), alvo, chave, periodo, valor.String()).Scan(&ok)
	return ok, err
}

// decidiuPedido diz se «quem» decidiu o pedido ou votou nele.
func decidiuPedido(ctx context.Context, tx pgx.Tx, pedido, quem uuid.UUID) (ok bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM aprovacoes WHERE id = $1 AND decisor_id = $2)
		OR EXISTS (SELECT 1 FROM aprovacao_votos WHERE aprovacao_id = $1 AND usuario_id = $2)`, pedido, quem).Scan(&ok)
	return ok, err
}

// pendenteDeOutro diz quem pediu o teto de pagamento que ainda espera decisão, quando não foi «quem»: só essa pessoa poderia usá-lo.
func pendenteDeOutro(ctx context.Context, tx pgx.Tx, pendente, quem uuid.UUID) (string, error) {
	var nome string
	err := tx.QueryRow(ctx, `SELECT solicitante_nome FROM aprovacoes WHERE id = $1 AND tipo = 'pagamento' AND teto_chave IS NOT NULL
		AND beneficiario_id IS DISTINCT FROM $2`, pendente, quem).Scan(&nome)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	return nome, err
}

type reservaTeto struct {
	id    uuid.UUID
	chave string
	// depois de gasta nesta transação: quem aprovou, de quem é o consumo, o período e quanto do valor aprovado já passou
	usada           bool
	por             string
	quem            uuid.UUID
	periodo         string
	gasto, aprovado decimal.Decimal
}

type chaveReservas struct{}

// ComTeto trava as aprovações de teto do documento que valem para o conteúdo dele de agora. Chame com o documento travado e já
// regravado, antes de gravar o que consome o teto: é o que TetoAprovado pode gastar nesta transação.
func ComTeto(ctx context.Context, tx pgx.Tx, alvo uuid.UUID) (context.Context, error) {
	if !tetoLigado(ctx, consumo.PagamentosDia) && !tetoLigado(ctx, consumo.ComprasMes) {
		return ctx, nil
	}
	rows, err := tx.Query(ctx, `SELECT id, teto_chave FROM aprovacoes WHERE alvo_id = $1 AND teto_chave IS NOT NULL AND teto_usada_em IS NULL
		AND estado = 'aprovada' AND consumida_em IS NULL AND expira_em > now() AND app_hash_confere(hash_alvo, tipo, alvo_id) ORDER BY id FOR UPDATE`, alvo)
	if err != nil {
		return ctx, err
	}
	novas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*reservaTeto, error) {
		x := &reservaTeto{}
		return x, r.Scan(&x.id, &x.chave)
	})
	if err != nil || len(novas) == 0 {
		return ctx, err
	}
	antes, _ := ctx.Value(chaveReservas{}).([]*reservaTeto)
	return context.WithValue(ctx, chaveReservas{}, append(slices.Clone(antes), novas...)), nil
}

// TetoAprovado é o consumo.Documento.Aprovada: gasta a aprovação travada por ComTeto que cobre o teto, o período e o valor do documento
// como ficou gravado. «quem» é quem consome o teto. Gasta uma vez, ela ainda cobre as próximas baixas da mesma transação (as parcelas
// da compra) enquanto a soma couber no valor aprovado. A alçada, se gastou a mesma aprovação nesta transação, não impede.
func TetoAprovado(ctx context.Context, tx pgx.Tx, chave, periodo string, quem uuid.UUID, valor decimal.Decimal) (string, uuid.UUID, bool, error) {
	reservas, _ := ctx.Value(chaveReservas{}).([]*reservaTeto)
	for _, r := range reservas {
		if r.chave != chave {
			continue
		}
		if r.usada {
			if r.quem == quem && r.periodo == periodo && !r.gasto.Add(valor).GreaterThan(r.aprovado) {
				r.gasto = r.gasto.Add(valor)
				return r.por, r.id, true, nil
			}
			continue
		}
		var por string
		var aprovado decimal.Decimal
		err := tx.QueryRow(ctx, `UPDATE aprovacoes a SET teto_usada_em = now()
			WHERE a.id = $2 AND a.teto_periodo = $3::text::date AND a.valor >= $4::numeric AND (a.consumida_em IS NULL OR a.consumida_em = now())`+sqlUsaTeto+`
			RETURNING coalesce(a.decisor_nome, ''), a.valor`, quem, r.id, periodo, valor.String()).Scan(&por, &aprovado)
		if err == pgx.ErrNoRows {
			continue
		}
		if err != nil {
			return "", uuid.Nil, false, err
		}
		r.usada, r.por, r.quem, r.periodo, r.gasto, r.aprovado = true, por, quem, periodo, valor, aprovado
		return por, r.id, true, audit.Log(ctx, tx, "aprovacao", r.id, "teto_usado", map[string]any{"teto": consumo.NomeDoTeto(chave), "periodo": periodo,
			"valor": valor.StringFixed(2), "usado_por": quem})
	}
	return "", uuid.Nil, false, nil
}

// resumirTeto põe no pedido pendente o que quem decide precisa ver: o que a pessoa já usou, os limites dela e até quando vale.
func resumirTeto(ctx context.Context, tx pgx.Tx, itens []Aprovacao) error {
	for i := range itens {
		a := &itens[i]
		if a.tetoChave == "" || a.Estado != "pendente" {
			continue
		}
		var nome string
		var quem uuid.UUID
		var ate time.Time
		var deOutro bool // pedido por outra pessoa sobre o teto do comprador
		if err := tx.QueryRow(ctx, `SELECT coalesce(u.nome, ''), coalesce(a.beneficiario_id, '00000000-0000-0000-0000-000000000000'),
				a.tipo = 'compra' AND a.beneficiario_id IS DISTINCT FROM a.solicitante_usuario_id,
				least(coalesce(a.teto_fim, 'infinity') - interval '1 second', now() + make_interval(mins => coalesce((a.fluxo->>'validade_min')::int, 1440)))
			FROM aprovacoes a LEFT JOIN users u ON u.id = a.beneficiario_id WHERE a.id = $1`, a.ID).Scan(&nome, &quem, &deOutro, &ate); err != nil {
			return err
		}
		p, err := consumo.PreverTeto(ctx, tx, quem, a.LojaID, a.tetoChave, decimal.RequireFromString(a.Valor))
		if err != nil {
			return err
		}
		if p.Livre == nil && p.Teto == nil { // o motor foi desligado: não há o que mostrar
			continue
		}
		de := "de"
		if deOutro {
			de, a.Teto = "do comprador", a.Teto+" do comprador"
		}
		a.TetoResumo = fmt.Sprintf("%s %s %s: já usado %s · livre %s · máximo %s · com esta fica %s. Libera só esta operação, até %s.",
			consumo.NomeDoTeto(a.tetoChave), de, strings.TrimSpace(nome), br.Reais(p.Usado), reaisOu(p.Livre, "nada"), reaisOu(p.Teto, "sem máximo"), br.Reais(p.Total),
			ate.In(br.Fuso).Format("02/01 15:04"))
		if deOutro {
			a.TetoResumo += " Vale também para a alçada desta compra: quem lançar em nome próprio gasta o próprio teto, não o do comprador."
		}
	}
	return nil
}

// As saídas que a mensagem do teto aponta quando não dá para pedir a aprovação neste documento.
const (
	saidaPedir          = " Ou solicite a aprovação de quem tem alçada, no documento salvo."
	SaidaSoCodigo       = " Neste caso só o código do gerente libera."
	SaidaSalveSemLancar = " Para pedir aprovação à distância, salve sem lançar e solicite a aprovação no documento."
	SaidaSalveSemPagar  = " Para pedir aprovação à distância, salve sem pagar e solicite a aprovação no documento."
)

// FaltaNoTeto completa o pedido de código do gerente que veio de um teto. saida vazia = dá para pedir a aprovação neste documento (ele
// já existia e ainda não conta no teto): a dica vai na mensagem e o documento vai no erro. Senão, vai o que dá para fazer.
func FaltaNoTeto(err error, alvo uuid.UUID, tipo Tipo, saida string) error {
	e, ok := apperr.As(err)
	if !ok || e.Code != apperr.CodigoGerenteExigido {
		return err
	}
	pedir := saida == ""
	if pedir {
		saida = saidaPedir
	}
	e.Fields["codigo_gerente"] += saida
	if !pedir {
		return err
	}
	return ComDocumento(err, alvo, tipo)
}
