package financeiro

import (
	"context"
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
	mpPointOrfa      = 30 * time.Minute // sem resposta da criação por mais que isso: a ordem (15 min) já venceu
)

var mpPointVivas = []string{"criando", "aberta", "paga"}

type MPPointCobranca struct {
	ID           uuid.UUID `json:"id"`
	LancamentoID uuid.UUID `json:"lancamento_id"`
	Valor        string    `json:"valor"`
	Situacao     string    `json:"situacao" enum:"criando,aberta,paga,conferencia,falhou,cancelada,expirada,estornada"`
	Terminal     string    `json:"terminal_id"`
	Mensagem     string    `json:"mensagem"`
	LiberadoEm   string    `json:"liberado_em" doc:"Quando o dinheiro foi liberado na conta Mercado Pago (vazio = ainda não): é quando o repasse entra na conciliação de cartões"`
	CriadaEm     time.Time `json:"criada_em"`
}

type MPPointLancamento struct {
	Ativo     bool              `json:"ativo" doc:"A maquininha está ligada e a conexão do Mercado Pago está ativa"`
	Saldo     string            `json:"saldo"`
	Cobrancas []MPPointCobranca `json:"cobrancas"`
}

type MPPointCobrarInput struct {
	LancamentoID uuid.UUID `json:"lancamento_id" doc:"Conta a receber em aberto: a cobrança sai com o saldo dela"`
	TerminalID   string    `json:"terminal_id" maxLength:"100"`
	Chave        uuid.UUID `json:"chave" doc:"Identificador da intenção, gerado por quem clicou: repetir o pedido com a mesma chave não cobra duas vezes"`
}

type MPPointConfigInput struct {
	Ativo bool `json:"ativo"`
}

type MPPointTerminal struct {
	ID         string `json:"id"`
	Integrado  bool   `json:"integrado" doc:"Está no modo de ponto de venda (PDV) e recebe cobranças"`
	Modo       string `json:"modo"`
	Referencia string `json:"caixa" doc:"Identificador do ponto de venda no Mercado Pago"`
}

type MPPointModoInput struct {
	TerminalID string `json:"terminal_id" maxLength:"100"`
}

// exigirPessoa recusa chave de API, agente e rotina: quem manda cobrança para a maquininha é uma pessoa, com um clique.
func exigirPessoa(ctx context.Context) error {
	p := authctx.Atual(ctx)
	if p.Tipo != "usuario" || p.Canal == "mcp" {
		return apperr.Forbidden("A cobrança na maquininha só pode ser enviada por uma pessoa, na tela.")
	}
	return nil
}

func pointLigado(c integracoes.ConexaoInfo) bool { v, _ := c.Config["point_ativo"].(bool); return v }

