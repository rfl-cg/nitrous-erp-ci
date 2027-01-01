package financeiro

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro/ofx"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/mercadopago"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// Mercado Pago (MP-01): link de pagamento (Checkout Pro) nas contas a receber, baixa pelo aviso e repasses na conciliação.
//
// Regras (as mesmas da F-20 do Inter): o aviso só diz QUAL pagamento olhar; quem confirma é o Mercado Pago, consultado de novo com
// a credencial da empresa antes de qualquer baixa. Valor diferente, reembolso, estorno ou conta já quitada: nada é baixado e a
// cobrança vai para «conferência», com o motivo. Cada pagamento do Mercado Pago baixa uma vez só (mp_pagamentos). O Nitrous nunca
// recebe dado de cartão: o cliente paga na página hospedada do Mercado Pago.

const (
	PermMPCobrar   = "integracoes.mercadopago.cobrar"
	PermMPRepasses = "integracoes.mercadopago.repasses"

	mpExpiraPadrao = 7 * 24 // horas
	mpExpiraMax    = 30 * 24
	mpLoteRodada   = 40
)

// ConfigMP liga o Mercado Pago ao Financeiro. Producao desliga o que só existe em teste.
type ConfigMP struct {
	Integracoes *integracoes.Service
	Conector    *mercadopago.Conector
	Producao    bool
	Simulado    bool // servidor falso (dev, CI): o aviso vai a endereço http mesmo assim
}

type mpIntegracao struct{ ConfigMP }

// ComMercadoPago liga o Mercado Pago (nil = a função fica desligada e as rotas respondem 409).
func (s *Service) ComMercadoPago(c ConfigMP) *Service {
	if c.Integracoes == nil || c.Conector == nil {
		return s
	}
	if c.Producao {
		c.Simulado = false
	}
	s.mp = &mpIntegracao{c}
	c.Integracoes.AoDesconectar(mercadopago.Provedor, desconectarPoint)
	c.Integracoes.AntesDeTrocarSemConta(mercadopago.Provedor, trocarChavesSemContaPoint)
	return s
}

func (s *Service) mpPronto() error {
	if s.mp == nil {
		return apperr.Conflict("O Mercado Pago não está disponível neste ambiente.")
	}
	return nil
}

func sistemaMP(tenant uuid.UUID, canal string) authctx.Principal {
	return authctx.Principal{TenantID: tenant, Nome: "Mercado Pago (integração)", Tipo: "sistema", Canal: canal, TodasLojas: true}
}

// ---------- Tipos ----------

type MPLink struct {
	ID               uuid.UUID  `json:"id"`
	LancamentoID     uuid.UUID  `json:"lancamento_id"`
	Valor            string     `json:"valor"`
	Situacao         string     `json:"situacao" enum:"ativa,paga,conferencia,expirada,cancelada"`
	Link             string     `json:"link" doc:"Página de pagamento hospedada pelo Mercado Pago (Pix e cartão); o Nitrous não recebe dado de cartão"`
	ExpiraEm         time.Time  `json:"expira_em"`
	PagoEm           string     `json:"pago_em"`
	ValorPago        string     `json:"valor_pago"`
	ValorReembolsado string     `json:"valor_reembolsado"`
	Taxa             string     `json:"taxa" doc:"Taxa cobrada pelo Mercado Pago neste pagamento (informativa)"`
	BaixaID          *uuid.UUID `json:"baixa_id"`
	Mensagem         string     `json:"mensagem" doc:"Por que ficou em conferência (valor diferente, reembolso, conta já quitada…)"`
	Ambiente         string     `json:"ambiente" enum:"producao,sandbox"`
	SemBaixa         bool       `json:"sem_baixa" doc:"Há dinheiro recebido por este link ainda sem baixa: a conta não pode ser excluída nem recriada até baixar, devolver ou marcar como resolvido"`
	// os pagamentos que esperam alguém: é a lista que «Já resolvi» recebe de volta
	Recebidos       []MPRecebido `json:"recebidos" nullable:"false" doc:"Pagamentos deste link ainda sem baixa, com o valor recebido (já sem os reembolsos)"`
	ResolvidoMotivo string       `json:"resolvido_motivo" doc:"O que a pessoa informou ao marcar o pagamento como já resolvido"`
}

// MPRecebido é um pagamento recebido por link e ainda sem baixa.
type MPRecebido struct {
	PagamentoID string `json:"pagamento_id"`
	Valor       string `json:"valor"`
}

type MPLinkInput struct {
	LancamentoID uuid.UUID `json:"lancamento_id" doc:"Conta a receber em aberto: o link é gerado com o saldo dela"`
	ExpiraHoras  int       `json:"expira_horas,omitempty" required:"false" minimum:"1" maximum:"720" doc:"Validade do link. Padrão: 7 dias"`
	// só quando o link é novo: devolver o que já está ativo não cria cobrança
	ConfirmarBoletoPix bool `json:"confirmar_boleto_pix_em_aberto,omitempty" required:"false" doc:"Criar o link mesmo com boleto ou Pix do banco em aberto para a conta (nada é cancelado). Apenas por uma pessoa, na tela"`
}

const mpCols = `c.id, c.lancamento_id, c.valor, c.situacao, c.init_point, c.expira_em, c.pago_em, c.valor_pago, c.valor_reembolsado, c.taxa, c.baixa_id, c.mensagem, k.ambiente,
	coalesce((SELECT json_agg(json_build_object('pagamento_id', p.pagamento_id, 'valor', (p.valor - p.reembolsado)::text) ORDER BY p.pagamento_id)
		FROM mp_pagamentos p WHERE p.cobranca_id = c.id AND ` + mpDinheiroSemBaixa + `), '[]'),
	coalesce((SELECT resolvido_motivo FROM mp_pagamentos WHERE cobranca_id = c.id AND resolvido_em IS NOT NULL ORDER BY resolvido_em DESC LIMIT 1), '')`

