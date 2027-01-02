package financeiro

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/livro"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// OE-29b: adiantamento e crédito do cliente.
//
// O dinheiro adiantado entra na conta bancária por um lançamento a receber já quitado (origem "adiantamento", plano 2.3.4, que a DRE
// ignora: ainda é dívida com o cliente). O crédito é gasto numa baixa de conta a receber (lancamento_baixas.credito_id): a baixa quita o
// título e é quem reconhece a receita, mas não move dinheiro (efeitoBaixaSQL dá zero). O saldo é o valor menos as baixas ativas, então
// estornar a baixa devolve o saldo sozinho, e o fechamento do financeiro vale pelos mesmos conferirFechamento da baixa comum.

// creditoSaldoSQL é o que ainda resta de um crédito (alias c = creditos_cliente): cancelado não tem saldo.
const creditoSaldoSQL = `(CASE WHEN c.cancelado_em IS NOT NULL THEN 0 ELSE c.valor - coalesce((SELECT sum(b.valor) FROM lancamento_baixas b
	WHERE b.credito_id = c.id AND b.estornada_em IS NULL), 0) - coalesce((SELECT sum(d.valor) FROM credito_devolucoes d WHERE d.credito_id = c.id AND d.desfeita_em IS NULL), 0) END)`

// pagoComCreditoSQL é a parte do valor pago do lançamento (alias l) que veio de crédito do cliente: não é dinheiro novo no caixa.
const pagoComCreditoSQL = `coalesce((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.lancamento_id = l.id AND b.credito_id IS NOT NULL AND b.estornada_em IS NULL), 0)`

// totalFluxoSQL é o total do lançamento no fluxo de caixa: o que foi pago com crédito do cliente já entrou no caixa como adiantamento,
// então sai do total da conta a receber (senão o mesmo dinheiro apareceria duas vezes).
const totalFluxoSQL = `(` + totalSQL + ` - ` + pagoComCreditoSQL + `)`

const permCreditoVer = "financeiro.receber.ver"

type CreditoCliente struct {
	ID               uuid.UUID  `json:"id"`
	ClienteID        uuid.UUID  `json:"cliente_id"`
	ClienteNome      string     `json:"cliente_nome"`
	Origem           string     `json:"origem" enum:"adiantamento,excedente" doc:"adiantamento = dinheiro recebido antes da venda; excedente = recebido a mais numa baixa"`
	Data             string     `json:"data"`
	Valor            string     `json:"valor" doc:"Valor recebido"`
	Utilizado        string     `json:"utilizado" doc:"Quanto já pagou de contas a receber (baixas ativas)"`
	Devolvido        string     `json:"devolvido" doc:"Quanto já voltou ao cliente em dinheiro (devolução do adiantamento)"`
	Saldo            string     `json:"saldo" doc:"O que ainda pode ser usado; zero se cancelado"`
	LancamentoID     uuid.UUID  `json:"lancamento_id" doc:"Recebimento do dinheiro na conta bancária"`
	LancamentoNumero int64      `json:"lancamento_numero"`
	ContaNome        string     `json:"conta_nome"`
	Observacao       string     `json:"observacao"`
	CanceladoEm      *time.Time `json:"cancelado_em"`
	AtorNome         string     `json:"ator_nome"`
	CriadoEm         time.Time  `json:"criado_em"`
}

type AdiantamentoClienteInput struct {
	ClienteID        uuid.UUID  `json:"cliente_id" doc:"Cliente que pagou adiantado"`
	Valor            string     `json:"valor" doc:"Valor recebido, em reais"`
	Data             string     `json:"data,omitempty" required:"false" doc:"AAAA-MM-DD do recebimento. Vazio: hoje. Não pode estar em período fechado"`
	ContaBancariaID  *uuid.UUID `json:"conta_bancaria_id,omitempty" required:"false" doc:"Conta que recebeu o valor. Vazio: a da forma de pagamento"`
	FormaPagamentoID *uuid.UUID `json:"forma_pagamento_id,omitempty" required:"false" doc:"Vazio: a primeira forma ativa de recebimento"`
	Observacao       string     `json:"observacao,omitempty" required:"false" maxLength:"500" doc:"Observação livre"`
}

type FiltroCreditos struct {
	ClienteID string `query:"cliente_id" doc:"Só os créditos deste cliente"`
	ComSaldo  bool   `query:"com_saldo" doc:"true = só os que ainda têm saldo"`
	Page      int    `query:"page" default:"1" minimum:"1"`
	PerPage   int    `query:"per_page" minimum:"1" maximum:"200"`
}

type SaldoClienteCredito struct {
	ClienteID   uuid.UUID `json:"cliente_id"`
	ClienteNome string    `json:"cliente_nome"`
	Saldo       string    `json:"saldo"`
}

type PaginaCreditos struct {
	Items      []CreditoCliente      `json:"items"`
	Total      int                   `json:"total"`
	SaldoTotal string                `json:"saldo_total" doc:"Soma do saldo dos créditos filtrados (com cliente_id, o saldo dele)"`
	Clientes   []SaldoClienteCredito `json:"clientes" doc:"Saldo por cliente (só os que têm saldo), do maior para o menor. Vazio quando se filtra por cliente"`
	Page       int                   `json:"page"`
	PerPage    int                   `json:"per_page"`
}

type ExtratoCreditoLinha struct {
	Data             string     `json:"data"`
	Tipo             string     `json:"tipo" enum:"adiantamento,excedente,uso,estorno_uso,cancelamento,devolucao,estorno_devolucao"`
	Descricao        string     `json:"descricao"`
	Valor            string     `json:"valor" doc:"Com sinal: positivo aumenta o saldo, negativo diminui"`
	SaldoApos        string     `json:"saldo_apos"`
	CreditoID        uuid.UUID  `json:"credito_id"`
	LancamentoID     *uuid.UUID `json:"lancamento_id" doc:"Conta a receber paga com o crédito (uso e estorno) ou o recebimento (entrada)"`
	LancamentoNumero *int64     `json:"lancamento_numero"`
	BaixaID          *uuid.UUID `json:"baixa_id"`
	DevolucaoID      *uuid.UUID `json:"devolucao_id" doc:"Só na devolução em dinheiro: use em desfazer-devolucao"`
	Desfeita         bool       `json:"desfeita" doc:"Só na devolução: já foi desfeita"`
}