// mpPointConexao é a conexão ativa com a maquininha ligada.
func (s *Service) mpPointConexao(ctx context.Context) (integracoes.ConexaoInfo, error) {
	if err := s.mpPronto(); err != nil {
		return integracoes.ConexaoInfo{}, err
	}
	c, err := s.mpConexao(ctx)
	if errors.Is(err, integracoes.ErrReconectar) {
		return c, apperr.Conflict("A autorização do Mercado Pago venceu: reconecte em Configurações › Integrações › Mercado Pago.")
	}
	if err != nil {
		return c, err
	}
	if !pointLigado(c) {
		return c, apperr.Conflict("A maquininha Point está desligada. Ligue em Configurações › Integrações › Mercado Pago.")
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
		out = append(out, MPPointTerminal{ID: t.ID, Integrado: t.Modo == mercadopago.ModoIntegrado, Modo: t.Modo, Referencia: t.PDV})
	}
	return out, tok, nil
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
	return out, err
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
	if !slices.ContainsFunc(ts, func(t MPPointTerminal) bool { return t.ID == in.TerminalID }) {
		return nil, apperr.Invalid(map[string]string{"terminal_id": "Maquininha não encontrada nesta conta."})
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	if err := s.mp.Conector.AtivarModoIntegrado(cx, tok, in.TerminalID); err != nil {
		return nil, s.erroMP(ctx, con, err)
	}
	out, _, err := s.terminaisMP(ctx, con)
	return out, err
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
}

const linhaPointCols = `id, loja_id, conexao_id, lancamento_id, chave, terminal_id, situacao, order_id, pagamento_id, valor, descricao, metodo, parcelas, transacao_id, paga_em, liberado_em, created_at`

func lerLinhaPoint(ctx context.Context, tx pgx.Tx, cond string, args ...any) (linhaPoint, error) {
	var l linhaPoint
	// x:ok sql: cond é constante escrita neste arquivo
	err := tx.QueryRow(ctx, `SELECT `+linhaPointCols+` FROM mp_point_cobrancas WHERE `+cond, args...).Scan(&l.ID, &l.Loja, &l.Conexao, &l.Lanc, &l.Chave, &l.Terminal,
		&l.Situacao, &l.Ordem, &l.PagamentoID, &l.Valor, &l.Descricao, &l.Metodo, &l.Parcelas, &l.Transacao, &l.PagaEm, &l.Liberado, &l.Criada)
	return l, err
}

// CobrarNaPoint manda o saldo da conta para a maquininha. Repetir com a mesma chave (ou enquanto a resposta não chegou) reenvia a
// mesma ordem, com a mesma chave de idempotência no Mercado Pago. Exige integracoes.mercadopago.cobrar, financeiro.receber.ver e
// uma pessoa (nunca chave de API, agente ou rotina).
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
	i := slices.IndexFunc(ts, func(t MPPointTerminal) bool { return t.ID == in.TerminalID })
	var l linhaPoint
	var replay bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// a mesma trava do link de pagamento: os dois cobram o mesmo saldo
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mp_link:' || $1::text, 0))`, in.LancamentoID); err != nil {
			return err
		}
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'expirada', mensagem = 'Sem resposta do Mercado Pago a tempo.', updated_at = now()
			WHERE lancamento_id = $1 AND situacao = 'criando' AND created_at < now() - make_interval(secs => $2)`, in.LancamentoID, mpPointOrfa.Seconds()); err != nil {
			return err
		}
		l, err = lerLinhaPoint(ctx, tx, `chave = $1`, in.Chave)
		switch {
		case err == nil:
			if l.Lanc != in.LancamentoID {
				return apperr.Invalid(map[string]string{"chave": "Este identificador já foi usado em outra conta."})
			}
			replay = l.Situacao != "criando"
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		l, err = lerLinhaPoint(ctx, tx, `lancamento_id = $1 AND situacao IN ('criando', 'aberta', 'paga', 'conferencia') ORDER BY created_at DESC LIMIT 1`, in.LancamentoID)
		switch {
		case err == nil && l.Situacao == "criando":
			return nil // resposta perdida numa tentativa anterior: reenvia a mesma ordem
		case err == nil:
			return apperr.Conflict(map[string]string{
				"aberta":      "Já há uma cobrança desta conta na maquininha. Conclua ou cancele antes de enviar outra.",
				"paga":        "Esta conta já foi paga na maquininha: a baixa sai na conciliação de cartões.",
				"conferencia": "Há um pagamento na maquininha que pede conferência: resolva antes de cobrar de novo.",
			}[l.Situacao])
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		switch {
		case x.CanceladoEm != nil:
			return apperr.Conflict("Este lançamento está cancelado.")
		case x.saldo().Sign() <= 0:
			return apperr.Conflict("Este lançamento já está quitado: não há saldo para cobrar.")
		}
		if i < 0 {
			return apperr.Invalid(map[string]string{"terminal_id": "Maquininha não encontrada nesta conta."})
		}
		if !ts[i].Integrado {
			return apperr.Invalid(map[string]string{"terminal_id": "Esta maquininha não está no modo integrado (PDV)."})
		}
		var outra bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mp_cobrancas WHERE lancamento_id = $1 AND situacao IN ('criando', 'ativa') AND expira_em > now())`, in.LancamentoID).Scan(&outra); err != nil {
			return err
		}
		if outra {
			return apperr.Conflict("Esta conta tem um link de pagamento ativo. Cancele o link antes de cobrar na maquininha.")
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cartao_parcelas WHERE lancamento_id = $1)`, in.LancamentoID).Scan(&outra); err != nil {
			return err
		}
		if outra {
			return apperr.Conflict("Esta conta já está ligada a uma venda no cartão na conciliação.")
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
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, id, x.LojaID, con.ID, in.LancamentoID, in.Chave, in.TerminalID, x.saldo(), desc, criador); err != nil {
			return err
		}
		l, err = lerLinhaPoint(ctx, tx, `id = $1`, id)
		return err
	})
	if err != nil {
		return zero, err
	}
	if !replay {
		if l.Conexao != con.ID {
			return zero, apperr.Conflict("A cobrança pendente é de outra conexão do Mercado Pago.")
		}
		if err := s.enviarPoint(ctx, con, tok, l); err != nil {
			return zero, err
		}
	}
	var out MPPointCobranca
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		out, e = obterMPPoint(ctx, tx, l.ID)
		return e
	})
	return out, err
}

// enviarPoint chama o Mercado Pago. Recusa clara (4xx) encerra a cobrança; sem resposta (rede, 5xx, limite) ela fica «criando» e o
// reenvio usa a mesma chave: não cobra duas vezes.
func (s *Service) enviarPoint(ctx context.Context, con integracoes.ConexaoInfo, tok string, l linhaPoint) error {
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	o, err := s.mp.Conector.CriarOrdem(cx, tok, mercadopago.NovaOrdem{Referencia: l.ID.String(), Terminal: l.Terminal, Valor: l.Valor, Descricao: l.Descricao, Chave: l.ID.String()})
	if err != nil {
		var e *mercadopago.ErroAPI
		if errors.As(err, &e) && e.Status >= 400 && e.Status < 500 && e.Status != 429 && e.Status != 408 {
			msg := strings.TrimRight(texto.Capitalizar(e.Msg), ".") + "."
			if e.Status == 409 {
				msg = "A maquininha já tem uma cobrança esperando. Conclua ou cancele no aparelho e tente de novo."
			}
			if x := s.db.Tx(ctx, func(tx pgx.Tx) error {
				_, x := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'falhou', mensagem = $2, updated_at = now() WHERE id = $1 AND situacao = 'criando'`, l.ID, msg)
				return x
			}); x != nil {
				return x
			}
			if e.Credencial() {
				return s.erroMP(ctx, con, err)
			}
			return apperr.Conflict(msg)
		}
		return apperr.Conflict("Não deu para confirmar se a cobrança chegou à maquininha. Envie de novo: o Mercado Pago não cobra duas vezes.")
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET order_id = $2, situacao = CASE WHEN situacao = 'criando' THEN 'aberta' ELSE situacao END, mensagem = '', updated_at = now()
			WHERE id = $1`, l.ID, o.ID); err != nil {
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

// aplicarOrdemPoint aplica o que o Mercado Pago disse da ordem. «paga» só com referência, ordem, valor, terminal e saldo conferidos.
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
		// mesma ordem de travas de quem cria a cobrança
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mp_link:' || $1::text, 0))`, lanc); err != nil {
			return err
		}
		l, err := lerLinhaPoint(ctx, tx, `id = $1 FOR UPDATE`, ref)
		if err != nil {
			return err
		}
		marcar := func(sit, msg string) error {
			out = sit
			_, e := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = $2, mensagem = $3, order_id = $4, updated_at = now() WHERE id = $1`, l.ID, sit, msg, o.ID)
			return e
		}
		if l.Ordem != "" && l.Ordem != o.ID {
			out = "ignorado"
			return nil
		}
		switch o.Status {
		case "processed":
			switch l.Situacao {
			case "paga":
				out = "paga"
				return nil
			case "estornada", "conferencia":
				out = "ignorado"
				return nil
			}
			o.Valor = o.Valor.Round(2)
			conferir := func(msg string) error {
				if _, e := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET pagamento_id = $2 WHERE id = $1`, l.ID, o.PagamentoID); e != nil {
					return e
				}
				return marcar("conferencia", msg+" Nada foi baixado: confira no Mercado Pago e baixe à mão, se for o caso.")
			}
			if o.Tipo != "point" || o.PagID == "" || !o.Valor.Equal(l.Valor) || !o.Pago.IsZero() && !o.Pago.Equal(l.Valor) || o.Terminal != "" && o.Terminal != l.Terminal {
				return conferir("O pagamento aprovado (" + br.Reais(o.Valor) + ") não bate com a cobrança enviada (" + br.Reais(l.Valor) + ").")
			}
			x, err := carregar(ctx, tx, Receber, l.Lanc, true)
			if err != nil {
				return err
			}
			var ocupada bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cartao_parcelas WHERE lancamento_id = $1)
				OR EXISTS (SELECT 1 FROM mp_point_cobrancas WHERE lancamento_id = $1 AND id <> $2 AND situacao = ANY($3))`, l.Lanc, l.ID, mpPointVivas).Scan(&ocupada); err != nil {
				return err
			}
			if x.CanceladoEm != nil || !x.saldo().Equal(l.Valor) || ocupada {
				return conferir("A conta a receber mudou depois do envio (saldo, cancelamento ou outra cobrança).")
			}
			l.Ordem, l.PagamentoID, l.Metodo, l.Parcelas = o.ID, o.PagamentoID, metodoPoint(o.Meio), max(o.Parcelas, 1)
			agora := time.Now()
			l.PagaEm = &agora
			if err := marcar("paga", ""); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET pagamento_id = $2, metodo = $3, parcelas = $4, paga_em = $5 WHERE id = $1`, l.ID, l.PagamentoID, l.Metodo, l.Parcelas, agora); err != nil {
				return err
			}
			if err := s.registrarVendaPoint(ctx, tx, con, l, o.PagID, nil); err != nil {
				return err
			}
			return audit.Log(ctx, tx, "lancamento", l.Lanc, "mp_point_paga", map[string]any{"cobranca_id": l.ID, "valor": num.S2(l.Valor)})
		case "refunded":
			if l.Situacao == "estornada" {
				out = "ignorado"
				return nil
			}
			return s.estornarPoint(ctx, tx, l, o, marcar)
		}
		if l.Situacao == "paga" || l.Situacao == "estornada" || l.Situacao == "conferencia" {
			out = "ignorado" // um estado anterior que chegou atrasado não desfaz o que já valeu
			return nil
		}
		switch o.Status {
		case "canceled":
			return marcar("cancelada", "Cancelada.")
		case "expired":
			return marcar("expirada", "A cobrança venceu sem pagamento.")
		case "failed":
			return marcar("falhou", "O pagamento não foi aprovado na maquininha.")
		case "action_required":
			if !slices.Contains([]string{"criando", "aberta"}, l.Situacao) {
				return nil
			}
			return marcar("aberta", "A maquininha pede confirmação: confira no aparelho.")
		case "created", "at_terminal":
			if !slices.Contains([]string{"criando", "aberta"}, l.Situacao) {
				return nil
			}
			msg := ""
			if o.PagDetalhe == "cancellation_requested" {
				msg = "Cancelamento pedido: aguardando a maquininha confirmar."
			}
			return marcar("aberta", msg)
		}
		out = "ignorado"
		return nil
	})
	return out, err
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
	if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET lancamento_id = $2, casamento = 'manual', casado_em = now(), updated_at = now() WHERE transacao_id = $1 AND lancamento_id IS NULL`, id, l.Lanc); err != nil {
		return err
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
	_, err = conferirTaxasCartao(ctx, tx, l.Loja, cfg, []uuid.UUID{id})
	return err
}

// estornarPoint trata a devolução: sem baixa, a venda é cancelada na conciliação e a conta volta a poder ser cobrada; com baixa,
// vai para conferência (nada é estornado sozinho).
func (s *Service) estornarPoint(ctx context.Context, tx pgx.Tx, l linhaPoint, o mercadopago.Ordem, marcar func(sit, msg string) error) error {
	if l.Transacao == nil {
		return marcar("estornada", "O pagamento foi devolvido no Mercado Pago.")
	}
	var baixada bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cartao_parcelas WHERE transacao_id = $1 AND baixa_id IS NOT NULL)`, *l.Transacao).Scan(&baixada); err != nil {
		return err
	}
	if baixada {
		return marcar("conferencia", "O pagamento foi devolvido no Mercado Pago depois de baixado. A baixa continua: confira e estorne, se for o caso.")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cartao_eventos (transacao_id, tipo, chave, valor, data, motivo) VALUES ($1, $2, 'point-estorno', $3, $4, 'Devolvido no Mercado Pago')
		ON CONFLICT (tenant_id, transacao_id, tipo, chave) DO NOTHING`, *l.Transacao, adquirentes.EvCancelamento, l.Valor, br.HojeData()); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE cartao_transacoes SET valor_cancelado = valor_bruto, updated_at = now() WHERE id = $1`, *l.Transacao); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM cartao_pagamentos WHERE adquirente = $1 AND extrato_linha_id IS NULL AND chave IN
		(SELECT pagamento_chave FROM cartao_parcelas WHERE transacao_id = $2 AND pagamento_chave <> '')`, mercadopoint.ID, *l.Transacao); err != nil {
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
	return marcar("estornada", "O pagamento foi devolvido no Mercado Pago.")
}

// liberarPoint completa a venda com a taxa e a data de liberação do pagamento. Melhor esforço: a rotina tenta de novo.
func (s *Service) liberarPoint(ctx context.Context, con integracoes.ConexaoInfo, tok string, id uuid.UUID) error {
	var l linhaPoint
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		l, e = lerLinhaPoint(ctx, tx, `id = $1`, id)
		return e
	}); err != nil {
		return err
	}
	if l.Situacao != "paga" || l.Liberado != nil || l.PagamentoID == "" || l.Transacao == nil {
		return nil
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	pg, err := s.mp.Conector.ObterPagamento(cx, tok, l.PagamentoID)
	if err != nil {
		return s.erroMP(ctx, con, err)
	}
	if !pg.Valor.Equal(l.Valor) {
		return nil // o pagamento consultado não é o desta cobrança: não preenche taxa
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := lerLinhaPoint(ctx, tx, `id = $1 FOR UPDATE`, id)
		if err != nil || l.Situacao != "paga" || l.Liberado != nil {
			return err
		}
		var chave string
		if err := tx.QueryRow(ctx, `SELECT chave FROM cartao_transacoes WHERE id = $1`, *l.Transacao).Scan(&chave); err != nil {
			return err
		}
		return s.registrarVendaPoint(ctx, tx, con, l, chave, &pg)
	})
}

// sincronizarPoint consulta a ordem (a única fonte), aplica e completa a venda.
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
			return "nao_encontrado", nil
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
			s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "aviso", "Taxa e liberação ainda não vieram do Mercado Pago: "+mensagemDe(e), o.Referencia)
		}
	}
	return r, nil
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
	if l.Ordem != "" {
		if _, err := s.sincronizarPoint(ctx, con, l.ID, l.Ordem); err != nil {
			return MPPointCobranca{}, err
		}
	}
	return s.devolverPoint(ctx, id)
}

// CancelarCobrancaPoint cancela a cobrança na maquininha (ou descarta uma em conferência, sem mexer em dinheiro). Exige
// integracoes.mercadopago.cobrar e uma pessoa.
func (s *Service) CancelarCobrancaPoint(ctx context.Context, id uuid.UUID) (MPPointCobranca, error) {
	l, con, err := s.cobrancaPointDe(ctx, id)
	if err != nil {
		return MPPointCobranca{}, err
	}
	if err := exigirPessoa(ctx); err != nil {
		return MPPointCobranca{}, err
	}
	switch l.Situacao {
	case "conferencia":
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'cancelada', updated_at = now() WHERE id = $1 AND situacao = 'conferencia'`, id); err != nil {
				return err
			}
			return audit.Log(ctx, tx, "lancamento", l.Lanc, "mp_point_cancelada", map[string]any{"cobranca_id": id, "conferida": true})
		}); err != nil {
			return MPPointCobranca{}, err
		}
		return s.devolverPoint(ctx, id)
	case "criando":
		return MPPointCobranca{}, apperr.Conflict("A cobrança ainda não foi confirmada: envie de novo antes de cancelar.")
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
		if !errors.As(err, &e) || e.Status != 409 {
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
// serve para achar a empresa, e a ordem é consultada no Mercado Pago antes de qualquer mudança.
func (s *Service) ReceberAvisoPoint(ctx context.Context, av MPAviso) error {
	if s.mp == nil {
		return apperr.NotFound("Aviso")
	}
	var corpo struct {
		Tipo string `json:"type"`
		Data struct {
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
	if con.Estado == "desconectada" {
		return nil
	}
	r, err := s.sincronizarPoint(ctx, con, uuid.Nil, av.DataID)
	if err != nil {
		if _, ok := apperr.As(err); ok {
			s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "falhou", mensagemDe(err), av.DataID)
			return nil
		}
		return err
	}
	switch r {
	case "paga":
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "ok", "Pagamento na maquininha confirmado", av.DataID)
	case "conferencia":
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "point", "aviso", "Pagamento na maquininha que pede conferência: nada foi baixado", av.DataID)
	}
	return nil
}

