package financeiro

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/acessolog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/situacoes"
	"nitrous/api/internal/platform/texto"
)

// ---------- Tipos ----------

type LancamentoRateio struct {
	PlanoContaID     uuid.UUID  `json:"plano_conta_id"`
	PlanoContaCodigo string     `json:"plano_conta_codigo"`
	PlanoContaNome   string     `json:"plano_conta_nome"`
	CentroCustoID    *uuid.UUID `json:"centro_custo_id"`
	CentroCustoNome  string     `json:"centro_custo_nome"`
	Percentual       string     `json:"percentual"`
	Valor            string     `json:"valor"`
}

type LancamentoBaixa struct {
	ID                    uuid.UUID  `json:"id"`
	Data                  string     `json:"data"`
	Valor                 string     `json:"valor" doc:"Quanto do saldo do lançamento esta baixa quitou"`
	Juros                 string     `json:"juros"`
	Multa                 string     `json:"multa"`
	Desconto              string     `json:"desconto"`
	Tarifa                string     `json:"tarifa"`
	JurosPlanoContaID     *uuid.UUID `json:"juros_plano_conta_id" doc:"Conta do plano dos juros e da multa; vazio: categoria padrão da DRE"`
	JurosCentroCustoID    *uuid.UUID `json:"juros_centro_custo_id"`
	DescontoPlanoContaID  *uuid.UUID `json:"desconto_plano_conta_id"`
	DescontoCentroCustoID *uuid.UUID `json:"desconto_centro_custo_id"`
	TarifaPlanoContaID    *uuid.UUID `json:"tarifa_plano_conta_id"`
	TarifaCentroCustoID   *uuid.UUID `json:"tarifa_centro_custo_id"`
	JurosPlanoNome        string     `json:"juros_plano_nome"`
	DescontoPlanoNome     string     `json:"desconto_plano_nome"`
	TarifaPlanoNome       string     `json:"tarifa_plano_nome"`
	Efeito                string     `json:"efeito" doc:"Valor efetivamente movimentado na conta (valor + juros + multa - desconto, com a tarifa)"`
	SemCaixa              bool       `json:"sem_caixa" doc:"Abatimento de adiantamento do fornecedor ou uso do crédito do cliente: quitou parte da conta sem mover dinheiro"`
	FormaID               *uuid.UUID `json:"forma_id"`
	FormaNome             string     `json:"forma_nome"`
	ContaID               *uuid.UUID `json:"conta_id"`
	ContaNome             string     `json:"conta_nome"`
	Observacao            string     `json:"observacao"`
	AtorNome              string     `json:"ator_nome"`
	Estornada             bool       `json:"estornada"`
	EstornadaEm           *time.Time `json:"estornada_em"`
	EstornadaPor          string     `json:"estornada_por"`
	CriadoEm              time.Time  `json:"criado_em"`
}

type LancamentoParcelaGrupo struct {
	ID         uuid.UUID `json:"id"`
	Numero     int64     `json:"numero"`
	Parcela    int       `json:"parcela"`
	Vencimento string    `json:"vencimento"`
	Valor      string    `json:"valor" doc:"Total da parcela"`
	Saldo      string    `json:"saldo"`
	Status     string    `json:"status" enum:"em_aberto,parcial,atrasado,confirmado,cancelado"`
}

// LancamentoResumo é a linha das listas.
type LancamentoResumo struct {
	ID                uuid.UUID  `json:"id"`
	Numero            int64      `json:"numero"`
	Tipo              string     `json:"tipo" enum:"pagar,receber"`
	Descricao         string     `json:"descricao"`
	Parcela           int        `json:"parcela"`
	Parcelas          int        `json:"parcelas"`
	EntidadeTipo      string     `json:"entidade_tipo" enum:"cliente,fornecedor,transportadora,funcionario,"`
	EntidadeID        *uuid.UUID `json:"entidade_id"`
	EntidadeNome      string     `json:"entidade_nome"`
	EntidadeFantasia  string     `json:"entidade_fantasia"`
	FormaNome         string     `json:"forma_nome"`
	ContaBancariaNome string     `json:"conta_bancaria_nome"`
	PlanoContaCodigo  string     `json:"plano_conta_codigo"`
	PlanoContaNome    string     `json:"plano_conta_nome"`
	CentroCustoNome   string     `json:"centro_custo_nome"`
	NFe               string     `json:"nfe"`
	NFSe              string     `json:"nfse"`
	Competencia       string     `json:"competencia"`
	Vencimento        string     `json:"vencimento"`
	DataBaixa         string     `json:"data_baixa" doc:"Compensação: data da última baixa"`
	SituacaoNome      string     `json:"situacao_nome"`
	SituacaoCor       string     `json:"situacao_cor"`
	Status            string     `json:"status" enum:"em_aberto,parcial,atrasado,confirmado,cancelado" doc:"Calculado: atrasado = em aberto com vencimento no passado; parcial = parte já baixada"`
	Valor             string     `json:"valor" doc:"Total: valor + juros - desconto"`
	ValorPago         string     `json:"valor_pago"`
	Saldo             string     `json:"saldo"`
	Origem            string     `json:"origem" enum:"manual,venda,compra,transferencia,conta_fixa,devolucao,devolucao_compra,nota,nfse_recebida,antecipacao_parcial,adiantamento,fatura_cartao"`
	OrigemID          *uuid.UUID `json:"origem_id"`
	LojaNome          string     `json:"loja_nome"`
	Travado           bool       `json:"travado" doc:"A situação atual não permite edição"`
}

type Lancamento struct {
	AtualizadoEm time.Time `json:"atualizado_em"`
	LancamentoResumo
	ValorBase        string                   `json:"valor_base"`
	Desconto         string                   `json:"desconto"`
	Juros            string                   `json:"juros"`
	PessoaID         *uuid.UUID               `json:"pessoa_id"`
	FuncionarioID    *uuid.UUID               `json:"funcionario_id"`
	PlanoContaID     uuid.UUID                `json:"plano_conta_id"`
	CentroCustoID    *uuid.UUID               `json:"centro_custo_id"`
	FormaPagamentoID uuid.UUID                `json:"forma_pagamento_id"`
	ContaBancariaID  uuid.UUID                `json:"conta_bancaria_id"`
	SituacaoID       uuid.UUID                `json:"situacao_id"`
	SituacaoQuitado  bool                     `json:"situacao_quitado"`
	GrupoID          *uuid.UUID               `json:"grupo_id"`
	ContaFixaID      *uuid.UUID               `json:"conta_fixa_id"`
	TransferenciaID  *uuid.UUID               `json:"transferencia_id"`
	Observacao       string                   `json:"observacao"`
	CodigoBarras     string                   `json:"codigo_barras" doc:"Só conta a pagar: 44 dígitos do código de barras do boleto ou da conta de consumo (FIN-03). Vazio quando não informado."`
	CamposExtras     map[string]any           `json:"campos_extras"`
	CanceladoEm      *time.Time               `json:"cancelado_em"`
	LojaID           uuid.UUID                `json:"loja_id"`
	CriadoEm         time.Time                `json:"criado_em"`
	Rateio           []LancamentoRateio       `json:"rateio"`
	Baixas           []LancamentoBaixa        `json:"baixas" doc:"Histórico de baixas (parciais e totais), inclusive as estornadas"`
	ParcelasGrupo    []LancamentoParcelaGrupo `json:"parcelas_grupo" doc:"Todas as parcelas do mesmo parcelamento (inclui esta)"`
	OrigemTipo       string                   `json:"origem_tipo" doc:"Do documento de origem, para abri-lo: origem nota = modelo (55 ou 65); origem compra = produto ou servico; nas demais, vazio"`
}

type LancamentoRateioInput struct {
	PlanoContaID  uuid.UUID  `json:"plano_conta_id" jsonschema:"id (uuid) do plano de contas desta linha"`
	CentroCustoID *uuid.UUID `json:"centro_custo_id,omitempty" required:"false" jsonschema:"id (uuid) do centro de custo desta linha (vazio: nenhum)"`
	Percentual    string     `json:"percentual" doc:"Em %. A soma de todas as linhas fecha em 100."`
}