type ExtratoCredito struct {
	ClienteID   uuid.UUID             `json:"cliente_id"`
	ClienteNome string                `json:"cliente_nome"`
	Saldo       string                `json:"saldo"`
	Creditos    []CreditoCliente      `json:"creditos" doc:"Os créditos do cliente, do mais antigo para o mais novo (a ordem em que são usados)"`
	Linhas      []ExtratoCreditoLinha `json:"linhas" doc:"Movimentos em ordem cronológica, com o saldo corrido"`
}

// creditoUtilizadoSQL: o que as baixas ativas já gastaram do crédito.
const creditoUtilizadoSQL = `coalesce((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.credito_id = c.id AND b.estornada_em IS NULL), 0)`

const creditoDevolvidoSQL = `coalesce((SELECT sum(d.valor) FROM credito_devolucoes d WHERE d.credito_id = c.id AND d.desfeita_em IS NULL), 0)`

const creditoSelect = `SELECT c.id, c.cliente_id, coalesce(p.razao_social, p.nome, ''), c.origem, c.data, c.valor, ` + creditoUtilizadoSQL + `, ` + creditoDevolvidoSQL + `, ` + creditoSaldoSQL + `,
	c.lancamento_id, l.numero, coalesce(cb.nome, ''), coalesce(c.observacao, ''), c.cancelado_em, coalesce(c.ator_nome, ''), c.created_at
	FROM creditos_cliente c JOIN pessoas p ON p.id = c.cliente_id JOIN lancamentos l ON l.id = c.lancamento_id
	LEFT JOIN contas_bancarias cb ON cb.id = l.conta_bancaria_id`

func lerCredito(r pgx.CollectableRow) (CreditoCliente, error) {
	var c CreditoCliente
	var data time.Time
	var valor, usado, devolvido, saldo decimal.Decimal
	err := r.Scan(&c.ID, &c.ClienteID, &c.ClienteNome, &c.Origem, &data, &valor, &usado, &devolvido, &saldo, &c.LancamentoID, &c.LancamentoNumero, &c.ContaNome,
		&c.Observacao, &c.CanceladoEm, &c.AtorNome, &c.CriadoEm)
	c.Data, c.Valor, c.Utilizado, c.Devolvido, c.Saldo = data.Format("2006-01-02"), num.S2(valor), num.S2(usado), num.S2(devolvido), num.S2(saldo)
	return c, err
}

// travarCreditoCliente serializa tudo o que mexe no saldo de crédito de um cliente (uso, cancelamento, devolução). No READ COMMITTED a subconsulta
// do saldo é avaliada antes de esperar o bloqueio da linha, então dois usos juntos passariam do saldo; com este bloqueio por cliente (liberado no
// fim da transação) o saldo é lido depois, em outro comando, já com o resultado de quem chegou primeiro.
func travarCreditoCliente(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) error {
	return livro.Travar(ctx, tx, "credito_cliente", cliente)
}

