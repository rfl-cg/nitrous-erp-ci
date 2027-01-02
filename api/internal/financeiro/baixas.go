package financeiro

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/edicao"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/situacoes"
	"nitrous/api/internal/platform/texto"
)

// BaixaLinhasInput são as linhas próprias da baixa: juros (com a multa), desconto e tarifa bancária. Cada uma pode ter a sua
// conta do plano de contas e o seu centro de custo (YT-02, antecipa a OE-29). Sem conta, o valor cai na categoria padrão da DRE
// (juros, descontos e tarifas das baixas). Só o dinheiro que sai ou entra na conta muda pelo valor líquido; o plano só classifica.
type BaixaLinhasInput struct {
	Juros                 string     `json:"juros,omitempty" required:"false" doc:"Juros pagos ou recebidos além do valor"`
	Multa                 string     `json:"multa,omitempty" required:"false" doc:"Multa por atraso; vai para a mesma conta dos juros"`
	Desconto              string     `json:"desconto,omitempty" required:"false" doc:"Desconto obtido ou concedido nesta baixa"`
	Tarifa                string     `json:"tarifa,omitempty" required:"false" doc:"Tarifa bancária cobrada na baixa: é debitada da conta além do valor (pagamento de 100 + tarifa de 10 = saída de 110)"`
	JurosPlanoContaID     *uuid.UUID `json:"juros_plano_conta_id,omitempty" required:"false" doc:"Conta do plano dos juros e da multa (último nível; de pagamento no a pagar, de recebimento no a receber). Vazio: categoria padrão da DRE. Só vale com juros ou multa."`
	JurosCentroCustoID    *uuid.UUID `json:"juros_centro_custo_id,omitempty" required:"false" doc:"Só com juros_plano_conta_id"`
	DescontoPlanoContaID  *uuid.UUID `json:"desconto_plano_conta_id,omitempty" required:"false" doc:"Conta do plano do desconto (último nível; de recebimento no a pagar, de pagamento no a receber). Vazio: categoria padrão da DRE. Só vale com desconto."`
	DescontoCentroCustoID *uuid.UUID `json:"desconto_centro_custo_id,omitempty" required:"false" doc:"Só com desconto_plano_conta_id"`
	TarifaPlanoContaID    *uuid.UUID `json:"tarifa_plano_conta_id,omitempty" required:"false" doc:"Conta do plano da tarifa (último nível, de pagamento). Vazio: categoria padrão Tarifas bancárias da DRE. Só vale com tarifa."`
	TarifaCentroCustoID   *uuid.UUID `json:"tarifa_centro_custo_id,omitempty" required:"false" doc:"Só com tarifa_plano_conta_id"`
}

type LancamentoBaixaInput struct {
	BaixaLinhasInput
	Data             string     `json:"data,omitempty" required:"false" doc:"AAAA-MM-DD. Vazio: hoje"`
	Valor            string     `json:"valor,omitempty" required:"false" doc:"Valor do saldo quitado por esta baixa. Vazio: todo o saldo (baixa total). Menor que o saldo = baixa parcial: o restante continua em aberto no mesmo lançamento."`
	FormaPagamentoID *uuid.UUID `json:"forma_pagamento_id,omitempty" required:"false" doc:"Vazio: a do lançamento"`
	ContaBancariaID  *uuid.UUID `json:"conta_bancaria_id,omitempty" required:"false" doc:"Vazio: a do lançamento"`
	Observacao       string     `json:"observacao,omitempty" required:"false" maxLength:"500" jsonschema:"observação da baixa (até 500 caracteres)"`
	// OE-29b: crédito do cliente. UsarCredito paga a baixa com o saldo de crédito do cliente (não move dinheiro, não aceita juros,
	// desconto nem tarifa); Excedente é o dinheiro recebido a mais, que vira crédito do cliente.
	UsarCredito bool   `json:"usar_credito,omitempty" required:"false" doc:"Só em conta a receber: quita com o crédito do cliente (adiantamento ou excedente), do mais antigo para o mais recente. Valor vazio: o menor entre o saldo da conta e o crédito. Não movimenta dinheiro."`
	Excedente   string `json:"excedente,omitempty" required:"false" doc:"Só em conta a receber de cliente: valor recebido além da baixa. É lançado na conta bancária como crédito do cliente (não é receita)."`
	// MP-04
	ConfirmarMaquininha bool `json:"confirmar_cobranca_na_maquininha,omitempty" required:"false" doc:"Baixar mesmo havendo cobrança desta conta na maquininha (sem isso, 409 cobranca-na-maquininha)"`
	// PERM-12
	CodigoGerente string `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Só em conta a pagar: autoriza o valor que excede o seu teto diário de pagamentos (módulo de permissões ativo)"`
}

type LancamentoBaixaLoteInput struct {
	IDs              []uuid.UUID `json:"ids" minItems:"1" maxItems:"500"`
	Data             string      `json:"data,omitempty" required:"false" doc:"AAAA-MM-DD. Vazio: hoje"`
	FormaPagamentoID *uuid.UUID  `json:"forma_pagamento_id,omitempty" required:"false" doc:"Vazio: a de cada lançamento"`
	ContaBancariaID  *uuid.UUID  `json:"conta_bancaria_id,omitempty" required:"false" doc:"Vazio: a de cada lançamento"`
	// MP-04
	ConfirmarMaquininha bool `json:"confirmar_cobranca_na_maquininha,omitempty" required:"false" doc:"Baixar mesmo havendo cobrança na maquininha (sem isso, 409 cobranca-na-maquininha)"`
	// PERM-12
	CodigoGerente string `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Só em conta a pagar: autoriza o valor que excede o seu teto diário de pagamentos (módulo de permissões ativo)"`
}

