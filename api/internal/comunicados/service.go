// Package comunicados é o comunicado do escritório para a equipe (LX-12): quem tem «comunicados.publicar» escolhe o público (todos,
// lojas, grupos de acesso ou pessoas), a equipe o recebe no sino (e no push, para quem aceitou), vê um card em destaque até ler
// (ou até confirmar a leitura, quando o comunicado exige) e o gestor acompanha quem leu e quando. Reaproveita o sino e o push do
// pacote notificacoes, os anexos do cadastros (entidade «comunicado») e as lojas e permissões de platform/perms.
package comunicados

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
)

const (
	PublicoTodos   = "todos"
	PublicoLojas   = "lojas"
	PublicoGrupos  = "grupos"
	PublicoPessoas = "pessoas"

	permPublicar = "comunicados.publicar"
	permVerTodos = "comunicados.ver_todos|comunicados.publicar"
	linkSino     = "/comunicados"
	maxAlvos     = 500
)

type Service struct {
	db     *db.DB
	avisos *notificacoes.Service
	push   sync.WaitGroup // pushes em segundo plano ainda em andamento
}

// AguardarPush espera os pushes em segundo plano terminarem (testes e encerramento do servidor).
func (s *Service) AguardarPush() { s.push.Wait() }

func NewService(d *db.DB, avisos *notificacoes.Service) *Service {
	return &Service{db: d, avisos: avisos}
}

// ComunicadoIn é o que o gestor escreve.
type ComunicadoIn struct {
	Titulo           string      `json:"titulo" minLength:"1" maxLength:"200"`
	Texto            string      `json:"texto" minLength:"1" maxLength:"5000"`
	ExigeConfirmacao bool        `json:"exige_confirmacao" doc:"A pessoa precisa confirmar a leitura: o card fica em destaque até ela confirmar"`
	Publico          string      `json:"publico" enum:"todos,lojas,grupos,pessoas" doc:"Quem recebe: todas as pessoas ativas, quem acessa as lojas, os grupos de acesso ou pessoas escolhidas"`
	AlvoIDs          []uuid.UUID `json:"alvo_ids,omitempty" required:"false" maxItems:"500" doc:"Ids das lojas, dos grupos ou das pessoas, conforme o público (vazio com «todos»)"`
}

// ComunicadoAnexo é o arquivo do comunicado (guardado em anexos; baixa por GET /anexos/{id}).
type ComunicadoAnexo struct {
	ID      uuid.UUID `json:"id"`
	Nome    string    `json:"nome"`
	Mime    string    `json:"mime"`
	Tamanho int64     `json:"tamanho"`
}

// Comunicado é a visão do gestor: o texto, o público e os números de leitura.
type Comunicado struct {
	ID               uuid.UUID         `json:"id"`
	Titulo           string            `json:"titulo"`
	Texto            string            `json:"texto"`
	ExigeConfirmacao bool              `json:"exige_confirmacao"`
	Publico          string            `json:"publico"`
	AlvoIDs          []uuid.UUID       `json:"alvo_ids"`
	AutorNome        string            `json:"autor_nome"`
	PublicadoEm      time.Time         `json:"publicado_em"`
	ArquivadoEm      *time.Time        `json:"arquivado_em,omitempty"`
	Destinatarios    int               `json:"destinatarios"`
	Lidos            int               `json:"lidos"`
	Confirmados      int               `json:"confirmados"`
	Anexos           []ComunicadoAnexo `json:"anexos"`
}

// ComunicadoRecebido é a visão de quem recebe.
type ComunicadoRecebido struct {
	ID               uuid.UUID         `json:"id"`
	Titulo           string            `json:"titulo"`
	Texto            string            `json:"texto"`
	ExigeConfirmacao bool              `json:"exige_confirmacao"`
	AutorNome        string            `json:"autor_nome"`
	PublicadoEm      time.Time         `json:"publicado_em"`
	LidoEm           *time.Time        `json:"lido_em,omitempty"`
	ConfirmadoEm     *time.Time        `json:"confirmado_em,omitempty"`
	Pendente         bool              `json:"pendente" doc:"Em destaque: ainda não lido (ou, se exige confirmação, ainda não confirmado)"`
	Anexos           []ComunicadoAnexo `json:"anexos"`
}