// validarUsoCredito confere o crédito escolhido para a baixa (já na transação do lançamento): é do mesmo cliente, não está cancelado,
// já existia na data da baixa e tem saldo. Trava o crédito para dois usos juntos não passarem do saldo.
func validarUsoCredito(ctx context.Context, tx pgx.Tx, f apperr.Fields, x linha, v valoresBaixa) error {
	if x.Tipo != Receber {
		f.Add("usar_credito", "O crédito do cliente só pode ser usado em contas a receber.")
		return nil
	}
	var cliente uuid.UUID
	err := tx.QueryRow(ctx, `SELECT cliente_id FROM creditos_cliente WHERE id = $1`, *v.credito).Scan(&cliente)
	if err == pgx.ErrNoRows {
		return apperr.NotFound("Crédito do cliente")
	}
	if err != nil {
		return err
	}
	if err := travarCreditoCliente(ctx, tx, cliente); err != nil {
		return err
	}
	var cancelado *time.Time
	var data time.Time
	var saldo decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT c.cancelado_em, c.data, `+creditoSaldoSQL+` FROM creditos_cliente c WHERE c.id = $1`, *v.credito).Scan(&cancelado, &data, &saldo); err != nil {
		return err
	}
	switch {
	case cancelado != nil:
		return apperr.Conflict("Este crédito do cliente está cancelado.")
	case x.PessoaID == nil || *x.PessoaID != cliente:
		f.Add("usar_credito", "O crédito é de outro cliente: só pode ser usado em contas a receber do próprio cliente.")
	case v.data.Before(data):
		f.Add("data", "A data da baixa é anterior ao recebimento do crédito ("+br.DataBRDe(data)+").")
	case !livro.Cobre(saldo, v.valor):
		f.Add("valor", fmt.Sprintf("O crédito do cliente tem apenas %s de saldo.", br.Reais(saldo)))
	}
	for campo, val := range map[string]decimal.Decimal{"juros": v.juros, "multa": v.multa, "desconto": v.desconto, "tarifa": v.tarifa} {
		if val.IsPositive() {
			f.Add(campo, "A baixa paga com crédito do cliente não aceita juros, multa, desconto nem tarifa.")
		}
	}
	return nil
}

// baixarOuUsarCredito é o miolo da baixa do Service.Baixar: baixa em dinheiro (com excedente opcional que vira crédito) ou paga com o
// crédito do cliente. Quem chama já conferiu a permissão.
func baixarOuUsarCredito(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, in LancamentoBaixaInput) error {
	excedente := strings.TrimSpace(in.Excedente)
	if in.UsarCredito && excedente != "" {
		return apperr.Invalid(map[string]string{"excedente": "Pagando com o crédito do cliente não há excedente."})
	}
	if in.UsarCredito {
		return usarCreditoTx(ctx, tx, tipo, id, in)
	}
	if excedente == "" {
		_, err := baixarTx(ctx, tx, tipo, id, in)
		return err
	}
	f := apperr.Fields{}
	exc := num.Moeda(f, "excedente", excedente)
	if !exc.IsPositive() {
		f.Add("excedente", num.MsgValorPositivo)
	}
	if tipo != Receber {
		f.Add("excedente", "Só a conta a receber gera crédito do cliente.")
	}
	if err := f.Err(); err != nil {
		return err
	}
	if _, err := baixarTx(ctx, tx, tipo, id, in); err != nil {
		return err
	}
	x, err := carregar(ctx, tx, tipo, id, false)
	if err != nil {
		return err
	}
	if x.PessoaID == nil {
		return apperr.Invalid(map[string]string{"excedente": "A conta não tem cliente: o excedente precisa de um cliente para gerar crédito."})
	}
	forma, conta := in.FormaPagamentoID, in.ContaBancariaID
	data := lerDataOpcional(f, "data", in.Data)
	_, err = registrarCreditoRecebido(ctx, tx, creditoNovo{cliente: *x.PessoaID, loja: x.LojaID, valor: exc, data: data, forma: forma, conta: conta, origem: "excedente",
		descricao: fmt.Sprintf("Excedente recebido na conta a receber nº %d", x.Numero), obs: in.Observacao})
	return err
}

// usarCreditoTx paga a conta a receber com o crédito do cliente, do mais antigo para o mais novo, uma baixa por crédito.
func usarCreditoTx(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, in LancamentoBaixaInput) error {
	if tipo != Receber {
		return apperr.Invalid(map[string]string{"usar_credito": "O crédito do cliente só pode ser usado em contas a receber."})
	}
	x, err := carregar(ctx, tx, Receber, id, true)
	if err != nil {
		return err
	}
	if x.TransfID != nil {
		return apperr.Conflict("Os lançamentos de uma transferência nascem quitados.")
	}
	if err := confirmarBaixaNaMaquininha(ctx, tx, id, in.ConfirmarMaquininha); err != nil {
		return err
	}
	f := apperr.Fields{}
	data := lerDataOpcional(f, "data", in.Data)
	for campo, s := range map[string]string{"juros": in.Juros, "multa": in.Multa, "desconto": in.Desconto, "tarifa": in.Tarifa} {
		if strings.TrimSpace(s) != "" {
			f.Add(campo, "A baixa paga com crédito do cliente não aceita juros, multa, desconto nem tarifa.")
		}
	}
	if x.PessoaID == nil {
		f.Add("usar_credito", "A conta não tem cliente: sem cliente não há crédito para usar.")
	}
	var valor decimal.Decimal
	if strings.TrimSpace(in.Valor) != "" {
		valor = num.Moeda(f, "valor", in.Valor)
	}
	if err := f.Err(); err != nil {
		return err
	}
	if err := travarCreditoCliente(ctx, tx, *x.PessoaID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT c.id, `+creditoSaldoSQL+` FROM creditos_cliente c
		WHERE c.cliente_id = $1 AND c.cancelado_em IS NULL AND c.data <= $2 ORDER BY c.data, c.created_at, c.id`, *x.PessoaID, data)
	if err != nil {
		return err
	}
	type disp struct {
		id    uuid.UUID
		saldo decimal.Decimal
	}
	creditos, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (disp, error) {
		var d disp
		err := r.Scan(&d.id, &d.saldo)
		return d, err
	})
	if err != nil {
		return err
	}
	total := decimal.Zero
	for _, c := range creditos {
		total = total.Add(c.saldo)
	}
	if !total.IsPositive() {
		// crédito que só chega depois da data da baixa: a data é que está errada (422); sem crédito nenhum, é conflito (409)
		var primeira *time.Time
		if err := tx.QueryRow(ctx, `SELECT min(c.data) FROM creditos_cliente c WHERE c.cliente_id = $1 AND c.cancelado_em IS NULL AND c.data > $2 AND `+creditoSaldoSQL+` > 0`,
			*x.PessoaID, data).Scan(&primeira); err != nil {
			return err
		}
		if primeira != nil {
			return apperr.Invalid(map[string]string{"data": "O crédito do cliente só vale a partir de " + br.DataBRDe(*primeira) + ": a baixa não pode ser anterior ao recebimento."})
		}
		return apperr.Conflict("O cliente não tem crédito disponível até " + br.DataBRDe(data) + ".")
	}
	if valor.IsZero() {
		valor = decimal.Min(x.saldo(), total)
	}
	if !valor.IsPositive() {
		return apperr.Invalid(map[string]string{"valor": num.MsgValorPositivo})
	}
	if !livro.Cobre(total, valor) {
		return apperr.Invalid(map[string]string{"valor": fmt.Sprintf("O cliente tem apenas %s de crédito.", br.Reais(total))})
	}
	restante := valor
	for _, c := range creditos {
		if !restante.IsPositive() {
			break
		}
		if !c.saldo.IsPositive() {
			continue
		}
		parte := decimal.Min(c.saldo, restante)
		cid := c.id
		x, err = carregar(ctx, tx, Receber, id, true)
		if err != nil {
			return err
		}
		if _, err := registrarBaixa(ctx, tx, x, valoresBaixa{data: data, valor: parte, semCaixa: true, obs: strings.TrimSpace(in.Observacao), credito: &cid}); err != nil {
			return err
		}
		restante = restante.Sub(parte)
	}
	return nil
}

type creditoNovo struct {
	cliente, loja uuid.UUID
	valor         decimal.Decimal
	data          time.Time
	forma, conta  *uuid.UUID
	origem        string // adiantamento | excedente
	descricao     string
	obs           string
}