func lerMPLink(r pgx.CollectableRow) (MPLink, error) {
	var l MPLink
	var valor, reemb decimal.Decimal
	var pago, taxa *decimal.Decimal
	var dia *time.Time
	err := r.Scan(&l.ID, &l.LancamentoID, &valor, &l.Situacao, &l.Link, &l.ExpiraEm, &dia, &pago, &reemb, &taxa, &l.BaixaID, &l.Mensagem, &l.Ambiente, &l.Recebidos, &l.ResolvidoMotivo)
	l.SemBaixa = len(l.Recebidos) > 0
	l.Valor, l.PagoEm, l.ValorReembolsado = num.S2(valor), num.DStr(dia), num.S2(reemb)
	if pago != nil {
		l.ValorPago = num.S2(*pago)
	}
	if taxa != nil {
		l.Taxa = num.S2(*taxa)
	}
	return l, err
}

func (s *Service) obterMPLink(ctx context.Context, tx pgx.Tx, id uuid.UUID) (MPLink, error) {
	rows, err := tx.Query(ctx, `SELECT `+mpCols+` FROM mp_cobrancas c JOIN integracoes_conexoes k ON k.id = c.conexao_id WHERE c.id = $1`, id)
	if err != nil {
		return MPLink{}, err
	}
	l, err := pgx.CollectExactlyOneRow(rows, lerMPLink)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, apperr.NotFound("Link de pagamento")
	}
	return l, err
}

// ---------- Conexão e configuração ----------

type MPEstado struct {
	Conectado        bool       `json:"conectado" doc:"Há uma conexão do Mercado Pago ativa nesta empresa"`
	ConexaoID        *uuid.UUID `json:"conexao_id,omitempty"`
	Apelido          string     `json:"apelido,omitempty"`
	Estado           string     `json:"estado,omitempty" enum:"conectada,reconectar,erro"`
	Ambiente         string     `json:"ambiente,omitempty" enum:"producao,sandbox"`
	ContaBancariaID  *uuid.UUID `json:"conta_bancaria_id,omitempty" doc:"Conta bancária que representa a conta Mercado Pago: recebe as baixas e o extrato de repasses"`
	ContaBancariaNom string     `json:"conta_bancaria_nome,omitempty"`
	AvisoPronto      bool       `json:"aviso_pronto" doc:"O endereço de avisos é público em https: o Mercado Pago consegue avisar os pagamentos"`
	UltimoRepasse    *time.Time `json:"ultimo_repasse,omitempty"`
	Simulado         bool       `json:"simulado" doc:"Ambiente de teste: o Mercado Pago é simulado"`
	PointAtivo       bool       `json:"point_ativo" doc:"A maquininha Point está ativada (desativada por padrão)"`
}

func (s *Service) mpConexao(ctx context.Context) (integracoes.ConexaoInfo, error) {
	cs, err := s.mp.Integracoes.ConexoesAtivas(ctx, mercadopago.Provedor)
	if err != nil {
		return integracoes.ConexaoInfo{}, err
	}
	for _, c := range cs {
		if c.Estado == "conectada" {
			return c, nil
		}
	}
	for _, c := range cs {
		if c.Estado == "reconectar" {
			return c, integracoes.ErrReconectar
		}
	}
	return integracoes.ConexaoInfo{}, apperr.Conflict("O Mercado Pago não está conectado. Conecte em Configurações › Integrações › Mercado Pago.")
}

// errMPReconectar é a recusa única de autorização vencida.
func errMPReconectar() error {
	return apperr.Conflict("A autorização do Mercado Pago venceu: reconecte em Configurações › Integrações › Mercado Pago.")
}

// mpConexaoAtiva é a conexão para operar agora: a que pede reconexão é recusada com a orientação.
func (s *Service) mpConexaoAtiva(ctx context.Context) (integracoes.ConexaoInfo, error) {
	c, err := s.mpConexao(ctx)
	if errors.Is(err, integracoes.ErrReconectar) {
		return c, errMPReconectar()
	}
	return c, err
}

func (s *Service) mpToken(ctx context.Context, c integracoes.ConexaoInfo) (string, error) {
	t, err := s.mp.Integracoes.Token(ctx, c.ID)
	if errors.Is(err, integracoes.ErrReconectar) {
		return "", errMPReconectar()
	}
	if err != nil {
		return "", err
	}
	tok := t.Credenciais["access_token"]
	if tok == "" {
		return "", apperr.Conflict("O Mercado Pago está sem credencial: reconecte em Configurações › Integrações › Mercado Pago.")
	}
	return tok, nil
}

func cfgStr(c map[string]any, k string) string {
	v, _ := c[k].(string)
	return v
}

func cfgRotacao(c map[string]any) int {
	if f, ok := c["rotacao"].(float64); ok && f >= 1 {
		return int(f)
	}
	return 1
}

// EstadoMP diz como está a conexão do Mercado Pago e a conta dos repasses. Exige integracoes.ver.
func (s *Service) EstadoMP(ctx context.Context) (MPEstado, error) {
	if err := perms.Require(ctx, integracoes.PermVer); err != nil {
		return MPEstado{}, err
	}
	out := MPEstado{}
	if s.mp == nil {
		return out, nil
	}
	out.Simulado = s.mp.Simulado
	c, err := s.mpConexao(ctx)
	if err != nil && !errors.Is(err, integracoes.ErrReconectar) {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindConflict {
			return out, nil
		}
		return out, err
	}
	out.Conectado, out.ConexaoID, out.Apelido, out.Estado, out.Ambiente = true, &c.ID, c.Apelido, c.Estado, c.Ambiente
	out.UltimoRepasse, out.PointAtivo = c.UltimaSync, pointLigado(c)
	out.AvisoPronto = s.mpAvisoURL(uuid.Nil, c.ID, 1) != ""
	if id, e := uuid.Parse(cfgStr(c.Config, "conta_bancaria_id")); e == nil {
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			var nome string
			if e := tx.QueryRow(ctx, `SELECT nome FROM contas_bancarias WHERE id = $1`, id).Scan(&nome); e != nil {
				if errors.Is(e, pgx.ErrNoRows) {
					return nil
				}
				return e
			}
			out.ContaBancariaID, out.ContaBancariaNom = &id, nome
			return nil
		})
	}
	return out, err
}

type MPConfigInput struct {
	ContaBancariaID *uuid.UUID `json:"conta_bancaria_id,omitempty" required:"false" nullable:"true" doc:"Conta bancária que representa a conta Mercado Pago (vazio: não importar repasses)"`
}