type LancamentoParcelaInput struct {
	Vencimento string `json:"vencimento" doc:"AAAA-MM-DD"`
	Valor      string `json:"valor" jsonschema:"valor da parcela em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
}

type LancamentoParcelamentoInput struct {
	Quantidade    int                      `json:"quantidade,omitempty" required:"false" minimum:"0" maximum:"120" doc:"Número de parcelas iguais (a diferença de centavos é somada à última). Respeita o máximo da forma de pagamento."`
	IntervaloDias int                      `json:"intervalo_dias,omitempty" required:"false" minimum:"0" maximum:"365" doc:"Dias entre as parcelas. Vazio: o da forma de pagamento."`
	Itens         []LancamentoParcelaInput `json:"itens,omitempty" maxItems:"120" required:"false" doc:"Parcelas digitadas (vencimento e valor de cada uma). A soma tem de ser igual ao valor."`
	CondicaoID    *uuid.UUID               `json:"condicao_pagamento_id,omitempty" required:"false" doc:"OE-11: parcela pela condição de pagamento (prazos e percentuais, resto de centavos na última). Os vencimentos são contados a partir da competência, e o vencimento informado é ignorado. Não pode ser usado com quantidade ou itens. O desconto por antecipação da condição é sugerido na baixa."`
}

type LancamentoInput struct {
	edicao.Precondicao
	Descricao        string                       `json:"descricao" minLength:"1" maxLength:"200" jsonschema:"descrição do lançamento (até 200 caracteres)"`
	Competencia      string                       `json:"competencia,omitempty" required:"false" doc:"AAAA-MM-DD. Vazio: hoje"`
	Vencimento       string                       `json:"vencimento" doc:"AAAA-MM-DD. No parcelamento, o da primeira parcela"`
	Valor            string                       `json:"valor" doc:"Valor base, sem juros e desconto"`
	Desconto         string                       `json:"desconto,omitempty" required:"false" jsonschema:"desconto em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Juros            string                       `json:"juros,omitempty" required:"false" jsonschema:"juros em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	PessoaID         *uuid.UUID                   `json:"pessoa_id,omitempty" required:"false" doc:"Fornecedor, cliente ou transportadora"`
	FuncionarioID    *uuid.UUID                   `json:"funcionario_id,omitempty" required:"false" jsonschema:"id (uuid) do funcionário relacionado (vazio: nenhum)"`
	PlanoContaID     *uuid.UUID                   `json:"plano_conta_id,omitempty" required:"false" doc:"Obrigatório, a menos que haja rateio. Conta do último nível, de pagamento (a pagar) ou recebimento (a receber)."`
	CentroCustoID    *uuid.UUID                   `json:"centro_custo_id,omitempty" required:"false" jsonschema:"id (uuid) do centro de custo (vazio: nenhum)"`
	Rateio           []LancamentoRateioInput      `json:"rateio,omitempty" maxItems:"200" required:"false" doc:"Divide o valor entre planos de contas e centros de custo; a soma deve ser 100%. A primeira linha passa a ser a classificação principal."`
	FormaPagamentoID uuid.UUID                    `json:"forma_pagamento_id" jsonschema:"id (uuid) da forma de pagamento"`
	ContaBancariaID  uuid.UUID                    `json:"conta_bancaria_id" doc:"Precisa estar disponível na loja ativa"`
	SituacaoID       *uuid.UUID                   `json:"situacao_id,omitempty" required:"false" doc:"Só situações pendentes. Vazio: a padrão"`
	NFe              string                       `json:"nfe,omitempty" required:"false" maxLength:"60" jsonschema:"número ou chave da NF-e relacionada (até 60 caracteres)"`
	NFSe             string                       `json:"nfse,omitempty" required:"false" maxLength:"60" jsonschema:"número da NFS-e relacionada (até 60 caracteres)"`
	CodigoBarras     string                       `json:"codigo_barras,omitempty" required:"false" maxLength:"80" doc:"Só conta a pagar: código de barras (44 dígitos) ou linha digitável (47 ou 48) do boleto ou da conta de consumo. Os dígitos verificadores são conferidos e o código de barras é armazenado (no parcelamento, só na primeira parcela). Como nfe, nfse e observacao, a atualização substitui os dados: omitir o campo remove o código guardado. Use ler-codigo-de-barras para preencher vencimento e valor." jsonschema:"Só conta a pagar: código de barras (44 dígitos) ou linha digitável (47 ou 48) do boleto ou da conta de consumo. Os dígitos verificadores são conferidos e o código de barras é armazenado (no parcelamento, só na primeira parcela). Como nfe, nfse e observacao, a atualização substitui os dados: omitir o campo remove o código guardado. Use ler-codigo-de-barras para preencher vencimento e valor."`
	Observacao       string                       `json:"observacao,omitempty" required:"false" maxLength:"2000" jsonschema:"observação livre (até 2000 caracteres)"`
	CamposExtras     map[string]any               `json:"campos_extras,omitempty" required:"false" jsonschema:"valores dos campos extras configurados, por nome do campo" doc:"Campos extras (id do campo → valor). Em campo numérico, número JSON vale o que é; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
	Parcelamento     *LancamentoParcelamentoInput `json:"parcelamento,omitempty" required:"false" doc:"Só na criação: gera um lançamento por parcela"`
	Pago             *bool                        `json:"pago,omitempty" required:"false" doc:"Só na criação de lançamento único: true já baixa o total; false deixa em aberto; vazio segue a confirmação automática da forma"`
	DataPagamento    string                       `json:"data_pagamento,omitempty" required:"false" doc:"Data da baixa quando pago (padrão: hoje)"`
	Baixa            *BaixaLinhasInput            `json:"baixa,omitempty" required:"false" doc:"YT-02: tarifa, juros, multa e desconto próprios do pagamento, cada um com a sua conta do plano e centro de custo (como na baixa). Aplica-se apenas a lançamento criado como pago. Ex.: pagamento de 100 com tarifa de 10 debita 110 da conta bancária e a tarifa vai para a DRE como tarifa bancária."`
	OrcamentoMotivo  string                       `json:"orcamento_motivo,omitempty" required:"false" maxLength:"300" doc:"FIN-08: motivo da exceção, para salvar uma conta a pagar que excede um orçamento de despesas configurado como «parar». Exige a permissão financeiro.orcamento.excecao e fica na auditoria do lançamento."`
	CodigoGerente    string                       `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Apenas em conta a pagar criada como paga: autoriza o valor que excede o seu teto diário de pagamentos (módulo de permissões ativo)"`

	verificarOrcamento bool           // FIN-08: só a criação e a edição pela API e pelo MCP conferem o orçamento (importação e conciliação, não)
	extrasGravados     map[string]any // na edição: o que o lançamento já tinha, para validarExtras não reler o que voltou igual
}

// ---------- Leitura ----------

// hojeSQL é a data de hoje (Brasília) como literal, para os cálculos de status.
// conferirFechamento recusa mexer em lançamento de período fechado (OE-01); data zero (inválida) a validação já recusa.
func conferirFechamento(ctx context.Context, tx pgx.Tx, dia time.Time) error {
	if dia.IsZero() {
		return nil
	}
	return fechamento.Conferir(ctx, tx, fechamento.Financeiro, dia)
}

func hojeSQL() string { return "'" + br.HojeData().Format("2006-01-02") + "'::date" }

const totalSQL = `(l.valor + l.juros - l.desconto)`
const saldoSQL = `greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)`

func statusSQL() string {
	return `(CASE WHEN l.cancelado_em IS NOT NULL THEN 'cancelado' WHEN s.quitado THEN 'confirmado' WHEN l.vencimento < ` + hojeSQL() +
		` THEN 'atrasado' WHEN l.valor_pago > 0 THEN 'parcial' ELSE 'em_aberto' END)`
}