type LancamentoLoteResultado struct {
	Baixados  int `json:"baixados"`
	Ignorados int `json:"ignorados" doc:"Já quitados ou cancelados"`
}

type LancamentosAfetados struct {
	Afetados int `json:"afetados"`
}

// permBaixar é a permissão de dar baixa e estornar baixas (e de conciliar linhas do extrato).
const permBaixar = "financeiro.baixar"

// exigir confere a permissão de uma ação sobre lançamentos do tipo; baixar também exige poder ver.
func exigir(ctx context.Context, tipo, acao string) error {
	if err := tipoValido(tipo); err != nil {
		return err
	}
	if acao == "baixar" {
		if err := perms.Require(ctx, permBaixar); err != nil {
			return err
		}
		return perms.Require(ctx, permLanc(tipo, "ver"))
	}
	return perms.Require(ctx, permLanc(tipo, acao))
}

func lerDataOpcional(f apperr.Fields, campo, s string) time.Time {
	if strings.TrimSpace(s) == "" {
		return br.HojeData()
	}
	if d := num.Data(f, campo, s, false); d != nil {
		return *d
	}
	return br.HojeData()
}

type valoresBaixa struct {
	data                                  time.Time
	valor, juros, multa, desconto, tarifa decimal.Decimal
	forma, conta                          *uuid.UUID
	// semConta grava a baixa sem conta bancária (conta_id nulo): não mexe no saldo de nenhuma conta, no fluxo por conta nem na conciliação.
	// Só o repasse de cheque (CHQ-01) usa: o papel muda de mãos e nenhum dinheiro passa pelo banco.
	semConta bool
	obs      string
	// classificação das linhas (YT-02): conta do plano e centro de custo de juros, desconto e tarifa; nil = categoria padrão da DRE
	jurosPlano, jurosCentro, descPlano, descCentro, tarPlano, tarCentro *uuid.UUID
	// semCaixa: a baixa quita a conta sem mover dinheiro (abatimento de adiantamento do fornecedor, FIN-10, e uso do crédito do cliente, OE-29b); não tem conta bancária.
	semCaixa bool
	credito  *uuid.UUID // OE-29b: baixa paga com o crédito do cliente (sempre semCaixa)
}

// lerLinhasBaixa preenche os valores e a classificação das linhas a partir da entrada.
func lerLinhasBaixa(f apperr.Fields, in BaixaLinhasInput, v *valoresBaixa) {
	v.juros, v.multa, v.desconto, v.tarifa = num.Moeda(f, "juros", in.Juros), num.Moeda(f, "multa", in.Multa), num.Moeda(f, "desconto", in.Desconto), num.Moeda(f, "tarifa", in.Tarifa)
	v.jurosPlano, v.jurosCentro, v.descPlano, v.descCentro, v.tarPlano, v.tarCentro = in.JurosPlanoContaID, in.JurosCentroCustoID, in.DescontoPlanoContaID, in.DescontoCentroCustoID, in.TarifaPlanoContaID, in.TarifaCentroCustoID
}

// validarClassificacao confere a conta do plano e o centro de custo de cada linha: só vale com valor na linha, o centro exige a
// conta, a conta é do último nível e ativa, e o tipo (pagamento ou recebimento) combina com o sentido da linha.
func validarClassificacao(ctx context.Context, tx pgx.Tx, f apperr.Fields, tipo string, v valoresBaixa) error {
	pagamento, recebimento := "pagamento", "recebimento"
	jurosMov, descMov := pagamento, recebimento // a pagar: juros são despesa, desconto obtido é receita
	if tipo == Receber {
		jurosMov, descMov = recebimento, pagamento // a receber: juros são receita, desconto concedido é despesa
	}
	linhas := []struct {
		nome, mov     string
		valor         decimal.Decimal
		plano, centro *uuid.UUID
	}{
		{"juros", jurosMov, v.juros.Add(v.multa), v.jurosPlano, v.jurosCentro},
		{"desconto", descMov, v.desconto, v.descPlano, v.descCentro},
		{"tarifa", pagamento, v.tarifa, v.tarPlano, v.tarCentro},
	}
	for _, l := range linhas {
		campo := l.nome + "_plano_conta_id"
		if l.plano == nil {
			if l.centro != nil {
				f.Add(l.nome+"_centro_custo_id", "Escolha a conta do plano antes do centro de custo.")
			}
			continue
		}
		if !l.valor.IsPositive() {
			f.Add(campo, "Só classifique uma linha com valor. Informe o valor ou remova a conta.")
			continue
		}
		if err := confere(ctx, tx, f, campo, "planos", *l.plano); err != nil {
			return err
		}
		if f[campo] == "" {
			var mp string
			if err := tx.QueryRow(ctx, `SELECT movimentacao FROM plano_contas WHERE id = $1`, *l.plano).Scan(&mp); err != nil {
				return err
			}
			if mp != l.mov {
				f.Add(campo, "Escolha uma conta de "+l.mov+" do plano de contas.")
			}
		}
		if l.centro != nil {
			if err := confere(ctx, tx, f, l.nome+"_centro_custo_id", "centros", *l.centro); err != nil {
				return err
			}
		}
	}
	return nil
}