// SalvarConfigMP escolhe a conta bancária dos repasses. Exige integracoes.mercadopago.repasses.
func (s *Service) SalvarConfigMP(ctx context.Context, in MPConfigInput) (MPEstado, error) {
	if err := perms.Require(ctx, PermMPRepasses); err != nil {
		return MPEstado{}, err
	}
	if err := s.mpPronto(); err != nil {
		return MPEstado{}, err
	}
	c, err := s.mpConexao(ctx)
	if err != nil && !errors.Is(err, integracoes.ErrReconectar) {
		return MPEstado{}, err
	}
	var valor any
	if in.ContaBancariaID != nil {
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			ct, e := obterConta(ctx, tx, *in.ContaBancariaID)
			if e != nil {
				return apperr.Invalid(map[string]string{"conta_bancaria_id": "Conta bancária não encontrada."})
			}
			if !ct.Ativo {
				return apperr.Invalid(map[string]string{"conta_bancaria_id": "Esta conta bancária está inativa."})
			}
			return nil
		}); err != nil {
			return MPEstado{}, err
		}
		valor = in.ContaBancariaID.String()
	}
	if err := s.mp.Integracoes.SalvarConfig(ctx, c.ID, map[string]any{"conta_bancaria_id": valor}); err != nil {
		return MPEstado{}, err
	}
	_ = s.db.TxRegistrando(ctx, "mercadopago.registrar_config", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "integracao_conexao", c.ID, "config_alterada", map[string]any{"conta_bancaria_id": valor})
	})
	return s.EstadoMP(ctx)
}

// mpAvisoURL é o endereço que o Mercado Pago chama para avisar pagamentos de uma conexão; vazio quando não serve (sem https).
func (s *Service) mpAvisoURL(tenant, conexao uuid.UUID, rotacao int) string {
	base := s.mp.Integracoes.URLPublica()
	//url:ok URLPublica é configuração do servidor (não vem de fora); no modo simulado aceita http local
	if !rede.EhHTTPS(base) && !(s.mp.Simulado && strings.HasPrefix(base, "http")) {
		return ""
	}
	if tenant == uuid.Nil { // só para saber se há endereço utilizável
		return base
	}
	tok := s.mp.Integracoes.TokenAviso(mercadopago.Provedor, tenant, conexao, rotacao)
	if tok == "" {
		return ""
	}
	return base + "/v1/publico/integracoes/mp/" + tenant.String() + "/" + conexao.String() + "/" + tok
}

// ---------- Criar o link ----------

func ehNaoEncontrado(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind == apperr.KindNotFound
}

// travarCobrancaConta serializa tudo o que cobra o saldo de uma conta (link e maquininha). Sempre ANTES de travar a linha da conta:
// a mesma ordem nos dois caminhos evita o impasse.
func travarCobrancaConta(ctx context.Context, tx pgx.Tx, lancamento uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mp_link:' || $1::text, 0))`, lancamento)
	return err
}

// CriarLinkMP cria o link de pagamento do saldo de uma conta a receber (Checkout Pro). Pedir de novo, com o link ainda ativo e o
// mesmo saldo, devolve o mesmo link.
func (s *Service) CriarLinkMP(ctx context.Context, in MPLinkInput) (MPLink, error) {
	if err := perms.Require(ctx, PermMPCobrar); err != nil {
		return MPLink{}, err
	}
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return MPLink{}, err
	}
	if err := s.mpPronto(); err != nil {
		return MPLink{}, err
	}
	// a conta a receber primeiro: de outra empresa ou de loja sem acesso é «não encontrada», antes de qualquer conversa sobre a conexão
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, false)
		if err != nil {
			return err
		}
		return perms.RequireLoja(ctx, tx, x.LojaID)
	}); err != nil {
		return MPLink{}, err
	}
	con, err := s.mpConexaoAtiva(ctx)
	if err != nil {
		return MPLink{}, err
	}
	horas := in.ExpiraHoras
	if horas <= 0 {
		horas = mpExpiraPadrao
	}
	horas = min(horas, mpExpiraMax)
	var out MPLink
	var cobID uuid.UUID
	var valor decimal.Decimal
	var titulo string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarCobrancaConta(ctx, tx, in.LancamentoID); err != nil {
			return err
		}
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, true)
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, x.LojaID); err != nil {
			return err
		}
		switch {
		case x.CanceladoEm != nil:
			return apperr.Conflict("Este lançamento está cancelado.")
		case x.saldo().Sign() <= 0:
			return apperr.Conflict("Este lançamento já está quitado: não há saldo para cobrar.")
		}
		// um link só por vez: a trava da conta (acima) e a do aviso de «criando» valem para pedidos simultâneos
		var emCriacao bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mp_cobrancas WHERE lancamento_id = $1 AND conexao_id = $2 AND situacao = 'criando' AND created_at > now() - interval '2 minutes')`,
			in.LancamentoID, con.ID).Scan(&emCriacao); err != nil {
			return err
		}
		if emCriacao {
			return apperr.Conflict("Link sendo criado, aguarde um instante e tente novamente.")
		}
		if naMaquininha, err := cobrancaPoint(ctx, tx, in.LancamentoID); err != nil {
			return err
		} else if naMaquininha != "" {
			return apperr.Conflict("Esta conta está sendo cobrada (ou já foi paga, ou requer conferência) na maquininha: resolva a cobrança antes de gerar o link.")
		}
		var existente uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM mp_cobrancas WHERE lancamento_id = $1 AND conexao_id = $2 AND situacao = 'ativa' AND expira_em > now() + interval '5 minutes' AND valor = $3 AND init_point <> ''
			ORDER BY created_at DESC LIMIT 1`, in.LancamentoID, con.ID, x.saldo()).Scan(&existente)
		if err == nil {
			out, err = s.obterMPLink(ctx, tx, existente)
			cobID = uuid.Nil
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := conferirBoletoPix(ctx, tx, x.ID, in.ConfirmarBoletoPix); err != nil {
			return err
		}
		valor = x.saldo()
		titulo = fmt.Sprintf("Conta nº %d", x.Numero)
		if d := strings.TrimSpace(x.Descricao); d != "" {
			titulo += " - " + d
		}
		if r := []rune(titulo); len(r) > 120 {
			titulo = string(r[:120])
		}
		cobID = uuid.Must(uuid.NewV7())
		var criador *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			criador = &a
		}
		_, err = tx.Exec(ctx, `INSERT INTO mp_cobrancas (id, tenant_id, loja_id, conexao_id, lancamento_id, valor, descricao, situacao, expira_em, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, 'criando', now() + make_interval(hours => $7), $8)`, cobID, x.LojaID, con.ID, in.LancamentoID, valor, titulo, horas, criador)
		return err
	})
	if err != nil || cobID == uuid.Nil {
		return out, err
	}
	desfazer := func() {
		_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `DELETE FROM mp_cobrancas WHERE id = $1 AND situacao = 'criando'`, cobID)
			return e
		})
	}
	tok, err := s.mpToken(ctx, con)
	if err != nil {
		desfazer()
		return MPLink{}, err
	}
	p := authctx.Principal{}
	p = authctx.Atual(ctx)
	pref, err := s.mp.Conector.CriarPreferencia(ctx, tok, mercadopago.PreferenciaPedido{Titulo: titulo, Valor: valor, Referencia: cobID.String(),
		NotificationURL: s.mpAvisoURL(p.TenantID, con.ID, cfgRotacao(con.Config)), Expira: time.Now().Add(time.Duration(horas) * time.Hour), Chave: cobID.String()})
	if err != nil {
		desfazer()
		return MPLink{}, s.erroMP(ctx, con, err)
	}
	link := pref.InitPoint
	if con.Ambiente == "sandbox" && pref.SandboxInitPoint != "" {
		link = pref.SandboxInitPoint
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `UPDATE mp_cobrancas SET preference_id = $2, init_point = $3, situacao = 'ativa', updated_at = now() WHERE id = $1`, cobID, pref.ID, link); e != nil {
			return e
		}
		if e := audit.Log(ctx, tx, "lancamento", in.LancamentoID, "mp_link_gerado", map[string]any{"cobranca_id": cobID, "valor": num.S2(valor)}); e != nil {
			return e
		}
		var e error
		out, e = s.obterMPLink(ctx, tx, cobID)
		return e
	})
	if err != nil {
		return MPLink{}, err
	}
	s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "link_criado", "ok", "Link de pagamento criado para "+titulo+" ("+num.S2(valor)+")", cobID.String())
	return out, nil
}