// LeituraComunicado é uma pessoa do público e o que ela já fez.
type LeituraComunicado struct {
	UserID       uuid.UUID  `json:"user_id"`
	Nome         string     `json:"nome"`
	Grupo        string     `json:"grupo"`
	LidoEm       *time.Time `json:"lido_em,omitempty"`
	ConfirmadoEm *time.Time `json:"confirmado_em,omitempty"`
}

type PaginaComunicados[T any] struct {
	Items   []T `json:"items"`
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
}

// FiltroComunicados das listas.
type FiltroComunicados struct {
	Pendentes     bool // recebidos: só os em destaque
	Arquivados    bool // gestão: os arquivados em vez dos ativos
	Page, PerPage int
}

// janela aplica a regra das listas (página a partir de 1, 20 por página, no máximo 100) e devolve a janela do SQL.
func (f *FiltroComunicados) janela() db.Janela {
	j := db.NovaJanela(f.Page, f.PerPage, 20, 100)
	f.Page, f.PerPage = j.Page, j.Per
	return j
}

func valida(in *ComunicadoIn) error {
	f := map[string]string{}
	in.Titulo, in.Texto = strings.TrimSpace(in.Titulo), strings.TrimSpace(in.Texto)
	if in.Titulo == "" {
		f["titulo"] = "Informe o título."
	}
	if in.Texto == "" {
		f["texto"] = "Escreva o comunicado."
	}
	switch in.Publico {
	case PublicoTodos:
		in.AlvoIDs = nil
	case PublicoLojas, PublicoGrupos, PublicoPessoas:
		if len(in.AlvoIDs) == 0 {
			f["alvo_ids"] = "Escolha " + map[string]string{PublicoLojas: "as lojas", PublicoGrupos: "os grupos", PublicoPessoas: "as pessoas"}[in.Publico] + "."
		}
	default:
		f["publico"] = "Público inválido."
	}
	if len(in.AlvoIDs) > maxAlvos {
		f["alvo_ids"] = "No máximo 500 destinos."
	}
	if len(f) > 0 {
		return apperr.Invalid(f)
	}
	return nil
}

// tabelaAlvo é a tabela cujos ids o público informa (o service confere que são da empresa).
var tabelaAlvo = map[string]string{PublicoLojas: "lojas", PublicoGrupos: "grupos_acesso", PublicoPessoas: "users"}

// confere garante que todos os ids do público existem na empresa (o RLS limita a consulta à empresa do contexto).
func confere(ctx context.Context, tx pgx.Tx, publico string, ids []uuid.UUID) ([]uuid.UUID, error) {
	if publico == PublicoTodos {
		return nil, nil
	}
	uniq := make([]uuid.UUID, 0, len(ids))
	vistos := map[uuid.UUID]bool{}
	for _, id := range ids {
		if !vistos[id] {
			vistos[id] = true
			uniq = append(uniq, id)
		}
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabelaAlvo[publico]+` WHERE id = ANY($1)`, uniq).Scan(&n); err != nil {
		return nil, err
	}
	if n != len(uniq) {
		return nil, apperr.Invalid(map[string]string{"alvo_ids": "Há destinos que não são desta empresa."})
	}
	return uniq, nil
}

