package integracoes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/observ"
)

// Acesso das integrações às conexões (MP-01): quem usa o provedor (por exemplo o Financeiro, com o link de pagamento) pede aqui a
// conexão, o token já renovado e grava atividade. Nada daqui confere permissão: quem chama confere a do seu módulo.

// ConexaoInfo é uma conexão genérica vista pelo módulo que a usa. Nunca traz credencial.
type ConexaoInfo struct {
	ID         uuid.UUID
	Provedor   string
	Apelido    string
	Ambiente   string
	Estado     string
	ExtContaID string
	Config     map[string]any
	UltimaSync *time.Time
}

// Credenciais é o que Token devolve: as credenciais abertas e a conexão.
type CredConexao struct {
	Credenciais Credenciais
	Conexao     ConexaoInfo
}

const margemRenovacao = 10 * time.Minute

// errConfigIlegivel marca o erro de lerConexao em que só a configuração não se decodifica (diferente de erro de leitura do banco).
var errConfigIlegivel = errors.New("configuração da conexão ilegível")

func lerConexao(r pgx.Row) (ConexaoInfo, error) {
	var c ConexaoInfo
	var cfg []byte
	err := r.Scan(&c.ID, &c.Provedor, &c.Apelido, &c.Ambiente, &c.Estado, &c.ExtContaID, &cfg, &c.UltimaSync)
	c.Config = map[string]any{}
	if err != nil {
		return c, err
	}
	// ROB-72: configuração quebrada propaga o erro; seguir com «vazia» faria Token e SalvarConfig regravarem em cima do que se perdeu.
	if e := db.DecodificarJSON(cfg, &c.Config, "integracoes_conexoes.config"); e != nil {
		return c, fmt.Errorf("conexão %s: %w: %w", c.ID, errConfigIlegivel, e)
	}
	return c, nil
}

const colsConexao = `id, provedor, apelido, ambiente, estado, ext_conta_id, config, ultima_sync_em`

// Conexao devolve a conexão da empresa do contexto (404 para a de outra empresa).
func (s *Service) Conexao(ctx context.Context, id uuid.UUID) (ConexaoInfo, error) {
	var c ConexaoInfo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		c, e = lerConexao(tx.QueryRow(ctx, `SELECT `+colsConexao+` FROM integracoes_conexoes WHERE id = $1`, id))
		return e
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperr.NotFound("Conexão")
	}
	return c, err
}

// ConexoesAtivas lista as conexões do provedor que ainda valem (conectada, com erro ou a reconectar).
func (s *Service) ConexoesAtivas(ctx context.Context, provedor string) ([]ConexaoInfo, error) {
	var out []ConexaoInfo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colsConexao+` FROM integracoes_conexoes WHERE provedor = $1 AND estado <> 'desconectada' ORDER BY created_at, id`, provedor)
		if err != nil {
			return err
		}
		defer rows.Close()
		out, err = lerConexoesAtivas(ctx, rows)
		return err
	})
	return out, err
}

// lerConexoesAtivas lê as linhas da lista. A conexão de configuração ilegível fica de fora (erro ao Sentry com o id, sem o conteúdo)
// para não parar a sincronização das outras; erro de leitura do banco continua propagando (ROB-72).
func lerConexoesAtivas(ctx context.Context, rows pgx.Rows) ([]ConexaoInfo, error) {
	var out []ConexaoInfo
	for rows.Next() {
		c, err := lerConexao(rows)
		if errors.Is(err, errConfigIlegivel) {
			observ.Falha(ctx, "integracoes.config_ilegivel", err)
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SalvarConfig mescla campos na configuração da conexão (jsonb); valor nil apaga a chave.
func (s *Service) SalvarConfig(ctx context.Context, id uuid.UUID, mudar map[string]any) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error { return salvarConfigTx(ctx, tx, id, mudar) })
}

func salvarConfigTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, mudar map[string]any) error {
	var cfg []byte
	if err := tx.QueryRow(ctx, `SELECT config FROM integracoes_conexoes WHERE id = $1 FOR UPDATE`, id).Scan(&cfg); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Conexão")
		}
		return err
	}
	m := map[string]any{}
	// ROB-72: se a configuração está quebrada, não grava as mudanças por cima (a configuração antiga sumiria): devolve o erro.
	if err := db.DecodificarJSON(cfg, &m, "integracoes_conexoes.config"); err != nil {
		return err
	}
	for k, v := range mudar {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	b, _ := json.Marshal(m)
	_, err := tx.Exec(ctx, `UPDATE integracoes_conexoes SET config = $2, updated_at = now() WHERE id = $1`, id, b)
	return err
}