// erroMP traduz o erro do Mercado Pago para a tela; credencial recusada marca a conexão para reconectar.
func (s *Service) erroMP(ctx context.Context, con integracoes.ConexaoInfo, err error) error {
	var e *mercadopago.ErroAPI
	if errors.As(err, &e) {
		if e.Credencial() {
			s.mp.Integracoes.MarcarErro(ctx, con.ID, "reconectar", "O Mercado Pago recusou a credencial: conecte a conta novamente.")
			return apperr.Conflict("O Mercado Pago recusou a credencial da conta: reconecte em Configurações › Integrações › Mercado Pago.")
		}
		return apperr.Conflict(strings.TrimRight(texto.Capitalizar(e.Msg), ".") + ".")
	}
	if _, ok := apperr.As(err); ok {
		return err
	}
	return apperr.Conflict(strings.TrimRight(texto.Capitalizar(err.Error()), ".") + ".")
}

// ListarLinksMP lista os links de uma conta a receber. Exige financeiro.receber.ver.
func (s *Service) ListarLinksMP(ctx context.Context, lancamentoID uuid.UUID) ([]MPLink, error) {
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return nil, err
	}
	out := []MPLink{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM lancamentos WHERE id = $1 AND deleted_at IS NULL`, lancamentoID).Scan(&loja); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Lançamento")
			}
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+mpCols+` FROM mp_cobrancas c JOIN integracoes_conexoes k ON k.id = c.conexao_id WHERE c.lancamento_id = $1 AND c.situacao <> 'criando' ORDER BY c.created_at DESC`, lancamentoID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, lerMPLink)
		return err
	})
	if out == nil {
		out = []MPLink{}
	}
	return out, err
}

// ObterLinkMP devolve um link (para o status do agente). Exige financeiro.receber.ver.
func (s *Service) ObterLinkMP(ctx context.Context, id uuid.UUID) (MPLink, error) {
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return MPLink{}, err
	}
	var out MPLink
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM mp_cobrancas WHERE id = $1 AND situacao <> 'criando'`, id).Scan(&loja); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Link de pagamento")
			}
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		var e error
		out, e = s.obterMPLink(ctx, tx, id)
		return e
	})
	return out, err
}

// ConsultarLinkMP pergunta ao Mercado Pago pelos pagamentos do link e baixa o recebimento quando confere. Exige poder baixar.
func (s *Service) ConsultarLinkMP(ctx context.Context, id uuid.UUID) (MPLink, error) {
	if err := exigir(ctx, Receber, "baixar"); err != nil {
		return MPLink{}, err
	}
	if err := s.mpPronto(); err != nil {
		return MPLink{}, err
	}
	if _, err := s.ObterLinkMP(ctx, id); err != nil {
		return MPLink{}, err
	}
	if _, err := s.sincronizarCobrancaMP(ctx, id); err != nil {
		return MPLink{}, err
	}
	return s.ObterLinkMP(ctx, id)
}

