package financeiro

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/adquirentes/mercadopoint"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/mercadopago"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Maquininha Point do Mercado Pago (MP-04). Uma pessoa manda o saldo de uma conta a receber para um terminal; o Mercado Pago é a
// única fonte para marcar «paga» (consulta da ordem, conferindo referência, valor e terminal). A venda aprovada entra na conciliação
// de cartões (CON-01) como venda da adquirente «mercadopago_point», já ligada à conta: a baixa (com a taxa como despesa) acontece
// lá, quando o repasse casa com o extrato. Desligado até alguém ligar em Integrações (config «point_ativo» da conexão).

const (
	permMPConfigurar = "integracoes.configurar"
	// sem confirmação da criação por mais que isso, a cobrança vai para revisão (nunca fica livre sozinha)
	mpPointOrfa = 30 * time.Minute
	// reserva de um envio em voo (o HTTP desiste em 30 s)
	mpPointReserva = time.Minute
)

// Máquina de estados (docs/notas-pacote/mp-04.md). Regra: cobrança de resultado desconhecido nunca vira recusa, expiração ou livre.
// mpPointBloqueiam impede outra cobrança na maquininha E outro link. O índice mp_point_viva_uq cobre só criando, aberta e paga:
// «conferencia» pode conviver com outra (pagamento tardio de uma encerrada), por isso quem cria confere esta lista sob a trava.
var mpPointBloqueiam = []string{"criando", "aberta", "paga", "conferencia"}

const (
	revSemConfirmacao = "sem_confirmacao" // não se sabe se chegou: a resposta do provedor ainda resolve
	revDivergencia    = "divergencia"     // há dinheiro que não bate com a cobrança
	revDevolucao      = "devolucao"       // estorno parcial, contestação ou devolução depois da baixa
	revLiberacao      = "liberacao"       // o provedor não informa a liberação do pagamento
)

const msgSemConfirmacao = "Não foi possível confirmar se a cobrança chegou à maquininha: confira na maquininha ou no aplicativo do Mercado Pago antes de cobrar novamente."

type MPPointCobranca struct {
	ID           uuid.UUID `json:"id"`
	LancamentoID uuid.UUID `json:"lancamento_id"`
	Valor        string    `json:"valor"`
	Situacao     string    `json:"situacao" enum:"criando,aberta,paga,conferencia,falhou,cancelada,expirada,estornada"`
	Terminal     string    `json:"terminal_id"`
	Mensagem     string    `json:"mensagem"`
	LiberadoEm   string    `json:"liberado_em" doc:"Quando o dinheiro foi liberado na conta Mercado Pago (vazio: ainda não): é quando o repasse entra na conciliação de cartões"`
	CriadaEm     time.Time `json:"criada_em"`
}

type MPPointLancamento struct {
	Ativo     bool              `json:"ativo" doc:"A maquininha está ativada e a conexão do Mercado Pago está ativa"`
	Saldo     string            `json:"saldo"`
	LojaID    uuid.UUID         `json:"loja_id" doc:"Loja da conta: apenas as maquininhas dela ou sem loja podem ser usadas"`
	Cobrancas []MPPointCobranca `json:"cobrancas"`
}

type MPPointCobrarInput struct {
	LancamentoID       uuid.UUID `json:"lancamento_id" doc:"Conta a receber em aberto: a cobrança é gerada com o saldo dela"`
	TerminalID         string    `json:"terminal_id" maxLength:"100"`
	Chave              uuid.UUID `json:"chave" doc:"Identificador da intenção, gerado no momento do clique: repetir o pedido com a mesma chave não cobra duas vezes"`
	ConfirmarBoletoPix bool      `json:"confirmar_boleto_pix_em_aberto,omitempty" required:"false" doc:"Cobrar mesmo com boleto ou Pix do banco em aberto para a conta (nada é cancelado)"`
}

type MPPointConfigInput struct {
	Ativo bool `json:"ativo"`
}

type MPPointTerminal struct {
	ID         string     `json:"id"`
	Integrado  bool       `json:"integrado" doc:"Está no modo de ponto de venda (PDV) e recebe cobranças"`
	Modo       string     `json:"modo"`
	Referencia string     `json:"caixa" doc:"Identificador do ponto de venda no Mercado Pago"`
	LojaID     *uuid.UUID `json:"loja_id,omitempty" doc:"Loja do Nitrous à qual a maquininha foi vinculada: apenas as contas dessa loja cobram nela. Vazio: todas as lojas"`
}

type MPPointLojaInput struct {
	TerminalID string     `json:"terminal_id" maxLength:"100"`
	LojaID     *uuid.UUID `json:"loja_id,omitempty" required:"false" nullable:"true" doc:"Vazio: a maquininha vale para todas as lojas"`
}

type MPPointModoInput struct {
	TerminalID string `json:"terminal_id" maxLength:"100"`
}

// exigirPessoa recusa chave de API, agente e rotina: quem manda cobrança para a maquininha é uma pessoa, com um clique.
func exigirPessoa(ctx context.Context) error {
	return soPessoa(ctx, "A cobrança na maquininha só pode ser enviada por uma pessoa, na tela.")
}

func soPessoa(ctx context.Context, recusa string) error {
	p := authctx.Atual(ctx)
	if p.Tipo != "usuario" || p.Canal == "mcp" {
		return apperr.Forbidden(recusa)
	}
	return nil
}

func pointLigado(c integracoes.ConexaoInfo) bool { v, _ := c.Config["point_ativo"].(bool); return v }

// mpPointConexao é a conexão ativa com a maquininha ligada.
func (s *Service) mpPointConexao(ctx context.Context) (integracoes.ConexaoInfo, error) {
	if err := s.mpPronto(); err != nil {
		return integracoes.ConexaoInfo{}, err
	}
	c, err := s.mpConexaoAtiva(ctx)
	if err != nil {
		return c, err
	}
	if !pointLigado(c) {
		return c, apperr.Conflict("A maquininha Point está desativada. Ative em Configurações › Integrações › Mercado Pago.")
	}
	return c, nil
}

// ConfigurarPointMP liga ou desliga a maquininha. Exige integracoes.configurar.
func (s *Service) ConfigurarPointMP(ctx context.Context, in MPPointConfigInput) (MPEstado, error) {
	if err := perms.Require(ctx, permMPConfigurar); err != nil {
		return MPEstado{}, err
	}
	if err := s.mpPronto(); err != nil {
		return MPEstado{}, err
	}
	c, err := s.mpConexao(ctx)
	if err != nil && !errors.Is(err, integracoes.ErrReconectar) {
		return MPEstado{}, err
	}
	if err := s.mp.Integracoes.SalvarConfig(ctx, c.ID, map[string]any{"point_ativo": in.Ativo}); err != nil {
		return MPEstado{}, err
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "integracao", c.ID, "mp_point_config", map[string]any{"ativo": in.Ativo})
	}); err != nil {
		return MPEstado{}, err
	}
	return s.EstadoMP(ctx)
}