// Registrar grava uma linha na atividade da integração (sem credencial e sem corpo de aviso).
func (s *Service) RegistrarEvento(ctx context.Context, conexao *uuid.UUID, provedor, tipo, resultado, resumo, ref string) {
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO integracoes_eventos (conexao_id, provedor, tipo, resultado, resumo, ref) VALUES ($1, $2, $3, $4, $5, $6)`,
			conexao, provedor, tipo, resultado, resumo, ref)
		return err
	})
}

// MarcarSync grava o instante da última sincronização boa.
func (s *Service) MarcarSync(ctx context.Context, id uuid.UUID) { s.MarcarSyncEm(ctx, id, time.Now()) }

// MarcarSyncEm é o MarcarSync de um sucesso ocorrido em «quando». Quem grava em segundo plano passa o instante do fato, não o da
// gravação. A saúde vale pelo fato mais novo (saude_em): um sucesso mais velho que o último fato registrado, bom ou ruim, não muda
// nada; um mais novo limpa o erro. Um UPDATE só, sem ler antes, então duas gravações ao mesmo tempo não se atropelam.
func (s *Service) MarcarSyncEm(ctx context.Context, id uuid.UUID, quando time.Time) {
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE integracoes_conexoes SET ultima_sync_em = GREATEST(ultima_sync_em, $2), saude_em = $2,
			estado = CASE WHEN estado = 'erro' THEN 'conectada' ELSE estado END, erro_codigo = '', erro_msg = ''
			WHERE id = $1 AND estado <> 'desconectada' AND estado <> 'reconectar' AND (saude_em IS NULL OR saude_em <= $2)`, id, quando)
		return err
	})
}

// MarcarErro põe a conexão «com erro» (ou «reconectar») com a mensagem que a tela mostra.
func (s *Service) MarcarErro(ctx context.Context, id uuid.UUID, estado, msg string) {
	s.MarcarErroEm(ctx, id, estado, msg, time.Now())
}

// MarcarErroEm é o MarcarErro de uma falha ocorrida em «quando»: vale se for o fato mais novo registrado (saude_em). Uma falha
// atrasada em segundo plano não derruba uma conta que já voltou, nem apaga a mensagem de uma falha mais nova.
func (s *Service) MarcarErroEm(ctx context.Context, id uuid.UUID, estado, msg string, quando time.Time) {
	if estado != "reconectar" {
		estado = "erro"
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var antes, provedor, apelido string
		var loja *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT estado, provedor, apelido, loja_id FROM integracoes_conexoes WHERE id = $1 FOR UPDATE`, id).Scan(&antes, &provedor, &apelido, &loja)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE integracoes_conexoes SET estado = $2, erro_codigo = 'sync', erro_msg = $3, updated_at = now(), saude_em = $4
			WHERE id = $1 AND estado <> 'desconectada' AND (saude_em IS NULL OR saude_em < $4)`, id, estado, msg, quando)
		if err != nil || tag.RowsAffected() == 0 || estado != "reconectar" || antes == "reconectar" {
			return err
		}
		return avisarReconectar(ctx, tx, id, loja, provedor, apelido)
	})
}

// avisarReconectar publica, na transação que põe a conexão em «reconectar», o fato que vira aviso a quem conecta integrações.
// Gmail e Outlook ficam de fora: o envio de e-mails já avisa por conta própria quando a conta para.
func avisarReconectar(ctx context.Context, tx pgx.Tx, id uuid.UUID, loja *uuid.UUID, provedor, apelido string) error {
	if err := audit.Log(ctx, tx, ConexaoAuditoria, id, "reconexao_necessaria", map[string]any{"provedor": provedor}); err != nil {
		return err
	}
	if provedor == "gmail" || provedor == "outlook" {
		return nil
	}
	nome := provedor
	for _, m := range catalogo {
		if m.ID == provedor {
			nome = m.Nome
		}
	}
	if apelido != "" && apelido != nome {
		nome += " (" + apelido + ")"
	}
	return eventos.PublicarNaLoja(ctx, tx, eventos.IntegracaoReconectar, id, loja, map[string]any{"id": id, "nome": nome, "origem": "integracao"})
}