// CancelarLinkMP deixa de valer o link no Nitrous. Exige integracoes.mercadopago.cobrar. (O Mercado Pago não cancela a
// preferência: se alguém pagar depois, o pagamento vai para conferência em vez de baixar.)
func (s *Service) CancelarLinkMP(ctx context.Context, id uuid.UUID) (MPLink, error) {
	if err := perms.Require(ctx, PermMPCobrar); err != nil {
		return MPLink{}, err
	}
	var out MPLink
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja, lanc uuid.UUID
		var sit string
		if err := tx.QueryRow(ctx, `SELECT loja_id, lancamento_id, situacao FROM mp_cobrancas WHERE id = $1 AND situacao <> 'criando' FOR UPDATE`, id).Scan(&loja, &lanc, &sit); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Link de pagamento")
			}
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if sit != "ativa" {
			return apperr.Conflict("Só um link ativo pode ser cancelado.")
		}
		if _, err := tx.Exec(ctx, `UPDATE mp_cobrancas SET situacao = 'cancelada', updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lancamento", lanc, "mp_link_cancelado", map[string]any{"cobranca_id": id}); err != nil {
			return err
		}
		var e error
		out, e = s.obterMPLink(ctx, tx, id)
		return e
	})
	return out, err
}

// ---------- Aviso (webhook) ----------

// MPAviso é o que o Mercado Pago manda: cabeçalhos assinados, a consulta (data.id, type) e o corpo.
type MPAviso struct {
	Assinatura string
	RequestID  string
	DataID     string // query data.id (ou id, no formato antigo)
	Tipo       string // query type (ou topic)
	Corpo      []byte
}

// ReceberAvisoMP processa um aviso do Mercado Pago. O endereço (empresa, conexão e segredo) e a assinatura x-signature são a
// autenticação; o corpo nunca é confiado: o pagamento é consultado no Mercado Pago antes de qualquer baixa. Falha de
// autenticação responde «não encontrado» sem dizer o motivo; erro de infraestrutura devolve erro (o Mercado Pago repete o aviso).
func (s *Service) ReceberAvisoMP(ctx context.Context, tenant, conexaoID uuid.UUID, token string, av MPAviso) error {
	naoEncontrado := apperr.NotFound("Aviso")
	if s.mp == nil {
		return naoEncontrado
	}
	rot, ok := s.mp.Integracoes.ConferirAviso(mercadopago.Provedor, tenant, conexaoID, token)
	if !ok {
		return naoEncontrado
	}
	dataID, tipo := av.DataID, av.Tipo
	if dataID == "" || tipo == "" {
		var corpo struct {
			Tipo string `json:"type"`
			Data struct {
				ID any `json:"id"`
			} `json:"data"`
		}
		if jsonLer(av.Corpo, &corpo) {
			if tipo == "" {
				tipo = corpo.Tipo
			}
			if dataID == "" && corpo.Data.ID != nil {
				dataID = fmt.Sprint(corpo.Data.ID)
			}
		}
	}
	ctx = authctx.With(ctx, sistemaMP(tenant, "webhook"))
	con, err := s.mp.Integracoes.Conexao(ctx, conexaoID)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			return naoEncontrado
		}
		return err
	}
	if con.Provedor != mercadopago.Provedor || con.Estado == "desconectada" || cfgRotacao(con.Config) != rot {
		return naoEncontrado
	}
	if err := mercadopago.VerificarAssinatura(s.mp.Conector.WebhookSecret(), av.Assinatura, av.RequestID, dataID, time.Now(), 10*time.Minute); err != nil {
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "aviso", "aviso", "Aviso recusado: a assinatura (x-signature) não confere. Nenhuma baixa foi registrada.", "")
		return apperr.Unauthorized("Assinatura inválida.")
	}
	if tipo != "payment" || dataID == "" {
		return nil // outros tópicos (merchant_order, chargebacks…) não baixam nada; o pagamento chega pelo tópico payment
	}
	res, err := s.sincronizarPagamentoMP(ctx, con, dataID)
	if err != nil {
		if _, ok := apperr.As(err); ok { // recusa do Mercado Pago ou da regra: registra e não pede repetição
			s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "aviso", "falhou", mensagemDe(err), dataID)
			return nil
		}
		return err
	}
	switch res {
	case "baixado":
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "pagamento", "ok", "Pagamento confirmado no Mercado Pago e baixado na conta a receber", dataID)
	case "conferencia":
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "pagamento", "aviso", "Pagamento que requer conferência (valor diferente, reembolso ou conta já quitada): nenhuma baixa foi registrada", dataID)
	case "nao_encontrado":
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "aviso", "aviso", "Aviso de um pagamento que não pertence a nenhum link gerado pelo Nitrous", dataID)
	}
	return nil
}

func jsonLer(b []byte, v any) bool {
	if len(b) == 0 {
		return false
	}
	return jsonUnmarshal(b, v) == nil
}

// sincronizarPagamentoMP consulta o pagamento no Mercado Pago (a única fonte) e aplica na cobrança dele.
func (s *Service) sincronizarPagamentoMP(ctx context.Context, con integracoes.ConexaoInfo, pagID string) (string, error) {
	tok, err := s.mpToken(ctx, con)
	if err != nil {
		return "", err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	pg, err := s.mp.Conector.ObterPagamento(cx, tok, pagID)
	if err != nil {
		var e *mercadopago.ErroAPI
		if errors.As(err, &e) && e.NaoEncontrado() {
			return "nao_encontrado", nil
		}
		return "", s.erroMP(ctx, con, err)
	}
	return s.aplicarPagamentoMP(ctx, con, pg)
}

// sincronizarCobrancaMP busca no Mercado Pago os pagamentos da cobrança (pelo external_reference) e aplica cada um.
func (s *Service) sincronizarCobrancaMP(ctx context.Context, id uuid.UUID) (string, error) {
	var con integracoes.ConexaoInfo
	var conID uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT conexao_id FROM mp_cobrancas WHERE id = $1 AND situacao <> 'criando'`, id).Scan(&conID)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", apperr.NotFound("Link de pagamento")
		}
		return "", err
	}
	if con, err = s.mp.Integracoes.Conexao(ctx, conID); err != nil {
		return "", err
	}
	tok, err := s.mpToken(ctx, con)
	if err != nil {
		return "", err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	pags, err := s.mp.Conector.BuscarPagamentos(cx, tok, id.String())
	if err != nil {
		return "", s.erroMP(ctx, con, err)
	}
	resultado := ""
	for _, pg := range pags {
		r, err := s.aplicarPagamentoMP(ctx, con, pg)
		if err != nil {
			return resultado, err
		}
		if r == "baixado" || (r == "conferencia" && resultado != "baixado") {
			resultado = r
		}
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE mp_cobrancas SET consultado_em = now() WHERE id = $1`, id)
		return e
	})
	return resultado, nil
}

// aplicarPagamentoMP aplica o que o Mercado Pago disse de um pagamento. Aprovado, do valor e do saldo da cobrança: baixa (uma vez
// por pagamento). Qualquer outra diferença: nada é baixado e a cobrança fica em «conferência», com o motivo.
func (s *Service) aplicarPagamentoMP(ctx context.Context, con integracoes.ConexaoInfo, pg mercadopago.Pagamento) (string, error) {
	cobID, err := uuid.Parse(pg.Referencia)
	if err != nil {
		return "nao_encontrado", nil
	}
	var resultado string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var c struct {
			lanc, conta uuid.UUID
			valor       decimal.Decimal
			sit, pagID  string
			baixa       *uuid.UUID
		}
		err := tx.QueryRow(ctx, `SELECT lancamento_id, valor, situacao, pagamento_id, baixa_id FROM mp_cobrancas WHERE id = $1 AND conexao_id = $2 AND situacao <> 'criando' FOR UPDATE`, cobID, con.ID).
			Scan(&c.lanc, &c.valor, &c.sit, &c.pagID, &c.baixa)
		if errors.Is(err, pgx.ErrNoRows) {
			resultado = "nao_encontrado"
			return nil
		}
		if err != nil {
			return err
		}
		// o pagamento deste id: guarda o que o Mercado Pago disse (idempotência e histórico)
		var anterior *uuid.UUID
		var jaVisto, resolvido bool
		var statusAnterior string
		err = tx.QueryRow(ctx, `SELECT baixa_id, resolvido_em IS NOT NULL, status FROM mp_pagamentos WHERE pagamento_id = $1`, pg.ID).Scan(&anterior, &resolvido, &statusAnterior)
		jaVisto = err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var aprovado any
		if !pg.AprovadoEm.IsZero() {
			aprovado = pg.AprovadoEm
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mp_pagamentos (tenant_id, cobranca_id, pagamento_id, status, status_detalhe, valor, reembolsado, taxa, aprovado_em)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (tenant_id, pagamento_id) DO UPDATE SET status = EXCLUDED.status, status_detalhe = EXCLUDED.status_detalhe, valor = EXCLUDED.valor,
				reembolsado = EXCLUDED.reembolsado, taxa = EXCLUDED.taxa, aprovado_em = coalesce(EXCLUDED.aprovado_em, mp_pagamentos.aprovado_em), updated_at = now()`,
			cobID, pg.ID, pg.Status, pg.Detalhe, pg.Valor, pg.Reembolsado, pg.Taxa, aprovado); err != nil {
			return err
		}
		conferir := func(msg string) error {
			resultado = "conferencia"
			_, e := tx.Exec(ctx, `UPDATE mp_cobrancas SET situacao = 'conferencia', mensagem = $2, pagamento_id = $3, updated_at = now() WHERE id = $1`, cobID, msg, pg.ID)
			return e
		}
		jaBaixado := anterior != nil
		// quitou a conta outro pagamento deste link: este é dinheiro em dobro, e a baixa que existe não é dele
		var outroBaixado bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mp_pagamentos WHERE cobranca_id = $1 AND pagamento_id <> $2 AND baixa_id IS NOT NULL)`, cobID, pg.ID).Scan(&outroBaixado); err != nil {
			return err
		}
		emDobro := outroBaixado && !jaBaixado
		dele := jaBaixado || (!outroBaixado && c.baixa != nil && c.pagID == pg.ID)
		dobroSemBaixa := func(oQue string) error {
			return conferir("O pagamento em dobro (" + pg.ID + ") " + oQue + " no Mercado Pago. A baixa dele não foi registrada: a baixa do pagamento que quitou a conta continua valendo, não a estorne.")
		}
		switch pg.Status {
		case "approved":
		case "refunded", "charged_back", "in_mediation":
			if emDobro {
				return dobroSemBaixa(map[string]string{"refunded": "foi reembolsado", "charged_back": "foi contestado (chargeback)", "in_mediation": "está em disputa"}[pg.Status])
			}
			if dele {
				rot := "reembolsado"
				if pg.Status == "charged_back" {
					rot = "contestado (chargeback)"
				}
				if pg.Status == "in_mediation" {
					rot = "em disputa"
				}
				_, e := tx.Exec(ctx, `UPDATE mp_cobrancas SET valor_reembolsado = $2 WHERE id = $1`, cobID, pg.Reembolsado)
				if e != nil {
					return e
				}
				return conferir("O pagamento foi " + rot + " no Mercado Pago depois de baixado. A baixa na conta a receber continua: confira e estorne a baixa se o valor foi devolvido ao cliente.")
			}
			resultado = "ignorado"
			return nil
		default: // pending, in_process, rejected, cancelled, authorized…: ainda não é dinheiro
			resultado = "ignorado"
			return nil
		}
		// aprovado
		if resolvido { // uma pessoa já deu destino a este dinheiro
			resultado = "ignorado"
			return nil
		}
		if emDobro && pg.Reembolsado.IsPositive() {
			return dobroSemBaixa("teve reembolso de " + num.S2(pg.Reembolsado))
		}
		if dele && jaVisto {
			resultado = "ignorado"
			if pg.Reembolsado.IsPositive() {
				_, e := tx.Exec(ctx, `UPDATE mp_cobrancas SET valor_reembolsado = $2 WHERE id = $1`, cobID, pg.Reembolsado)
				if e != nil {
					return e
				}
				return conferir("Reembolso de " + num.S2(pg.Reembolsado) + " feito no Mercado Pago depois da baixa. A baixa na conta a receber continua: confira e estorne, se for o caso.")
			}
			return nil
		}
		if pg.Reembolsado.IsPositive() {
			if _, e := tx.Exec(ctx, `UPDATE mp_cobrancas SET valor_reembolsado = $2 WHERE id = $1`, cobID, pg.Reembolsado); e != nil {
				return e
			}
			return conferir("O pagamento teve reembolso de " + num.S2(pg.Reembolsado) + " no Mercado Pago (valor líquido " + num.S2(pg.Valor.Sub(pg.Reembolsado)) + "): nenhuma baixa foi registrada. Confira e baixe manualmente.")
		}
		// link em conferência é de uma pessoa: nenhum pagamento aprovado e sem baixa é baixado sozinho (aviso repetido ou fora de
		// ordem, disputa desfeita, segundo pagamento). Só um pagamento ainda não visto como aprovado atualiza a mensagem.
		if c.sit == "conferencia" {
			resultado = "conferencia"
			if jaVisto && (statusAnterior == "approved" || c.pagID == pg.ID) {
				return nil
			}
			return conferir("Chegou mais um pagamento (" + pg.ID + ") para um link em conferência: nenhuma baixa foi registrada. Confira no Mercado Pago.")
		}
		if c.sit == "cancelada" || c.sit == "expirada" {
			return conferir("O pagamento chegou depois de o link ser " + map[string]string{"cancelada": "cancelado", "expirada": "expirado"}[c.sit] + ": nenhuma baixa foi registrada. Confira com o cliente e registre a baixa manualmente, se for o caso.")
		}
		if c.sit == "paga" { // outro pagamento do mesmo link: dinheiro em dobro
			return conferir("Chegou um segundo pagamento (" + pg.ID + ") para um link que já estava pago: nenhuma baixa foi registrada. Devolva o valor ao cliente pelo Mercado Pago.")
		}
		lanc, err := carregar(ctx, tx, Receber, c.lanc, true)
		if ehNaoEncontrado(err) { // o dinheiro entrou: nunca desfaz o registro nem faz o aviso repetir para sempre
			return conferir("O pagamento foi aprovado (" + num.S2(pg.Valor) + "), mas a conta a receber foi excluída: nenhuma baixa foi registrada. Confira no Mercado Pago e devolva ou lance o recebimento.")
		}
		if err != nil {
			return err
		}
		if lanc.CanceladoEm != nil || !lanc.saldo().Equal(c.valor) || !pg.Valor.Equal(c.valor) {
			return conferir("O pagamento foi aprovado (" + num.S2(pg.Valor) + "), mas o valor ou o saldo da conta a receber não confere com o link (" + num.S2(c.valor) + "): nenhuma baixa foi registrada. Confira e baixe manualmente.")
		}
		quando := br.HojeData()
		if !pg.AprovadoEm.IsZero() {
			quando = br.DiaEmBrasilia(pg.AprovadoEm)
		}
		var conta *uuid.UUID
		if id, e := uuid.Parse(cfgStr(con.Config, "conta_bancaria_id")); e == nil {
			conta = &id
		}
		var bid uuid.UUID
		e := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
			var err error
			bid, err = registrarBaixa(ctx, sp, lanc, valoresBaixa{data: quando, valor: c.valor, conta: conta, obs: "Mercado Pago, pagamento " + pg.ID})
			return err
		})
		if e != nil {
			if ae, ok := apperr.As(e); ok && !db.FalhaDoSavepoint(e) {
				return conferir("Não foi possível baixar automaticamente: " + mensagemDe(ae))
			}
			return e
		}
		resultado = "baixado"
		if _, err := tx.Exec(ctx, `UPDATE mp_pagamentos SET baixa_id = $2 WHERE pagamento_id = $1`, pg.ID, bid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mp_cobrancas SET situacao = 'paga', pagamento_id = $2, valor_pago = $3, taxa = $4, pago_em = $5, baixa_id = $6, mensagem = '', updated_at = now() WHERE id = $1`,
			cobID, pg.ID, pg.Valor, pg.Taxa, quando, bid); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "lancamento", c.lanc, "mp_pago", map[string]any{"pagamento_id": pg.ID, "valor": num.S2(c.valor), "baixa_id": bid})
	})
	return resultado, err
}

