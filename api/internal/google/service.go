package google

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/relatorios/agendados"
)

// PermGoogle: quem usa a Agenda ou os relatórios agendados usa a própria ligação com o Google. Cada pessoa só enxerga e mexe na dela.
const PermGoogle = agenda.PermVer + "|" + agendados.PermAcesso

// Auditoria é a entidade das linhas de auditoria deste módulo.
const Auditoria = "google_vinculo"

const (
	intervaloSync  = 5 * time.Minute  // de quanto em quanto tempo cada pessoa é sincronizada
	esperaFalha    = 15 * time.Minute // depois de uma falha temporária (limite de uso, Google fora do ar)
	leaseSync      = 10 * time.Minute // uma queda no meio libera sozinha depois disto
	maxPorRodada   = 20               // pessoas por empresa em cada rodada
	tempoSync      = 2 * time.Minute  // limite de cada pessoa
	nomeCalendario = "Nitrous"
)

// Agendamentos é o que o módulo precisa dos relatórios agendados: conferir que o agendamento é de quem pergunta.
type Agendamentos interface {
	Obter(ctx context.Context, id uuid.UUID) (agendados.RelAgendamento, error)
}

// Service é a ligação da pessoa com o Google Agenda e o Google Planilhas. O handler HTTP e o MCP chamam este mesmo service.
type Service struct {
	db     *db.DB
	integ  *integracoes.Service
	agenda *agenda.Service
	ag     Agendamentos
	cli    *Cliente      // Google: calendário e planilhas
	graph  *ClienteGraph // Microsoft (Outlook): só o calendário; nil = Outlook desligado
	appURL string
	agora  func() time.Time
}

func New(d *db.DB, integ *integracoes.Service, ag *agenda.Service, cli *Cliente, appURL string) *Service {
	s := &Service{db: d, integ: integ, agenda: ag, cli: cli, appURL: appURL, agora: time.Now}
	// quem conclui a autorização do Google liga a conexão à pessoa que a fez, na mesma transação
	integ.AoConectar(Provedor, s.aoConectar)
	integ.AoConectar(ProvedorMicrosoft, s.aoConectar)
	return s
}

// ComMicrosoft liga o Outlook (CRM-G14): o mesmo motor de sincronia, com o calendário do Microsoft Graph no lugar do Google.
func (s *Service) ComMicrosoft(c *ClienteGraph) { s.graph = c }

// calendarioDe é o provedor de calendário de um vínculo. Nil: o provedor não está ligado neste servidor.
func (s *Service) calendarioDe(prov string) Calendario {
	if prov == ProvMicrosoft {
		if s.graph == nil {
			return nil
		}
		return s.graph
	}
	return s.cli
}

// ComAgendamentos liga o módulo aos relatórios agendados (planilha).
func (s *Service) ComAgendamentos(a Agendamentos) { s.ag = a }

// UsarRelogio troca o relógio (só os testes).
func (s *Service) UsarRelogio(f func() time.Time) { s.agora = f }

// aoConectar liga a conexão recém-feita à pessoa. Com outra conta no lugar da anterior, o calendário e o mapa de eventos antigos não valem
// mais: recomeça do zero. A pessoa liga UM provedor por vez (Google OU Outlook): com o outro já ligado, a conexão é recusada e ela
// desliga o primeiro antes (nada é apagado sozinho na conta dela).
func (s *Service) aoConectar(ctx context.Context, tx pgx.Tx, conexao uuid.UUID, pessoa *uuid.UUID) error {
	if pessoa == nil {
		return nil
	}
	var prov string
	if err := tx.QueryRow(ctx, `SELECT provedor FROM integracoes_conexoes WHERE id = $1`, conexao).Scan(&prov); err != nil {
		return err
	}
	prov = provedorDaConexao(prov)
	// a conexão é da conta (Google ou Outlook) de UMA pessoa: a mesma conta ligada por outra pessoa da empresa seria dividir tokens (e o calendário)
	var outra bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM google_vinculos WHERE conexao_id = $1 AND user_id <> $2)`, conexao, *pessoa).Scan(&outra); err != nil {
		return err
	}
	if outra {
		return apperr.Conflict("Esta conta " + nomeProvedor(prov) + " já está vinculada a outra pessoa da empresa. Use a sua própria conta.")
	}
	var id, antiga uuid.UUID
	var atual string
	err := tx.QueryRow(ctx, `SELECT id, conexao_id, provedor FROM google_vinculos WHERE user_id = $1 FOR UPDATE`, *pessoa).Scan(&id, &antiga, &atual)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		_, err = tx.Exec(ctx, `INSERT INTO google_vinculos (user_id, conexao_id, provedor) VALUES ($1, $2, $3)`, *pessoa, conexao, prov)
		return err
	case err != nil:
		return err
	}
	if atual != prov {
		return apperr.Conflict("Você já conectou o " + nomeProvedor(atual) + ". Desconecte-o antes de conectar o " + nomeProvedor(prov) + ".")
	}
	if antiga != conexao {
		if _, err := tx.Exec(ctx, `DELETE FROM google_agenda_eventos WHERE vinculo_id = $1`, id); err != nil {
			return err
		}
		// as planilhas dos relatórios agendados eram da conta anterior (o Nitrous não as enxerga na nova): a próxima entrega cria outra
		if _, err := tx.Exec(ctx, `UPDATE google_planilhas SET planilha_id = '', url = '' WHERE vinculo_id = $1`, id); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE google_vinculos SET conexao_id = $2, estado = 'ativo', ultimo_erro = '', proxima_em = now(), lease_ate = NULL, updated_at = now(),
		calendario_id = CASE WHEN conexao_id = $2 THEN calendario_id ELSE '' END WHERE id = $1`, id, conexao)
	return err
}

