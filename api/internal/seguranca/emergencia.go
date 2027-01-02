package seguranca

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/metricas"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
)

// PERM-26 (permissoes-v2.md §19): acesso de emergência (break-glass). A pessoa (o dono ou até 3 marcadas por ele) diz o motivo e prova o
// aplicativo autenticador; por 15 a 240 minutos (padrão 60) a sessão de tela dela vale «*» em todas as lojas, sem limites, escopo nem contexto
// (o iam entrega isso em Verify, a partir de users.emergencia_*). Nunca é silenciosa: alerta fixo a quem administra, cada requisição vira linha
// da trilha com emergencia = true, o fim gera relatório e a revisão de OUTRA pessoa fica pendente por 7 dias.
// Não relaxa a RLS, a aprovação do próprio pedido, chaves de API e OAuth/MCP (estes nunca entram em emergência). Sem uso, nada muda.
const (
	emergenciaMotivoMin  = 20
	emergenciaMotivoMax  = 500
	emergenciaPadraoMin  = 60
	emergenciaPrazoRev   = 7 * 24 * time.Hour
	emergenciaMaxPessoas = 3
	acaoEmergencia       = "acesso_emergencia"
)

// ProvaApp confere o código do aplicativo autenticador da pessoa logada (o iam.Service).
type ProvaApp interface {
	ProvarCodigoApp(ctx context.Context, codigo string) error
}

// ComProvaApp liga a prova do aplicativo autenticador (a montagem do app chama; o seguranca não importa o iam). Sem ela, a emergência não inicia.
func (s *Service) ComProvaApp(p ProvaApp) { s.provaApp = p }

// EmergenciaOperacao conta as requisições de uma operação feitas na emergência.
type EmergenciaOperacao struct {
	Operacao string `json:"operacao" doc:"Id da operação da API"`
	Total    int    `json:"total"`
}

// EmergenciaRelatorio é o que foi feito durante a emergência, montado ao encerrar a partir da trilha de acesso.
type EmergenciaRelatorio struct {
	Requisicoes int                  `json:"requisicoes"`
	Operacoes   []EmergenciaOperacao `json:"operacoes" doc:"As 30 operações mais usadas"`
}

// EmergenciaItem é um acesso de emergência.
type EmergenciaItem struct {
	ID              uuid.UUID            `json:"id"`
	UsuarioID       uuid.UUID            `json:"usuario_id"`
	UsuarioNome     string               `json:"usuario_nome"`
	Motivo          string               `json:"motivo"`
	Inicio          time.Time            `json:"inicio"`
	FimPrevisto     time.Time            `json:"fim_previsto"`
	EncerradoEm     *time.Time           `json:"encerrado_em,omitempty"`
	EncerradoPor    string               `json:"encerrado_por,omitempty" enum:"pessoa,prazo,"`
	RevisarAte      time.Time            `json:"revisar_ate"`
	RevisadoPor     *uuid.UUID           `json:"revisado_por,omitempty"`
	RevisadoPorNome string               `json:"revisado_por_nome,omitempty"`
	RevisadoEm      *time.Time           `json:"revisado_em,omitempty"`
	Revisao         string               `json:"revisao,omitempty"`
	Relatorio       *EmergenciaRelatorio `json:"relatorio,omitempty"`
	Ativa           bool                 `json:"ativa"`
	RevisaoPendente bool                 `json:"revisao_pendente" doc:"Encerrada e ainda sem a revisão de outra pessoa"`
}

// EmergenciaPagina é a lista de acessos de emergência.
type EmergenciaPagina struct {
	Items   []EmergenciaItem `json:"items"`
	Page    int              `json:"page"`
	PerPage int              `json:"per_page"`
	Total   int              `json:"total"`
}

// EmergenciaEstado é o que a tela de «Minha conta» precisa para oferecer (ou não) o botão e mostrar a faixa.
type EmergenciaEstado struct {
	Pode       bool            `json:"pode" doc:"A pessoa é o dono ou foi marcada para usar a emergência"`
	DuracaoMin int             `json:"duracao_min"`
	Atual      *EmergenciaItem `json:"atual,omitempty"`
}