// totalDoGrupo é a soma das parcelas do mesmo parcelamento (ou o total da própria conta, se não há grupo): a alçada olha o documento inteiro.
func totalDoGrupo(ctx context.Context, tx pgx.Tx, x linha) (decimal.Decimal, error) {
	if x.GrupoID == nil {
		return x.total(), nil
	}
	var t decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor + juros - desconto), 0) FROM lancamentos WHERE grupo_id = $1 AND tipo = 'pagar' AND deleted_at IS NULL AND cancelado_em IS NULL`, *x.GrupoID).Scan(&t)
	return t, err
}

// registrarBaixa grava uma baixa no lançamento (já travado), refaz situação e valor pago e devolve o id da baixa.
func registrarBaixa(ctx context.Context, tx pgx.Tx, x linha, v valoresBaixa) (uuid.UUID, error) {
	if err := aprovacao.ConferirRetrato(ctx, tx, x.ID); err != nil { // Q14: toda baixa passa por aqui, com a conta já travada
		return uuid.Nil, err
	}
	ctx, err := aprovacao.ComTeto(ctx, tx, x.ID)
	if err != nil {
		return uuid.Nil, err
	}
	switch {
	case x.CanceladoEm != nil:
		return uuid.Nil, apperr.Conflict("Este lançamento está cancelado.")
	case x.saldo().Sign() <= 0:
		return uuid.Nil, apperr.Conflict("Este lançamento já está quitado.")
	}
	if x.Origem == origemFatura && v.valor.LessThan(x.saldo()) { // FIN-04: a fatura do cartão se paga inteira (pagamento parcial fica para depois)
		return uuid.Nil, apperr.Conflict("A fatura do cartão deve ser paga integralmente (" + br.Reais(x.saldo()) + "). Pagamento parcial de fatura não é aceito.")
	}
	if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Lancamento, x.SituacaoID, "alterar lançamentos"); err != nil {
		return uuid.Nil, err
	}
	if err := conferirFechamento(ctx, tx, v.data); err != nil {
		return uuid.Nil, err
	}
	if x.Tipo == Receber && v.valor.IsPositive() {
		dispensa := acesso.Medida{Chave: "financeiro.dispensa_juros_pct", Calcular: func() (decimal.Decimal, error) {
			if !v.data.After(x.Vencimento) || x.FormaID == uuid.Nil {
				return decimal.Zero, nil
			}
			forma, err := obterForma(ctx, tx, x.FormaID)
			if err != nil {
				return decimal.Zero, err
			}
			dias := decimal.NewFromInt(int64(v.data.Sub(x.Vencimento) / (24 * time.Hour)))
			taxa := num.DecOuZero(forma.JurosMultaPct).Add(num.DecOuZero(forma.JurosMoraPct).Mul(dias).Div(decimal.NewFromInt(30)))
			previsto := v.valor.Mul(taxa).Div(decimal.NewFromInt(100)).Round(2)
			return acesso.Percentual(decimal.Max(decimal.Zero, previsto.Sub(v.juros).Sub(v.multa)), previsto), nil
		}}
		if err := acesso.ConferirMedidas(ctx, tx, x.LojaID, x.ID, acesso.Valor("financeiro.baixa_receber_valor", v.valor), acesso.Valor("financeiro.desconto_baixa_pct", acesso.Percentual(v.desconto, v.valor)), dispensa); err != nil {
			return uuid.Nil, err
		}
	}
	// OE-19: conta a pagar acima da alçada só é baixada depois de aprovada (transferência entre contas próprias não conta).
	// Vale o que sai de fato (valor + juros + multa + tarifa - desconto) e o total da conta ou do parcelamento, o que for maior;
	// a aprovação é gasta quando a baixa quita a conta.
	// O abatimento de adiantamento não move dinheiro (a saída foi a do próprio adiantamento, que passa pela alçada aqui como qualquer pagamento).
	if x.Tipo == "pagar" && x.TransfID == nil && !v.semCaixa {
		base := x.total()
		if gt, err := totalDoGrupo(ctx, tx, x); err != nil {
			return uuid.Nil, err
		} else if gt.GreaterThan(base) {
			base = gt
		}
		saida := v.valor.Add(v.juros).Add(v.multa).Add(v.tarifa).Sub(v.desconto)
		if err := aprovacao.Exigir(ctx, tx, aprovacao.Consulta{Tipo: aprovacao.Pagamento, Loja: x.LojaID, AlvoID: x.ID, Valor: saida, Base: base,
			Consome: v.valor.GreaterThanOrEqual(x.saldo())}); err != nil {
			return uuid.Nil, err
		}
	}
	f := apperr.Fields{}
	if !v.valor.IsPositive() {
		f.Add("valor", num.MsgValorPositivo)
	} else if v.valor.GreaterThan(x.saldo()) {
		f.Add("valor", fmt.Sprintf("O valor excede o saldo em aberto (%s).", br.Reais(x.saldo())))
	}
	for campo, val := range map[string]decimal.Decimal{"juros": v.juros, "multa": v.multa, "desconto": v.desconto, "tarifa": v.tarifa} {
		if val.IsNegative() {
			f.Add(campo, "Não pode ser negativo.")
		}
	}
	if v.desconto.GreaterThan(v.valor.Add(v.juros).Add(v.multa)) {
		f.Add("desconto", "O desconto não pode ultrapassar o valor da baixa mais juros e multa.")
	}
	if err := validarClassificacao(ctx, tx, f, x.Tipo, v); err != nil {
		return uuid.Nil, err
	}
	if v.credito != nil {
		if err := validarUsoCredito(ctx, tx, f, x, v); err != nil {
			return uuid.Nil, err
		}
	}
	forma, conta := x.FormaID, &x.ContaID
	if v.forma != nil && v.credito == nil {
		if err := confere(ctx, tx, f, "forma_pagamento_id", "formas", *v.forma); err != nil {
			return uuid.Nil, err
		}
		forma = *v.forma
	}
	if v.conta != nil && v.credito == nil {
		if err := confere(ctx, tx, f, "conta_bancaria_id", "contas", *v.conta); err != nil {
			return uuid.Nil, err
		}
		conta = v.conta
	}
	if v.semConta {
		conta = nil
	}
	if err := f.Err(); err != nil {
		return uuid.Nil, err
	}
	var contaBaixa *uuid.UUID
	if !v.semCaixa {
		contaBaixa = conta
	}
	p := authctx.Atual(ctx)
	var criador *uuid.UUID
	if a := p.AtorID(); a != uuid.Nil {
		criador = &a
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO lancamento_baixas (id, tenant_id, lancamento_id, data, valor, juros, multa, desconto, tarifa, forma_id, conta_id, observacao, ator_nome, created_by,
			juros_plano_id, juros_centro_id, desconto_plano_id, desconto_centro_id, tarifa_plano_id, tarifa_centro_id, sem_caixa, credito_id)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)`,
		id, x.ID, v.data, v.valor, v.juros, v.multa, v.desconto, v.tarifa, forma, contaBaixa, num.Nz(v.obs), p.Nome, criador,
		v.jurosPlano, v.jurosCentro, v.descPlano, v.descCentro, v.tarPlano, v.tarCentro, v.semCaixa, v.credito); err != nil {
		return uuid.Nil, err
	}
	if err := recalcular(ctx, tx, x.ID); err != nil {
		return uuid.Nil, err
	}
	if err := acertarPagamentos(ctx, tx, true, id); err != nil {
		return uuid.Nil, faltaNoTetoDaBaixa(ctx, tx, x, err)
	}
	parcial := v.valor.LessThan(x.saldo())
	return id, audit.Log(ctx, tx, "lancamento", x.ID, "baixa", map[string]any{"valor": num.S2(v.valor), "parcial": parcial, "data": v.data.Format("2006-01-02"), "baixa_id": id, "credito_id": v.credito})
}