// publico resolve o público em pessoas ativas. Quem tem «*» acessa todas as lojas (como no sino).
func publicoDe(ctx context.Context, tx pgx.Tx, publico string, ids []uuid.UUID) ([]uuid.UUID, error) {
	var sql string
	var args []any
	switch publico {
	case PublicoTodos:
		sql = `SELECT u.id FROM users u WHERE u.ativo`
	case PublicoLojas:
		sql = `SELECT u.id FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id
			WHERE u.ativo AND ('*' = ANY(g.permissoes) OR EXISTS (SELECT 1 FROM user_lojas ul WHERE ul.user_id = u.id AND ul.loja_id = ANY($1)))`
		args = []any{ids}
	case PublicoGrupos:
		sql = `SELECT u.id FROM users u WHERE u.ativo AND u.grupo_id = ANY($1)`
		args = []any{ids}
	default:
		sql = `SELECT u.id FROM users u WHERE u.ativo AND u.id = ANY($1)`
		args = []any{ids}
	}
	rows, err := tx.Query(ctx, sql+` ORDER BY u.id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// escopoGestor é o que um gestor alcança: com acesso a todas as lojas, a empresa toda; restrito a algumas lojas, só os comunicados que
// ele mesmo criou ou cujo público são lojas dele (nunca os da empresa toda, de grupos ou de pessoas de outros).
type escopoGestor struct {
	quem  uuid.UUID
	todas bool
	lojas []uuid.UUID
}

func escopoDoGestor(ctx context.Context, tx pgx.Tx) (escopoGestor, error) {
	pr := authctx.Atual(ctx)
	e := escopoGestor{quem: pr.LojasDe}
	if e.quem == uuid.Nil {
		e.quem = pr.UserID
	}
	lojas, todas, err := perms.Lojas(ctx, tx)
	e.todas, e.lojas = todas, lojas
	if e.lojas == nil {
		e.lojas = []uuid.UUID{}
	}
	return e, err
}

// cond devolve a condição (alias «c») e os argumentos, com os marcadores a partir de $ini.
func (e escopoGestor) cond(ini int) (string, []any) {
	n := strconv.Itoa(ini)
	return `($` + n + ` OR c.criado_por = $` + strconv.Itoa(ini+1) + ` OR (c.publico = 'lojas' AND c.alvo_ids <@ $` + strconv.Itoa(ini+2) + `::uuid[]))`, []any{e.todas, e.quem, e.lojas}
}

// PodeGerir diz se quem está no contexto gere o comunicado (ver_todos ou publicar, dentro do alcance das lojas dele). Serve aos anexos.
func PodeGerir(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	if pr := authctx.Atual(ctx); !pr.Can("comunicados.ver_todos") && !pr.Can(permPublicar) {
		return false, nil
	}
	e, err := escopoDoGestor(ctx, tx)
	if err != nil {
		return false, err
	}
	c, args := e.cond(2)
	var ok bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM comunicados c WHERE c.id = $1 AND `+c+`)`, append([]any{id}, args...)...).Scan(&ok)
	return ok, err
}

// Publicar grava o comunicado, fixa o público (uma linha por pessoa), põe o aviso no sino de cada uma e manda o push a quem aceitou.
func (s *Service) Publicar(ctx context.Context, in ComunicadoIn) (Comunicado, error) {
	if err := perms.Require(ctx, permPublicar); err != nil {
		return Comunicado{}, err
	}
	if err := valida(&in); err != nil {
		return Comunicado{}, err
	}
	pr := authctx.Atual(ctx)
	autor := pr.LojasDe
	if autor == uuid.Nil {
		autor = pr.UserID
	}
	if autor == uuid.Nil {
		return Comunicado{}, apperr.Forbidden("O comunicado precisa de uma pessoa como autora.")
	}
	id := uuid.Must(uuid.NewV7())
	var out Comunicado
	var avisadas []uuid.UUID
	var agora time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// quem só acessa algumas lojas publica só para elas (nunca para a empresa toda, grupos ou pessoas de outras lojas)
		_, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		if !todas {
			if in.Publico != PublicoLojas {
				return apperr.Forbidden("Com acesso a apenas algumas lojas, você só publica comunicado para as suas lojas.")
			}
			for _, l := range in.AlvoIDs {
				if err := perms.RequireLoja(ctx, tx, l); err != nil {
					return err
				}
			}
		}
		alvos, err := confere(ctx, tx, in.Publico, in.AlvoIDs)
		if err != nil {
			return err
		}
		pessoas, err := publicoDe(ctx, tx, in.Publico, alvos)
		if err != nil {
			return err
		}
		if len(pessoas) == 0 {
			return apperr.Invalid(map[string]string{"alvo_ids": "Nenhuma pessoa ativa recebe este comunicado."})
		}
		if alvos == nil {
			alvos = []uuid.UUID{}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO comunicados (id, tenant_id, titulo, texto, exige_confirmacao, publico, alvo_ids, criado_por)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7) RETURNING publicado_em`, id, in.Titulo, in.Texto, in.ExigeConfirmacao, in.Publico, alvos, autor).Scan(&agora); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO comunicado_destinatarios (tenant_id, comunicado_id, user_id) SELECT app_tenant(), $1, unnest($2::uuid[])`, id, pessoas); err != nil {
			return err
		}
		avisadas, err = notificacoes.GravarAvisosLoteTx(ctx, tx, pessoas, notificacoes.NovoAviso{EventoID: id, Tipo: notificacoes.ComunicadoAviso, Titulo: in.Titulo, Texto: in.Texto,
			Link: linkSino, Quando: agora, Categoria: notificacoes.CatComunicados, Importancia: notificacoes.ImpAtencao})
		if err != nil {
			return err
		}
		out = Comunicado{ID: id, Titulo: in.Titulo, Texto: in.Texto, ExigeConfirmacao: in.ExigeConfirmacao, Publico: in.Publico, AlvoIDs: alvos, PublicadoEm: agora,
			Destinatarios: len(pessoas), Anexos: []ComunicadoAnexo{}}
		out.AutorNome, _, _ = db.NomeDe(ctx, tx, "users", autor) // só enfeita a resposta: sem nome, o campo fica vazio
		return audit.Log(ctx, tx, "comunicado", id, "publicado", map[string]any{"titulo": in.Titulo, "publico": in.Publico, "destinatarios": len(pessoas), "exige_confirmacao": in.ExigeConfirmacao})
	})
	if err != nil {
		return Comunicado{}, err
	}
	// O push não segura a resposta de quem publica: segue em segundo plano, na mesma empresa, sem o cancelamento do pedido HTTP.
	bg := context.WithoutCancel(ctx)
	s.push.Add(1)
	jobs.Go(bg, "comunicados: push", func() {
		defer s.push.Done()
		s.avisos.Empurrar(bg, avisadas, notificacoes.Empurrao{Categoria: notificacoes.CatComunicados, Titulo: in.Titulo, Texto: in.Texto, Link: linkSino, Tag: "comunicado-" + id.String(), Urgencia: "normal"})
	})
	return out, nil
}