// EmergenciaConfig é a escolha da empresa: a duração e quem, além do dono, pode usar.
type EmergenciaConfig struct {
	DuracaoMin int         `json:"duracao_min" minimum:"15" maximum:"240"`
	Pessoas    []uuid.UUID `json:"pessoas" maxItems:"3" doc:"Usuários que podem usar a emergência além do dono (no máximo 3)"`
	DonoID     uuid.UUID   `json:"dono_id"`
}

// EmergenciaIniciarIn é o pedido de emergência.
type EmergenciaIniciarIn struct {
	Motivo string `json:"motivo" minLength:"20" maxLength:"500" doc:"Motivo do acesso de emergência (20 caracteres ou mais)"`
	Codigo string `json:"codigo" minLength:"6" maxLength:"7" writeOnly:"true" doc:"Código de 6 dígitos do aplicativo autenticador"`
}

// EmergenciaRevisaoIn é a revisão de outra pessoa.
type EmergenciaRevisaoIn struct {
	Revisao string `json:"revisao" minLength:"20" maxLength:"1000" doc:"Itens conferidos e conclusão (20 caracteres ou mais)"`
}

// EmergenciaConfigIn é a escolha do dono.
type EmergenciaConfigIn struct {
	DuracaoMin int         `json:"duracao_min" minimum:"15" maximum:"240"`
	Pessoas    []uuid.UUID `json:"pessoas" maxItems:"3"`
}

const sqlDonoDaEmpresa = `coalesce((SELECT primeiro_acesso_user_id FROM tenants WHERE id = app_tenant()),
	(SELECT u.id FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.ativo AND '*' = ANY(g.permissoes) ORDER BY u.created_at, u.id LIMIT 1))`

type emergenciaCfg struct {
	duracao int
	pessoas []uuid.UUID
	dono    uuid.UUID
}

func lerEmergenciaCfg(ctx context.Context, tx pgx.Tx) (emergenciaCfg, error) {
	c := emergenciaCfg{duracao: emergenciaPadraoMin, pessoas: []uuid.UUID{}}
	err := tx.QueryRow(ctx, `SELECT `+sqlDonoDaEmpresa).Scan(&c.dono)
	if err != nil && err != pgx.ErrNoRows {
		return c, err
	}
	err = tx.QueryRow(ctx, `SELECT duracao_min, pessoas FROM acesso_emergencia_config`).Scan(&c.duracao, &c.pessoas)
	if err == pgx.ErrNoRows {
		return c, nil
	}
	return c, err
}

func (c emergenciaCfg) pode(u uuid.UUID) bool {
	return u != uuid.Nil && (u == c.dono || slices.Contains(c.pessoas, u))
}

const colunasEmergencia = `e.id, e.usuario_id, coalesce(u.nome, ''), e.motivo, e.inicio, e.fim_previsto, e.encerrado_em, coalesce(e.encerrado_por, ''), e.revisar_ate,
	e.revisado_por, coalesce(r.nome, ''), e.revisado_em, coalesce(e.revisao, ''), e.relatorio, now()`
const origemEmergencia = ` FROM acesso_emergencia e LEFT JOIN users u ON u.id = e.usuario_id LEFT JOIN users r ON r.id = e.revisado_por`

func lerEmergencia(row pgx.Row) (EmergenciaItem, error) {
	var it EmergenciaItem
	var rel *EmergenciaRelatorio
	var agora time.Time
	if err := row.Scan(&it.ID, &it.UsuarioID, &it.UsuarioNome, &it.Motivo, &it.Inicio, &it.FimPrevisto, &it.EncerradoEm, &it.EncerradoPor, &it.RevisarAte,
		&it.RevisadoPor, &it.RevisadoPorNome, &it.RevisadoEm, &it.Revisao, &rel, &agora); err != nil {
		return it, err
	}
	it.Relatorio = rel
	it.Ativa = it.EncerradoEm == nil && it.FimPrevisto.After(agora)
	it.RevisaoPendente = it.EncerradoEm != nil && it.RevisadoEm == nil
	return it, nil
}

func emergenciaDeCtx(ctx context.Context) (authctx.Principal, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return p, err
	}
	if p.Tipo != "usuario" || p.Canal == "mcp" {
		return p, apperr.ForbiddenCode("emergencia_so_pessoa", "O acesso de emergência é exclusivo do usuário, pela tela: chaves de API e agentes não entram em emergência.")
	}
	return p, nil
}