// pessoa devolve a pessoa dona da ligação (a logada ou o dono da chave de API). Sem permissão, 403 antes de qualquer leitura.
func pessoa(ctx context.Context) (authctx.Principal, uuid.UUID, error) {
	if err := perms.Require(ctx, PermGoogle); err != nil {
		return authctx.Principal{}, uuid.Nil, err
	}
	return perms.Dono(ctx, "A conexão com o Google pertence ao usuário conectado.")
}

// pessoaLogada é a pessoa no navegador: conectar, mudar e desligar são só dela (chaves de API e agentes só consultam).
func pessoaLogada(ctx context.Context) (authctx.Principal, uuid.UUID, error) {
	p, eu, err := pessoa(ctx)
	if err != nil {
		return p, eu, err
	}
	if p.Tipo != "usuario" || p.UserID == uuid.Nil {
		return p, eu, apperr.Forbidden("Somente um usuário conectado ao sistema pode conectar ou alterar a conta Google. Chaves de API e agentes apenas consultam.")
	}
	return p, eu, nil
}

type vinculo struct {
	ID            uuid.UUID
	Pessoa        uuid.UUID
	ConexaoID     uuid.UUID
	Provedor      string // ProvGoogle ou ProvMicrosoft
	CalendarioID  string
	EnviarAgenda  bool
	TrazerOcupado bool
	Estado        string
	UltimaSyncEm  *time.Time
	UltimoErro    string
}

const colunasVinculo = `id, user_id, conexao_id, provedor, calendario_id, enviar_agenda, trazer_ocupado, estado, ultima_sync_em, ultimo_erro`

func lerVinculo(r pgx.Row) (vinculo, error) {
	var v vinculo
	err := r.Scan(&v.ID, &v.Pessoa, &v.ConexaoID, &v.Provedor, &v.CalendarioID, &v.EnviarAgenda, &v.TrazerOcupado, &v.Estado, &v.UltimaSyncEm, &v.UltimoErro)
	return v, err
}

// lerVinculoOpc lê um vínculo que pode não existir. Use quando a falta de linha é um caminho normal e o chamador decide depois da
// transação: a Tx do banco troca pgx.ErrNoRows por «Registro não encontrado» (404), então errors.Is fora dela nunca acha a falta.
func lerVinculoOpc(r pgx.Row) (v vinculo, achou bool, err error) {
	v, err = lerVinculo(r)
	if errors.Is(err, pgx.ErrNoRows) {
		return vinculo{}, false, nil
	}
	return v, err == nil, err
}

func (s *Service) disponivel() bool { return s.disponivelDe(Provedor) }

func (s *Service) disponivelDe(conector string) bool {
	oc, ok := s.integ.ConectorDe(conector).(integracoes.ConectorOAuth)
	return ok && oc.OAuthDisponivel()
}

// Status é a ligação da pessoa com o Google.
func (s *Service) Status(ctx context.Context) (GoogleStatus, error) {
	_, eu, err := pessoa(ctx)
	if err != nil {
		return GoogleStatus{}, err
	}
	var out GoogleStatus
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		out, err = s.statusTx(ctx, tx, eu)
		return err
	})
	return out, err
}