const lancFrom = ` FROM lancamentos l
	JOIN lojas lj ON lj.id = l.loja_id
	JOIN plano_contas pc ON pc.id = l.plano_conta_id
	JOIN formas_pagamento fp ON fp.id = l.forma_pagamento_id
	JOIN contas_bancarias cb ON cb.id = l.conta_bancaria_id
	JOIN situacoes_financeiro s ON s.id = l.situacao_id
	LEFT JOIN pessoas p ON p.id = l.pessoa_id
	LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id
	LEFT JOIN centros_custo cc ON cc.id = l.centro_custo_id`

func lancSelect() string {
	return `SELECT l.id, l.numero, l.tipo, l.descricao, l.competencia, l.vencimento, l.valor, l.desconto, l.juros, l.valor_pago, l.data_baixa,
		l.pessoa_id, coalesce(p.papel,''), coalesce(p.razao_social, p.nome, ''), coalesce(p.nome,''), l.funcionario_id, coalesce(fu.nome,''),
		l.plano_conta_id, pc.codigo, pc.nome, l.centro_custo_id, coalesce(cc.nome,''),
		l.forma_pagamento_id, fp.nome, l.conta_bancaria_id, cb.nome,
		s.id, s.nome, s.cor, s.quitado, s.permite_edicao,
		l.parcela, l.parcelas, l.grupo_id, l.origem, l.origem_id, l.conta_fixa_id, l.transferencia_id,
		coalesce(l.nfe,''), coalesce(l.nfse,''), coalesce(l.observacao,''), coalesce(l.codigo_barras,''), l.campos_extras, l.cancelado_em, l.loja_id, lj.nome, l.created_at, l.updated_at,
		` + statusSQL() + lancFrom
}

type linha struct {
	ID                                  uuid.UUID
	Numero                              int64
	Tipo, Descricao                     string
	Competencia, Vencimento             time.Time
	Valor, Desconto, Juros, Pago        decimal.Decimal
	DataBaixa                           *time.Time
	PessoaID                            *uuid.UUID
	PessoaPapel, PessoaNome, PessoaFant string
	FuncionarioID                       *uuid.UUID
	FuncionarioNome                     string
	PlanoID                             uuid.UUID
	PlanoCodigo, PlanoNome              string
	CentroID                            *uuid.UUID
	CentroNome                          string
	FormaID                             uuid.UUID
	FormaNome                           string
	ContaID                             uuid.UUID
	ContaNome                           string
	SituacaoID                          uuid.UUID
	SituacaoNome, SituacaoCor           string
	Quitado, PermiteEdicao              bool
	Parcela, Parcelas                   int
	GrupoID                             *uuid.UUID
	Origem                              string
	OrigemID, ContaFixaID, TransfID     *uuid.UUID
	NFe, NFSe, Obs, CodBarras           string
	Extras                              map[string]any
	CanceladoEm                         *time.Time
	LojaID                              uuid.UUID
	LojaNome                            string
	CriadoEm, AtualizadoEm              time.Time
	Status                              string
}

func lerLinha(r pgx.CollectableRow) (linha, error) {
	var x linha
	err := r.Scan(&x.ID, &x.Numero, &x.Tipo, &x.Descricao, &x.Competencia, &x.Vencimento, &x.Valor, &x.Desconto, &x.Juros, &x.Pago, &x.DataBaixa,
		&x.PessoaID, &x.PessoaPapel, &x.PessoaNome, &x.PessoaFant, &x.FuncionarioID, &x.FuncionarioNome,
		&x.PlanoID, &x.PlanoCodigo, &x.PlanoNome, &x.CentroID, &x.CentroNome,
		&x.FormaID, &x.FormaNome, &x.ContaID, &x.ContaNome,
		&x.SituacaoID, &x.SituacaoNome, &x.SituacaoCor, &x.Quitado, &x.PermiteEdicao,
		&x.Parcela, &x.Parcelas, &x.GrupoID, &x.Origem, &x.OrigemID, &x.ContaFixaID, &x.TransfID,
		&x.NFe, &x.NFSe, &x.Obs, &x.CodBarras, &x.Extras, &x.CanceladoEm, &x.LojaID, &x.LojaNome, &x.CriadoEm, &x.AtualizadoEm, &x.Status)
	if x.Extras == nil {
		x.Extras = map[string]any{}
	}
	return x, err
}

func (x linha) total() decimal.Decimal { return x.Valor.Add(x.Juros).Sub(x.Desconto) }
func (x linha) saldo() decimal.Decimal {
	s := x.total().Sub(x.Pago)
	if s.IsNegative() {
		return decimal.Zero
	}
	return s
}

func (x linha) resumo() LancamentoResumo {
	r := LancamentoResumo{ID: x.ID, Numero: x.Numero, Tipo: x.Tipo, Descricao: x.Descricao, Parcela: x.Parcela, Parcelas: x.Parcelas,
		FormaNome: x.FormaNome, ContaBancariaNome: x.ContaNome, PlanoContaCodigo: x.PlanoCodigo, PlanoContaNome: x.PlanoNome, CentroCustoNome: x.CentroNome,
		NFe: x.NFe, NFSe: x.NFSe, Competencia: x.Competencia.Format("2006-01-02"), Vencimento: x.Vencimento.Format("2006-01-02"), DataBaixa: num.DStr(x.DataBaixa),
		SituacaoNome: x.SituacaoNome, SituacaoCor: x.SituacaoCor, Status: x.Status, Valor: num.S2(x.total()), ValorPago: num.S2(x.Pago), Saldo: num.S2(x.saldo()),
		Origem: x.Origem, OrigemID: x.OrigemID, LojaNome: x.LojaNome, Travado: !x.PermiteEdicao}
	switch {
	case x.PessoaID != nil:
		r.EntidadeTipo, r.EntidadeID, r.EntidadeNome, r.EntidadeFantasia = x.PessoaPapel, x.PessoaID, x.PessoaNome, x.PessoaFant
	case x.FuncionarioID != nil:
		r.EntidadeTipo, r.EntidadeID, r.EntidadeNome = "funcionario", x.FuncionarioID, x.FuncionarioNome
	}
	return r
}

func (x linha) completo() Lancamento {
	return Lancamento{LancamentoResumo: x.resumo(), ValorBase: num.S2(x.Valor), Desconto: num.S2(x.Desconto), Juros: num.S2(x.Juros),
		PessoaID: x.PessoaID, FuncionarioID: x.FuncionarioID, PlanoContaID: x.PlanoID, CentroCustoID: x.CentroID, FormaPagamentoID: x.FormaID,
		ContaBancariaID: x.ContaID, SituacaoID: x.SituacaoID, SituacaoQuitado: x.Quitado, GrupoID: x.GrupoID, ContaFixaID: x.ContaFixaID,
		TransferenciaID: x.TransfID, Observacao: x.Obs, CodigoBarras: x.CodBarras, CamposExtras: x.Extras, CanceladoEm: x.CanceladoEm, LojaID: x.LojaID, CriadoEm: x.CriadoEm, AtualizadoEm: x.AtualizadoEm,
		Rateio: []LancamentoRateio{}, Baixas: []LancamentoBaixa{}, ParcelasGrupo: []LancamentoParcelaGrupo{}}
}