// IniciarEmergencia abre o acesso de emergência da pessoa logada.
func (s *Service) IniciarEmergencia(ctx context.Context, in EmergenciaIniciarIn) (EmergenciaItem, error) {
	p, err := emergenciaDeCtx(ctx)
	if err != nil {
		return EmergenciaItem{}, err
	}
	if p.AparelhoRestrito || p.EmailNaoConfirmado || p.FamiliaSessao == uuid.Nil {
		return EmergenciaItem{}, apperr.Forbidden("Confirme a conta e o aparelho para iniciar a emergência.")
	}
	motivo := strings.TrimSpace(in.Motivo)
	if n := utf8.RuneCountInString(motivo); n < emergenciaMotivoMin || n > emergenciaMotivoMax {
		return EmergenciaItem{}, apperr.Invalid(map[string]string{"motivo": fmt.Sprintf("Informe o motivo com %d a %d caracteres.", emergenciaMotivoMin, emergenciaMotivoMax)})
	}
	if p.EmergenciaID != uuid.Nil {
		return EmergenciaItem{}, apperr.Conflict("Você já está em acesso de emergência.")
	}
	var cfg emergenciaCfg
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { cfg, e = lerEmergenciaCfg(ctx, tx); return e }); err != nil {
		return EmergenciaItem{}, err
	}
	if !cfg.pode(p.UserID) {
		return EmergenciaItem{}, apperr.ForbiddenCode("emergencia_nao_permitida", "Somente o dono da empresa e os usuários autorizados por ele podem usar o acesso de emergência.")
	}
	if s.provaApp == nil {
		return EmergenciaItem{}, apperr.IndisponivelPrevisto("A verificação em duas etapas não está disponível no momento.", 30*time.Second)
	}
	if err := s.provaApp.ProvarCodigoApp(ctx, in.Codigo); err != nil { // quem pode, mas sem o app, não passa; o código errado conta no limite de sempre
		return EmergenciaItem{}, err
	}
	id := uuid.Must(uuid.NewV7())
	var out EmergenciaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ate time.Time
		var anterior *uuid.UUID
		var ocupada bool
		if err := tx.QueryRow(ctx, `SELECT emergencia_id, coalesce(emergencia_ate > now(), false) FROM users WHERE id = $1 FOR UPDATE`, p.UserID).Scan(&anterior, &ocupada); err != nil {
			return err
		}
		if ocupada {
			return apperr.Conflict("Você já está em acesso de emergência.")
		}
		if anterior != nil {
			if _, err := encerrarEmergencia(ctx, tx, *anterior, p, "prazo"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM acesso_emergencia_config FOR SHARE`); err != nil {
			return err
		}
		cfg, err := lerEmergenciaCfg(ctx, tx)
		if err != nil {
			return err
		}
		if !cfg.pode(p.UserID) {
			return apperr.Forbidden("A autorização de emergência foi revogada.")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO acesso_emergencia (id, usuario_id, motivo, fim_previsto, revisar_ate)
			VALUES ($1, $2, $3, now() + make_interval(mins => $4), now() + make_interval(secs => $5)) RETURNING fim_previsto`,
			id, p.UserID, motivo, cfg.duracao, emergenciaPrazoRev.Seconds()).Scan(&ate); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET emergencia_id = $2, emergencia_ate = $3, emergencia_familia=$4 WHERE id = $1`, p.UserID, id, ate, p.FamiliaSessao); err != nil {
			return err
		}
		// a trilha e o alerta andam na transação do ato: se um falhar, a emergência não nasce (nunca silenciosa)
		pe := p
		pe.EmergenciaID = id
		ectx := authctx.With(ctx, pe)
		if err := acessolog.Registrar(ectx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoEmergencia, Dominio: "seguranca.emergencia", Motivo: "iniciada", EntidadeID: id, Quantidade: acessolog.Quantidade(cfg.duracao)}); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, acaoEmergencia, id, "iniciada", map[string]any{"duracao_min": cfg.duracao}); err != nil {
			return err
		}
		texto := fmt.Sprintf("%s ativou o acesso de emergência por %d minutos (até %s). Motivo informado: %s", p.Nome, cfg.duracao, ate.In(br.Fuso).Format("02/01 15:04"), motivo)
		if _, err := Registrar(ctx, tx, Alerta{Tipo: EmergenciaAtivada, Chave: "emergencia:" + id.String(), UserID: p.UserID, IP: authctx.IP(ctx),
			Texto: texto, Detalhe: map[string]any{"emergencia_id": id, "duracao_min": cfg.duracao}}); err != nil {
			return err
		}
		out, err = lerEmergencia(tx.QueryRow(ctx, `SELECT `+colunasEmergencia+origemEmergencia+` WHERE e.id = $1`, id))
		return err
	})
	return out, err
}

// EncerrarEmergencia termina antes do prazo o acesso de emergência da pessoa logada.
func (s *Service) EncerrarEmergencia(ctx context.Context) (EmergenciaItem, error) {
	p, err := emergenciaDeCtx(ctx)
	if err != nil {
		return EmergenciaItem{}, err
	}
	var out EmergenciaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT emergencia_id FROM users WHERE id = $1 FOR UPDATE`, p.UserID).Scan(&id); err != nil {
			return err
		}
		if id == nil || *id != p.EmergenciaID {
			return apperr.Conflict("Você não está em acesso de emergência.")
		}
		var e error
		out, e = encerrarEmergencia(ctx, tx, *id, p, "pessoa")
		return e
	})
	return out, err
}