// ---------- Rotinas de fundo ----------

const mpIntervalo = 10 * time.Minute

// IniciarMercadoPago liga a rotina: consulta dos links em aberto (reserva para o aviso que não chegou) e os repasses do dia.
func (s *Service) IniciarMercadoPago(ctx context.Context) <-chan struct{} {
	if s.mp == nil {
		pronto := make(chan struct{})
		close(pronto)
		return pronto
	}
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "mercado pago: rodada", Monitor: observ.MonitorIntervalo("mercado-pago", mpIntervalo, 10, 30), AtrasoInicial: 2 * time.Minute, Intervalo: mpIntervalo}, s.RodarMercadoPago)
}

// RodarMercadoPago faz uma rodada em todas as empresas com conexão ativa.
func (s *Service) RodarMercadoPago(ctx context.Context) error {
	if s.mp == nil {
		return nil
	}
	empresas, err := s.mp.Integracoes.EmpresasMP(ctx)
	if err != nil {
		return err
	}
	var primeiro error
	for _, id := range empresas {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.RodarMercadoPagoEmpresa(authctx.With(ctx, sistemaMP(id, "agendador"))); err != nil && primeiro == nil {
			slog.ErrorContext(ctx, "mercado pago: empresa", "tenant", id, "err", err)
			primeiro = err
		}
	}
	return primeiro
}