// registrarCreditoRecebido recebe o dinheiro na conta bancária (lançamento a receber quitado, origem "adiantamento") e abre o crédito.
// O fechamento do financeiro vale pela competência (inserir) e pela data da baixa (baixarAutomatico).
func registrarCreditoRecebido(ctx context.Context, tx pgx.Tx, n creditoNovo) (uuid.UUID, error) {
	plano, err := planoPadrao(ctx, tx, "2.3.4")
	if err != nil {
		return uuid.Nil, err
	}
	f := apperr.Fields{}
	if n.forma != nil {
		if err := confere(ctx, tx, f, "forma_pagamento_id", "formas", *n.forma); err != nil {
			return uuid.Nil, err
		}
	}
	if n.conta != nil {
		if err := confere(ctx, tx, f, "conta_bancaria_id", "contas", *n.conta); err != nil {
			return uuid.Nil, err
		}
	}
	if err := f.Err(); err != nil {
		return uuid.Nil, err
	}
	fi, err := formaDaParcela(ctx, tx, Receber, ParcelaOrigem{FormaID: n.forma})
	if err != nil {
		return uuid.Nil, err
	}
	var conta uuid.UUID
	if n.conta != nil {
		conta = *n.conta
	} else if conta, err = contaDaForma(ctx, tx, fi, n.loja); err != nil {
		return uuid.Nil, err
	}
	sit, err := situacaoPendente(ctx, tx)
	if err != nil {
		return uuid.Nil, err
	}
	var nome string
	if err := tx.QueryRow(ctx, `SELECT coalesce(razao_social, nome, '') FROM pessoas WHERE id = $1`, n.cliente).Scan(&nome); err != nil {
		return uuid.Nil, err
	}
	creditoID := uuid.Must(uuid.NewV7())
	cli := n.cliente
	desc := n.descricao
	if desc == "" {
		desc = "Adiantamento do cliente"
	}
	d := dados{descricao: desc + " " + nome, competencia: n.data, vencimento: n.data, valor: n.valor, pessoaID: &cli, plano: plano, forma: fi.id, conta: conta, obs: num.Nz(n.obs)}
	lid, numero, err := inserir(ctx, tx, novoLancamento{tipo: Receber, loja: n.loja, d: d, valor: n.valor, vencimento: n.data, parcela: 1, parcelas: 1,
		origem: OrigemAdiantamento, origemID: &creditoID, situacao: sit})
	if err != nil {
		return uuid.Nil, err
	}
	if err := audit.Log(ctx, tx, "lancamento", lid, "criado", map[string]any{"numero": numero, "origem": OrigemAdiantamento, "valor": num.S2(n.valor)}); err != nil {
		return uuid.Nil, err
	}
	if err := baixarAutomatico(ctx, tx, lid, n.valor, fi.id, conta, n.data, "Recebimento antecipado do cliente"); err != nil {
		return uuid.Nil, err
	}
	p := authctx.Atual(ctx)
	var criador *uuid.UUID
	if a := p.AtorID(); a != uuid.Nil {
		criador = &a
	}
	if _, err := tx.Exec(ctx, `INSERT INTO creditos_cliente (id, tenant_id, loja_id, cliente_id, lancamento_id, origem, valor, data, observacao, ator_nome, created_by)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10)`, creditoID, n.loja, n.cliente, lid, n.origem, n.valor, n.data, num.Nz(n.obs), p.Nome, criador); err != nil {
		return uuid.Nil, err
	}
	return creditoID, audit.Log(ctx, tx, "credito_cliente", creditoID, "criado", map[string]any{"valor": num.S2(n.valor), "origem": n.origem, "cliente_id": n.cliente, "lancamento_id": lid})
}

func (s *Service) obterCredito(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CreditoCliente, error) {
	rows, err := tx.Query(ctx, creditoSelect+` WHERE c.id = $1`, id)
	if err != nil {
		return CreditoCliente{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, lerCredito)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Crédito do cliente")
	}
	return c, err
}

