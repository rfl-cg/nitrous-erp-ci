package canais

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
)

// errContaIndisponivel: a conta não está conectada (desconectada ou esperando reconexão); nada vai ao canal.
var errContaIndisponivel = errors.New("a conta não está conectada")

// credencialVista é a credencial aberta mais a versão dela, para saber se alguém já renovou desde a última leitura.
type credencialVista struct {
	conector.Credencial
	Versao int
}

// Credencial devolve a credencial em claro da conta, renovando antes se faltar menos que MargemRenovacao.
//
// A renovação é SERIALIZADA: as linhas de mkt_contas e mkt_credenciais ficam travadas (FOR UPDATE OF c, k: sempre a conta
// primeiro, a mesma ordem de quem altera a conta, para não dar impasse) do início ao fim da renovação, dentro da
// transação. O refresh token do canal gira e só vale uma vez; duas renovações juntas derrubariam a conta. Quem chega depois
// espera o lock, relê a linha já renovada e não chama o canal. Se o canal recusa a renovação (ErrAutenticacao), a conta passa
// a «reconectar», os jobs dela param e o motivo fica gravado.
func (s *Service) credencial(ctx context.Context, tenant, conta uuid.UUID, forcarSeVersao int) (credencialVista, error) {
	ctx = sistema(ctx, tenant)
	var out credencialVista
	var autFalha *conector.ErrAutenticacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var canal, situacao, extConta string
		var sel Selada
		var versao int
		err := tx.QueryRow(ctx, `SELECT c.canal, c.situacao, c.ext_conta_id, k.access_cifrado, k.refresh_cifrado, k.expira_em, k.refresh_expira_em, k.versao
			FROM mkt_credenciais k JOIN mkt_contas c ON c.id = k.conta_id WHERE k.conta_id = $1 FOR UPDATE OF c, k`, conta).
			Scan(&canal, &situacao, &extConta, &sel.Acesso, &sel.Renovacao, &sel.ExpiraEm, &sel.RenovacaoExpiraEm, &versao)
		if errors.Is(err, pgx.ErrNoRows) {
			return errContaIndisponivel
		}
		if err != nil {
			return err
		}
		if situacao != SituacaoConectada {
			return errContaIndisponivel
		}
		cr, err := s.cofre.Abrir(tenant, conta, sel)
		if err != nil {
			return err
		}
		cr.ContaExtID = extConta
		out = credencialVista{Credencial: cr, Versao: versao}
		// Só renova se vence em breve; ou, quando o chamador viu 401 com a versão N, só se ninguém renovou depois de N.
		precisa := cr.Vencendo(s.agora(), s.cfg.MargemRenovacao)
		if forcarSeVersao > 0 && versao <= forcarSeVersao {
			precisa = true
		}
		if !precisa {
			return nil
		}
		cn, ok := s.reg.Obter(canal)
		if !ok {
			return apperr.Conflict("O canal não está disponível.")
		}
		cctx, cancel := context.WithTimeout(ctx, s.cfg.LimiteChamada)
		defer cancel()
		nova, err := cn.Renovar(cctx, cr)
		var aut *conector.ErrAutenticacao
		if errors.As(err, &aut) {
			autFalha = aut
			if _, e := tx.Exec(ctx, `UPDATE mkt_contas SET situacao = 'reconectar', erro_codigo = $2, erro_msg = $3, updated_at = now() WHERE id = $1`, conta, aut.Codigo, aut.Msg); e != nil {
				return e
			}
			slog.WarnContext(ctx, "canais: conta precisa reconectar", "canal_detalhe", canal, "conta", conta, "motivo", aut.Codigo)
			if e := avisarReconectar(ctx, tx, conta); e != nil {
				return e
			}
			return s.registrar(ctx, tx, conta, "reconectar", "erro", "O canal recusou a renovação do acesso. Reconecte a conta.", map[string]any{"codigo": aut.Codigo})
		}
		if err != nil {
			return err
		}
		nova.ContaExtID = extConta
		s2, err := s.cofre.Selar(tenant, conta, nova)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_credenciais SET access_cifrado = $2, refresh_cifrado = $3, expira_em = $4, refresh_expira_em = $5, versao = versao + 1, renovada_em = now() WHERE conta_id = $1`,
			conta, s2.Acesso, s2.Renovacao, s2.ExpiraEm, s2.RenovacaoExpiraEm); err != nil {
			return err
		}
		out = credencialVista{Credencial: nova, Versao: versao + 1}
		return nil
	})
	if err != nil {
		return credencialVista{}, err
	}
	if autFalha != nil {
		return credencialVista{}, autFalha
	}
	return out, nil
}

// avisarReconectar publica, na transação que põe a conta em «reconectar», o fato que vira aviso a quem conecta os canais.
func avisarReconectar(ctx context.Context, tx pgx.Tx, conta uuid.UUID) error {
	var canal, apelido string
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT canal, apelido, loja_id FROM mkt_contas WHERE id = $1`, conta).Scan(&canal, &apelido, &loja); err != nil {
		return err
	}
	nome := nomeDoCanal(canal)
	if apelido != "" {
		nome += " (" + apelido + ")"
	}
	if err := audit.Log(ctx, tx, "canal_conta", conta, "reconexao_necessaria", nil); err != nil {
		return err
	}
	return eventos.PublicarNaLoja(ctx, tx, eventos.IntegracaoReconectar, conta, &loja, map[string]any{"id": conta, "nome": nome, "origem": "canal"})
}