// RodarMercadoPagoEmpresa roda a empresa do contexto (testes e rotina).
func (s *Service) RodarMercadoPagoEmpresa(ctx context.Context) error {
	var ids []uuid.UUID
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mp_cobrancas SET situacao = 'expirada', updated_at = now() WHERE situacao = 'ativa' AND expira_em < now() - interval '1 day'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mp_cobrancas WHERE situacao = 'criando' AND created_at < now() - interval '1 hour'`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM mp_cobrancas WHERE situacao = 'ativa' ORDER BY consultado_em NULLS FIRST LIMIT $1`, mpLoteRodada)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	}); err != nil {
		return err
	}
	var primeiro error
	for _, id := range ids {
		if _, err := s.sincronizarCobrancaMP(ctx, id); err != nil {
			if primeiro == nil {
				primeiro = err
			}
			if e, ok := apperr.As(err); ok && e.Kind == apperr.KindConflict { // credencial recusada: não adianta insistir nas outras
				break
			}
		}
	}
	if err := s.rodarPoint(ctx); err != nil && primeiro == nil {
		primeiro = err
	}
	cs, err := s.mp.Integracoes.ConexoesAtivas(ctx, mercadopago.Provedor)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if c.Estado != "conectada" || cfgStr(c.Config, "conta_bancaria_id") == "" {
			continue
		}
		if c.UltimaSync != nil && time.Since(*c.UltimaSync) < 20*time.Hour {
			continue
		}
		if _, err := s.sincronizarRepassesMP(ctx, c, 0); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

// ---------- Repasses (relatório de liberações → conciliação) ----------

type MPRepassesInput struct {
	Dias int `json:"dias,omitempty" required:"false" minimum:"1" maximum:"90" doc:"Quantidade de dias anteriores consultados no Mercado Pago. Padrão: 30"`
}

type MPRepasses struct {
	Pedido    bool   `json:"pedido" doc:"Um relatório novo foi pedido ao Mercado Pago (ele gera em segundos ou minutos)"`
	Arquivos  int    `json:"arquivos" doc:"Relatórios importados agora"`
	Linhas    int    `json:"linhas"`
	Novas     int    `json:"novas" doc:"Linhas novas no extrato da conciliação"`
	Repetidas int    `json:"repetidas" doc:"Linhas que já estavam na conciliação"`
	Mensagem  string `json:"mensagem"`
}