// faltaNoTetoDaBaixa diz o caminho quando a baixa passa do teto do dia. A conta que já existia aceita o pedido de aprovação; a criada
// nesta mesma gravação não existe para pedir: a lançada à mão pode ser salva sem pagar, e as que nascem de outro documento (compra,
// adiantamento) ficam com quem gravou o documento, que sabe o que dá para pedir.
func faltaNoTetoDaBaixa(ctx context.Context, tx pgx.Tx, x linha, erro error) error {
	if e, ok := apperr.As(erro); !ok || e.Code != apperr.CodigoGerenteExigido {
		return erro
	}
	var nova bool
	if err := tx.QueryRow(ctx, `SELECT created_at = now() FROM lancamentos WHERE id = $1`, x.ID).Scan(&nova); err != nil {
		return err
	}
	switch {
	case !nova:
		return aprovacao.FaltaNoTeto(erro, x.ID, aprovacao.Pagamento, "")
	case x.Origem == "manual":
		return aprovacao.FaltaNoTeto(erro, x.ID, aprovacao.Pagamento, aprovacao.SaidaSalveSemPagar)
	}
	return erro
}

// baixarTotalCom quita o saldo inteiro (usado na criação com Pago, com as linhas de juros, desconto e tarifa já em v); o valor vem do saldo.
func baixarTotalCom(ctx context.Context, tx pgx.Tx, id uuid.UUID, v valoresBaixa) (bool, error) {
	x, err := carregar(ctx, tx, "", id, true)
	if err != nil {
		return false, err
	}
	v.valor = x.saldo()
	if _, err := registrarBaixa(ctx, tx, x, v); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) Baixar(ctx context.Context, tipo string, id uuid.UUID, in LancamentoBaixaInput) (Lancamento, error) {
	if err := exigir(ctx, tipo, "baixar"); err != nil {
		return Lancamento{}, err
	}
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return Lancamento{}, err
	}
	var out Lancamento
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		if err := baixarOuUsarCredito(ctx, tx, tipo, id, in); err != nil {
			return err
		}
		x, err := carregar(ctx, tx, tipo, id, false)
		if err != nil {
			return err
		}
		out, err = detalhar(ctx, tx, x)
		return err
	})
	return out, err
}

// baixarTx é o miolo da baixa: trava o lançamento, confere e registra. Devolve o id da baixa. Quem chama confere a permissão.
func baixarTx(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, in LancamentoBaixaInput) (uuid.UUID, error) {
	return baixarTxCom(ctx, tx, tipo, id, in, false)
}

func baixarTxCom(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, in LancamentoBaixaInput, semConta bool) (uuid.UUID, error) {
	x, err := carregar(ctx, tx, tipo, id, true)
	if err != nil {
		return uuid.Nil, err
	}
	if x.TransfID != nil {
		return uuid.Nil, apperr.Conflict("Os lançamentos de uma transferência nascem quitados.")
	}
	if err := confirmarBaixaNaMaquininha(ctx, tx, id, in.ConfirmarMaquininha); err != nil {
		return uuid.Nil, err
	}
	f := apperr.Fields{}
	v := valoresBaixa{data: lerDataOpcional(f, "data", in.Data), forma: in.FormaPagamentoID, conta: in.ContaBancariaID, obs: strings.TrimSpace(in.Observacao), semConta: semConta}
	v.valor = x.saldo()
	if strings.TrimSpace(in.Valor) != "" {
		v.valor = num.Moeda(f, "valor", in.Valor)
	}
	lerLinhasBaixa(f, in.BaixaLinhasInput, &v)
	if err := f.Err(); err != nil {
		return uuid.Nil, err
	}
	return registrarBaixa(ctx, tx, x, v)
}

// BaixarRecebimentoEmTx baixa uma conta a receber na transação de quem chama, SEM conferir a permissão do Financeiro: o chamador (a entrega,
// LX-07) já conferiu a própria permissão. Devolve o id da baixa, para um estorno posterior.
func (s *Service) BaixarRecebimentoEmTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, in LancamentoBaixaInput) (uuid.UUID, error) {
	return baixarTx(ctx, tx, "receber", id, in)
}