func (s *Service) statusTx(ctx context.Context, tx pgx.Tx, eu uuid.UUID) (GoogleStatus, error) {
	out := GoogleStatus{Disponivel: s.disponivel(), DisponivelMicrosoft: s.graph != nil && s.disponivelDe(ProvedorMicrosoft), Estado: "desconectado", PodeAgenda: perms.Has(ctx, agenda.PermVer)}
	v, err := lerVinculo(tx.QueryRow(ctx, `SELECT `+colunasVinculo+` FROM google_vinculos WHERE user_id = $1`, eu))
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Conectado, out.Estado, out.ConexaoID, out.Provedor = true, v.Estado, &v.ConexaoID, v.Provedor
	out.EnviarAgenda, out.TrazerOcupado, out.UltimaSyncEm, out.UltimoErro = v.EnviarAgenda, v.TrazerOcupado, v.UltimaSyncEm, v.UltimoErro
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT apelido FROM integracoes_conexoes WHERE id = $1), '')`, v.ConexaoID).Scan(&out.Conta); err != nil {
		return out, err
	}
	err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE sentido = 'saida'), count(*) FILTER (WHERE sentido = 'ocupado') FROM google_agenda_eventos WHERE vinculo_id = $1`, v.ID).Scan(&out.Eventos, &out.Ocupados)
	return out, err
}

// Preferencias muda o que a pessoa quer sincronizar. Desligar «trazer ocupado» apaga os blocos já trazidos (a agenda deixa de mostrá-los).
func (s *Service) Preferencias(ctx context.Context, in GooglePreferenciasEntrada) (GoogleStatus, error) {
	_, eu, err := pessoaLogada(ctx)
	if err != nil {
		return GoogleStatus{}, err
	}
	var out GoogleStatus
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `UPDATE google_vinculos SET enviar_agenda = $2, trazer_ocupado = $3, proxima_em = now(), updated_at = now() WHERE user_id = $1 RETURNING id`,
			eu, in.EnviarAgenda, in.TrazerOcupado).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.Conflict("Conecte a sua conta Google ou Outlook primeiro.")
			}
			return err
		}
		if !in.TrazerOcupado {
			if _, err := tx.Exec(ctx, `DELETE FROM google_agenda_eventos WHERE vinculo_id = $1 AND sentido = 'ocupado'`, id); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, Auditoria, id, "preferencias", map[string]any{"enviar_agenda": in.EnviarAgenda, "trazer_ocupado": in.TrazerOcupado}); err != nil {
			return err
		}
		out, err = s.statusTx(ctx, tx, eu)
		return err
	})
	return out, err
}

// Desligar apaga o calendário «Nitrous» da conta Google (os eventos que o Nitrous criou), o vínculo e a conexão (os tokens). O que a
// pessoa tem no Google fora do calendário «Nitrous» nunca foi tocado. Falha do Google ao apagar não impede de desligar: a pessoa
// revoga o acesso e o calendário vira dela para apagar.
func (s *Service) Desligar(ctx context.Context) error {
	_, eu, err := pessoaLogada(ctx)
	if err != nil {
		return err
	}
	var v vinculo
	var achou bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		v, achou, e = lerVinculoOpc(tx.QueryRow(ctx, `SELECT `+colunasVinculo+` FROM google_vinculos WHERE user_id = $1`, eu))
		return e
	})
	if err != nil {
		return err
	}
	if !achou {
		return nil // idempotente
	}
	if cal := s.calendarioDe(v.Provedor); cal != nil && v.CalendarioID != "" && v.Estado == "ativo" {
		cx, cancela := context.WithTimeout(ctx, 20*time.Second)
		defer cancela()
		if err := s.nova(v.ConexaoID).chamar(cx, func(acesso string) error { return cal.ApagarCalendario(cx, acesso, v.CalendarioID) }); err != nil {
			slog.WarnContext(ctx, "google: excluir o calendário ao desligar", "vinculo", v.ID, "provedor", v.Provedor, "err", observ.Mascarar(err.Error()))
		}
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM google_vinculos WHERE id = $1`, v.ID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, Auditoria, v.ID, "desligar", map[string]any{"conexao": v.ConexaoID})
	}); err != nil {
		return err
	}
	if err := s.integ.Desconectar(ctx, v.ConexaoID); err != nil {
		if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindNotFound {
			return err
		}
	}
	return nil
}