func (s *Service) terminaisMP(ctx context.Context, con integracoes.ConexaoInfo) ([]MPPointTerminal, string, error) {
	tok, err := s.mpToken(ctx, con)
	if err != nil {
		return nil, "", err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	ts, err := s.mp.Conector.ListarTerminais(cx, tok)
	if err != nil {
		return nil, "", s.erroMP(ctx, con, err)
	}
	out := []MPPointTerminal{}
	for _, t := range ts {
		out = append(out, MPPointTerminal{ID: t.ID, Integrado: t.Modo == mercadopago.ModoIntegrado, Modo: t.Modo, Referencia: t.PDV, LojaID: lojaDoTerminal(con, t.ID)})
	}
	return out, tok, s.soLojasAtivas(ctx, out)
}

// soLojasAtivas trata o vínculo com loja inativada (ou que não existe mais) como vínculo nenhum, na tela e na cobrança: a
// maquininha volta a servir a todas em vez de ficar presa a uma loja que ninguém consegue escolher.
func (s *Service) soLojasAtivas(ctx context.Context, ts []MPPointTerminal) error {
	if !slices.ContainsFunc(ts, func(t MPPointTerminal) bool { return t.LojaID != nil }) {
		return nil
	}
	var ativas []uuid.UUID
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce(array_agg(id), '{}') FROM lojas WHERE ativo`).Scan(&ativas)
	}); err != nil {
		return err
	}
	for i := range ts {
		if ts[i].LojaID != nil && !slices.Contains(ativas, *ts[i].LojaID) {
			ts[i].LojaID = nil
		}
	}
	return nil
}

// cfgPointLoja: chave da configuração da conexão com a loja de cada maquininha. Uma chave por aparelho, para duas pessoas
// mexendo em aparelhos diferentes não se atropelarem (SalvarConfig mescla por chave).
const cfgPointLoja = "point_loja:"

func lojaDoTerminal(c integracoes.ConexaoInfo, terminal string) *uuid.UUID {
	id, err := uuid.Parse(cfgStr(c.Config, cfgPointLoja+terminal))
	if err != nil {
		return nil
	}
	return &id
}

// soDasMinhasLojas tira da lista as maquininhas ligadas a uma loja a que a pessoa não tem acesso.
func (s *Service) soDasMinhasLojas(ctx context.Context, ts []MPPointTerminal) ([]MPPointTerminal, error) {
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ids, todas, err := perms.Lojas(ctx, tx)
		if err != nil || todas {
			return err
		}
		ts = slices.DeleteFunc(ts, func(t MPPointTerminal) bool { return t.LojaID != nil && !slices.Contains(ids, *t.LojaID) })
		return nil
	})
	return ts, err
}

// LigarTerminalPointMP liga uma maquininha a uma loja ativa (ou solta, sem loja_id). Exige integracoes.configurar, uma pessoa
// e acesso à loja escolhida e à anterior.
func (s *Service) LigarTerminalPointMP(ctx context.Context, in MPPointLojaInput) ([]MPPointTerminal, error) {
	if err := perms.Require(ctx, permMPConfigurar); err != nil {
		return nil, err
	}
	if err := exigirPessoa(ctx); err != nil {
		return nil, err
	}
	con, err := s.mpPointConexao(ctx)
	if err != nil {
		return nil, err
	}
	ts, _, err := s.terminaisMP(ctx, con)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ts, func(t MPPointTerminal) bool { return t.ID == in.TerminalID })
	if i < 0 {
		return nil, apperr.Invalid(map[string]string{"terminal_id": "Maquininha não encontrada nesta conta."})
	}
	var valor any
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLojaOpcional(ctx, tx, ts[i].LojaID); err != nil {
			return err
		}
		if in.LojaID == nil {
			return nil
		}
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lojas WHERE id = $1 AND ativo)`, *in.LojaID).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada ou inativa."})
		}
		valor = in.LojaID.String()
		return perms.RequireLoja(ctx, tx, *in.LojaID)
	}); err != nil {
		return nil, err
	}
	if err := s.mp.Integracoes.SalvarConfig(ctx, con.ID, map[string]any{cfgPointLoja + in.TerminalID: valor}); err != nil {
		return nil, err
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "integracao", con.ID, "mp_point_config", map[string]any{"terminal": in.TerminalID, "loja_id": valor})
	}); err != nil {
		return nil, err
	}
	ts[i].LojaID = in.LojaID
	return s.soDasMinhasLojas(ctx, ts)
}

// TerminaisPointMP lista as maquininhas da conta. Exige integracoes.mercadopago.cobrar ou integracoes.configurar.
func (s *Service) TerminaisPointMP(ctx context.Context) ([]MPPointTerminal, error) {
	if err := perms.Require(ctx, PermMPCobrar+"|"+permMPConfigurar); err != nil {
		return nil, err
	}
	con, err := s.mpPointConexao(ctx)
	if err != nil {
		return nil, err
	}
	out, _, err := s.terminaisMP(ctx, con)
	if err != nil {
		return nil, err
	}
	return s.soDasMinhasLojas(ctx, out)
}

// IntegrarTerminalPointMP põe o terminal no modo PDV (muda o aparelho). Exige integracoes.configurar e uma pessoa.
func (s *Service) IntegrarTerminalPointMP(ctx context.Context, in MPPointModoInput) ([]MPPointTerminal, error) {
	if err := perms.Require(ctx, permMPConfigurar); err != nil {
		return nil, err
	}
	if err := exigirPessoa(ctx); err != nil {
		return nil, err
	}
	con, err := s.mpPointConexao(ctx)
	if err != nil {
		return nil, err
	}
	ts, tok, err := s.terminaisMP(ctx, con)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ts, func(t MPPointTerminal) bool { return t.ID == in.TerminalID })
	if i < 0 {
		return nil, apperr.Invalid(map[string]string{"terminal_id": "Maquininha não encontrada nesta conta."})
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return perms.RequireLojaOpcional(ctx, tx, ts[i].LojaID) }); err != nil {
		return nil, err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	if err := s.mp.Conector.AtivarModoIntegrado(cx, tok, in.TerminalID); err != nil {
		return nil, s.erroMP(ctx, con, err)
	}
	out, _, err := s.terminaisMP(ctx, con)
	if err != nil {
		return nil, err
	}
	return s.soDasMinhasLojas(ctx, out)
}

const mpPointCols = `id, lancamento_id, valor, situacao, terminal_id, mensagem, liberado_em, created_at`

func lerMPPoint(r pgx.CollectableRow) (MPPointCobranca, error) {
	var c MPPointCobranca
	var v decimal.Decimal
	var lib *time.Time
	err := r.Scan(&c.ID, &c.LancamentoID, &v, &c.Situacao, &c.Terminal, &c.Mensagem, &lib, &c.CriadaEm)
	c.Valor, c.LiberadoEm = num.S2(v), num.DStr(lib)
	return c, err
}

func lerMPPointPendente(r pgx.CollectableRow) (MPPointPendente, error) {
	var p MPPointPendente
	var v decimal.Decimal
	var lib *time.Time
	c := &p.MPPointCobranca
	err := r.Scan(&c.ID, &c.LancamentoID, &v, &c.Situacao, &c.Terminal, &c.Mensagem, &lib, &c.CriadaEm, &p.ContaNumero, &p.ContaDescricao, &p.ContaExcluida, &p.ContaBaixadaPorFora)
	c.Valor, c.LiberadoEm = num.S2(v), num.DStr(lib)
	return p, err
}

func obterMPPoint(ctx context.Context, tx pgx.Tx, id uuid.UUID) (MPPointCobranca, error) {
	rows, err := tx.Query(ctx, `SELECT `+mpPointCols+` FROM mp_point_cobrancas WHERE id = $1`, id)
	if err != nil {
		return MPPointCobranca{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, lerMPPoint)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperr.NotFound("Cobrança")
	}
	return c, err
}

// PointDoLancamento diz se a maquininha está disponível e lista as cobranças da conta. Exige financeiro.receber.ver.
func (s *Service) PointDoLancamento(ctx context.Context, lancamentoID uuid.UUID) (MPPointLancamento, error) {
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return MPPointLancamento{}, err
	}
	out := MPPointLancamento{Cobrancas: []MPPointCobranca{}, Saldo: "0.00"}
	if s.mp != nil {
		c, err := s.mpConexao(ctx)
		if err != nil {
			if _, ok := apperr.As(err); !ok && !errors.Is(err, integracoes.ErrReconectar) {
				return out, err
			}
		} else {
			out.Ativo = pointLigado(c)
		}
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, Receber, lancamentoID, false)
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, x.LojaID); err != nil {
			return err
		}
		out.LojaID = x.LojaID
		if x.CanceladoEm == nil && x.saldo().IsPositive() {
			out.Saldo = num.S2(x.saldo())
		}
		rows, err := tx.Query(ctx, `SELECT `+mpPointCols+` FROM mp_point_cobrancas WHERE lancamento_id = $1 ORDER BY created_at DESC, id DESC LIMIT 10`, lancamentoID)
		if err != nil {
			return err
		}
		out.Cobrancas, err = pgx.CollectRows(rows, lerMPPoint)
		return err
	})
	if out.Cobrancas == nil {
		out.Cobrancas = []MPPointCobranca{}
	}
	return out, err
}