// EstornarBaixaEmTx desfaz uma baixa de conta a receber na transação de quem chama (mesma regra de BaixarRecebimentoEmTx). Baixa já estornada vale como feito.
func (s *Service) EstornarBaixaEmTx(ctx context.Context, tx pgx.Tx, id, baixaID uuid.UUID) error {
	return estornarBaixaEmTx(ctx, tx, Receber, id, baixaID)
}

// EstornarPagamentoEmTx desfaz uma baixa de conta a pagar (o repasse de cheque, CHQ-01, estorna a baixa do fornecedor). Sem conferir a permissão do Financeiro:
// o chamador já conferiu a própria.
func (s *Service) EstornarPagamentoEmTx(ctx context.Context, tx pgx.Tx, id, baixaID uuid.UUID) error {
	return estornarBaixaEmTx(ctx, tx, Pagar, id, baixaID)
}

// BaixarSemContaEmTx baixa a conta (a pagar ou a receber) sem conta bancária, para o repasse de cheque (CHQ-01).
func (s *Service) BaixarSemContaEmTx(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, in LancamentoBaixaInput) (uuid.UUID, error) {
	return baixarTxCom(ctx, tx, tipo, id, in, true)
}

func estornarBaixaEmTx(ctx context.Context, tx pgx.Tx, tipo string, id, baixaID uuid.UUID) error {
	x, err := carregar(ctx, tx, tipo, id, true)
	if err != nil {
		return err
	}
	var ativa bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lancamento_baixas WHERE id = $1 AND lancamento_id = $2 AND estornada_em IS NULL)`, baixaID, id).Scan(&ativa); err != nil {
		return err
	}
	if !ativa {
		return nil
	}
	_, err = estornarBaixaTx(ctx, tx, x, &baixaID)
	return err
}

// BaixarLote quita o saldo inteiro de vários lançamentos. Os já quitados ou cancelados são ignorados.
func (s *Service) BaixarLote(ctx context.Context, tipo string, in LancamentoBaixaLoteInput) (LancamentoLoteResultado, error) {
	if err := exigir(ctx, tipo, "baixar"); err != nil {
		return LancamentoLoteResultado{}, err
	}
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return LancamentoLoteResultado{}, err
	}
	var out LancamentoLoteResultado
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		data := lerDataOpcional(f, "data", in.Data)
		if err := f.Err(); err != nil {
			return err
		}
		ids := slices.Clone(in.IDs)
		slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
		// PERM-12: todos os lançamentos antes do saldo do teto do dia, para o lote não travar em ciclo com uma baixa avulsa da mesma pessoa
		if _, err := tx.Exec(ctx, `SELECT 1 FROM lancamentos WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids); err != nil {
			return err
		}
		// acima da alçada: o lote segue conferindo as outras contas (nada fica: a transação desfaz tudo) para dizer quantas param
		var naAlcada error
		acima := 0
		// depois de uma recusa da alçada, outra recusa do produto não troca a mensagem; o erro que não é do produto (banco, rede) sobe
		// como é, para ir ao log
		outro := func(err error) error {
			if _, ok := apperr.As(err); ok {
				return cmp.Or(naAlcada, err)
			}
			return err
		}
		for _, id := range ids {
			x, err := carregar(ctx, tx, tipo, id, true)
			if err != nil {
				return outro(err)
			}
			if x.CanceladoEm != nil || x.saldo().Sign() <= 0 || x.TransfID != nil {
				out.Ignorados++
				continue
			}
			if err := confirmarBaixaNaMaquininha(ctx, tx, id, in.ConfirmarMaquininha); err != nil {
				return outro(err)
			}
			if _, err := registrarBaixa(ctx, tx, x, valoresBaixa{data: data, valor: x.saldo(), forma: in.FormaPagamentoID, conta: in.ContaBancariaID}); err != nil {
				if e, ok := apperr.As(err); ok && e.Code == aprovacao.CodigoNecessaria {
					naAlcada, acima = cmp.Or(naAlcada, err), acima+1
					continue
				}
				return outro(err)
			}
			out.Baixados++
		}
		if acima > 1 {
			// sem o documento anotado no erro: a liberação num clique vale para um só, e aqui ela não é oferecida
			return apperr.ConflictCode(aprovacao.CodigoNecessaria, fmt.Sprintf("%d contas deste lote estão acima da alçada de pagamento, e a liberação direta vale para apenas uma: solicite a aprovação de cada uma antes de baixar o lote (baixar uma por vez também pede a aprovação de cada uma).", acima))
		}
		return naAlcada
	})
	return out, err
}

// conferirBaixas recusa estornar baixa cuja data cai em período fechado do financeiro (OE-01): o estorno mexe no caixa daquele dia.
// Confere as baixas ativas do lançamento, ou só a indicada.
func conferirBaixas(ctx context.Context, tx pgx.Tx, lancID uuid.UUID, baixaID *uuid.UUID) error {
	drows, err := tx.Query(ctx, `SELECT data FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL AND ($2::uuid IS NULL OR id = $2)`, lancID, baixaID)
	if err != nil {
		return err
	}
	datas, err := pgx.CollectRows(drows, pgx.RowTo[time.Time])
	if err != nil {
		return err
	}
	for _, d := range datas {
		if err := conferirFechamento(ctx, tx, d); err != nil {
			return err
		}
	}
	return nil
}