// carregar lê um lançamento (sem apagado) e confere que ele é do tipo da rota.
func carregar(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, travar bool) (linha, error) {
	if travar {
		// Trava primeiro e lê depois: com FOR UPDATE na consulta com junções, quem espera pelo lock reavalia a linha contra as
		// versões antigas das tabelas ligadas (situação, por exemplo) e acaba não achando o lançamento que acabou de ser baixado.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM lancamentos WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id); err != nil {
			return linha{}, err
		}
	}
	rows, err := tx.Query(ctx, lancSelect()+` WHERE l.id = $1 AND l.deleted_at IS NULL`, id)
	if err != nil {
		return linha{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, lerLinha)
	if err == pgx.ErrNoRows || (err == nil && tipo != "" && x.Tipo != tipo) {
		return linha{}, apperr.NotFound("Lançamento")
	}
	if err != nil {
		return x, err
	}
	if err := perms.RequireLoja(ctx, tx, x.LojaID); err != nil {
		return x, err
	}
	// PERM-05: a conta a receber fora do escopo da pessoa não existe para ela (404); travar para escrever usa o escopo de «editar».
	if d := acesso.DominioDoLancamento(x.Tipo); d != "" {
		op := acesso.OpVer
		if travar {
			op = acesso.OpEditar
		}
		return x, acesso.ExigirRegistro(ctx, tx, d, op, x.ID, "Lançamento")
	}
	return x, nil
}

func detalhar(ctx context.Context, tx pgx.Tx, x linha) (Lancamento, error) {
	out := x.completo()
	if x.OrigemID != nil && (x.Origem == "nota" || x.Origem == "compra") {
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT modelo::text FROM notas_fiscais WHERE id = $1 AND $2 = 'nota'), (SELECT tipo FROM compras WHERE id = $1 AND $2 = 'compra'), '')`,
			*x.OrigemID, x.Origem).Scan(&out.OrigemTipo); err != nil {
			return out, err
		}
	}
	rr, err := tx.Query(ctx, `SELECT r.plano_conta_id, p.codigo, p.nome, r.centro_custo_id, coalesce(c.nome,''), r.percentual, r.valor
		FROM lancamento_rateios r JOIN plano_contas p ON p.id = r.plano_conta_id LEFT JOIN centros_custo c ON c.id = r.centro_custo_id
		WHERE r.lancamento_id = $1 ORDER BY r.ordem`, x.ID)
	if err != nil {
		return out, err
	}
	out.Rateio, err = pgx.CollectRows(rr, func(r pgx.CollectableRow) (LancamentoRateio, error) {
		var l LancamentoRateio
		var pct, v decimal.Decimal
		err := r.Scan(&l.PlanoContaID, &l.PlanoContaCodigo, &l.PlanoContaNome, &l.CentroCustoID, &l.CentroCustoNome, &pct, &v)
		l.Percentual, l.Valor = pct.StringFixed(4), num.S2(v)
		return l, err
	})
	if err != nil {
		return out, err
	}
	br, err := tx.Query(ctx, `SELECT b.id, b.data, b.valor, b.juros, b.multa, b.desconto, b.tarifa, b.forma_id, coalesce(f.nome,''), b.conta_id, coalesce(c.nome,''),
			coalesce(b.observacao,''), coalesce(b.ator_nome,''), b.estornada_em, coalesce(b.estornada_por,''), b.created_at,
			b.juros_plano_id, b.juros_centro_id, b.desconto_plano_id, b.desconto_centro_id, b.tarifa_plano_id, b.tarifa_centro_id,
			coalesce(pj.nome,''), coalesce(pd.nome,''), coalesce(pt.nome,''), b.sem_caixa
		FROM lancamento_baixas b LEFT JOIN formas_pagamento f ON f.id = b.forma_id LEFT JOIN contas_bancarias c ON c.id = b.conta_id
		LEFT JOIN plano_contas pj ON pj.id = b.juros_plano_id LEFT JOIN plano_contas pd ON pd.id = b.desconto_plano_id LEFT JOIN plano_contas pt ON pt.id = b.tarifa_plano_id
		WHERE b.lancamento_id = $1 ORDER BY b.created_at`, x.ID)
	if err != nil {
		return out, err
	}
	out.Baixas, err = pgx.CollectRows(br, func(r pgx.CollectableRow) (LancamentoBaixa, error) {
		var b LancamentoBaixa
		var d time.Time
		var v, j, m, de, t decimal.Decimal
		err := r.Scan(&b.ID, &d, &v, &j, &m, &de, &t, &b.FormaID, &b.FormaNome, &b.ContaID, &b.ContaNome, &b.Observacao, &b.AtorNome, &b.EstornadaEm, &b.EstornadaPor, &b.CriadoEm,
			&b.JurosPlanoContaID, &b.JurosCentroCustoID, &b.DescontoPlanoContaID, &b.DescontoCentroCustoID, &b.TarifaPlanoContaID, &b.TarifaCentroCustoID,
			&b.JurosPlanoNome, &b.DescontoPlanoNome, &b.TarifaPlanoNome, &b.SemCaixa)
		b.Data, b.Valor, b.Juros, b.Multa, b.Desconto, b.Tarifa = d.Format("2006-01-02"), num.S2(v), num.S2(j), num.S2(m), num.S2(de), num.S2(t)
		efeito := v.Add(j).Add(m).Sub(de)
		if x.Tipo == Receber {
			efeito = efeito.Sub(t)
		} else {
			efeito = efeito.Add(t)
		}
		if b.SemCaixa {
			efeito = decimal.Zero
		}
		b.Efeito = num.S2(efeito)
		b.Estornada = b.EstornadaEm != nil
		return b, err
	})
	if err != nil {
		return out, err
	}
	if x.GrupoID != nil {
		gr, err := tx.Query(ctx, `SELECT l.id, l.numero, l.parcela, l.vencimento, `+totalSQL+`, `+saldoSQL+`, `+statusSQL()+`
			FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE l.grupo_id = $1 AND l.deleted_at IS NULL ORDER BY l.parcela`, *x.GrupoID)
		if err != nil {
			return out, err
		}
		out.ParcelasGrupo, err = pgx.CollectRows(gr, func(r pgx.CollectableRow) (LancamentoParcelaGrupo, error) {
			var p LancamentoParcelaGrupo
			var v time.Time
			var t, s decimal.Decimal
			err := r.Scan(&p.ID, &p.Numero, &p.Parcela, &v, &t, &s, &p.Status)
			p.Vencimento, p.Valor, p.Saldo = v.Format("2006-01-02"), num.S2(t), num.S2(s)
			return p, err
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

func (s *Service) Obter(ctx context.Context, tipo string, id uuid.UUID) (Lancamento, error) {
	if err := tipoValido(tipo); err != nil {
		return Lancamento{}, err
	}
	if err := perms.Require(ctx, permLanc(tipo, "ver")); err != nil {
		return Lancamento{}, err
	}
	var out Lancamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, tipo, id, false)
		if err != nil {
			return err
		}
		out, err = detalhar(ctx, tx, x)
		return err
	})
	if err == nil && tipo == Receber {
		acessolog.Ver(ctx, "financeiro", "financeiro.receber", id)
	}
	return out, err
}

// ---------- Validação e gravação ----------

type dados struct {
	descricao               string
	competencia, vencimento time.Time
	valor, desconto, juros  decimal.Decimal
	pessoaID, funcionarioID *uuid.UUID
	plano                   uuid.UUID
	centro                  *uuid.UUID
	forma, conta            uuid.UUID
	rateio                  []linhaRateio
	nfe, nfse, obs          *string
	codBarras               *string
	extras                  map[string]any
	situacaoID              *uuid.UUID
}

func (s *Service) validarDados(ctx context.Context, tx pgx.Tx, tipo string, in LancamentoInput, f apperr.Fields) (dados, error) {
	var d dados
	if !texto.CabeLista(f, "rateio", len(in.Rateio), texto.MaxLinhasFilho, "A lista de rateio") {
		return d, f.Err()
	}
	d.descricao = strings.TrimSpace(in.Descricao)
	if d.descricao == "" {
		f.Add("descricao", "Informe a descrição.")
	}
	if strings.TrimSpace(in.Competencia) == "" {
		d.competencia = br.HojeData()
	} else if c := num.Data(f, "competencia", in.Competencia, true); c != nil {
		d.competencia = *c
	}
	if v := num.Data(f, "vencimento", in.Vencimento, true); v != nil {
		d.vencimento = *v
	}
	d.valor, d.desconto, d.juros = num.MoedaPositiva(f, "valor", in.Valor), num.Moeda(f, "desconto", in.Desconto), num.Moeda(f, "juros", in.Juros)
	if d.desconto.IsNegative() {
		f.Add("desconto", "O desconto não pode ser negativo.")
	}
	if d.juros.IsNegative() {
		f.Add("juros", "Os juros não podem ser negativos.")
	}
	if d.valor.Add(d.juros).Sub(d.desconto).Sign() <= 0 && f["valor"] == "" {
		f.Add("desconto", "O desconto não pode zerar o valor.")
	}
	if in.PessoaID != nil && in.FuncionarioID != nil {
		f.Add("pessoa_id", "Escolha apenas um: a pessoa ou o funcionário.")
	}
	if in.PessoaID != nil {
		if err := cadastros.RecusarMesclado(ctx, tx, "pessoa_id", in.PessoaID); err != nil {
			return d, err
		}
		if err := confere(ctx, tx, f, "pessoa_id", "pessoas", *in.PessoaID); err != nil {
			return d, err
		}
	}
	if in.FuncionarioID != nil {
		if err := confere(ctx, tx, f, "funcionario_id", "funcionarios", *in.FuncionarioID); err != nil {
			return d, err
		}
	}
	d.pessoaID, d.funcionarioID = in.PessoaID, in.FuncionarioID

	mov := movimentacao(tipo)
	if len(in.Rateio) > 0 {
		var err error
		if d.rateio, err = validarRateio(ctx, tx, f, "rateio", mov, rateioParaTabela(in.Rateio)); err != nil {
			return d, err
		}
		if len(d.rateio) > 0 {
			d.plano, d.centro = d.rateio[0].plano, d.rateio[0].centro
		}
	} else {
		if in.PlanoContaID == nil {
			f.Add("plano_conta_id", "Escolha o plano de contas.")
		} else {
			d.plano, d.centro = *in.PlanoContaID, in.CentroCustoID
			if err := confere(ctx, tx, f, "plano_conta_id", "planos", d.plano); err != nil {
				return d, err
			}
			var mp string
			if err := tx.QueryRow(ctx, `SELECT movimentacao FROM plano_contas WHERE id = $1`, d.plano).Scan(&mp); err == nil && mp != mov {
				f.Add("plano_conta_id", "Escolha uma conta de "+mov+" do plano de contas.")
			}
			if d.centro != nil {
				if err := confere(ctx, tx, f, "centro_custo_id", "centros", *d.centro); err != nil {
					return d, err
				}
			}
		}
	}

	d.forma, d.conta = in.FormaPagamentoID, in.ContaBancariaID
	if err := confere(ctx, tx, f, "forma_pagamento_id", "formas", d.forma); err != nil {
		return d, err
	}
	if err := confere(ctx, tx, f, "conta_bancaria_id", "contas", d.conta); err != nil {
		return d, err
	}
	if f["forma_pagamento_id"] == "" {
		var ok bool
		var disp string
		if err := tx.QueryRow(ctx, `SELECT disponivel_em FROM formas_pagamento WHERE id = $1`, d.forma).Scan(&disp); err != nil {
			return d, err
		}
		ok = disp == "pagar_receber" || disp == tipo
		if !ok {
			f.Add("forma_pagamento_id", "Esta forma de pagamento não está disponível para "+nomeTipo(tipo)+".")
		}
	}
	if f["conta_bancaria_id"] == "" {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM conta_bancaria_lojas WHERE conta_id = $1 AND loja_id = $2)`, d.conta, authctx.Atual(ctx).LojaID).Scan(&ok); err != nil {
			return d, err
		}
		if !ok {
			f.Add("conta_bancaria_id", "Esta conta bancária não está disponível na loja ativa.")
		}
	}
	if in.SituacaoID != nil {
		var quit bool
		if err := tx.QueryRow(ctx, `SELECT quitado FROM situacoes_financeiro WHERE id = $1`, *in.SituacaoID).Scan(&quit); err != nil {
			f.Add("situacao_id", "Situação não encontrada.")
		} else if quit {
			f.Add("situacao_id", "Use uma situação pendente; o lançamento só é quitado com a baixa.")
		}
		d.situacaoID = in.SituacaoID
	}
	d.nfe, d.nfse, d.obs = num.Nz(in.NFe), num.Nz(in.NFSe), num.Nz(in.Observacao)
	d.codBarras = validarCodigoBarras(tipo, in.CodigoBarras, f)
	d.extras = in.CamposExtras
	if err := cadastros.ValidarExtras(ctx, tx, "lancamento", d.extras, in.extrasGravados, f); err != nil {
		return d, err
	}
	return d, nil
}