// linhaPoint é a cobrança inteira, para reenviar, conferir e registrar a venda.
type linhaPoint struct {
	ID, Loja, Conexao, Lanc, Chave         uuid.UUID
	Terminal, Situacao, Ordem, PagamentoID string
	Valor                                  decimal.Decimal
	Descricao, Metodo                      string
	Parcelas                               int
	Transacao                              *uuid.UUID
	PagaEm                                 *time.Time
	Liberado                               *time.Time
	Criada                                 time.Time
	Motivo, Mensagem                       string
	Descartada, EnvioAte                   *time.Time
	EnvioToken                             *uuid.UUID
	Tentativas                             int
}

// semResposta: ainda não se sabe o que o Mercado Pago fez com a cobrança.
func (l linhaPoint) semResposta() bool {
	return l.Situacao == "criando" || l.Situacao == "conferencia" && l.Motivo == revSemConfirmacao
}

const linhaPointCols = `id, loja_id, conexao_id, lancamento_id, chave, terminal_id, situacao, order_id, pagamento_id, valor, descricao, metodo, parcelas, transacao_id, paga_em, liberado_em, created_at, motivo_revisao, descartada_em, envio_ate, envio_token, tentativas, mensagem`

func lerLinhaPoint(ctx context.Context, tx pgx.Tx, cond string, args ...any) (linhaPoint, error) {
	var l linhaPoint
	// x:ok sql: cond é constante escrita neste arquivo
	err := tx.QueryRow(ctx, `SELECT `+linhaPointCols+` FROM mp_point_cobrancas WHERE `+cond, args...).Scan(&l.ID, &l.Loja, &l.Conexao, &l.Lanc, &l.Chave, &l.Terminal,
		&l.Situacao, &l.Ordem, &l.PagamentoID, &l.Valor, &l.Descricao, &l.Metodo, &l.Parcelas, &l.Transacao, &l.PagaEm, &l.Liberado, &l.Criada,
		&l.Motivo, &l.Descartada, &l.EnvioAte, &l.EnvioToken, &l.Tentativas, &l.Mensagem)
	return l, err
}

// CobrarNaPoint manda o saldo da conta para a maquininha. Enquanto a resposta não chegou, pedir de novo reenvia a MESMA ordem (mesma
// chave e mesmo corpo), um envio por vez. Exige integracoes.mercadopago.cobrar, financeiro.receber.ver e uma pessoa (nunca chave de
// API, agente ou rotina).
func (s *Service) CobrarNaPoint(ctx context.Context, in MPPointCobrarInput) (MPPointCobranca, error) {
	var zero MPPointCobranca
	if err := perms.Require(ctx, PermMPCobrar); err != nil {
		return zero, err
	}
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return zero, err
	}
	if err := exigirPessoa(ctx); err != nil {
		return zero, err
	}
	if in.Chave == uuid.Nil {
		return zero, apperr.Invalid(map[string]string{"chave": "Informe o identificador da cobrança."})
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, false)
		if err != nil {
			return err
		}
		return perms.RequireLoja(ctx, tx, x.LojaID)
	}); err != nil {
		return zero, err
	}
	con, err := s.mpPointConexao(ctx)
	if err != nil {
		return zero, err
	}
	// o terminal vem da lista da conta, nunca do que foi digitado
	ts, tok, err := s.terminaisMP(ctx, con)
	if err != nil {
		return zero, err
	}
	if err := s.vencerDaConta(ctx, con, tok, in.LancamentoID); err != nil {
		return zero, err
	}
	var l linhaPoint
	var replay, revisao bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// a mesma trava do link de pagamento: os dois cobram o mesmo saldo
		if err := travarCobrancaConta(ctx, tx, in.LancamentoID); err != nil {
			return err
		}
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, true)
		if err != nil {
			return err
		}
		l, err = lerLinhaPoint(ctx, tx, `chave = $1`, in.Chave)
		switch {
		case err == nil:
			if l.Lanc != in.LancamentoID {
				return apperr.Invalid(map[string]string{"chave": "Este identificador já foi usado em outra conta."})
			}
			switch l.Situacao {
			case "aberta", "paga":
				replay = true
				return nil
			case "conferencia":
				return apperr.Conflict(msgEmRevisao)
			case "criando":
			default:
				return apperr.Conflict("Esta cobrança já foi encerrada sem pagamento: envie uma nova.")
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		default:
			l, err = lerLinhaPoint(ctx, tx, `lancamento_id = $1 AND situacao = ANY($2) ORDER BY (situacao = 'conferencia') DESC, created_at DESC LIMIT 1`, in.LancamentoID, mpPointBloqueiam)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				l = linhaPoint{}
			case err != nil:
				return err
			case l.Situacao == "aberta":
				return apperr.Conflict("Já há uma cobrança desta conta na maquininha. Conclua ou cancele antes de enviar outra.")
			case l.Situacao == "paga":
				return apperr.Conflict("Esta conta já foi paga na maquininha: a baixa é registrada na conciliação de cartões.")
			case l.Situacao == "conferencia":
				return apperr.Conflict(msgEmRevisao)
			}
		}
		reenvio := l.ID != uuid.Nil
		if reenvio {
			if l.EnvioAte != nil && l.EnvioAte.After(time.Now()) {
				return apperr.Conflict("A cobrança está sendo enviada: aguarde um instante e consulte.")
			}
			if l.Conexao != con.ID {
				return apperr.Conflict("A cobrança pendente é de outra conexão do Mercado Pago.")
			}
		}
		// toda tentativa confere tudo de novo, debaixo da mesma trava
		terminal := in.TerminalID
		if reenvio {
			terminal = l.Terminal
		}
		recusa, err := podeCobrarPoint(ctx, tx, x, ts, terminal)
		if err == nil && recusa == nil && reenvio && !x.saldo().Equal(l.Valor) {
			recusa = apperr.Conflict("O saldo da conta foi alterado depois do primeiro envio.")
		}
		if err != nil {
			return err
		}
		if recusa != nil {
			if !reenvio {
				return recusa
			}
			// não se reenvia o valor antigo, e não se sabe se o primeiro chegou: uma pessoa confere
			revisao = true
			return marcarRevisao(ctx, tx, l.ID, revSemConfirmacao, "A conta foi alterada depois do envio. "+msgSemConfirmacao)
		}
		if !reenvio {
			// o reenvio é a mesma cobrança, já confirmada; enquanto ela existe não nasce boleto nem Pix
			if err := conferirBoletoPix(ctx, tx, x.ID, in.ConfirmarBoletoPix); err != nil {
				return err
			}
			desc := fmt.Sprintf("Conta nº %d", x.Numero)
			if d := strings.TrimSpace(x.Descricao); d != "" {
				desc += " - " + d
			}
			if r := []rune(desc); len(r) > 150 {
				desc = string(r[:150])
			}
			var criador *uuid.UUID
			if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
				criador = &a
			}
			id := uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO mp_point_cobrancas (id, loja_id, conexao_id, lancamento_id, chave, terminal_id, valor, descricao, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, id, x.LojaID, con.ID, in.LancamentoID, in.Chave, terminal, x.saldo(), desc, criador); err != nil {
				return err
			}
			if l, err = lerLinhaPoint(ctx, tx, `id = $1`, id); err != nil {
				return err
			}
		}
		token := uuid.New()
		if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET envio_token = $2, envio_ate = now() + make_interval(secs => $3), tentativas = tentativas + 1, updated_at = now() WHERE id = $1`,
			l.ID, token, mpPointReserva.Seconds()); err != nil {
			return err
		}
		l.EnvioToken, l.Tentativas = &token, l.Tentativas+1
		return nil
	})
	if err != nil {
		return zero, err
	}
	if revisao {
		return zero, apperr.Conflict("A conta foi alterada depois do envio: nada foi reenviado. " + msgSemConfirmacao)
	}
	if !replay {
		if err := s.enviarPoint(ctx, con, tok, l); err != nil {
			return zero, err
		}
	}
	return s.devolverPoint(ctx, l.ID)
}

const msgEmRevisao = "Há uma cobrança desta conta na maquininha que requer conferência: resolva antes de cobrar novamente."

// podeCobrarPoint são as condições de toda tentativa de envio. recusa é a resposta para a pessoa; err é falha do banco.
func podeCobrarPoint(ctx context.Context, tx pgx.Tx, x linha, ts []MPPointTerminal, terminal string) (recusa, err error) {
	switch {
	case x.CanceladoEm != nil:
		return apperr.Conflict("Este lançamento está cancelado."), nil
	case x.saldo().Sign() <= 0:
		return apperr.Conflict("Este lançamento já está quitado: não há saldo para cobrar."), nil
	}
	switch i := slices.IndexFunc(ts, func(t MPPointTerminal) bool { return t.ID == terminal }); {
	case i < 0:
		return apperr.Invalid(map[string]string{"terminal_id": "Maquininha não encontrada nesta conta."}), nil
	case ts[i].LojaID != nil && *ts[i].LojaID != x.LojaID:
		return apperr.Invalid(map[string]string{"terminal_id": "Esta maquininha é de outra loja."}), nil
	case !ts[i].Integrado:
		return apperr.Invalid(map[string]string{"terminal_id": "Esta maquininha não está no modo integrado (PDV)."}), nil
	}
	ativo, comDinheiro, err := cobrancaLink(ctx, tx, x.ID)
	switch {
	case err != nil:
		return nil, err
	case comDinheiro:
		return apperr.ConflictCode(apperr.CodigoPagamentoLinkSemBaixa, "Esta conta já recebeu um pagamento pelo link de pagamento, ainda sem baixa: confira antes de cobrar novamente."), nil
	case ativo:
		return apperr.Conflict("Esta conta tem um link de pagamento ativo. Cancele o link antes de cobrar na maquininha."), nil
	}
	var outra bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cartao_parcelas WHERE lancamento_id = $1)`, x.ID).Scan(&outra); err != nil {
		return nil, err
	}
	if outra {
		return apperr.Conflict("Esta conta já está vinculada a uma venda no cartão na conciliação."), nil
	}
	return nil, nil
}