// encerrarEmergencia fecha a emergência id da pessoa p: limpa a sessão, monta o relatório pela trilha, grava a linha da trilha e avisa.
// Chamada pela pessoa e pela rotina de vencimento (com p montada em nome da pessoa). Idempotente.
func encerrarEmergencia(ctx context.Context, tx pgx.Tx, id uuid.UUID, p authctx.Principal, por string) (EmergenciaItem, error) {
	p.EmergenciaID = id
	ectx := authctx.With(ctx, p)
	var inicio time.Time
	var usuario uuid.UUID
	var encerrada *time.Time
	if err := tx.QueryRow(ctx, `SELECT inicio, usuario_id, encerrado_em FROM acesso_emergencia WHERE id = $1 FOR UPDATE`, id).Scan(&inicio, &usuario, &encerrada); err != nil {
		return EmergenciaItem{}, err
	}
	if encerrada == nil {
		rel := EmergenciaRelatorio{Operacoes: []EmergenciaOperacao{}}
		rows, err := tx.Query(ctx, `SELECT coalesce(motivo, ''), count(*)::int FROM acesso_log
			WHERE usuario_id = $1 AND emergencia AND evento = 'emergencia' AND criado_em >= $2 AND dominio <> 'seguranca.emergencia'
			GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 30`, usuario, inicio)
		if err != nil {
			return EmergenciaItem{}, err
		}
		for rows.Next() {
			var o EmergenciaOperacao
			if err := rows.Scan(&o.Operacao, &o.Total); err != nil {
				rows.Close()
				return EmergenciaItem{}, err
			}
			rel.Operacoes = append(rel.Operacoes, o)
			rel.Requisicoes += o.Total
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return EmergenciaItem{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE acesso_emergencia SET encerrado_em = now(), encerrado_por = $2, relatorio = $3 WHERE id = $1`, id, por, rel); err != nil {
			return EmergenciaItem{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET emergencia_id = NULL, emergencia_ate = NULL, emergencia_familia=NULL WHERE id = $1 AND emergencia_id = $2`, usuario, id); err != nil {
			return EmergenciaItem{}, err
		}
		if err := acessolog.Registrar(ectx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoEmergencia, Dominio: "seguranca.emergencia", Motivo: "encerrada_" + por, EntidadeID: id, Quantidade: acessolog.Quantidade(rel.Requisicoes)}); err != nil {
			return EmergenciaItem{}, err
		}
		if err := audit.Log(ctx, tx, acaoEmergencia, id, "encerrada", map[string]any{"por": por, "requisicoes": rel.Requisicoes}); err != nil {
			return EmergenciaItem{}, err
		}
		texto := fmt.Sprintf("O acesso de emergência de %s terminou (%s) com %d requisições. Outro administrador deve revisar o que foi feito em até 7 dias, em Segurança › Emergências.", p.Nome, map[string]string{"pessoa": "encerrado pelo próprio usuário", "prazo": "o tempo acabou"}[por], rel.Requisicoes)
		if _, err := Registrar(ctx, tx, Alerta{Tipo: EmergenciaEncerrada, Chave: "fim:" + id.String(), UserID: usuario, Texto: texto,
			Detalhe: map[string]any{"emergencia_id": id, "requisicoes": rel.Requisicoes, "operacoes": rel.Operacoes}}); err != nil {
			return EmergenciaItem{}, err
		}
	}
	return lerEmergencia(tx.QueryRow(ctx, `SELECT `+colunasEmergencia+origemEmergencia+` WHERE e.id = $1`, id))
}