// RegistrarAdiantamento recebe um valor adiantado do cliente: o dinheiro entra na conta bancária e vira crédito para as próximas baixas.
func (s *Service) RegistrarAdiantamento(ctx context.Context, in AdiantamentoClienteInput) (CreditoCliente, error) {
	for _, p := range []string{permLanc(Receber, "criar"), "financeiro.baixar"} {
		if err := perms.Require(ctx, p); err != nil {
			return CreditoCliente{}, err
		}
	}
	var out CreditoCliente
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		valor := num.Moeda(f, "valor", in.Valor)
		if !valor.IsPositive() {
			f.Add("valor", num.MsgValorPositivo)
		}
		data := lerDataOpcional(f, "data", in.Data)
		if err := f.Err(); err != nil {
			return err
		}
		var ehCliente bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL)`, in.ClienteID).Scan(&ehCliente); err != nil {
			return err
		}
		if !ehCliente {
			return apperr.Invalid(map[string]string{"cliente_id": "Cliente não encontrado."})
		}
		loja := authctx.Atual(ctx).LojaID
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		id, err := registrarCreditoRecebido(ctx, tx, creditoNovo{cliente: in.ClienteID, loja: loja, valor: valor, data: data, forma: in.FormaPagamentoID, conta: in.ContaBancariaID,
			origem: "adiantamento", descricao: "Adiantamento de", obs: in.Observacao})
		if err != nil {
			return err
		}
		out, err = s.obterCredito(ctx, tx, id)
		return err
	})
	return out, err
}

// CancelarCredito desfaz um adiantamento que ainda não foi usado: estorna o recebimento e cancela o lançamento. Crédito já gasto
// só se desfaz estornando antes as baixas que o usaram. Vale o fechamento do financeiro (o estorno mexe no caixa do dia).
func (s *Service) CancelarCredito(ctx context.Context, id uuid.UUID) (CreditoCliente, error) {
	for _, p := range []string{permLanc(Receber, "editar"), "financeiro.baixar"} {
		if err := perms.Require(ctx, p); err != nil {
			return CreditoCliente{}, err
		}
	}
	var out CreditoCliente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lid, cliente, lojaCredito uuid.UUID
		err := tx.QueryRow(ctx, `SELECT lancamento_id, cliente_id, loja_id FROM creditos_cliente WHERE id = $1`, id).Scan(&lid, &cliente, &lojaCredito)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Crédito do cliente")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, lojaCredito); err != nil {
			return err
		}
		if err := travarCreditoCliente(ctx, tx, cliente); err != nil {
			return err
		}
		var cancelado *time.Time
		var usado, devolvido decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT c.cancelado_em, `+creditoUtilizadoSQL+`, `+creditoDevolvidoSQL+` FROM creditos_cliente c WHERE c.id = $1`, id).Scan(&cancelado, &usado, &devolvido); err != nil {
			return err
		}
		switch {
		case cancelado != nil:
			return apperr.Conflict("Este crédito do cliente já está cancelado.")
		case usado.IsPositive():
			return apperr.Conflict(fmt.Sprintf("Este crédito já pagou %s de contas a receber. Estorne essas baixas antes de cancelá-lo.", br.Reais(usado)))
		case devolvido.IsPositive():
			return apperr.Conflict(fmt.Sprintf("%s deste crédito foram devolvidos ao cliente em dinheiro; não é possível cancelá-lo.", br.Reais(devolvido)))
		}
		x, err := carregar(ctx, tx, Receber, lid, true)
		if err != nil {
			return err
		}
		if err := conferirFechamento(ctx, tx, x.Competencia); err != nil {
			return err
		}
		if err := cobrancaOnlineImpede(ctx, tx, lid, "cancelar o crédito"); err != nil {
			return err
		}
		if _, err := estornarBaixaTx(ctx, tx, x, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lancamentos SET cancelado_em = now(), updated_at = now() WHERE id = $1`, lid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE creditos_cliente SET cancelado_em = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "credito_cliente", id, "cancelado", map[string]any{"lancamento_id": lid}); err != nil {
			return err
		}
		out, err = s.obterCredito(ctx, tx, id)
		return err
	})
	return out, err
}

// ListarCreditos lista os créditos com o saldo de cada um e o saldo por cliente.
func (s *Service) ListarCreditos(ctx context.Context, fl FiltroCreditos) (PaginaCreditos, error) {
	if err := perms.Require(ctx, permCreditoVer); err != nil {
		return PaginaCreditos{}, err
	}
	if err := cadastros.ExigirVerCredito(ctx); err != nil { // REGRAS-78
		return PaginaCreditos{}, err
	}
	page, per := fl.Page, fl.PerPage
	if per <= 0 || per > 200 {
		per = s.db.PaginaPadrao(ctx)
	}
	if page <= 0 {
		page = 1
	}
	out := PaginaCreditos{Items: []CreditoCliente{}, Clientes: []SaldoClienteCredito{}, SaldoTotal: "0.00", Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cc := db.NovasCondicoes("true")
		if lojas, restrito, err := perms.Restrito(ctx, tx); err != nil {
			return err
		} else if restrito {
			cc.Add("c.loja_id = ANY(?)", lojas)
		}
		cliente, errCli := uuid.Parse(fl.ClienteID)
		if fl.ClienteID != "" && errCli != nil {
			return apperr.Invalid(map[string]string{"cliente_id": "Id inválido."})
		}
		if errCli == nil {
			cc.Add("c.cliente_id = ?", cliente)
		}
		if fl.ComSaldo {
			cc.Raw(creditoSaldoSQL + " > 0")
		}
		cond, args := strings.Join(cc.Onde, " AND "), cc.Args
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(`+creditoSaldoSQL+`), 0) FROM creditos_cliente c WHERE `+cond, args...).Scan(&out.Total, &saldo); err != nil {
			return err
		}
		out.SaldoTotal = num.S2(saldo)
		rows, err := tx.Query(ctx, creditoSelect+` WHERE `+cond+` ORDER BY c.data DESC, c.created_at DESC, c.id`+(db.Janela{Page: page, Per: per}).SQL(), args...)
		if err != nil {
			return err
		}
		if out.Items, err = pgx.CollectRows(rows, lerCredito); err != nil {
			return err
		}
		if errCli == nil {
			return nil
		}
		rows, err = tx.Query(ctx, `SELECT c.cliente_id, coalesce(p.razao_social, p.nome, ''), sum(`+creditoSaldoSQL+`) s FROM creditos_cliente c JOIN pessoas p ON p.id = c.cliente_id
			WHERE `+cond+` GROUP BY c.cliente_id, p.razao_social, p.nome HAVING sum(`+creditoSaldoSQL+`) > 0 ORDER BY s DESC, 2 LIMIT 200`, args...)
		if err != nil {
			return err
		}
		out.Clientes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (SaldoClienteCredito, error) {
			var c SaldoClienteCredito
			var v decimal.Decimal
			err := r.Scan(&c.ClienteID, &c.ClienteNome, &v)
			c.Saldo = num.S2(v)
			return c, err
		})
		return err
	})
	return out, err
}

// SaldoCreditoCliente é o que a baixa de uma conta a receber pode usar do crédito do cliente.
type SaldoCreditoCliente struct {
	ClienteID uuid.UUID `json:"cliente_id"`
	Saldo     string    `json:"saldo" doc:"Crédito disponível do cliente na empresa toda, somando os recebidos em qualquer loja"`
}