func marcarRevisao(ctx context.Context, tx pgx.Tx, id uuid.UUID, motivo, msg string) error {
	_, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'conferencia', motivo_revisao = $2, mensagem = $3, descartada_em = NULL, descartada_por = NULL, updated_at = now() WHERE id = $1`, id, motivo, msg)
	return err
}

// enviarPoint chama o Mercado Pago. Só encerra a cobrança numa recusa definitiva do PRIMEIRO envio (o pedido não virou ordem). Todo o
// resto (409 de idempotência, 423, 408, 425, 429, 401, 403, 5xx, rede, resposta ilegível, qualquer erro num reenvio) deixa «criando».
func (s *Service) enviarPoint(ctx context.Context, con integracoes.ConexaoInfo, tok string, l linhaPoint) error {
	cx, cancela := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancela()
	o, err := s.mp.Conector.CriarOrdem(cx, tok, mercadopago.NovaOrdem{Referencia: l.ID.String(), Terminal: l.Terminal, Valor: l.Valor, Descricao: l.Descricao, Chave: l.ID.String()})
	ctx = context.WithoutCancel(ctx) // o pedido já saiu: o resultado é gravado mesmo que a tela desista
	if err != nil {
		var e *mercadopago.ErroAPI
		definitiva := l.Tentativas == 1 && errors.As(err, &e) && (e.Status == 400 || e.Status == 422 || e.Status == 409 && e.Codigo == "already_queued_order_for_terminal")
		msg := msgSemConfirmacao
		sit := "criando"
		if definitiva {
			msg, sit = strings.TrimRight(texto.Capitalizar(e.Msg), ".")+".", "falhou"
		}
		if x := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, x := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = $3, mensagem = $4, envio_ate = NULL, updated_at = now()
				WHERE id = $1 AND envio_token = $2 AND situacao = 'criando' AND order_id = ''`, l.ID, l.EnvioToken, sit, msg)
			return x
		}); x != nil {
			return x
		}
		if errors.As(err, &e) && e.Credencial() {
			return s.erroMP(ctx, con, err)
		}
		if definitiva {
			return apperr.Conflict(msg)
		}
		return apperr.Conflict("Não foi possível confirmar se a cobrança chegou à maquininha. Confira o aparelho; enviar novamente repete a mesma cobrança, sem cobrar duas vezes.")
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarCobrancaConta(ctx, tx, l.Lanc); err != nil {
			return err
		}
		a, err := lerLinhaPoint(ctx, tx, `id = $1 FOR UPDATE`, l.ID)
		if err != nil {
			return err
		}
		sit, motivo := a.Situacao, a.Motivo
		switch {
		case a.Descartada != nil:
			sit, motivo = "conferencia", revSemConfirmacao // criada depois de descartada: aparece para conferir
		case a.semResposta() || a.Situacao == "falhou" || a.Situacao == "expirada":
			sit, motivo = "aberta", ""
		}
		msg := a.Mensagem
		if sit == "aberta" {
			msg = ""
		}
		if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET order_id = $2, situacao = $3, motivo_revisao = $4, mensagem = $5, descartada_em = NULL, envio_ate = NULL, updated_at = now() WHERE id = $1`,
			l.ID, o.ID, sit, motivo, msg); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "lancamento", l.Lanc, "mp_point_enviada", map[string]any{"cobranca_id": l.ID, "valor": num.S2(l.Valor), "terminal": l.Terminal})
	}); err != nil {
		return err
	}
	s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "ok", "Cobrança enviada à maquininha ("+num.S2(l.Valor)+")", l.ID.String())
	_, err = s.aplicarOrdemPoint(ctx, con, o) // o reenvio pode devolver uma ordem que já andou
	return err
}

// aplicarOrdemPoint é o único lugar que aplica o que o Mercado Pago disse de uma ordem. A cobrança nunca anda para trás; um
// pagamento de verdade descoberto numa cobrança encerrada aparece para conferir. «paga» só com tudo conferido.
func (s *Service) aplicarOrdemPoint(ctx context.Context, con integracoes.ConexaoInfo, o mercadopago.Ordem) (string, error) {
	ref, err := uuid.Parse(o.Referencia)
	if err != nil {
		return "nao_encontrado", nil
	}
	var out string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lanc uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT lancamento_id FROM mp_point_cobrancas WHERE id = $1 AND conexao_id = $2`, ref, con.ID).Scan(&lanc); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				out = "nao_encontrado"
				return nil
			}
			return err
		}
		if err := travarCobrancaConta(ctx, tx, lanc); err != nil {
			return err
		}
		l, err := lerLinhaPoint(ctx, tx, `id = $1 FOR UPDATE`, ref)
		if err != nil {
			return err
		}
		marcar := func(sit, motivo, msg string) error {
			out = sit
			_, e := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = $2, motivo_revisao = $3, mensagem = $4, order_id = $5, updated_at = now() WHERE id = $1`, l.ID, sit, motivo, msg, o.ID)
			return e
		}
		if l.Ordem != "" && l.Ordem != o.ID {
			out = "ignorado"
			return nil
		}
		status := o.Status
		if o.Detalhe == "partially_refunded" || status == "charged_back" {
			status = "contestada"
		}
		out = "ignorado"
		switch status {
		case "contestada":
			if l.Situacao == "estornada" || l.Situacao == "conferencia" && l.Motivo != revSemConfirmacao || l.Descartada != nil {
				return nil
			}
			out = "conferencia"
			return s.contestarPoint(ctx, tx, l, "O pagamento teve devolução parcial ou contestação no Mercado Pago.", decimal.Zero, adquirentes.EvChargeback)
		case "processed":
			return s.pagarPoint(ctx, tx, con, l, o, marcar, &out)
		case "refunded":
			if l.Situacao == "estornada" {
				return nil
			}
			return s.estornarPoint(ctx, tx, l, marcar)
		}
		if !l.semResposta() && l.Situacao != "aberta" {
			return nil // estado anterior ou tardio não desfaz o que já valeu
		}
		switch status {
		case "canceled":
			return marcar("cancelada", "", "Cancelada.")
		case "expired":
			return marcar("expirada", "", "A cobrança venceu sem pagamento.")
		case "failed":
			return marcar("falhou", "", "O pagamento não foi aprovado na maquininha.")
		case "action_required":
			return marcar("aberta", "", "A maquininha pede confirmação: confira no aparelho.")
		case "created", "at_terminal":
			msg := ""
			if o.PagDetalhe == "cancellation_requested" {
				msg = "Cancelamento pedido: aguardando a maquininha confirmar."
			}
			return marcar("aberta", "", msg)
		}
		return marcar("aberta", "", "O Mercado Pago devolveu um estado não reconhecido: confira no aparelho.")
	})
	return out, err
}

// pagarPoint trata a ordem aprovada.
func (s *Service) pagarPoint(ctx context.Context, tx pgx.Tx, con integracoes.ConexaoInfo, l linhaPoint, o mercadopago.Ordem, marcar func(sit, motivo, msg string) error, out *string) error {
	pagamento := cmp.Or(o.PagamentoID, o.PagID)
	switch {
	case l.Situacao == "paga":
		*out = "paga"
		return nil
	case l.Situacao == "estornada", l.Situacao == "conferencia" && l.Motivo != revSemConfirmacao:
		return nil
	case l.Descartada != nil && l.PagamentoID != "" && l.PagamentoID == pagamento:
		return nil // a pessoa já viu este pagamento e descartou
	}
	o.Valor = o.Valor.Round(2)
	conferir := func(msg string) error {
		if _, e := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET pagamento_id = $2, descartada_em = NULL, descartada_por = NULL WHERE id = $1`, l.ID, pagamento); e != nil {
			return e
		}
		return marcar("conferencia", revDivergencia, msg+" Nenhuma baixa foi registrada: confira no Mercado Pago e registre a baixa manualmente, se for o caso.")
	}
	switch {
	case !l.semResposta() && l.Situacao != "aberta":
		return conferir("Chegou um pagamento (" + br.Reais(o.Valor) + ") de uma cobrança já encerrada.")
	case o.Tipo != "point" || o.PagID == "" || !o.Valor.Equal(l.Valor) || !o.Pago.IsZero() && !o.Pago.Equal(l.Valor) || o.Terminal != "" && o.Terminal != l.Terminal:
		return conferir("O pagamento aprovado (" + br.Reais(o.Valor) + ") não confere com a cobrança enviada (" + br.Reais(l.Valor) + ").")
	case o.PagamentoID == "":
		return conferir("O Mercado Pago aprovou, mas não informou o número do pagamento.")
	}
	x, err := carregar(ctx, tx, Receber, l.Lanc, true)
	if ehNaoEncontrado(err) {
		return conferir("Chegou um pagamento (" + br.Reais(o.Valor) + ") de uma conta a receber que foi excluída.")
	}
	if err != nil {
		return err
	}
	var ocupada bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cartao_parcelas WHERE lancamento_id = $1)
		OR EXISTS (SELECT 1 FROM mp_point_cobrancas WHERE lancamento_id = $1 AND id <> $2 AND situacao = ANY($3))`, l.Lanc, l.ID, mpPointBloqueiam).Scan(&ocupada); err != nil {
		return err
	}
	if x.CanceladoEm != nil || !x.saldo().Equal(l.Valor) || ocupada {
		return conferir("A conta a receber foi alterada depois do envio (saldo, cancelamento ou outra cobrança).")
	}
	l.Ordem, l.PagamentoID, l.Metodo, l.Parcelas = o.ID, o.PagamentoID, metodoPoint(o.Meio), max(o.Parcelas, 1)
	agora := time.Now()
	l.PagaEm = &agora
	if err := marcar("paga", "", ""); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET pagamento_id = $2, metodo = $3, parcelas = $4, paga_em = $5, descartada_em = NULL WHERE id = $1`, l.ID, l.PagamentoID, l.Metodo, l.Parcelas, agora); err != nil {
		return err
	}
	if err := s.registrarVendaPoint(ctx, tx, con, l, o.PagID, nil); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "lancamento", l.Lanc, "mp_point_paga", map[string]any{"cobranca_id": l.ID, "valor": num.S2(l.Valor)})
}