func rateioParaTabela(in []LancamentoRateioInput) []TabelaRateioItemInput {
	out := make([]TabelaRateioItemInput, len(in))
	for i, r := range in {
		out[i] = TabelaRateioItemInput(r)
	}
	return out
}

// repartir divide total em partes proporcionais aos pesos, com centavos; a última parte absorve a diferença. É num.RatearTruncado
// (a regra única de rateio truncado, DUP-249); a única diferença é pesos sem soma positiva: aqui todas as partes ficam zeradas e a
// última leva o total (RatearTruncado dividiria em partes iguais).
func repartir(total decimal.Decimal, pesos []decimal.Decimal) []decimal.Decimal {
	soma := decimal.Zero
	for _, p := range pesos {
		soma = soma.Add(p)
	}
	if !soma.IsPositive() {
		out := make([]decimal.Decimal, len(pesos))
		if len(out) > 0 {
			out[len(out)-1] = total
		}
		return out
	}
	return num.RatearTruncado(total, pesos)
}

func iguais(n int) []decimal.Decimal {
	p := make([]decimal.Decimal, n)
	for i := range p {
		p[i] = decimal.NewFromInt(1)
	}
	return p
}

type parcelaCalc struct {
	vencimento             time.Time
	valor, desconto, juros decimal.Decimal
	descAntecipPct         decimal.Decimal // OE-11: desconto por antecipação da condição (zero = não tem)
	descAntecipAte         time.Time
}

// parcelasDaCondicao parcela o valor pela condição de pagamento (OE-11), a partir da competência. Desconto e juros do lançamento
// se repartem na proporção das parcelas, como no parcelamento comum.
func parcelasDaCondicao(ctx context.Context, tx pgx.Tx, f apperr.Fields, p *LancamentoParcelamentoInput, d dados, forma FinFormaPagamento) ([]parcelaCalc, error) {
	if p.Quantidade > 1 || len(p.Itens) > 0 {
		f.Add("parcelamento", "Escolha a condição de pagamento ou digite as parcelas, não os dois.")
		return nil, nil
	}
	gs, err := condicoes.GerarDe(ctx, tx, f, "parcelamento.condicao_pagamento_id", *p.CondicaoID, authctx.Atual(ctx).LojaID, d.valor, d.competencia)
	if err != nil || len(gs) == 0 {
		return nil, err
	}
	if len(gs) > forma.MaxParcelas { // a condição já não passa de texto.MaxParcelas
		recusarParcelas(f, len(gs), forma)
		return nil, nil
	}
	valores := make([]decimal.Decimal, len(gs))
	for i, g := range gs {
		valores[i] = g.Valor
	}
	descontos, juros := repartir(d.desconto, valores), repartir(d.juros, valores)
	out := make([]parcelaCalc, len(gs))
	for i, g := range gs {
		out[i] = parcelaCalc{vencimento: g.Vencimento, valor: g.Valor, desconto: descontos[i], juros: juros[i], descAntecipPct: g.DescontoPct, descAntecipAte: g.DescontoAte}
		if out[i].valor.Add(out[i].juros).Sub(out[i].desconto).Sign() <= 0 {
			f.Add("parcelamento", "O desconto deixaria uma parcela sem valor.")
		}
	}
	return out, nil
}