// SaldoCreditoCliente (VENDAS-CRED-01) devolve só o total disponível, de todas as lojas, porque a baixa usa o crédito de qualquer uma (o
// CNPJ é um só). Sem loja, valor por crédito nem histórico: quem só vê algumas lojas continua vendo lista, extrato e estorno só delas.
func (s *Service) SaldoCreditoCliente(ctx context.Context, cliente uuid.UUID) (SaldoCreditoCliente, error) {
	out := SaldoCreditoCliente{ClienteID: cliente, Saldo: "0.00"}
	if err := perms.Require(ctx, permCreditoVer); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL)`, cliente).Scan(&existe); err != nil {
			return err
		} else if !existe {
			return apperr.NotFound("Cliente")
		}
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomClientes, acesso.OpVer, cliente, "Cliente"); err != nil { // PERM-05
			return err
		}
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(`+creditoSaldoSQL+`), 0) FROM creditos_cliente c WHERE c.cliente_id = $1`, cliente).Scan(&saldo); err != nil {
			return err
		}
		out.Saldo = num.S2(saldo)
		return nil
	})
	return out, err
}

// ExtratoCreditoCliente é o extrato do crédito de um cliente: entradas, usos, estornos e cancelamentos, com o saldo corrido.
func (s *Service) ExtratoCreditoCliente(ctx context.Context, cliente uuid.UUID) (ExtratoCredito, error) {
	if err := perms.Require(ctx, permCreditoVer); err != nil {
		return ExtratoCredito{}, err
	}
	if err := cadastros.ExigirVerCredito(ctx); err != nil { // REGRAS-78
		return ExtratoCredito{}, err
	}
	out := ExtratoCredito{ClienteID: cliente, Saldo: "0.00", Creditos: []CreditoCliente{}, Linhas: []ExtratoCreditoLinha{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT coalesce(razao_social, nome, '') FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL`, cliente).Scan(&out.ClienteNome); err == pgx.ErrNoRows {
			return apperr.NotFound("Cliente")
		} else if err != nil {
			return err
		}
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomClientes, acesso.OpVer, cliente, "Cliente"); err != nil { // PERM-05
			return err
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		// L3: quem só vê algumas lojas só vê os créditos recebidos nelas (o uso na baixa vale para a empresa toda, como o CNPJ é um só)
		rows, err := tx.Query(ctx, creditoSelect+` WHERE c.cliente_id = $1 AND (NOT $2::boolean OR c.loja_id = ANY($3)) ORDER BY c.data, c.created_at, c.id`, cliente, restrito, lojas)
		if err != nil {
			return err
		}
		if out.Creditos, err = pgx.CollectRows(rows, lerCredito); err != nil {
			return err
		}
		type mov struct {
			quando time.Time
			linha  ExtratoCreditoLinha
			sinal  decimal.Decimal
		}
		var movs []mov
		for _, c := range out.Creditos {
			v := num.DecOuZero(c.Valor)
			lid, nl := c.LancamentoID, c.LancamentoNumero
			desc := map[string]string{"adiantamento": "Adiantamento recebido", "excedente": "Excedente recebido"}[c.Origem] + fmt.Sprintf(" (recebimento nº %d)", nl)
			movs = append(movs, mov{c.CriadoEm, ExtratoCreditoLinha{Data: c.Data, Tipo: c.Origem, Descricao: desc, CreditoID: c.ID, LancamentoID: &lid, LancamentoNumero: &nl}, v})
			if c.CanceladoEm != nil {
				movs = append(movs, mov{*c.CanceladoEm, ExtratoCreditoLinha{Data: br.DataEm(*c.CanceladoEm), Tipo: "cancelamento",
					Descricao: fmt.Sprintf("Crédito cancelado (recebimento nº %d)", nl), CreditoID: c.ID, LancamentoID: &lid, LancamentoNumero: &nl}, v.Neg()})
			}
		}
		rows, err = tx.Query(ctx, `SELECT b.id, b.credito_id, b.data, b.valor, b.created_at, b.estornada_em, l.id, l.numero
			FROM lancamento_baixas b JOIN creditos_cliente c ON c.id = b.credito_id JOIN lancamentos l ON l.id = b.lancamento_id
			WHERE c.cliente_id = $1 AND (NOT $2::boolean OR c.loja_id = ANY($3)) ORDER BY b.created_at`, cliente, restrito, lojas)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var baixa, credito, lid uuid.UUID
			var data, criado time.Time
			var estornada *time.Time
			var v decimal.Decimal
			var numero int64
			if err := rows.Scan(&baixa, &credito, &data, &v, &criado, &estornada, &lid, &numero); err != nil {
				return err
			}
			b, l, n := baixa, lid, numero
			movs = append(movs, mov{criado, ExtratoCreditoLinha{Data: data.Format("2006-01-02"), Tipo: "uso", Descricao: fmt.Sprintf("Pagou a conta a receber nº %d", n),
				CreditoID: credito, LancamentoID: &l, LancamentoNumero: &n, BaixaID: &b}, v.Neg()})
			if estornada != nil {
				movs = append(movs, mov{*estornada, ExtratoCreditoLinha{Data: br.DataEm(*estornada), Tipo: "estorno_uso",
					Descricao: fmt.Sprintf("Baixa estornada na conta a receber nº %d", n), CreditoID: credito, LancamentoID: &l, LancamentoNumero: &n, BaixaID: &b}, v})
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		drows, err := tx.Query(ctx, `SELECT d.credito_id, d.data, d.valor, d.created_at, l.id, l.numero, d.id, d.desfeita_em
			FROM credito_devolucoes d JOIN creditos_cliente c ON c.id = d.credito_id JOIN lancamentos l ON l.id = d.lancamento_id
			WHERE c.cliente_id = $1 AND (NOT $2::boolean OR c.loja_id = ANY($3)) ORDER BY d.created_at`, cliente, restrito, lojas)
		if err != nil {
			return err
		}
		defer drows.Close()
		for drows.Next() {
			var credito, lid, did uuid.UUID
			var data, criado time.Time
			var desfeita *time.Time
			var v decimal.Decimal
			var numero int64
			if err := drows.Scan(&credito, &data, &v, &criado, &lid, &numero, &did, &desfeita); err != nil {
				return err
			}
			l, n, d := lid, numero, did
			movs = append(movs, mov{criado, ExtratoCreditoLinha{Data: data.Format("2006-01-02"), Tipo: "devolucao", Descricao: fmt.Sprintf("Devolvido ao cliente em dinheiro (pagamento nº %d)", n),
				CreditoID: credito, LancamentoID: &l, LancamentoNumero: &n, DevolucaoID: &d, Desfeita: desfeita != nil}, v.Neg()})
			if desfeita != nil {
				movs = append(movs, mov{*desfeita, ExtratoCreditoLinha{Data: br.DataEm(*desfeita), Tipo: "estorno_devolucao",
					Descricao: fmt.Sprintf("Devolução desfeita (pagamento nº %d estornado)", n), CreditoID: credito, LancamentoID: &l, LancamentoNumero: &n, DevolucaoID: &d}, v})
			}
		}
		if err := drows.Err(); err != nil {
			return err
		}
		sort.SliceStable(movs, func(i, j int) bool {
			if movs[i].linha.Data != movs[j].linha.Data {
				return movs[i].linha.Data < movs[j].linha.Data
			}
			return movs[i].quando.Before(movs[j].quando)
		})
		saldo := decimal.Zero
		for _, m := range movs {
			saldo = saldo.Add(m.sinal)
			m.linha.Valor, m.linha.SaldoApos = num.S2(m.sinal), num.S2(saldo)
			out.Linhas = append(out.Linhas, m.linha)
		}
		out.Saldo = num.S2(saldo)
		return nil
	})
	return out, err
}

type DevolucaoCreditoInput struct {
	CodigoGerente    string     `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o seu teto de pagamentos do dia (módulo de permissões ativo)"`
	Valor            string     `json:"valor,omitempty" required:"false" doc:"Valor da devolução em dinheiro. Vazio: todo o saldo do crédito"`
	Data             string     `json:"data,omitempty" required:"false" doc:"AAAA-MM-DD da saída do dinheiro. Vazio: hoje. Não pode estar em período fechado nem ser anterior ao recebimento"`
	ContaBancariaID  *uuid.UUID `json:"conta_bancaria_id,omitempty" required:"false" doc:"Conta de saída do valor. Vazio: a da forma de pagamento"`
	FormaPagamentoID *uuid.UUID `json:"forma_pagamento_id,omitempty" required:"false" doc:"Vazio: a primeira forma ativa de pagamento"`
	Observacao       string     `json:"observacao,omitempty" required:"false" maxLength:"500" doc:"Observação livre"`
}

// DevolverCredito devolve ao cliente, em dinheiro, o que sobrou de um adiantamento: cria a saída já paga (conta a pagar, plano 2.3.2, origem
// "adiantamento") e tira o valor do saldo do crédito. Vale o fechamento do financeiro; a baixa da saída entra na conciliação como qualquer outra.
func (s *Service) DevolverCredito(ctx context.Context, id uuid.UUID, in DevolucaoCreditoInput) (CreditoCliente, error) {
	for _, p := range []string{permLanc(Pagar, "criar"), "financeiro.baixar"} {
		if err := perms.Require(ctx, p); err != nil {
			return CreditoCliente{}, err
		}
	}
	f := apperr.Fields{}
	var valor decimal.Decimal
	if strings.TrimSpace(in.Valor) != "" {
		if valor = num.Moeda(f, "valor", in.Valor); !valor.IsPositive() {
			f.Add("valor", num.MsgValorPositivo)
		}
	}
	data := lerDataOpcional(f, "data", in.Data)
	if err := f.Err(); err != nil {
		return CreditoCliente{}, err
	}
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return CreditoCliente{}, err
	}
	var out CreditoCliente
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		var cliente, lojaCredito uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT cliente_id, loja_id FROM creditos_cliente WHERE id = $1`, id).Scan(&cliente, &lojaCredito); err == pgx.ErrNoRows {
			return apperr.NotFound("Crédito do cliente")
		} else if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, lojaCredito); err != nil {
			return err
		}
		if err := travarCreditoCliente(ctx, tx, cliente); err != nil {
			return err
		}
		var cancelado *time.Time
		var dataCredito time.Time
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT c.cancelado_em, c.data, `+creditoSaldoSQL+` FROM creditos_cliente c WHERE c.id = $1`, id).Scan(&cancelado, &dataCredito, &saldo); err != nil {
			return err
		}
		if err := aprovacao.ConferirRetrato(ctx, tx, id); err != nil { // Q14
			return err
		}
		ctx, err := aprovacao.ComTeto(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case cancelado != nil:
			return apperr.Conflict("Este crédito do cliente está cancelado.")
		case !saldo.IsPositive():
			return apperr.Conflict("Este crédito não tem saldo para devolver.")
		case data.Before(dataCredito):
			return apperr.Invalid(map[string]string{"data": "A data é anterior ao recebimento do crédito (" + br.DataBRDe(dataCredito) + ")."})
		}
		if valor.IsZero() {
			valor = saldo
		}
		if !livro.Cobre(saldo, valor) {
			return apperr.Invalid(map[string]string{"valor": fmt.Sprintf("O crédito tem apenas %s de saldo.", br.Reais(saldo))})
		}
		loja := authctx.Atual(ctx).LojaID
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		// OE-19: dinheiro saindo da empresa passa pela alçada de pagamento; a aprovação é pedida para o crédito (alvo) e gasta aqui
		if err := aprovacao.Exigir(ctx, tx, aprovacao.Consulta{Tipo: aprovacao.Pagamento, Loja: lojaCredito, AlvoID: id, Valor: valor, Base: valor, Consome: true}); err != nil {
			return err
		}
		ff := apperr.Fields{}
		if in.FormaPagamentoID != nil {
			if err := confere(ctx, tx, ff, "forma_pagamento_id", "formas", *in.FormaPagamentoID); err != nil {
				return err
			}
		}
		if in.ContaBancariaID != nil {
			if err := confere(ctx, tx, ff, "conta_bancaria_id", "contas", *in.ContaBancariaID); err != nil {
				return err
			}
		}
		if err := ff.Err(); err != nil {
			return err
		}
		plano, err := planoPadrao(ctx, tx, "2.3.2")
		if err != nil {
			return err
		}
		fi, err := formaDaParcela(ctx, tx, Pagar, ParcelaOrigem{FormaID: in.FormaPagamentoID})
		if err != nil {
			return err
		}
		var conta uuid.UUID
		if in.ContaBancariaID != nil {
			conta = *in.ContaBancariaID
		} else if conta, err = contaDaForma(ctx, tx, fi, loja); err != nil {
			return err
		}
		sit, err := situacaoPendente(ctx, tx)
		if err != nil {
			return err
		}
		var nome string
		if err := tx.QueryRow(ctx, `SELECT coalesce(razao_social, nome, '') FROM pessoas WHERE id = $1`, cliente).Scan(&nome); err != nil {
			return err
		}
		cli := cliente
		d := dados{descricao: "Devolução de adiantamento a " + nome, competencia: data, vencimento: data, valor: valor, pessoaID: &cli, plano: plano, forma: fi.id, conta: conta, obs: num.Nz(in.Observacao)}
		lid, numero, err := inserir(ctx, tx, novoLancamento{tipo: Pagar, loja: loja, d: d, valor: valor, vencimento: data, parcela: 1, parcelas: 1, origem: OrigemAdiantamento, origemID: &id, situacao: sit})
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lancamento", lid, "criado", map[string]any{"numero": numero, "origem": OrigemAdiantamento, "valor": num.S2(valor)}); err != nil {
			return err
		}
		if err := baixarAutomatico(ctx, tx, lid, valor, fi.id, conta, data, "Devolução do adiantamento ao cliente"); err != nil {
			return aprovacao.FaltaNoTeto(err, id, aprovacao.Pagamento, "") // tetos-57: a aprovação é pedida para o crédito, que já existe
		}
		p := authctx.Atual(ctx)
		var criador *uuid.UUID
		if a := p.AtorID(); a != uuid.Nil {
			criador = &a
		}
		if _, err := tx.Exec(ctx, `INSERT INTO credito_devolucoes (id, tenant_id, credito_id, lancamento_id, valor, data, observacao, ator_nome, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)`, uuid.Must(uuid.NewV7()), id, lid, valor, data, num.Nz(in.Observacao), p.Nome, criador); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "credito_cliente", id, "devolvido", map[string]any{"valor": num.S2(valor), "lancamento_id": lid}); err != nil {
			return err
		}
		out, err = s.obterCredito(ctx, tx, id)
		return err
	})
	return out, err
}