func metodoPoint(meio string) string {
	switch meio {
	case "credit_card":
		return adquirentes.Credito
	case "debit_card":
		return adquirentes.Debito
	case "voucher_card":
		return adquirentes.Voucher
	case "bank_transfer", "qr", "pix":
		return adquirentes.Pix
	}
	return adquirentes.Outro
}

// registrarVendaPoint grava (ou completa) a venda na conciliação de cartões, ligada à conta a receber. pg nil = ainda sem os dados
// de taxa e liberação; o repasse só nasce quando o dinheiro já foi liberado, para nunca conciliar com taxa errada.
func (s *Service) registrarVendaPoint(ctx context.Context, tx pgx.Tx, con integracoes.ConexaoInfo, l linhaPoint, pagID string, pg *mercadopago.Pagamento) error {
	var arquivo uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO cartao_arquivos (loja_id, adquirente, nome, hash, origem, importado_por, data_referencia)
		VALUES ($1, $2, $3, $4, 'api', 'Maquininha Point', $5) ON CONFLICT (tenant_id, loja_id, adquirente, hash) DO UPDATE SET nome = EXCLUDED.nome RETURNING id`,
		l.Loja, mercadopoint.ID, "Cobrança na maquininha "+pagID, "point-"+pagID, br.HojeData()).Scan(&arquivo); err != nil {
		return err
	}
	var conta *uuid.UUID
	if id, e := uuid.Parse(cfgStr(con.Config, "conta_bancaria_id")); e == nil {
		conta = &id
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cartao_config (loja_id, adquirente, conta_bancaria_id) VALUES ($1, $2, $3) ON CONFLICT (tenant_id, loja_id, adquirente) DO NOTHING`,
		l.Loja, mercadopoint.ID, conta); err != nil {
		return err
	}
	par := adquirentes.Parcela{Numero: 1, Bruto: l.Valor, Liquido: l.Valor, TaxaUnica: true}
	liberado := false
	if pg != nil && !pg.LiberaEm.IsZero() {
		par.Previsao = br.DiaEmBrasilia(pg.LiberaEm)
		par.TaxaMDR, par.Liquido = pg.Taxa, l.Valor.Sub(pg.Taxa)
		if !pg.LiberaEm.After(time.Now()) && pg.Status == "approved" {
			liberado, par.PagoEm, par.PagamentoChave = true, par.Previsao, "point-"+pagID
		}
	}
	id, _, _, _, err := gravarTransacaoCartao(ctx, tx, l.Loja, mercadopoint.ID, arquivo, adquirentes.Transacao{Chave: pagID, RefExterna: l.ID.String(), Capturada: true,
		CapturadaEm: *l.PagaEm, Metodo: l.Metodo, Terminal: l.Terminal, NumParcelas: l.Parcelas, Bruto: l.Valor, Parcelas: []adquirentes.Parcela{par}})
	if err != nil {
		return err
	}
	// liga à conta só na primeira vez: se uma pessoa soltar a parcela, a rotina não religa
	if l.Transacao == nil {
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET lancamento_id = $2, casamento = 'manual', casado_em = now(), updated_at = now() WHERE transacao_id = $1 AND lancamento_id IS NULL`, id, l.Lanc); err != nil {
			return err
		}
	}
	if liberado && par.Liquido.IsPositive() {
		if _, err := tx.Exec(ctx, `INSERT INTO cartao_pagamentos (loja_id, adquirente, chave, data, valor, carteira, arquivo_id) VALUES ($1, $2, $3, $4, $5, 'Mercado Pago', $6)
			ON CONFLICT (tenant_id, adquirente, chave) DO NOTHING`, l.Loja, mercadopoint.ID, par.PagamentoChave, par.PagoEm, par.Liquido, arquivo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET liberado_em = $2 WHERE id = $1`, l.ID, par.PagoEm); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET transacao_id = $2 WHERE id = $1`, l.ID, id); err != nil {
		return err
	}
	cfg, err := lerCfg(ctx, tx, mercadopoint.ID, l.Loja)
	if err != nil {
		return err
	}
	if err := recalcularSituacaoCartao(ctx, tx, id); err != nil {
		return err
	}
	_, _, err = conferirTaxasCartao(ctx, tx, l.Loja, cfg, []uuid.UUID{id})
	return err
}

// semRepasse tira os repasses ainda não casados com o extrato: o valor cheio de uma venda devolvida ou contestada não é liberado.
func semRepasse(ctx context.Context, tx pgx.Tx, transacao uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM cartao_pagamentos WHERE adquirente = $1 AND extrato_linha_id IS NULL AND chave IN
		(SELECT pagamento_chave FROM cartao_parcelas WHERE transacao_id = $2 AND pagamento_chave <> '')`, mercadopoint.ID, transacao)
	return err
}