// EmergenciaDaPessoa diz se a pessoa pode usar a emergência e como está a dela agora.
func (s *Service) EmergenciaDaPessoa(ctx context.Context) (EmergenciaEstado, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return EmergenciaEstado{}, err
	}
	var out EmergenciaEstado
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := lerEmergenciaCfg(ctx, tx)
		if err != nil {
			return err
		}
		out.DuracaoMin = cfg.duracao
		out.Pode = p.Tipo == "usuario" && p.Canal != "mcp" && !p.AparelhoRestrito && cfg.pode(p.UserID)
		if p.EmergenciaID == uuid.Nil {
			return nil
		}
		it, err := lerEmergencia(tx.QueryRow(ctx, `SELECT `+colunasEmergencia+origemEmergencia+` WHERE e.id=$2 AND e.usuario_id = $1 AND e.encerrado_em IS NULL AND e.fim_previsto > now() ORDER BY e.inicio DESC LIMIT 1`, p.UserID, p.EmergenciaID))
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		out.Atual = &it
		return nil
	})
	return out, err
}

// ListarEmergencias lista os acessos de emergência da empresa (config.seguranca); pendentes = só os encerrados sem revisão.
func (s *Service) ListarEmergencias(ctx context.Context, pendentes bool, page, perPage int) (EmergenciaPagina, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return EmergenciaPagina{}, err
	}
	jan := db.NovaJanela(page, perPage, 25, 100)
	out := EmergenciaPagina{Items: []EmergenciaItem{}, Page: jan.Page, PerPage: jan.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		filtro := ""
		if pendentes {
			filtro = ` WHERE e.encerrado_em IS NOT NULL AND e.revisado_em IS NULL`
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM acesso_emergencia e`+filtro).Scan(&out.Total); err != nil {
			return err
		}
		limite, args := jan.SQLParam(1)
		rows, err := tx.Query(ctx, `SELECT `+colunasEmergencia+origemEmergencia+filtro+` ORDER BY e.inicio DESC, e.id`+limite, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			it, err := lerEmergencia(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, it)
		}
		return rows.Err()
	})
	return out, err
}

// RevisarEmergencia registra a revisão de uma emergência já encerrada por OUTRA pessoa que audita (config.seguranca).
func (s *Service) RevisarEmergencia(ctx context.Context, id uuid.UUID, in EmergenciaRevisaoIn) (EmergenciaItem, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return EmergenciaItem{}, err
	}
	p := authctx.Atual(ctx)
	texto := strings.TrimSpace(in.Revisao)
	if n := utf8.RuneCountInString(texto); n < 20 || n > 1000 {
		return EmergenciaItem{}, apperr.Invalid(map[string]string{"revisao": "Descreva a revisão com 20 a 1000 caracteres."})
	}
	var out EmergenciaItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var usuario uuid.UUID
		var encerrada, revisada *time.Time
		if err := tx.QueryRow(ctx, `SELECT usuario_id, encerrado_em, revisado_em FROM acesso_emergencia WHERE id = $1 FOR UPDATE`, id).Scan(&usuario, &encerrada, &revisada); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Acesso de emergência não encontrado.")
			}
			return err
		}
		if usuario == p.DonoID() {
			return apperr.ForbiddenCode("revisao_propria", "O usuário que utilizou a emergência não pode revisá-la: solicite a outro administrador.")
		}
		if encerrada == nil {
			return apperr.Conflict("A emergência ainda está em andamento: revise após o término.")
		}
		if revisada != nil {
			return apperr.Conflict("Esta emergência já foi revisada.")
		}
		if _, err := tx.Exec(ctx, `UPDATE acesso_emergencia SET revisado_por = $2, revisado_em = now(), revisao = $3 WHERE id = $1`, id, p.DonoID(), texto); err != nil {
			return err
		}
		if err := acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoEmergencia, Dominio: "seguranca.emergencia", Motivo: "revisada", EntidadeID: id}); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, acaoEmergencia, id, "revisada", map[string]any{}); err != nil {
			return err
		}
		var e error
		out, e = lerEmergencia(tx.QueryRow(ctx, `SELECT `+colunasEmergencia+origemEmergencia+` WHERE e.id = $1`, id))
		return e
	})
	return out, err
}

// LerConfigEmergencia devolve a duração e as pessoas marcadas (dono e auditores).
func (s *Service) LerConfigEmergencia(ctx context.Context) (EmergenciaConfig, error) {
	p := authctx.Atual(ctx)
	var out EmergenciaConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := lerEmergenciaCfg(ctx, tx)
		if err != nil {
			return err
		}
		if c.dono != p.DonoID() && !perms.Has(ctx, PermVer) {
			return apperr.SemPermissao()
		}
		out = EmergenciaConfig{DuracaoMin: c.duracao, Pessoas: c.pessoas, DonoID: c.dono}
		return nil
	})
	return out, err
}

// SalvarConfigEmergencia grava a duração e quem pode usar. Só o dono escolhe quem; a pessoa marcada precisa ser ativa, da empresa e diferente do dono.
func (s *Service) SalvarConfigEmergencia(ctx context.Context, in EmergenciaConfigIn) (EmergenciaConfig, error) {
	p, err := emergenciaDeCtx(ctx)
	if err != nil {
		return EmergenciaConfig{}, err
	}
	if in.DuracaoMin < 15 || in.DuracaoMin > 240 {
		return EmergenciaConfig{}, apperr.Invalid(map[string]string{"duracao_min": "A duração deve ser de 15 a 240 minutos."})
	}
	pessoas := []uuid.UUID{}
	for _, u := range in.Pessoas {
		if !slices.Contains(pessoas, u) {
			pessoas = append(pessoas, u)
		}
	}
	if len(pessoas) > emergenciaMaxPessoas {
		return EmergenciaConfig{}, apperr.Invalid(map[string]string{"pessoas": "No máximo 3 usuários além do dono."})
	}
	var out EmergenciaConfig
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := lerEmergenciaCfg(ctx, tx)
		if err != nil {
			return err
		}
		if c.dono != p.UserID {
			return apperr.ForbiddenCode("emergencia_so_dono", "Somente o dono da empresa define quem pode usar o acesso de emergência.")
		}
		for _, u := range pessoas {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND ativo)`, u).Scan(&ok); err != nil {
				return err
			}
			if !ok || u == c.dono {
				return apperr.Invalid(map[string]string{"pessoas": "Selecione usuários ativos da empresa, além do dono."})
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO acesso_emergencia_config (duracao_min, pessoas, atualizado_por) VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id) DO UPDATE SET duracao_min = $1, pessoas = $2, atualizado_por = $3, atualizado_em = now()`, in.DuracaoMin, pessoas, p.UserID); err != nil {
			return err
		}
		if err := acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoPolitica, Dominio: "seguranca.emergencia", Motivo: "config_alterada", Quantidade: acessolog.Quantidade(len(pessoas))}); err != nil {
			return err
		}
		// o histórico só ganha linha quando a duração ou as pessoas mudam (REG-06A)
		if antes := c.pessoas; c.duracao != in.DuracaoMin || !mesmasPessoas(antes, pessoas) {
			if err := audit.Log(ctx, tx, "acesso_emergencia", p.TenantID, "alterada", map[string]any{
				"duracao_min": audit.Mudanca{De: c.duracao, Para: in.DuracaoMin},
				"pessoas":     audit.Mudanca{De: append([]uuid.UUID{}, antes...), Para: pessoas},
			}); err != nil {
				return err
			}
		}
		out = EmergenciaConfig{DuracaoMin: in.DuracaoMin, Pessoas: pessoas, DonoID: c.dono}
		return nil
	})
	return out, err
}

// mesmasPessoas compara as duas listas sem depender da ordem (nenhuma tem repetidos).
func mesmasPessoas(a, b []uuid.UUID) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(u uuid.UUID) bool { return !slices.Contains(b, u) })
}

// IniciarEmergencias liga a rotina do minuto: encerra as vencidas e cobra as revisões atrasadas.
func (s *Service) IniciarEmergencias(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "seguranca: emergências", Monitor: observ.MonitorIntervalo("seguranca-emergencias", time.Minute, 10, 5),
		AtrasoInicial: 15 * time.Second, Intervalo: time.Minute}, func(ctx context.Context) error {
		_, _, err := s.RodarEmergencias(ctx)
		return err
	})
}

// ---------- Rotina (vencimento e cobrança da revisão) ----------

// RodarEmergencias encerra as emergências cujo prazo passou (limpa a sessão, relatório, aviso) e cobra, uma vez por dia, as revisões com mais
// de 7 dias. O vencimento em si não depende da rotina: Verify já ignora emergencia_ate vencida. Devolve quantas encerrou e cobrou.
func (s *Service) RodarEmergencias(ctx context.Context) (encerradas, cobradas int, err error) {
	type alvo struct{ tenant, id, usuario uuid.UUID }
	var vencidas, atrasadas []alvo
	consulta := func(sql string, dest *[]alvo) error {
		rows, e := s.db.Sys.Query(ctx, sql)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var a alvo
			if e := rows.Scan(&a.tenant, &a.id, &a.usuario); e != nil {
				return e
			}
			*dest = append(*dest, a)
		}
		return rows.Err()
	}
	if err = consulta(`SELECT tenant_id, emergencia_id, id FROM users WHERE emergencia_id IS NOT NULL AND emergencia_ate <= now() LIMIT 200`, &vencidas); err != nil {
		return
	}
	if err = consulta(`SELECT tenant_id, id, usuario_id FROM acesso_emergencia WHERE encerrado_em IS NOT NULL AND revisado_em IS NULL AND revisar_ate <= now() LIMIT 200`, &atrasadas); err != nil {
		return
	}
	for _, a := range vencidas {
		pc := authctx.Principal{TenantID: a.tenant, UserID: a.usuario, LojasDe: a.usuario, Tipo: "usuario", Canal: "api", Nome: "Acesso de emergência (prazo)"}
		tctx := authctx.With(ctx, pc)
		e := s.db.Tx(tctx, func(tx pgx.Tx) error {
			nome, achou, err := db.NomeDe(tctx, tx, "users", a.usuario)
			if err != nil {
				return err
			}
			if !achou {
				return pgx.ErrNoRows
			}
			pc.Nome = nome
			_, err = encerrarEmergencia(tctx, tx, a.id, pc, "prazo")
			return err
		})
		if e != nil {
			slogErro(tctx, "encerrar a emergência vencida", e)
			continue
		}
		encerradas++
	}
	for _, a := range atrasadas {
		tctx := authctx.With(ctx, authctx.Principal{TenantID: a.tenant, Nome: "Segurança", Tipo: "sistema", Canal: "agendador"})
		e := s.db.Tx(tctx, func(tx pgx.Tx) error {
			_, err := Registrar(tctx, tx, Alerta{Tipo: EmergenciaSemRevisao, Chave: "revisao:" + a.id.String(), UserID: a.usuario,
				Texto: "Uma emergência excedeu 7 dias sem a revisão de outro administrador. Abra Segurança › Emergências e registre a revisão."})
			return err
		})
		if e != nil {
			slogErro(tctx, "cobrar a revisão da emergência", e)
			continue
		}
		cobradas++
	}
	return
}

// ColetarMetricas liga o medidor nitrous_emergencia_ativa (PERM-31): quantas pessoas estão em emergência agora, somando as empresas (sem rótulo de empresa).
func (s *Service) ColetarMetricas() {
	metricas.Registrar("emergencia", func(e *metricas.Escritor) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var n int
		if err := s.db.Sys.QueryRow(ctx, `SELECT count(*)::int FROM users WHERE emergencia_id IS NOT NULL AND emergencia_ate > now()`).Scan(&n); err != nil {
			slogErro(ctx, "contar as emergências ativas", err)
			return
		}
		e.Medidor("nitrous_emergencia_ativa", "Pessoas em acesso de emergência agora", float64(n))
	})
}