// DesfazerDevolucaoCredito desfaz uma devolução de adiantamento: estorna a baixa da saída (que não pode estar conciliada com o extrato nem cair em
// período fechado), cancela o lançamento e devolve o valor ao saldo do crédito.
func (s *Service) DesfazerDevolucaoCredito(ctx context.Context, credito, devolucao uuid.UUID) (CreditoCliente, error) {
	for _, p := range []string{permLanc(Pagar, "editar"), "financeiro.baixar"} {
		if err := perms.Require(ctx, p); err != nil {
			return CreditoCliente{}, err
		}
	}
	var out CreditoCliente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var cliente, lid, lojaCredito uuid.UUID
		err := tx.QueryRow(ctx, `SELECT c.cliente_id, d.lancamento_id, c.loja_id FROM credito_devolucoes d JOIN creditos_cliente c ON c.id = d.credito_id WHERE d.id = $1 AND d.credito_id = $2`,
			devolucao, credito).Scan(&cliente, &lid, &lojaCredito)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Devolução do adiantamento")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, lojaCredito); err != nil {
			return err
		}
		if err := travarCreditoCliente(ctx, tx, cliente); err != nil {
			return err
		}
		var desfeita *time.Time
		var cancelado *time.Time
		if err := tx.QueryRow(ctx, `SELECT d.desfeita_em, c.cancelado_em FROM credito_devolucoes d JOIN creditos_cliente c ON c.id = d.credito_id WHERE d.id = $1`, devolucao).Scan(&desfeita, &cancelado); err != nil {
			return err
		}
		switch {
		case desfeita != nil:
			return apperr.Conflict("Esta devolução já foi desfeita.")
		case cancelado != nil:
			return apperr.Conflict("Este crédito do cliente está cancelado.")
		}
		x, err := carregar(ctx, tx, Pagar, lid, true)
		if err != nil {
			return err
		}
		var conciliada bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lancamento_baixas b WHERE b.lancamento_id = $1 AND b.estornada_em IS NULL AND (
				EXISTS (SELECT 1 FROM extrato_linhas e WHERE e.baixa_id = b.id) OR EXISTS (SELECT 1 FROM extrato_linha_itens i WHERE i.baixa_id = b.id)))`, lid).Scan(&conciliada); err != nil {
			return err
		}
		if conciliada {
			return apperr.Conflict("A saída desta devolução já foi conciliada com o extrato. Desfaça a conciliação antes de desfazer a devolução.")
		}
		if err := conferirFechamento(ctx, tx, x.Competencia); err != nil {
			return err
		}
		if _, err := estornarBaixaTx(ctx, tx, x, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lancamentos SET cancelado_em = now(), updated_at = now() WHERE id = $1`, lid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE credito_devolucoes SET desfeita_em = now() WHERE id = $1`, devolucao); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "credito_cliente", credito, "devolucao_desfeita", map[string]any{"devolucao_id": devolucao, "lancamento_id": lid}); err != nil {
			return err
		}
		out, err = s.obterCredito(ctx, tx, credito)
		return err
	})
	return out, err
}