func pointBaixada(ctx context.Context, tx pgx.Tx, transacao uuid.UUID) (bool, error) {
	var b bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cartao_parcelas WHERE transacao_id = $1 AND baixa_id IS NOT NULL)`, transacao).Scan(&b)
	return b, err
}

// contestarPoint trata devolução parcial, contestação e disputa: marca para uma pessoa e não deixa o valor cheio ser liberado.
func (s *Service) contestarPoint(ctx context.Context, tx pgx.Tx, l linhaPoint, msg string, devolvido decimal.Decimal, evento string) error {
	if l.Transacao != nil {
		baixada, err := pointBaixada(ctx, tx, *l.Transacao)
		if err != nil {
			return err
		}
		if baixada {
			msg += " A baixa já feita continua: confira e estorne, se for o caso."
		} else {
			valor := l.Valor
			if devolvido.IsPositive() {
				valor = decimal.Min(devolvido, l.Valor)
				if _, err := tx.Exec(ctx, `UPDATE cartao_transacoes SET valor_cancelado = $2, updated_at = now() WHERE id = $1`, *l.Transacao, valor); err != nil {
					return err
				}
				evento = adquirentes.EvCancelamento
			}
			if _, err := tx.Exec(ctx, `INSERT INTO cartao_eventos (transacao_id, tipo, chave, valor, data, motivo) VALUES ($1, $2, 'point-contestacao', $3, $4, 'Devolução ou contestação no Mercado Pago')
				ON CONFLICT (tenant_id, transacao_id, tipo, chave) DO NOTHING`, *l.Transacao, evento, valor, br.HojeData()); err != nil {
				return err
			}
			if err := semRepasse(ctx, tx, *l.Transacao); err != nil {
				return err
			}
			if err := recalcularSituacaoCartao(ctx, tx, *l.Transacao); err != nil {
				return err
			}
			msg += " O repasse não é registrado automaticamente: confira no Mercado Pago e ajuste na conciliação."
		}
	}
	return marcarRevisao(ctx, tx, l.ID, revDevolucao, msg)
}

// estornarPoint trata a devolução total: sem baixa, a venda é cancelada na conciliação e a conta volta a poder ser cobrada; com baixa,
// vai para conferência (nada é estornado sozinho).
func (s *Service) estornarPoint(ctx context.Context, tx pgx.Tx, l linhaPoint, marcar func(sit, motivo, msg string) error) error {
	if l.Transacao == nil {
		return marcar("estornada", "", "O pagamento foi devolvido no Mercado Pago.")
	}
	baixada, err := pointBaixada(ctx, tx, *l.Transacao)
	if err != nil {
		return err
	}
	if baixada {
		return marcar("conferencia", revDevolucao, "O pagamento foi devolvido no Mercado Pago depois de baixado. A baixa continua: confira e estorne, se for o caso.")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cartao_eventos (transacao_id, tipo, chave, valor, data, motivo) VALUES ($1, $2, 'point-estorno', $3, $4, 'Devolvido no Mercado Pago')
		ON CONFLICT (tenant_id, transacao_id, tipo, chave) DO NOTHING`, *l.Transacao, adquirentes.EvCancelamento, l.Valor, br.HojeData()); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE cartao_transacoes SET valor_cancelado = valor_bruto, updated_at = now() WHERE id = $1`, *l.Transacao); err != nil {
		return err
	}
	if err := semRepasse(ctx, tx, *l.Transacao); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET lancamento_id = NULL, casamento = '', casado_em = NULL, updated_at = now() WHERE transacao_id = $1`, *l.Transacao); err != nil {
		return err
	}
	if err := recalcularSituacaoCartao(ctx, tx, *l.Transacao); err != nil {
		return err
	}
	if err := audit.Log(ctx, tx, "lancamento", l.Lanc, "mp_point_estornada", map[string]any{"cobranca_id": l.ID, "valor": num.S2(l.Valor)}); err != nil {
		return err
	}
	return marcar("estornada", "", "O pagamento foi devolvido no Mercado Pago.")
}

// liberarPoint olha o pagamento de uma cobrança paga: devolução ou disputa vão para uma pessoa; senão completa a venda com a taxa e a
// data de liberação. Melhor esforço: a rotina tenta de novo.
func (s *Service) liberarPoint(ctx context.Context, con integracoes.ConexaoInfo, tok string, id uuid.UUID) error {
	var l linhaPoint
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		l, e = lerLinhaPoint(ctx, tx, `id = $1`, id)
		return e
	}); err != nil {
		return err
	}
	if l.Situacao != "paga" || l.PagamentoID == "" {
		return nil
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	pg, err := s.mp.Conector.ObterPagamento(cx, tok, l.PagamentoID)
	semPagamento := ""
	if err != nil {
		var e *mercadopago.ErroAPI
		if !errors.As(err, &e) || !e.NaoEncontrado() {
			return s.erroMP(ctx, con, err)
		}
		// logo depois da aprovação o pagamento pode demorar a aparecer
		if l.Liberado != nil || l.PagaEm == nil || time.Since(*l.PagaEm) < 24*time.Hour {
			return nil
		}
		semPagamento = "O Mercado Pago não informa a liberação deste pagamento: confira no Mercado Pago e registre a baixa manualmente."
	} else if !pg.Valor.Equal(l.Valor) {
		semPagamento = "O pagamento consultado no Mercado Pago tem outro valor (" + br.Reais(pg.Valor) + "): confira antes de baixar."
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarCobrancaConta(ctx, tx, l.Lanc); err != nil {
			return err
		}
		l, err := lerLinhaPoint(ctx, tx, `id = $1 FOR UPDATE`, id)
		if err != nil || l.Situacao != "paga" {
			return err
		}
		switch {
		case semPagamento != "":
			return marcarRevisao(ctx, tx, l.ID, revLiberacao, semPagamento)
		case pg.Status == "charged_back" || pg.Status == "in_mediation":
			return s.contestarPoint(ctx, tx, l, "O pagamento está contestado no Mercado Pago.", decimal.Zero, adquirentes.EvChargeback)
		case pg.Reembolsado.IsPositive() || pg.Status == "refunded":
			return s.contestarPoint(ctx, tx, l, "O Mercado Pago informa devolução de "+br.Reais(pg.Reembolsado)+".", pg.Reembolsado, adquirentes.EvCancelamento)
		case l.Liberado != nil || l.Transacao == nil:
			return nil
		}
		if !pg.AprovadoEm.IsZero() {
			l.PagaEm = &pg.AprovadoEm
		}
		var chave string
		if err := tx.QueryRow(ctx, `SELECT chave FROM cartao_transacoes WHERE id = $1`, *l.Transacao).Scan(&chave); err != nil {
			return err
		}
		return s.registrarVendaPoint(ctx, tx, con, l, chave, &pg)
	})
}