// marcarReconectar põe a conta em «reconectar» quando o canal recusa o acesso mesmo depois de renovar.
func (s *Service) marcarReconectar(ctx context.Context, tenant, conta uuid.UUID, aut *conector.ErrAutenticacao) error {
	ctx = sistema(ctx, tenant)
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE mkt_contas SET situacao = 'reconectar', erro_codigo = $2, erro_msg = $3, updated_at = now() WHERE id = $1 AND situacao = 'conectada'`, conta, aut.Codigo, aut.Msg)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := avisarReconectar(ctx, tx, conta); err != nil {
			return err
		}
		return s.registrar(ctx, tx, conta, "reconectar", "erro", "O canal recusou o acesso da conta. Reconecte a conta.", map[string]any{"codigo": aut.Codigo})
	})
}

// chamarCanal faz uma chamada ao canal em nome da conta: pega a credencial (renovando se preciso), espera a ficha do
// limitador global, chama, e trata o que o canal responde: 401 renova uma vez e tenta de novo (depois, «reconectar»); 429
// faz o canal inteiro recuar pelo Retry-After.
func (s *Service) chamarCanal(ctx context.Context, tenant uuid.UUID, conta ContaRef, fn func(ctx context.Context, cn conector.Conector, cr conector.Credencial) error) error {
	cn, ok := s.reg.Obter(conta.Canal)
	if !ok {
		return &conector.ErrRegra{Codigo: "canal_indisponivel", Msg: "O canal não está disponível no Nitrous."}
	}
	vista, err := s.credencial(ctx, tenant, conta.ID, 0)
	if err != nil {
		return err
	}
	for tentativa := 0; ; tentativa++ {
		if err := s.lim.Esperar(ctx, conta.Canal); err != nil {
			return err
		}
		cctx, cancel := context.WithTimeout(ctx, s.cfg.LimiteChamada)
		err = fn(cctx, cn, vista.Credencial)
		cancel()
		jobs.Sinal(ctx) // uma chamada ao canal concluída: a rodada avança (a sincronização pagina por muitos minutos)
		var lim *conector.ErrLimite
		if errors.As(err, &lim) {
			s.lim.Recuar(conta.Canal, lim.Espera)
			return err
		}
		var aut *conector.ErrAutenticacao
		if !errors.As(err, &aut) {
			return err
		}
		if tentativa > 0 {
			_ = s.marcarReconectar(ctx, tenant, conta.ID, aut)
			return aut
		}
		if vista, err = s.credencial(ctx, tenant, conta.ID, vista.Versao); err != nil {
			return err
		}
	}
}

// Credencial devolve a credencial em claro de uma conta, renovada se faltar pouco para vencer (renovação serializada). É para
// código do servidor que fala com o canal (conectores, trabalhadores); nunca para uma resposta de API.
func (s *Service) Credencial(ctx context.Context, tenant, conta uuid.UUID) (conector.Credencial, error) {
	v, err := s.credencial(ctx, tenant, conta, 0)
	return v.Credencial, err
}