// recusarParcelas anota o erro quando n parcelas passam do que a forma aceita ou do teto do produto (texto.MaxParcelas). Com os
// dois estourados, fica a mensagem da forma (apperr.Fields não sobrescreve).
func recusarParcelas(f apperr.Fields, n int, forma FinFormaPagamento) {
	if n > forma.MaxParcelas {
		f.Add("parcelamento", fmt.Sprintf("A forma %s aceita até %d parcelas.", forma.Nome, forma.MaxParcelas))
	}
	if n > texto.MaxParcelas {
		f.Add("parcelamento", fmt.Sprintf("O máximo é %d parcelas.", texto.MaxParcelas))
	}
}

// montarParcelas calcula as parcelas do lançamento. Sem parcelamento, devolve uma só.
func montarParcelas(f apperr.Fields, p *LancamentoParcelamentoInput, d dados, forma FinFormaPagamento) []parcelaCalc {
	if p != nil && !texto.CabeLista(f, "parcelamento.itens", len(p.Itens), texto.MaxParcelas, "A lista de parcelas") {
		return []parcelaCalc{{vencimento: d.vencimento, valor: d.valor, desconto: d.desconto, juros: d.juros}} // o f já barra a gravação
	}
	if p == nil || (p.Quantidade <= 1 && len(p.Itens) == 0) {
		return []parcelaCalc{{vencimento: d.vencimento, valor: d.valor, desconto: d.desconto, juros: d.juros}}
	}
	var venc []time.Time
	var valores []decimal.Decimal
	if len(p.Itens) > 0 {
		soma := decimal.Zero
		for i, it := range p.Itens {
			v := num.Data(f, fmt.Sprintf("parcelamento.itens[%d].vencimento", i), it.Vencimento, true)
			val := num.Moeda(f, fmt.Sprintf("parcelamento.itens[%d].valor", i), it.Valor)
			if v == nil {
				return nil
			}
			if !val.IsPositive() {
				f.Add("parcelamento", "O valor de cada parcela precisa ser maior que zero.")
			}
			venc, valores, soma = append(venc, *v), append(valores, val), soma.Add(val)
		}
		if !soma.Equal(d.valor) {
			f.Add("parcelamento", fmt.Sprintf("As parcelas somam %s, mas o valor é %s.", br.Reais(soma), br.Reais(d.valor)))
		}
	} else {
		n := p.Quantidade
		// O teto vem antes de iguais(n), que aloca n posições: o MCP não lê o `maximum` da tag (ROB-130).
		if n > texto.MaxParcelas {
			recusarParcelas(f, n, forma)
			return nil
		}
		intervalo := p.IntervaloDias
		if intervalo <= 0 {
			intervalo = forma.IntervaloDias
		}
		valores = repartir(d.valor, iguais(n))
		for i := 0; i < n; i++ {
			venc = append(venc, d.vencimento.AddDate(0, 0, i*intervalo))
			if !valores[i].IsPositive() {
				f.Add("parcelamento", "O valor é pequeno demais para tantas parcelas.")
				break
			}
		}
	}
	recusarParcelas(f, len(venc), forma)
	if len(valores) == 0 || f["parcelamento"] != "" {
		return nil
	}
	descontos, juros := repartir(d.desconto, valores), repartir(d.juros, valores)
	out := make([]parcelaCalc, len(valores))
	for i := range valores {
		out[i] = parcelaCalc{vencimento: venc[i], valor: valores[i], desconto: descontos[i], juros: juros[i]}
		if out[i].valor.Add(out[i].juros).Sub(out[i].desconto).Sign() <= 0 {
			f.Add("parcelamento", "O desconto deixaria uma parcela sem valor.")
		}
	}
	return out
}

func situacaoPendente(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM situacoes_financeiro WHERE NOT quitado ORDER BY padrao DESC, sistema DESC, ordem LIMIT 1`).Scan(&id)
	if err == pgx.ErrNoRows {
		return id, apperr.InvalidMsg("Cadastre uma situação pendente em Financeiro › Contas, plano e categorias.")
	}
	return id, err
}

func situacaoQuitada(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM situacoes_financeiro WHERE quitado ORDER BY padrao DESC, sistema DESC, ordem LIMIT 1`).Scan(&id)
	if err == pgx.ErrNoRows {
		return id, apperr.InvalidMsg("Cadastre uma situação quitada em Financeiro › Contas, plano e categorias.")
	}
	return id, err
}

// novoLancamento descreve um lançamento a inserir (usado pela criação manual, contas fixas e transferências).
type novoLancamento struct {
	tipo            string
	loja            uuid.UUID
	d               dados
	valor           decimal.Decimal
	desconto, juros decimal.Decimal
	vencimento      time.Time
	parcela         int
	parcelas        int
	grupo           *uuid.UUID
	origem          string
	origemID        *uuid.UUID
	contaFixaID     *uuid.UUID
	transferenciaID *uuid.UUID
	situacao        uuid.UUID
	descAntecipPct  decimal.Decimal // OE-11: desconto por antecipação (zero = não tem); vale até descAntecipAte
	descAntecipAte  time.Time
}

// antecipAte: NULL no banco quando a parcela não tem desconto por antecipação.

func antecipAte(p decimal.Decimal, ate time.Time) *time.Time {
	if !p.IsPositive() || ate.IsZero() {
		return nil
	}
	return &ate
}