// sincronizarPoint consulta a ordem (a única fonte), aplica e olha o pagamento. Erro = não deu para ler.
func (s *Service) sincronizarPoint(ctx context.Context, con integracoes.ConexaoInfo, id uuid.UUID, ordem string) (string, error) {
	tok, err := s.mpToken(ctx, con)
	if err != nil {
		return "", err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	o, err := s.mp.Conector.ObterOrdem(cx, tok, ordem)
	if err != nil {
		var e *mercadopago.ErroAPI
		if errors.As(err, &e) && e.NaoEncontrado() {
			return s.ordemSumida(ctx, con, ordem)
		}
		return "", s.erroMP(ctx, con, err)
	}
	if id != uuid.Nil && o.Referencia != id.String() {
		return "nao_encontrado", nil
	}
	r, err := s.aplicarOrdemPoint(ctx, con, o)
	if err != nil || r != "paga" {
		return r, err
	}
	if ref, e := uuid.Parse(o.Referencia); e == nil {
		if e := s.liberarPoint(ctx, con, tok, ref); e != nil {
			s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "aviso", "Taxa e liberação ainda não informadas pelo Mercado Pago: "+mensagemDe(e), o.Referencia)
		}
	}
	return r, nil
}

// procurarPoint tenta achar pela referência a ordem de uma cobrança sem confirmação e, achando, aplica o que ela diz.
func (s *Service) procurarPoint(ctx context.Context, con integracoes.ConexaoInfo, tok string, l linhaPoint) (bool, error) {
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	ids, err := s.mp.Conector.BuscarOrdens(cx, tok, l.ID.String(), l.Criada.Add(-24*time.Hour), l.Criada.Add(48*time.Hour))
	if err != nil || len(ids) == 0 {
		return false, err
	}
	for _, id := range ids {
		if _, err := s.sincronizarPoint(ctx, con, l.ID, id); err != nil {
			return false, err
		}
	}
	return true, nil
}

// vencer leva para revisão a cobrança sem confirmação que passou do prazo (depois de procurá-la). Nunca a libera.
func (s *Service) vencer(ctx context.Context, con integracoes.ConexaoInfo, tok string, l linhaPoint) error {
	if l.Situacao != "criando" || time.Since(l.Criada) < mpPointOrfa || l.EnvioAte != nil && l.EnvioAte.After(time.Now()) {
		return nil
	}
	if tok != "" {
		// a busca é tentativa: se falhar, a revisão continua bloqueando e a rotina procura de novo
		if achou, err := s.procurarPoint(ctx, con, tok, l); achou {
			return err
		}
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'conferencia', motivo_revisao = $2, mensagem = $3, updated_at = now()
			WHERE id = $1 AND situacao = 'criando' AND (envio_ate IS NULL OR envio_ate < now())`, l.ID, revSemConfirmacao, msgSemConfirmacao)
		return err
	})
}

func (s *Service) vencerDaConta(ctx context.Context, con integracoes.ConexaoInfo, tok string, lanc uuid.UUID) error {
	var l linhaPoint
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		if l, e = lerLinhaPoint(ctx, tx, `lancamento_id = $1 AND situacao = 'criando'`, lanc); errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		return e
	})
	if err != nil || l.ID == uuid.Nil {
		return err
	}
	return s.vencer(ctx, con, tok, l)
}

// cobrancaPointDe confere o acesso à cobrança e devolve a linha e a conexão.
func (s *Service) cobrancaPointDe(ctx context.Context, id uuid.UUID) (linhaPoint, integracoes.ConexaoInfo, error) {
	var l linhaPoint
	var con integracoes.ConexaoInfo
	if err := perms.Require(ctx, PermMPCobrar); err != nil {
		return l, con, err
	}
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return l, con, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		l, e = lerLinhaPoint(ctx, tx, `id = $1`, id)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperr.NotFound("Cobrança")
		}
		if e != nil {
			return e
		}
		return perms.RequireLoja(ctx, tx, l.Loja)
	})
	if err != nil {
		return l, con, err
	}
	if err := s.mpPronto(); err != nil {
		return l, con, err
	}
	con, err = s.mp.Integracoes.Conexao(ctx, l.Conexao)
	return l, con, err
}

func (s *Service) devolverPoint(ctx context.Context, id uuid.UUID) (MPPointCobranca, error) {
	var out MPPointCobranca
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		out, e = obterMPPoint(ctx, tx, id)
		return e
	})
	return out, err
}

// ConsultarCobrancaPoint pergunta ao Mercado Pago como está a cobrança. Exige integracoes.mercadopago.cobrar.
func (s *Service) ConsultarCobrancaPoint(ctx context.Context, id uuid.UUID) (MPPointCobranca, error) {
	l, con, err := s.cobrancaPointDe(ctx, id)
	if err != nil {
		return MPPointCobranca{}, err
	}
	switch {
	case l.Ordem != "":
		_, err = s.sincronizarPoint(ctx, con, l.ID, l.Ordem)
	case l.semResposta():
		var tok string
		if tok, err = s.mpToken(ctx, con); err == nil {
			if _, e := s.procurarPoint(ctx, con, tok, l); e != nil {
				err = s.erroMP(ctx, con, e)
			}
		}
	}
	if err != nil {
		return MPPointCobranca{}, err
	}
	return s.devolverPoint(ctx, id)
}

// CancelarCobrancaPoint cancela a cobrança na maquininha. Uma em conferência só sai pela pessoa, confirmando que conferiu no
// aparelho ou no Mercado Pago (conferi), sem mexer em dinheiro. Exige integracoes.mercadopago.cobrar e uma pessoa.
func (s *Service) CancelarCobrancaPoint(ctx context.Context, id uuid.UUID, conferi bool) (MPPointCobranca, error) {
	l, con, err := s.cobrancaPointDe(ctx, id)
	if err != nil {
		return MPPointCobranca{}, err
	}
	if err := exigirPessoa(ctx); err != nil {
		return MPPointCobranca{}, err
	}
	switch l.Situacao {
	case "conferencia":
		if !conferi {
			return MPPointCobranca{}, apperr.Invalid(map[string]string{"conferi": "Confirme que conferiu na maquininha ou no aplicativo do Mercado Pago."})
		}
		// antes de descartar uma sem confirmação, mais uma tentativa de achá-la
		if l.Motivo == revSemConfirmacao && l.Ordem == "" {
			if tok, e := s.mpToken(ctx, con); e == nil {
				if achou, _ := s.procurarPoint(ctx, con, tok, l); achou {
					return s.devolverPoint(ctx, id)
				}
			}
		}
		var quem *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			quem = &a
		}
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			if err := travarCobrancaConta(ctx, tx, l.Lanc); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'cancelada', descartada_em = now(), descartada_por = $2, mensagem = 'Conferida e descartada por um usuário.', updated_at = now()
				WHERE id = $1 AND situacao = 'conferencia' AND motivo_revisao = $3`, id, quem, l.Motivo)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return apperr.Conflict("A cobrança foi alterada durante a conferência: verifique novamente.")
			}
			return audit.Log(ctx, tx, "lancamento", l.Lanc, "mp_point_cancelada", map[string]any{"cobranca_id": id, "conferida": true, "motivo": l.Motivo})
		}); err != nil {
			return MPPointCobranca{}, err
		}
		return s.devolverPoint(ctx, id)
	case "criando":
		return MPPointCobranca{}, apperr.Conflict("A cobrança ainda não foi confirmada: consulte ou envie novamente antes de cancelar.")
	case "aberta":
	default:
		return MPPointCobranca{}, apperr.Conflict("Só uma cobrança aberta pode ser cancelada.")
	}
	tok, err := s.mpToken(ctx, con)
	if err != nil {
		return MPPointCobranca{}, err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	if err := s.mp.Conector.CancelarOrdem(cx, tok, l.Ordem, "cancelar-"+l.ID.String()); err != nil {
		var e *mercadopago.ErroAPI
		if !errors.As(err, &e) || e.Status != 409 && !e.NaoEncontrado() {
			return MPPointCobranca{}, s.erroMP(ctx, con, err)
		}
		if _, err := s.sincronizarPoint(ctx, con, l.ID, l.Ordem); err != nil {
			return MPPointCobranca{}, err
		}
		out, err := s.devolverPoint(ctx, id)
		if err == nil && out.Situacao == "aberta" {
			return out, apperr.Conflict("A maquininha não aceitou o cancelamento agora: cancele no aparelho.")
		}
		return out, err
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "lancamento", l.Lanc, "mp_point_cancelada", map[string]any{"cobranca_id": id})
	}); err != nil {
		return MPPointCobranca{}, err
	}
	if _, err := s.sincronizarPoint(ctx, con, l.ID, l.Ordem); err != nil {
		return MPPointCobranca{}, err
	}
	return s.devolverPoint(ctx, id)
}