func anexosDe(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]ComunicadoAnexo, error) {
	out := map[uuid.UUID][]ComunicadoAnexo{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT entidade_id, id, nome, mime, tamanho FROM anexos WHERE entidade = 'comunicado' AND entidade_id = ANY($1) ORDER BY created_at`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c uuid.UUID
		var a ComunicadoAnexo
		if err := rows.Scan(&c, &a.ID, &a.Nome, &a.Mime, &a.Tamanho); err != nil {
			return nil, err
		}
		out[c] = append(out[c], a)
	}
	return out, rows.Err()
}

// Gestao lista os comunicados da empresa com os números de leitura (quem tem comunicados.ver_todos ou publicar).
func (s *Service) Gestao(ctx context.Context, f FiltroComunicados) (PaginaComunicados[Comunicado], error) {
	if err := perms.Require(ctx, permVerTodos); err != nil {
		return PaginaComunicados[Comunicado]{}, err
	}
	j := f.janela()
	out := PaginaComunicados[Comunicado]{Items: []Comunicado{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		arq := "c.arquivado_em IS NULL"
		if f.Arquivados {
			arq = "c.arquivado_em IS NOT NULL"
		}
		esc, err := escopoDoGestor(ctx, tx)
		if err != nil {
			return err
		}
		cond, cargs := esc.cond(1)
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM comunicados c WHERE `+arq+` AND `+cond, cargs...).Scan(&out.Total); err != nil {
			return err
		}
		cond, cargs = esc.cond(3)
		arq += " AND " + cond
		lim, largs := j.SQLParam(1)
		rows, err := tx.Query(ctx, `SELECT c.id, c.titulo, c.texto, c.exige_confirmacao, c.publico, c.alvo_ids, coalesce(u.nome, ''), c.publicado_em, c.arquivado_em,
				count(d.user_id), count(d.lido_em), count(d.confirmado_em)
			FROM comunicados c LEFT JOIN users u ON u.id = c.criado_por LEFT JOIN comunicado_destinatarios d ON d.comunicado_id = c.id
			WHERE `+arq+` GROUP BY c.id, u.nome ORDER BY c.publicado_em DESC, c.id DESC`+lim, append(largs, cargs...)...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Comunicado, error) {
			var c Comunicado
			err := r.Scan(&c.ID, &c.Titulo, &c.Texto, &c.ExigeConfirmacao, &c.Publico, &c.AlvoIDs, &c.AutorNome, &c.PublicadoEm, &c.ArquivadoEm, &c.Destinatarios, &c.Lidos, &c.Confirmados)
			return c, err
		})
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(out.Items))
		for i, c := range out.Items {
			ids[i] = c.ID
		}
		an, err := anexosDe(ctx, tx, ids)
		if err != nil {
			return err
		}
		for i := range out.Items {
			out.Items[i].Anexos = append([]ComunicadoAnexo{}, an[out.Items[i].ID]...)
			if out.Items[i].AlvoIDs == nil {
				out.Items[i].AlvoIDs = []uuid.UUID{}
			}
		}
		return nil
	})
	return out, err
}