// SincronizarRepassesMP pede o relatório de liberações do Mercado Pago e traz para a conciliação o que já foi gerado. Exige
// integracoes.mercadopago.repasses e poder importar extratos.
func (s *Service) SincronizarRepassesMP(ctx context.Context, in MPRepassesInput) (MPRepasses, error) {
	if err := perms.Require(ctx, PermMPRepasses); err != nil {
		return MPRepasses{}, err
	}
	if err := exigirExtrato(ctx); err != nil {
		return MPRepasses{}, err
	}
	if err := s.mpPronto(); err != nil {
		return MPRepasses{}, err
	}
	c, err := s.mpConexaoAtiva(ctx)
	if err != nil {
		return MPRepasses{}, err
	}
	return s.sincronizarRepassesMP(ctx, c, in.Dias)
}

func (s *Service) sincronizarRepassesMP(ctx context.Context, con integracoes.ConexaoInfo, dias int) (MPRepasses, error) {
	var out MPRepasses
	contaID, err := uuid.Parse(cfgStr(con.Config, "conta_bancaria_id"))
	if err != nil {
		return out, apperr.Conflict("Escolha a conta bancária dos repasses do Mercado Pago (Configurações › Integrações › Mercado Pago).")
	}
	tok, err := s.mpToken(ctx, con)
	if err != nil {
		return out, err
	}
	if dias <= 0 {
		dias = 30
	}
	cx, cancela := context.WithTimeout(ctx, 90*time.Second)
	defer cancela()
	ate := br.HojeData()
	de := ate.AddDate(0, 0, -min(dias, 90))
	if err := s.mp.Conector.GerarRelatorio(cx, tok, de, ate.AddDate(0, 0, 1)); err != nil {
		return out, s.erroMP(ctx, con, err)
	}
	out.Pedido = true
	arquivos, err := s.mp.Conector.ListarRelatorios(cx, tok)
	if err != nil {
		return out, s.erroMP(ctx, con, err)
	}
	var feitos map[string]bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT arquivo FROM mp_relatorios WHERE conexao_id = $1`, con.ID)
		if err != nil {
			return err
		}
		l, err := pgx.CollectRows(rows, pgx.RowTo[string])
		feitos = map[string]bool{}
		for _, a := range l {
			feitos[a] = true
		}
		return err
	}); err != nil {
		return out, err
	}
	n := 0
	for _, a := range arquivos {
		if feitos[a.Nome] {
			continue
		}
		if n++; n > 5 { // os mais recentes primeiro; o resto entra nas próximas rodadas
			break
		}
		b, err := s.mp.Conector.BaixarRelatorio(cx, tok, a.Nome)
		if err != nil {
			return out, s.erroMP(ctx, con, err)
		}
		linhas, err := mercadopago.LerRelatorio(b)
		if err != nil {
			return out, apperr.Conflict(strings.TrimRight(texto.Capitalizar(err.Error()), ".") + ".")
		}
		var imp ExtratoImportado
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, "extrato:"+contaID.String()); err != nil {
				return err
			}
			x := extratoDoMP(linhas, a)
			an, err := analisarExtrato(ctx, tx, contaID, x)
			if err != nil {
				return err
			}
			loja := authctx.Atual(ctx).LojaID
			if loja == uuid.Nil {
				if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT loja_id FROM conta_bancaria_lojas WHERE conta_id = $1 ORDER BY loja_id LIMIT 1), (SELECT id FROM lojas ORDER BY created_at LIMIT 1))`, contaID).Scan(&loja); err != nil {
					return err
				}
			}
			imp, err = s.gravarExtrato(ctx, tx, contaID, "Mercado Pago "+a.Nome, an, loja)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO mp_relatorios (conexao_id, arquivo, linhas, novas, extrato_id) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (conexao_id, arquivo) DO NOTHING`,
				con.ID, a.Nome, imp.Linhas, imp.Novas, imp.ExtratoID)
			return err
		})
		if err != nil {
			s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "repasses", "falhou", "Não foi possível importar o relatório "+a.Nome+": "+mensagemDe(err), a.Nome)
			return out, err
		}
		out.Arquivos++
		out.Linhas += imp.Linhas
		out.Novas += imp.Novas
		out.Repetidas += imp.JaImportadas
		s.mp.Integracoes.RegistrarEvento(ctx, &con.ID, mercadopago.Provedor, "repasses", "ok", fmt.Sprintf("Relatório de liberações %s: %s, %s na conciliação", a.Nome, texto.Plural(imp.Linhas, "linha", "linhas"), texto.Plural(imp.Novas, "nova", "novas")), a.Nome)
	}
	s.mp.Integracoes.MarcarSync(ctx, con.ID)
	switch {
	case out.Arquivos == 0:
		out.Mensagem = "Relatório pedido ao Mercado Pago. Ele leva alguns minutos para ficar pronto: o Nitrous o importa automaticamente, ou toque em «Buscar repasses» novamente."
	default:
		out.Mensagem = fmt.Sprintf("%s: %s na conciliação.", texto.Plural(out.Arquivos, "relatório importado", "relatórios importados"), texto.Plural(out.Novas, "linha nova", "linhas novas"))
	}
	return out, nil
}

// extratoDoMP converte o relatório de liberações no formato interno da conciliação (valor com sinal; chave estável por linha).
func extratoDoMP(linhas []mercadopago.LinhaRelatorio, a mercadopago.ArquivoRelatorio) *ofx.Extrato {
	x := &ofx.Extrato{Formato: "api", Moeda: "BRL", Banco: "Mercado Pago", Inicio: a.Inicio, Fim: a.Fim}
	for _, l := range linhas {
		desc := strings.TrimSpace(l.Descricao)
		if desc == "" {
			desc = l.Tipo
		}
		if l.Referencia != "" {
			desc += " ref " + l.Referencia
		}
		tipo := "CREDIT"
		if l.Liquido.IsNegative() {
			tipo = "DEBIT"
		}
		x.Transacoes = append(x.Transacoes, ofx.Transacao{Chave: l.Chave, FITID: l.Chave, Tipo: tipo, Data: l.Data, Valor: l.Liquido, Descricao: "Mercado Pago " + desc, Documento: l.OrigemID})
		if x.Inicio.IsZero() || l.Data.Before(x.Inicio) {
			x.Inicio = l.Data
		}
		if l.Data.After(x.Fim) {
			x.Fim = l.Data
		}
	}
	return x
}