// rodarPoint é a reserva para o aviso que não chegou (e a liberação do dinheiro, que não tem aviso).
func (s *Service) rodarPoint(ctx context.Context) error {
	type par struct {
		ID, Conexao uuid.UUID
		Ordem       string
	}
	var ls []par
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'expirada', mensagem = 'Sem resposta do Mercado Pago a tempo.', updated_at = now()
			WHERE situacao = 'criando' AND created_at < now() - make_interval(secs => $1)`, mpPointOrfa.Seconds()); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, conexao_id, order_id FROM mp_point_cobrancas WHERE order_id <> '' AND (situacao = 'aberta' OR situacao = 'paga' AND liberado_em IS NULL)
			ORDER BY updated_at LIMIT $1`, mpLoteRodada)
		if err != nil {
			return err
		}
		ls, err = pgx.CollectRows(rows, pgx.RowToStructByPos[par])
		return err
	}); err != nil {
		return err
	}
	var primeiro error
	for _, x := range ls {
		con, err := s.mp.Integracoes.Conexao(ctx, x.Conexao)
		if err == nil && con.Estado == "conectada" {
			_, err = s.sincronizarPoint(ctx, con, x.ID, x.Ordem)
			if err == nil {
				_, err = s.tocarPoint(ctx, x.ID)
			}
		}
		if err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

// tocarPoint põe a cobrança no fim da fila da rotina.
func (s *Service) tocarPoint(ctx context.Context, id uuid.UUID) (bool, error) {
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET updated_at = now() WHERE id = $1`, id)
		return e
	})
	return err == nil, err
}