func inserir(ctx context.Context, tx pgx.Tx, n novoLancamento) (uuid.UUID, int64, error) {
	// OE-01: ponto único de nascimento de lançamento (duplicar, conta fixa, transferência…): período fechado nunca ganha lançamento novo.
	if err := conferirFechamento(ctx, tx, n.d.competencia); err != nil {
		return uuid.Nil, 0, err
	}
	numero, err := proximoNumero(ctx, tx, n.loja)
	if err != nil {
		return uuid.Nil, 0, err
	}
	id := uuid.Must(uuid.NewV7())
	p := authctx.Atual(ctx)
	var criador *uuid.UUID
	if a := p.AtorID(); a != uuid.Nil {
		criador = &a
	}
	if n.origem == "" {
		n.origem = "manual"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lancamentos (id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, desconto, juros,
			pessoa_id, funcionario_id, plano_conta_id, centro_custo_id, forma_pagamento_id, conta_bancaria_id, situacao_id, parcela, parcelas, grupo_id,
			origem, origem_id, conta_fixa_id, transferencia_id, nfe, nfse, observacao, campos_extras, created_by, desconto_antecip_pct, desconto_antecip_ate, codigo_barras)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32)`,
		id, n.loja, numero, n.tipo, n.d.descricao, n.d.competencia, n.vencimento, n.valor, n.desconto, n.juros,
		n.d.pessoaID, n.d.funcionarioID, n.d.plano, n.d.centro, n.d.forma, n.d.conta, n.situacao, n.parcela, n.parcelas, n.grupo,
		n.origem, n.origemID, n.contaFixaID, n.transferenciaID, n.d.nfe, n.d.nfse, n.d.obs, jsonMapa(n.d.extras), criador, num.PositivoOuNil(n.descAntecipPct), antecipAte(n.descAntecipPct, n.descAntecipAte), n.d.codBarras); err != nil {
		return uuid.Nil, 0, err
	}
	if err := gravarRateio(ctx, tx, id, n.d.rateio, n.valor); err != nil {
		return uuid.Nil, 0, err
	}
	return id, numero, nil
}

// gravarRateio substitui o rateio do lançamento; o valor de cada linha sai do valor base.
func gravarRateio(ctx context.Context, tx pgx.Tx, id uuid.UUID, linhas []linhaRateio, base decimal.Decimal) error {
	if _, err := tx.Exec(ctx, `DELETE FROM lancamento_rateios WHERE lancamento_id = $1`, id); err != nil {
		return err
	}
	if len(linhas) == 0 {
		return nil
	}
	pesos := make([]decimal.Decimal, len(linhas))
	for i, l := range linhas {
		pesos[i] = l.pct
	}
	valores := repartir(base, pesos)
	for i, l := range linhas {
		if _, err := tx.Exec(ctx, `INSERT INTO lancamento_rateios (tenant_id, lancamento_id, ordem, plano_conta_id, centro_custo_id, percentual, valor)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6)`, id, i+1, l.plano, l.centro, l.pct, valores[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Criar(ctx context.Context, tipo string, in LancamentoInput) (Lancamento, error) {
	if err := tipoValido(tipo); err != nil {
		return Lancamento{}, err
	}
	if err := perms.Require(ctx, permLanc(tipo, "criar")); err != nil {
		return Lancamento{}, err
	}
	in.verificarOrcamento = true
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return Lancamento{}, err
	}
	var out Lancamento
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) (err error) {
		out, err = s.criarTx(ctx, tx, tipo, in)
		return err
	})
	return out, err
}

// criarTx cria o lançamento (ou as parcelas) dentro de uma transação já aberta, para quem precisa gravar outras
// coisas junto (a conciliação cria o lançamento a partir de uma linha do extrato e já dá a baixa).
func (s *Service) criarTx(ctx context.Context, tx pgx.Tx, tipo string, in LancamentoInput) (Lancamento, error) {
	f := apperr.Fields{}
	d, err := s.validarDados(ctx, tx, tipo, in, f)
	if err != nil {
		return Lancamento{}, err
	}
	if err := conferirFechamento(ctx, tx, d.competencia); err != nil {
		return Lancamento{}, err
	}
	var forma FinFormaPagamento
	if f["forma_pagamento_id"] == "" {
		if forma, err = obterForma(ctx, tx, d.forma); err != nil {
			return Lancamento{}, err
		}
	}
	var parcelas []parcelaCalc
	if in.Parcelamento != nil && in.Parcelamento.CondicaoID != nil {
		if parcelas, err = parcelasDaCondicao(ctx, tx, f, in.Parcelamento, d, forma); err != nil {
			return Lancamento{}, err
		}
	} else {
		parcelas = montarParcelas(f, in.Parcelamento, d, forma)
	}
	unico := len(parcelas) == 1
	baixar := false
	if in.Pago != nil && *in.Pago {
		baixar = true
	} else if in.Pago == nil && forma.ConfirmacaoAutomatica == "sempre" {
		baixar = true
	}
	if baixar && !unico {
		if in.Pago != nil {
			f.Add("pago", "Registre a baixa das parcelas após a criação; a opção «pago» vale apenas para lançamento único.")
		}
		baixar = false
	}
	var dataPag time.Time
	var vBaixa valoresBaixa
	if in.Baixa != nil && !baixar {
		f.Add("baixa", "Tarifa, juros e desconto do pagamento só valem com o lançamento já pago.")
	}
	if baixar {
		if err := perms.Require(ctx, "financeiro.baixar"); err != nil {
			if in.Pago != nil {
				return Lancamento{}, err
			}
			baixar = false // confirmação automática da forma, sem permissão de baixar: fica em aberto
		}
		dataPag = br.HojeData()
		if strings.TrimSpace(in.DataPagamento) != "" {
			if dp := num.Data(f, "data_pagamento", in.DataPagamento, false); dp != nil {
				dataPag = *dp
			}
		}
		if in.Baixa != nil {
			lerLinhasBaixa(f, *in.Baixa, &vBaixa)
		}
	}
	if err := f.Err(); err != nil {
		return Lancamento{}, err
	}
	var sit uuid.UUID
	if d.situacaoID != nil {
		sit = *d.situacaoID
	} else if sit, err = situacaoPendente(ctx, tx); err != nil {
		return Lancamento{}, err
	}
	loja := authctx.Atual(ctx).LojaID
	var excecoes []OrcamentoAviso
	totalManual := decimal.Zero
	for _, p := range parcelas {
		totalManual = totalManual.Add(p.valor).Add(p.juros).Sub(p.desconto)
	}
	if err := acesso.ConferirMedidas(ctx, tx, loja, uuid.Nil, acesso.Valor("financeiro.lancamento_valor", totalManual)); err != nil {
		return Lancamento{}, err
	}
	if tipo == Pagar && in.verificarOrcamento {
		total := totalManual
		if excecoes, err = conferirOrcamento(ctx, tx, loja, partesDoLancamento(d, total), uuid.Nil, in.OrcamentoMotivo); err != nil {
			return Lancamento{}, err
		}
	}
	var grupo *uuid.UUID
	if !unico {
		g := uuid.Must(uuid.NewV7())
		grupo = &g
	}
	var primeiro uuid.UUID
	for i, p := range parcelas {
		dp := d
		if i > 0 {
			dp.codBarras = nil // o código de barras vale para um boleto só: fica na primeira parcela (ou no lançamento único)
		}
		id, numero, err := inserir(ctx, tx, novoLancamento{tipo: tipo, loja: loja, d: dp, valor: p.valor, desconto: p.desconto, juros: p.juros,
			vencimento: p.vencimento, parcela: i + 1, parcelas: len(parcelas), grupo: grupo, situacao: sit, descAntecipPct: p.descAntecipPct, descAntecipAte: p.descAntecipAte})
		if err != nil {
			return Lancamento{}, err
		}
		if i == 0 {
			primeiro = id
		}
		if err := audit.Log(ctx, tx, "lancamento", id, "criado", map[string]any{"numero": numero, "tipo": tipo, "valor": num.S2(p.valor), "parcela": fmt.Sprintf("%d/%d", i+1, len(parcelas))}); err != nil {
			return Lancamento{}, err
		}
	}
	if err := registrarExcecaoOrcamento(ctx, tx, primeiro, excecoes, in.OrcamentoMotivo); err != nil {
		return Lancamento{}, err
	}
	if baixar {
		vBaixa.data = dataPag
		if _, err := baixarTotalCom(ctx, tx, primeiro, vBaixa); err != nil {
			return Lancamento{}, err
		}
	}
	x, err := carregar(ctx, tx, tipo, primeiro, false)
	if err != nil {
		return Lancamento{}, err
	}
	return detalhar(ctx, tx, x)
}

func (s *Service) Atualizar(ctx context.Context, tipo string, id uuid.UUID, in LancamentoInput) (Lancamento, error) {
	if err := tipoValido(tipo); err != nil {
		return Lancamento{}, err
	}
	if err := perms.Require(ctx, permLanc(tipo, "editar")); err != nil {
		return Lancamento{}, err
	}
	var out Lancamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := carregar(ctx, tx, tipo, id, true)
		if err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, antes.AtualizadoEm); err != nil {
			return err
		}
		if antes.Origem == origemFatura { // FIN-04: a conta da fatura do cartão só aceita mudar o vencimento
			if err := atualizarVencimentoFatura(ctx, tx, antes, in); err != nil {
				return err
			}
			x, err := carregar(ctx, tx, tipo, id, false)
			if err != nil {
				return err
			}
			out, err = detalhar(ctx, tx, x)
			return err
		}
		switch {
		case antes.CanceladoEm != nil:
			return apperr.Conflict("Este lançamento está cancelado e não pode ser editado.")
		case !antes.PermiteEdicao:
			return apperr.Conflict("A situação " + antes.SituacaoNome + " bloqueia a edição deste lançamento.")
		case antes.TransfID != nil:
			return apperr.Conflict("Este lançamento veio de uma transferência entre contas; refaça ou exclua a transferência.")
		case ehDocumento(antes.Origem):
			return apperr.Conflict("Este lançamento vem de uma " + nomeDocumento(antes.Origem) + "; altere-o na origem.")
		}
		if err := conferirFechamento(ctx, tx, antes.Competencia); err != nil {
			return err
		}
		f := apperr.Fields{}
		in.extrasGravados = antes.Extras
		d, err := s.validarDados(ctx, tx, tipo, in, f)
		if err != nil {
			return err
		}
		if err := conferirFechamento(ctx, tx, d.competencia); err != nil {
			return err
		}
		if novo := d.valor.Add(d.juros).Sub(d.desconto); f["valor"] == "" && novo.LessThan(antes.Pago) {
			f.Add("valor", fmt.Sprintf("O novo total fica abaixo do que já foi baixado (%s). Estorne a baixa antes.", br.Reais(antes.Pago)))
		}
		if err := f.Err(); err != nil {
			return err
		}
		// o boleto no banco tem valor, vencimento e pagador fixos: quem mudar isso precisa cancelá-lo antes
		if !d.valor.Equal(antes.Valor) || !d.juros.Equal(antes.Juros) || !d.desconto.Equal(antes.Desconto) || !d.vencimento.Equal(antes.Vencimento) ||
			d.forma != antes.FormaID || !num.IgualPtr(d.pessoaID, antes.PessoaID) {
			if err := boletoAtivoImpede(ctx, tx, id, "alterar valor, vencimento, cliente ou forma de pagamento"); err != nil {
				return err
			}
		}
		if !d.valor.Equal(antes.Valor) || !d.juros.Equal(antes.Juros) || !d.desconto.Equal(antes.Desconto) || !num.IgualPtr(d.pessoaID, antes.PessoaID) {
			if err := cobrancaOnlineImpede(ctx, tx, id, "alterar o valor ou o cliente"); err != nil {
				return err
			}
		}
		// FIN-08: só confere o orçamento das contas e meses em que a edição aumenta o gasto (rateio incluído)
		var excecoes []OrcamentoAviso
		if novoTotal := d.valor.Add(d.juros).Sub(d.desconto); tipo == Pagar {
			velhas, err := partesGravadas(ctx, tx, id, antes.PlanoID, antes.Competencia, antes.total())
			if err != nil {
				return err
			}
			if cresceu := partesQueCresceram(velhas, partesDoLancamento(d, novoTotal)); len(cresceu) > 0 {
				if excecoes, err = conferirOrcamento(ctx, tx, antes.LojaID, cresceu, id, in.OrcamentoMotivo); err != nil {
					return err
				}
			}
		}
		sit := antes.SituacaoID
		if d.situacaoID != nil && !antes.Quitado {
			sit = *d.situacaoID
		}
		if sit != antes.SituacaoID {
			if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Lancamento, antes.SituacaoID, "alterar lançamentos"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE lancamentos SET descricao=$2, competencia=$3, vencimento=$4, valor=$5, desconto=$6, juros=$7, pessoa_id=$8, funcionario_id=$9,
				plano_conta_id=$10, centro_custo_id=$11, forma_pagamento_id=$12, conta_bancaria_id=$13, situacao_id=$14, nfe=$15, nfse=$16, observacao=$17,
				campos_extras=$18, codigo_barras=$19, updated_at=now() WHERE id=$1`,
			id, d.descricao, d.competencia, d.vencimento, d.valor, d.desconto, d.juros, d.pessoaID, d.funcionarioID, d.plano, d.centro, d.forma, d.conta, sit,
			d.nfe, d.nfse, d.obs, jsonMapa(d.extras), d.codBarras); err != nil {
			return err
		}
		if err := gravarRateio(ctx, tx, id, d.rateio, d.valor); err != nil {
			return err
		}
		if err := registrarExcecaoOrcamento(ctx, tx, id, excecoes, in.OrcamentoMotivo); err != nil {
			return err
		}
		if err := recalcular(ctx, tx, id); err != nil {
			return err
		}
		x, err := carregar(ctx, tx, tipo, id, false)
		if err != nil {
			return err
		}
		det := map[string]any{"valor": num.S2(d.valor), "vencimento": d.vencimento.Format("2006-01-02")}
		if m := audit.Mudancas("lancamento", mapaRastreado(antes), mapaRastreado(x)); len(m) > 0 { // OE-07
			det["mudancas"] = m
		}
		if err := audit.Log(ctx, tx, "lancamento", id, "atualizado", det); err != nil {
			return err
		}
		out, err = detalhar(ctx, tx, x)
		return err
	})
	return out, err
}