// Leituras diz, pessoa por pessoa, quem leu e confirmou o comunicado e quando (gestão).
func (s *Service) Leituras(ctx context.Context, id uuid.UUID) ([]LeituraComunicado, error) {
	if err := perms.Require(ctx, permVerTodos); err != nil {
		return nil, err
	}
	out := []LeituraComunicado{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		existe, err := PodeGerir(ctx, tx, id)
		if err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Comunicado")
		}
		rows, err := tx.Query(ctx, `SELECT d.user_id, u.nome, coalesce(g.nome, ''), d.lido_em, d.confirmado_em
			FROM comunicado_destinatarios d JOIN users u ON u.id = d.user_id LEFT JOIN grupos_acesso g ON g.id = u.grupo_id
			WHERE d.comunicado_id = $1 ORDER BY (d.confirmado_em IS NULL), (d.lido_em IS NULL), u.nome`, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[LeituraComunicado])
		return err
	})
	return out, err
}

// Arquivar tira o comunicado do sino e dos cards (os registros de leitura ficam). Desarquivar desfaz.
func (s *Service) Arquivar(ctx context.Context, id uuid.UUID, arquivar bool) error {
	if err := perms.Require(ctx, permPublicar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		esc, err := escopoDoGestor(ctx, tx)
		if err != nil {
			return err
		}
		var tag pgx.Row
		if arquivar {
			cond, cargs := esc.cond(3)
			tag = tx.QueryRow(ctx, `UPDATE comunicados c SET arquivado_em = coalesce(arquivado_em, now()), arquivado_por = coalesce(arquivado_por, $2) WHERE c.id = $1 AND `+cond+` RETURNING c.id`, append([]any{id, esc.quem}, cargs...)...)
		} else {
			cond, cargs := esc.cond(2)
			tag = tx.QueryRow(ctx, `UPDATE comunicados c SET arquivado_em = NULL, arquivado_por = NULL WHERE c.id = $1 AND `+cond+` RETURNING c.id`, append([]any{id}, cargs...)...)
		}
		var x uuid.UUID
		if err := tag.Scan(&x); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Comunicado")
			}
			return err
		}
		acao := "desarquivado"
		if arquivar {
			acao = "arquivado"
			// o aviso sai do selo do sino de quem ainda não o tinha lido (a lista do sino guarda o histórico)
			if _, err := tx.Exec(ctx, `UPDATE notificacoes SET lida_em = now() WHERE evento_id = $1 AND lida_em IS NULL`, id); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "comunicado", id, acao, nil)
	})
}