// EmpresasComConexao lista as empresas com conexão do provedor (papel nitrous_sys, por função; só o mp tem função hoje).
func (s *Service) EmpresasMP(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.db.Sys.Query(ctx, `SELECT o_tenant FROM app_mp_empresas()`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// EmpresasStone lista as empresas com conexão da Stone ativa (CON-01; papel nitrous_sys, pela função app_stone_empresas).
func (s *Service) EmpresasStone(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.db.Sys.Query(ctx, `SELECT o_tenant FROM app_stone_empresas()`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Token devolve as credenciais abertas da conexão. Quando o acesso (OAuth) vence em menos de 10 minutos, renova antes, com a
// conexão travada (duas chamadas juntas renovam uma vez só). Se o provedor recusar a renovação, a conexão vira «reconectar» e o
// erro é ErrReconectar.
func (s *Service) Token(ctx context.Context, id uuid.UUID) (CredConexao, error) {
	return s.token(ctx, id, false)
}

// TokenRenovado é como Token, mas renova o acesso mesmo que ainda não tenha vencido (o provedor o recusou antes da hora).
func (s *Service) TokenRenovado(ctx context.Context, id uuid.UUID) (CredConexao, error) {
	return s.token(ctx, id, true)
}

func (s *Service) token(ctx context.Context, id uuid.UUID, forcar bool) (CredConexao, error) {
	p := authctx.Atual(ctx)
	var out CredConexao
	var reconectar bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := lerConexao(tx.QueryRow(ctx, `SELECT `+colsConexao+` FROM integracoes_conexoes WHERE id = $1 FOR UPDATE`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Conexão")
		}
		if err != nil {
			return err
		}
		out.Conexao = c
		if c.Estado == "desconectada" || c.Estado == "reconectar" {
			reconectar = true
			return nil
		}
		if s.cofre == nil {
			return apperr.Conflict("A chave de criptografia do servidor não está configurada.")
		}
		rows, err := tx.Query(ctx, `SELECT campo, cifrado, expira_em FROM integracoes_credenciais WHERE conexao_id = $1`, id)
		if err != nil {
			return err
		}
		cred := Credenciais{}
		var expira *time.Time
		for rows.Next() {
			var campo string
			var cif []byte
			var exp *time.Time
			if err := rows.Scan(&campo, &cif, &exp); err != nil {
				rows.Close()
				return err
			}
			v, err := s.cofre.abrir(p.TenantID.String(), id.String(), campo, cif)
			if err != nil {
				rows.Close()
				return apperr.Conflict("Não foi possível abrir as credenciais armazenadas. Conecte a conta novamente.")
			}
			cred[campo] = v
			if campo == "access_token" {
				expira = exp
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if oc, ok := s.conector(c.Provedor).(ConectorOAuth); ok && cred["refresh_token"] != "" && (forcar || (expira != nil && time.Until(*expira) < margemRenovacao)) {
			cx, cancela := context.WithTimeout(ctx, 15*time.Second)
			defer cancela()
			novo, exp, err := oc.Renovar(cx, cred, c.Ambiente)
			if errors.Is(err, ErrReautorizar) {
				if _, e := tx.Exec(ctx, `UPDATE integracoes_conexoes SET estado = 'reconectar', erro_codigo = 'renovar', erro_msg = 'A autorização venceu ou foi revogada: conecte a conta novamente.', updated_at = now(), saude_em = clock_timestamp() WHERE id = $1`, id); e != nil {
					return e
				}
				_ = s.evento(ctx, tx, &id, c.Provedor, "renovar", "falhou", "O serviço recusou a renovação da autorização")
				var loja *uuid.UUID
				if e := tx.QueryRow(ctx, `SELECT loja_id FROM integracoes_conexoes WHERE id = $1`, id).Scan(&loja); e != nil {
					return e
				}
				if e := avisarReconectar(ctx, tx, id, loja, c.Provedor, c.Apelido); e != nil {
					return e
				}
				reconectar = true
				return nil
			}
			if err != nil {
				return apperr.Conflict("Não foi possível renovar o acesso agora: " + err.Error())
			}
			if err := s.guardar(ctx, tx, p.TenantID, id, novo); err != nil {
				return err
			}
			if !exp.IsZero() {
				if _, err := tx.Exec(ctx, `UPDATE integracoes_credenciais SET expira_em = $2 WHERE conexao_id = $1 AND campo = 'access_token'`, id, exp); err != nil {
					return err
				}
			}
			for k, v := range novo {
				cred[k] = v
			}
		}
		out.Credenciais = cred
		return nil
	})
	if err != nil {
		return CredConexao{}, err
	}
	if reconectar {
		return out, ErrReconectar
	}
	return out, nil
}

// ConectorDe devolve o conector registrado (nil se não houver).
func (s *Service) ConectorDe(id string) Conector { return s.conector(id) }

// TokenAviso é o segredo do endereço de avisos da conexão (vazio sem a chave mestra).
func (s *Service) TokenAviso(provedor string, tenant, conexao uuid.UUID, rotacao int) string {
	return s.cofre.AssinarAviso(provedor, tenant.String(), conexao.String(), rotacao)
}