// recalcular refaz o que depende das baixas: valor pago, data da compensação e situação (quitada ou pendente).
func recalcular(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	return recalcularOpt(ctx, tx, id, true)
}

// recalcularSemTrava é o recalcular das integrações (baixa automática): não olha os grupos bloqueados da situação.
func recalcularSemTrava(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	return recalcularOpt(ctx, tx, id, false)
}

func recalcularOpt(ctx context.Context, tx pgx.Tx, id uuid.UUID, travas bool) error {
	var total, pago decimal.Decimal
	var data *time.Time
	var quitadoHoje bool
	var situacaoID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT l.valor + l.juros - l.desconto,
			coalesce((SELECT sum(valor) FROM lancamento_baixas WHERE lancamento_id = l.id AND estornada_em IS NULL), 0),
			(SELECT max(data) FROM lancamento_baixas WHERE lancamento_id = l.id AND estornada_em IS NULL), s.quitado, l.situacao_id
		FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE l.id = $1`, id).Scan(&total, &pago, &data, &quitadoHoje, &situacaoID); err != nil {
		return err
	}
	quitado := pago.IsPositive() && pago.GreaterThanOrEqual(total)
	var nova *uuid.UUID
	switch {
	case quitado && !quitadoHoje:
		sq, err := situacaoQuitada(ctx, tx)
		if err != nil {
			return err
		}
		nova = &sq
	case !quitado && quitadoHoje:
		sp, err := situacaoPendente(ctx, tx)
		if err != nil {
			return err
		}
		nova = &sp
	}
	if nova != nil && travas {
		if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Lancamento, situacaoID, "alterar lançamentos"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE lancamentos SET valor_pago = $2, data_baixa = $3, situacao_id = coalesce($4, situacao_id), updated_at = now() WHERE id = $1`, id, pago, data, nova); err != nil {
		return err
	}
	return sincronizarFatura(ctx, tx, id, quitado, data) // FIN-04: a fatura do cartão acompanha a conta a pagar que ela gerou
}

// CriarEmTx cria o lançamento (ou as parcelas) numa transação já aberta, com as mesmas regras e permissões de Criar.
// Serve às importações em lote (migração de dados), que gravam várias linhas na mesma transação.
func (s *Service) CriarEmTx(ctx context.Context, tx pgx.Tx, tipo string, in LancamentoInput) (Lancamento, error) {
	if err := tipoValido(tipo); err != nil {
		return Lancamento{}, err
	}
	if err := perms.Require(ctx, permLanc(tipo, "criar")); err != nil {
		return Lancamento{}, err
	}
	return s.criarTx(ctx, tx, tipo, in)
}

// ConferirDestinoTx diz, sem gravar nada, se um lançamento com esta conta do plano, forma de pagamento e conta bancária passa
// na validação de CriarEmTx na loja ativa (inclusive campos extras obrigatórios). Serve a quem precisa avisar antes de uma
// importação em lote.
func (s *Service) ConferirDestinoTx(ctx context.Context, tx pgx.Tx, tipo string, plano, forma, conta uuid.UUID) error {
	f := apperr.Fields{}
	hoje := br.Hoje()
	if _, err := s.validarDados(ctx, tx, tipo, LancamentoInput{Descricao: "Conferência", Competencia: hoje, Vencimento: hoje, Valor: "1.00",
		PlanoContaID: &plano, FormaPagamentoID: forma, ContaBancariaID: conta}, f); err != nil {
		return err
	}
	return f.Err()
}

// mapaRastreado: os campos do lançamento que guardam de/para no histórico (audit.rastreados), como texto.
func mapaRastreado(x linha) map[string]any {
	return map[string]any{"valor": num.S2(x.Valor), "desconto": num.S2(x.Desconto), "juros": num.S2(x.Juros),
		"vencimento": x.Vencimento.Format("2006-01-02"), "situacao": x.SituacaoNome}
}

// anoMes identifica o mês de uma data (ano e mês) para comparar competências.
func anoMes(t time.Time) int { return t.Year()*12 + int(t.Month()) }