// Recebidos lista os comunicados que a pessoa logada recebeu (os arquivados saem), os pendentes primeiro.
func (s *Service) Recebidos(ctx context.Context, f FiltroComunicados) (PaginaComunicados[ComunicadoRecebido], error) {
	_, dono, err := notificacoes.Dono(ctx)
	if err != nil {
		return PaginaComunicados[ComunicadoRecebido]{}, err
	}
	j := f.janela()
	out := PaginaComunicados[ComunicadoRecebido]{Items: []ComunicadoRecebido{}, Page: f.Page, PerPage: f.PerPage}
	const pendente = `(CASE WHEN c.exige_confirmacao THEN d.confirmado_em IS NULL ELSE d.lido_em IS NULL END)`
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		onde := `d.user_id = $1 AND c.arquivado_em IS NULL`
		if f.Pendentes {
			onde += ` AND ` + pendente
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM comunicado_destinatarios d JOIN comunicados c ON c.id = d.comunicado_id WHERE `+onde, dono).Scan(&out.Total); err != nil {
			return err
		}
		lim, largs := j.SQLParam(2)
		rows, err := tx.Query(ctx, `SELECT c.id, c.titulo, c.texto, c.exige_confirmacao, coalesce(u.nome, ''), c.publicado_em, d.lido_em, d.confirmado_em, `+pendente+`
			FROM comunicado_destinatarios d JOIN comunicados c ON c.id = d.comunicado_id LEFT JOIN users u ON u.id = c.criado_por
			WHERE `+onde+` ORDER BY `+pendente+` DESC, c.publicado_em DESC, c.id DESC`+lim, append([]any{dono}, largs...)...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ComunicadoRecebido, error) {
			var c ComunicadoRecebido
			err := r.Scan(&c.ID, &c.Titulo, &c.Texto, &c.ExigeConfirmacao, &c.AutorNome, &c.PublicadoEm, &c.LidoEm, &c.ConfirmadoEm, &c.Pendente)
			return c, err
		})
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(out.Items))
		for i, c := range out.Items {
			ids[i] = c.ID
		}
		an, err := anexosDe(ctx, tx, ids)
		if err != nil {
			return err
		}
		for i := range out.Items {
			out.Items[i].Anexos = append([]ComunicadoAnexo{}, an[out.Items[i].ID]...)
		}
		return nil
	})
	return out, err
}

// Ler marca o comunicado como lido pela pessoa logada (idempotente) e apaga o aviso dele do selo do sino.
func (s *Service) Ler(ctx context.Context, id uuid.UUID) error { return s.marcar(ctx, id, false) }

// Confirmar confirma a leitura (só nos comunicados que exigem); vale também como lido.
func (s *Service) Confirmar(ctx context.Context, id uuid.UUID) error { return s.marcar(ctx, id, true) }

func (s *Service) marcar(ctx context.Context, id uuid.UUID, confirmar bool) error {
	if err := notificacoes.SessaoDaPessoa(ctx); err != nil {
		return err
	}
	_, dono, err := notificacoes.Dono(ctx)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var exige bool
		err := tx.QueryRow(ctx, `SELECT c.exige_confirmacao FROM comunicado_destinatarios d JOIN comunicados c ON c.id = d.comunicado_id
			WHERE d.comunicado_id = $1 AND d.user_id = $2 AND c.arquivado_em IS NULL`, id, dono).Scan(&exige)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Comunicado")
		}
		if err != nil {
			return err
		}
		if confirmar && !exige {
			return apperr.InvalidMsg("Este comunicado não pede confirmação de leitura.")
		}
		if _, err := tx.Exec(ctx, `UPDATE comunicado_destinatarios SET lido_em = coalesce(lido_em, now()), confirmado_em = CASE WHEN $3 THEN coalesce(confirmado_em, now()) ELSE confirmado_em END
			WHERE comunicado_id = $1 AND user_id = $2`, id, dono, confirmar); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE notificacoes SET lida_em = now() WHERE user_id = $1 AND evento_id = $2 AND lida_em IS NULL`, dono, id); err != nil {
			return err
		}
		if confirmar {
			return audit.Log(ctx, tx, "comunicado", id, "leitura_confirmada", nil)
		}
		return nil
	})
}

// Opcao é um destino possível do público (loja, grupo de acesso ou pessoa).
type Opcao struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Grupo string    `json:"grupo,omitempty" doc:"Das pessoas: o grupo de acesso"`
}

// Opcoes são os destinos que o formulário oferece: as lojas a que o gestor tem acesso, os grupos de acesso e as pessoas ativas.
type Opcoes struct {
	Lojas   []Opcao `json:"lojas"`
	Grupos  []Opcao `json:"grupos"`
	Pessoas []Opcao `json:"pessoas"`
	// Todos é falso quando o gestor só acessa algumas lojas: ele publica só para elas.
	Todos bool `json:"todos"`
}

// OpcoesDoPublico lista os destinos para o formulário de novo comunicado.
func (s *Service) OpcoesDoPublico(ctx context.Context) (Opcoes, error) {
	if err := perms.Require(ctx, permPublicar); err != nil {
		return Opcoes{}, err
	}
	out := Opcoes{Lojas: []Opcao{}, Grupos: []Opcao{}, Pessoas: []Opcao{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ids, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		out.Todos = todas
		ler := func(sql string, args ...any) ([]Opcao, error) {
			rows, err := tx.Query(ctx, sql, args...)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Opcao, error) {
				var o Opcao
				return o, r.Scan(&o.ID, &o.Nome, &o.Grupo)
			})
		}
		if out.Lojas, err = ler(`SELECT id, nome, '' FROM lojas WHERE ativo AND ($1 OR id = ANY($2)) ORDER BY nome`, todas, ids); err != nil {
			return err
		}
		if !todas {
			return nil
		}
		if out.Grupos, err = ler(`SELECT id, nome, '' FROM grupos_acesso ORDER BY nome`); err != nil {
			return err
		}
		out.Pessoas, err = ler(`SELECT u.id, u.nome, coalesce(g.nome, '') FROM users u LEFT JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.ativo ORDER BY u.nome`)
		return err
	})
	return out, err
}