// estornarBaixaTx marca como estornadas as baixas ativas do lançamento (já travado), ou só a indicada, refaz situação
// e valor pago e reabre os boletos que o retorno tinha pago com elas. Devolve quantas baixas foram estornadas (0 se não
// havia nenhuma ativa).
func estornarBaixaTx(ctx context.Context, tx pgx.Tx, x linha, baixaID *uuid.UUID) (int64, error) {
	// CON-01: baixa dada pela conciliação de cartões só se desfaz pela conciliação do extrato (o repasse e a linha voltam juntos)
	var deCartao bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cartao_parcelas p JOIN lancamento_baixas b ON b.id = p.baixa_id
		WHERE b.lancamento_id = $1 AND b.estornada_em IS NULL AND ($2::uuid IS NULL OR b.id = $2))`, x.ID, baixaID).Scan(&deCartao); err != nil {
		return 0, err
	}
	if deCartao {
		return 0, apperr.Conflict("Esta baixa veio da conciliação de cartões: desfaça na conciliação do extrato (Financeiro › Conciliação), para que o repasse e a linha do banco sejam revertidos juntos.")
	}
	if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Lancamento, x.SituacaoID, "alterar lançamentos"); err != nil {
		return 0, err
	}
	if err := conferirBaixas(ctx, tx, x.ID, baixaID); err != nil {
		return 0, err
	}
	if err := acesso.ConferirMedidas(ctx, tx, x.LojaID, x.ID, acesso.Medida{Chave: "financeiro.estorno_janela_h", Calcular: func() (decimal.Decimal, error) {
		var inicio *time.Time
		err := tx.QueryRow(ctx, `SELECT min(created_at) FROM lancamento_baixas WHERE lancamento_id=$1 AND estornada_em IS NULL AND ($2::uuid IS NULL OR id=$2)`, x.ID, baixaID).Scan(&inicio)
		if err != nil || inicio == nil {
			return decimal.Zero, err
		}
		return acesso.Horas(*inicio, time.Now()), nil
	}}); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `UPDATE lancamento_baixas SET estornada_em = now(), estornada_por = $3
		WHERE lancamento_id = $1 AND estornada_em IS NULL AND ($2::uuid IS NULL OR id = $2) RETURNING id`, x.ID, baixaID, authctx.Atual(ctx).Nome)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	n := int64(len(ids))
	if n == 0 {
		return 0, nil
	}
	if err := recalcular(ctx, tx, x.ID); err != nil {
		return 0, err
	}
	if err := reabrirBoletosDasBaixas(ctx, tx, ids); err != nil {
		return 0, err
	}
	if err := devolverAbatimentos(ctx, tx, ids); err != nil { // FIN-10: o crédito usado por estas baixas volta ao adiantamento
		return 0, err
	}
	if err := acertarPagamentos(ctx, tx, false, ids...); err != nil {
		return 0, err
	}
	return n, audit.Log(ctx, tx, "lancamento", x.ID, "baixa_estornada", map[string]any{"baixas": n})
}

// EstornarBaixas é o "cancelar confirmação": desfaz uma baixa (ou todas) e o lançamento volta a ficar em aberto.
func (s *Service) EstornarBaixas(ctx context.Context, tipo string, id uuid.UUID, baixaID *uuid.UUID, conferir ...edicao.Conferencia) (Lancamento, error) {
	if err := exigir(ctx, tipo, "baixar"); err != nil {
		return Lancamento{}, err
	}
	var out Lancamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, tipo, id, true)
		if err != nil {
			return err
		}
		if x.TransfID != nil {
			return apperr.Conflict("Os lançamentos de uma transferência são desfeitos pela transferência.")
		}
		if x.Origem == OrigemAdiantamento {
			if x.Tipo == Receber {
				return apperr.Conflict("Este recebimento é um adiantamento do cliente; desfaça-o em Crédito do cliente.")
			}
			return apperr.Conflict("Este lançamento é um adiantamento a fornecedor: estorne o adiantamento, que só é possível enquanto nenhum abatimento o usou.")
		}
		if err := edicao.ConferirTudo(ctx, tx, conferir); err != nil {
			return err
		}
		n, err := estornarBaixaTx(ctx, tx, x, baixaID)
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.Conflict("Este lançamento não tem baixa para estornar.")
		}
		x, err = carregar(ctx, tx, tipo, id, false)
		if err != nil {
			return err
		}
		out, err = detalhar(ctx, tx, x)
		return err
	})
	return out, err
}

// Cancelar tira o lançamento dos totais sem apagá-lo. Só vale sem baixa ativa.
func (s *Service) Cancelar(ctx context.Context, tipo string, id uuid.UUID) (Lancamento, error) {
	if err := exigir(ctx, tipo, "editar"); err != nil {
		return Lancamento{}, err
	}
	var out Lancamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = s.cancelarTx(ctx, tx, tipo, id)
		return err
	})
	return out, err
}

// CancelarEmTx é o Cancelar na transação de quem chama (o desfazer do fechamento de comissões cancela a conta a pagar junto com o
// fechamento). Confere a mesma permissão e as mesmas regras: sem baixa ativa, período aberto, sem boleto ativo.
func (s *Service) CancelarEmTx(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID) (Lancamento, error) {
	if err := exigir(ctx, tipo, "editar"); err != nil {
		return Lancamento{}, err
	}
	return s.cancelarTx(ctx, tx, tipo, id)
}

func (s *Service) cancelarTx(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID) (Lancamento, error) {
	x, err := carregar(ctx, tx, tipo, id, true)
	if err != nil {
		return Lancamento{}, err
	}
	switch {
	case x.CanceladoEm != nil:
		return Lancamento{}, apperr.Conflict("Este lançamento já está cancelado.")
	case x.Pago.IsPositive():
		return Lancamento{}, apperr.Conflict("Há baixa neste lançamento. Cancele a confirmação (estorne a baixa) antes de cancelar.")
	case x.TransfID != nil:
		return Lancamento{}, apperr.Conflict("Os lançamentos de uma transferência são desfeitos pela transferência.")
	case x.Origem == origemFatura:
		return Lancamento{}, apperr.Conflict("Esta conta vem da fatura do cartão. Reabra a fatura em Cartões em vez de cancelar.")
	}
	if err := conferirFechamento(ctx, tx, x.Competencia); err != nil {
		return Lancamento{}, err
	}
	if err := boletoAtivoImpede(ctx, tx, id, "cancelar"); err != nil {
		return Lancamento{}, err
	}
	if err := cobrancaOnlineImpede(ctx, tx, id, "cancelar"); err != nil {
		return Lancamento{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE lancamentos SET cancelado_em = now(), updated_at = now() WHERE id = $1`, id); err != nil {
		return Lancamento{}, err
	}
	if err := audit.Log(ctx, tx, "lancamento", id, "cancelado", nil); err != nil {
		return Lancamento{}, err
	}
	x, err = carregar(ctx, tx, tipo, id, false)
	if err != nil {
		return Lancamento{}, err
	}
	return detalhar(ctx, tx, x)
}