// ReceberAvisoPoint processa o aviso de ordem (endereço único da aplicação). A autenticação é a assinatura x-signature; o corpo só
// serve para achar a empresa, e a ordem é consultada no Mercado Pago antes de qualquer mudança. Se não der para ler a ordem, a
// resposta é 503 para o Mercado Pago repetir o aviso.
func (s *Service) ReceberAvisoPoint(ctx context.Context, av MPAviso) error {
	if s.mp == nil {
		return apperr.NotFound("Aviso")
	}
	var corpo struct {
		Tipo    string      `json:"type"`
		Usuario json.Number `json:"user_id"`
		Data    struct {
			ID  string `json:"id"`
			Ref string `json:"external_reference"`
		} `json:"data"`
	}
	jsonLer(av.Corpo, &corpo)
	if av.DataID == "" {
		return apperr.Unauthorized("Assinatura inválida.")
	}
	if err := mercadopago.VerificarAssinatura(s.mp.Conector.WebhookSecret(), av.Assinatura, av.RequestID, av.DataID, time.Now(), 10*time.Minute); err != nil {
		return apperr.Unauthorized("Assinatura inválida.")
	}
	if tipo := av.Tipo; tipo != "order" && corpo.Tipo != "order" {
		return nil
	}
	ref, _ := uuid.Parse(corpo.Data.Ref)
	var tenant, conexao uuid.UUID
	if err := s.db.Sys.QueryRow(ctx, `SELECT o_tenant, o_conexao FROM app_mp_point_destino($1, $2)`, av.DataID, ref).Scan(&tenant, &conexao); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// sem referência, pode ser a ordem de um envio que ainda não gravou o número dela: o Mercado Pago repete
			var enviando bool
			if ref == uuid.Nil && corpo.Usuario != "" {
				if err := s.db.Sys.QueryRow(ctx, `SELECT app_mp_point_enviando($1)`, corpo.Usuario.String()).Scan(&enviando); err != nil {
					return err
				}
			}
			if enviando {
				return apperr.Indisponivel("A cobrança ainda está sendo enviada.", time.Minute)
			}
			return nil // ordem de outro sistema da mesma aplicação: nada a fazer
		}
		return err
	}
	ctx = authctx.With(ctx, sistemaMP(tenant, "webhook"))
	con, err := s.mp.Integracoes.Conexao(ctx, conexao)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			return nil
		}
		return err
	}
	const repita = "Não foi possível consultar a ordem agora."
	if con.Estado == "desconectada" {
		return apperr.Indisponivel(repita, time.Hour)
	}
	r, err := s.sincronizarPoint(ctx, con, uuid.Nil, av.DataID)
	if err != nil {
		if _, ok := apperr.As(err); !ok {
			return err
		}
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "falhou", mensagemDe(err), av.DataID)
		return apperr.Indisponivel(repita, time.Minute)
	}
	switch r {
	case "nao_encontrado":
		return apperr.Indisponivel(repita, time.Minute)
	case "paga":
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "ok", "Pagamento na maquininha confirmado", av.DataID)
	case "conferencia":
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "aviso", "Pagamento na maquininha que requer conferência: nenhuma baixa foi registrada", av.DataID)
	}
	return nil
}

// rodarPoint é a reserva para o aviso que não chegou: procura as sem confirmação, consulta as abertas, olha liberação, devolução e
// disputa das pagas e leva para revisão as sem confirmação que passaram do prazo.
func (s *Service) rodarPoint(ctx context.Context) error {
	var ls []uuid.UUID
	// três filas, nesta ordem: as sem desfecho (todas), as pagas esperando liberação e, uma vez por dia, as já liberadas (devolução
	// e disputa). Assim o histórico de vendas nunca atrasa uma cobrança em andamento.
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, fila := range []struct {
			sql  string
			args []any
		}{
			{`SELECT id FROM mp_point_cobrancas WHERE situacao = 'aberta'
				OR situacao = 'criando' AND (envio_ate IS NULL OR envio_ate < now())
				OR situacao = 'conferencia' AND motivo_revisao = $2 AND created_at > now() - interval '30 days'
				ORDER BY updated_at LIMIT $1`, []any{5 * mpLoteRodada, revSemConfirmacao}},
			{`SELECT id FROM mp_point_cobrancas WHERE situacao = 'paga' AND liberado_em IS NULL ORDER BY updated_at LIMIT $1`, []any{mpLoteRodada}},
			{`SELECT id FROM mp_point_cobrancas WHERE situacao = 'paga' AND liberado_em IS NOT NULL AND created_at > now() - interval '120 days'
				AND updated_at < now() - interval '1 day' ORDER BY updated_at LIMIT $1`, []any{mpLoteRodada}},
		} {
			rows, err := tx.Query(ctx, fila.sql, fila.args...) // x:ok sql: as três consultas são constantes acima
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if err != nil {
				return err
			}
			ls = append(ls, ids...)
		}
		return nil
	}); err != nil {
		return err
	}
	var primeiro error
	for _, id := range ls {
		if err := s.rodarUmaPoint(ctx, id); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

func (s *Service) rodarUmaPoint(ctx context.Context, id uuid.UUID) error {
	var l linhaPoint
	// vai para o fim da fila antes de tentar: uma que falha sempre não segura as outras
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		if l, e = lerLinhaPoint(ctx, tx, `id = $1`, id); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE mp_point_cobrancas SET updated_at = now() WHERE id = $1`, id)
		return e
	}); err != nil {
		return err
	}
	con, err := s.mp.Integracoes.Conexao(ctx, l.Conexao)
	if err != nil {
		return err
	}
	if conexaoMorta(con.Estado) {
		return s.db.Tx(ctx, func(tx pgx.Tx) error { return soltarPoint(ctx, tx, con.ID, &l.ID) })
	}
	tok := ""
	if con.Estado == "conectada" {
		switch {
		case l.Ordem != "":
			_, err = s.sincronizarPoint(ctx, con, l.ID, l.Ordem)
			return err
		case l.semResposta():
			if tok, err = s.mpToken(ctx, con); err == nil && time.Since(l.Criada) < mpPointOrfa {
				_, err = s.procurarPoint(ctx, con, tok, l)
			}
		}
	}
	if e := s.vencer(ctx, con, tok, l); e != nil {
		return e
	}
	if err == nil && l.Situacao == "conferencia" && tok != "" {
		_, err = s.procurarPoint(ctx, con, tok, l)
	}
	return err
}