// Excluir apaga lançamentos (sem baixa ativa e que não vieram de venda, compra ou transferência).
func (s *Service) Excluir(ctx context.Context, tipo string, ids []uuid.UUID, conferir ...edicao.Conferencia) (int, error) {
	if err := exigir(ctx, tipo, "excluir"); err != nil {
		return 0, err
	}
	n := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, id := range ids {
			if err := excluirTx(ctx, tx, tipo, id, conferir...); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// excluirTx é uma exclusão do Excluir, com todas as recusas, na transação de quem chama (a permissão já foi conferida).
func excluirTx(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, conferir ...edicao.Conferencia) error {
	x, err := carregar(ctx, tx, tipo, id, true)
	if err != nil {
		return err
	}
	ref := fmt.Sprintf("O lançamento nº %d", x.Numero)
	switch {
	case x.Pago.IsPositive():
		return apperr.Conflict(ref + " tem baixa. Cancele a confirmação antes de excluir.")
	case x.TransfID != nil:
		return apperr.Conflict(ref + " é de uma transferência; exclua a transferência.")
	case ehDocumento(x.Origem):
		return apperr.Conflict(ref + " vem de uma " + nomeDocumento(x.Origem) + ". Altere a situação no documento de origem em vez de excluir.")
	case !x.PermiteEdicao:
		return apperr.Conflict(ref + " está em " + x.SituacaoNome + ", que bloqueia alterações.")
	}
	if err := conferirFechamento(ctx, tx, x.Competencia); err != nil {
		return err
	}
	if err := boletoAtivoImpede(ctx, tx, id, "excluir"); err != nil {
		return err
	}
	if err := cobrancaOnlineImpede(ctx, tx, id, "excluir"); err != nil {
		return err
	}
	if err := edicao.ConferirTudo(ctx, tx, conferir); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE lancamentos SET deleted_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "lancamento", id, "excluido", map[string]any{"numero": x.Numero})
}

// LancamentoDuplicarInput é o que se muda na cópia (GAP-03); sem nada, a cópia sai igual ao original.
type LancamentoDuplicarInput struct {
	Vencimento  string `json:"vencimento,omitempty" required:"false" doc:"AAAA-MM-DD. Vazio: o mesmo vencimento do original"`
	Competencia string `json:"competencia,omitempty" required:"false" doc:"AAAA-MM-DD. Vazio: a do original, ou o novo vencimento quando ele for informado"`
}

// Duplicar cria um lançamento novo, em aberto e sem baixas, com os mesmos dados. A cópia pode ganhar outro vencimento.
func (s *Service) Duplicar(ctx context.Context, tipo string, id uuid.UUID, in LancamentoDuplicarInput) (Lancamento, error) {
	if err := exigir(ctx, tipo, "criar"); err != nil {
		return Lancamento{}, err
	}
	f := apperr.Fields{}
	novoVenc := num.Data(f, "vencimento", in.Vencimento, false)
	novaComp := num.Data(f, "competencia", in.Competencia, false)
	if err := f.Err(); err != nil {
		return Lancamento{}, err
	}
	var out Lancamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, tipo, id, false)
		if err != nil {
			return err
		}
		if ehDocumento(x.Origem) || x.TransfID != nil {
			return apperr.Conflict("Este lançamento não pode ser duplicado: ele pertence a outro documento.")
		}
		venc, comp := x.Vencimento, x.Competencia
		if novoVenc != nil {
			venc, comp = *novoVenc, *novoVenc
		}
		if novaComp != nil {
			comp = *novaComp
		}
		d := dados{descricao: x.Descricao, competencia: comp, vencimento: venc, valor: x.Valor, desconto: x.Desconto, juros: x.Juros,
			pessoaID: x.PessoaID, funcionarioID: x.FuncionarioID, plano: x.PlanoID, centro: x.CentroID, forma: x.FormaID, conta: x.ContaID,
			nfe: num.Nz(x.NFe), nfse: num.Nz(x.NFSe), obs: num.Nz(x.Obs), extras: x.Extras}
		rr, err := tx.Query(ctx, `SELECT plano_conta_id, centro_custo_id, percentual FROM lancamento_rateios WHERE lancamento_id = $1 ORDER BY ordem`, id)
		if err != nil {
			return err
		}
		d.rateio, err = pgx.CollectRows(rr, func(r pgx.CollectableRow) (linhaRateio, error) {
			var l linhaRateio
			err := r.Scan(&l.plano, &l.centro, &l.pct)
			return l, err
		})
		if err != nil {
			return err
		}
		sit, err := situacaoPendente(ctx, tx)
		if err != nil {
			return err
		}
		novo, numero, err := inserir(ctx, tx, novoLancamento{tipo: tipo, loja: authctx.Atual(ctx).LojaID, d: d, valor: x.Valor, desconto: x.Desconto, juros: x.Juros,
			vencimento: venc, parcela: 1, parcelas: 1, situacao: sit})
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lancamento", novo, "criado", map[string]any{"numero": numero, "duplicado_de": x.Numero}); err != nil {
			return err
		}
		nx, err := carregar(ctx, tx, tipo, novo, false)
		if err != nil {
			return err
		}
		out, err = detalhar(ctx, tx, nx)
		return err
	})
	return out, err
}

// ---------- Histórico e anotações ----------

func (s *Service) Eventos(ctx context.Context, tipo string, id uuid.UUID) ([]audit.Evento, error) {
	if err := exigir(ctx, tipo, "ver"); err != nil {
		return nil, err
	}
	var out []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := carregar(ctx, tx, tipo, id, false); err != nil {
			return err
		}
		var err error
		out, err = audit.List(ctx, tx, "lancamento", id)
		return err
	})
	if out == nil {
		out = []audit.Evento{}
	}
	return out, err
}

type LancamentoAnotacao struct {
	ID       uuid.UUID   `json:"id"`
	Texto    string      `json:"texto"`
	Mencoes  []uuid.UUID `json:"mencoes"`
	AtorNome string      `json:"ator_nome"`
	CriadoEm time.Time   `json:"criado_em"`
}

type LancamentoAnotacaoInput struct {
	Texto   string      `json:"texto" minLength:"1" maxLength:"2000"`
	Mencoes []uuid.UUID `json:"mencoes,omitempty" maxItems:"200" required:"false"`
}

func (s *Service) Anotacoes(ctx context.Context, tipo string, id uuid.UUID) ([]LancamentoAnotacao, error) {
	if err := exigir(ctx, tipo, "ver"); err != nil {
		return nil, err
	}
	var out []LancamentoAnotacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := carregar(ctx, tx, tipo, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, texto, mencoes, coalesce(ator_nome,''), created_at FROM anotacoes WHERE entidade = 'lancamento' AND entidade_id = $1 ORDER BY created_at`, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[LancamentoAnotacao])
		return err
	})
	if out == nil {
		out = []LancamentoAnotacao{}
	}
	return out, err
}

func (s *Service) Anotar(ctx context.Context, tipo string, id uuid.UUID, in LancamentoAnotacaoInput) (LancamentoAnotacao, error) {
	if err := exigir(ctx, tipo, "ver"); err != nil {
		return LancamentoAnotacao{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "mencoes", len(in.Mencoes), texto.MaxDestinatarios, "A lista de menções") {
		return LancamentoAnotacao{}, f.Err()
	}
	p := authctx.Atual(ctx)
	a := LancamentoAnotacao{ID: uuid.Must(uuid.NewV7()), Texto: strings.TrimSpace(in.Texto), Mencoes: in.Mencoes, AtorNome: p.Nome, CriadoEm: time.Now()}
	if a.Mencoes == nil {
		a.Mencoes = []uuid.UUID{}
	}
	if a.Texto == "" {
		return a, apperr.Invalid(map[string]string{"texto": "Informe o comentário."})
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				// ID próprio, fora do histórico do lançamento: app_aprovacao_elegivel tira do aprovador quem tem linha no audit_log do alvo
				err = audit.Log(ctx, tx, "anotacao", a.ID, "criada", map[string]any{"entidade": "lancamento", "entidade_id": id})
			}
		}()
		if _, err := carregar(ctx, tx, tipo, id, false); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO anotacoes (id, tenant_id, entidade, entidade_id, texto, mencoes, ator_id, ator_nome) VALUES ($1, app_tenant(), 'lancamento', $2, $3, $4, $5, $6)`,
			a.ID, id, a.Texto, a.Mencoes, p.AtorID(), p.Nome)
		if err != nil {
			return err
		}
		return notificacoes.AvisarMencoesTx(ctx, tx, notificacoes.EntidadeLancamento, id, a.ID, a.Texto, a.Mencoes)
	})
	return a, err
}

// ValorBaixa é o dinheiro que a baixa move (valor, ou o saldo inteiro, mais juros, multa e tarifa, cada um em valor absoluto), lido do servidor,
// para o perfil de IA conferir o teto de proposta antes de a baixa ser proposta ou confirmada. Não trava nem grava nada.
func ValorBaixa(ctx context.Context, tx pgx.Tx, raw json.RawMessage) (decimal.Decimal, error) {
	var in struct {
		Tipo   string               `json:"tipo"`
		ID     uuid.UUID            `json:"id"`
		Campos LancamentoBaixaInput `json:"campos"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return decimal.Zero, apperr.InvalidMsg("Baixa inválida.")
	}
	x, err := carregar(ctx, tx, in.Tipo, in.ID, false)
	if err != nil {
		return decimal.Zero, err
	}
	f := apperr.Fields{}
	var v valoresBaixa
	v.valor = x.saldo()
	if strings.TrimSpace(in.Campos.Valor) != "" {
		v.valor = num.Moeda(f, "valor", in.Campos.Valor)
	}
	lerLinhasBaixa(f, in.Campos.BaixaLinhasInput, &v)
	if err := f.Err(); err != nil {
		return decimal.Zero, err
	}
	return v.valor.Abs().Add(v.juros.Abs()).Add(v.multa.Abs()).Add(v.tarifa.Abs()), nil
}
