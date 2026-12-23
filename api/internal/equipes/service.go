// Package equipes é a árvore de equipes da empresa (PERM-04, docs/modulos/permissoes-v2.md §5.3): equipes com subequipes,
// integrantes (membro ou supervisor) e o fechamento que diz quem está debaixo de quem. Quem supervisiona uma equipe alcança,
// no escopo «equipe» das permissões que já tem, os integrantes dela e de todas as subequipes (GeridasDe e SubordinadosDe,
// que o motor de acesso e as listas por escopo consomem). Ser supervisor não dá permissão nenhuma.
package equipes

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
)

const (
	permVer   = "config.equipes.ver|config.equipes"
	permGerir = "config.equipes"

	PapelMembro     = "membro"
	PapelSupervisor = "supervisor"

	entidadeAuditoria = "equipe"
	msgNomeRepetido   = "Já existe uma equipe com este nome."
	msgCiclo          = "Uma equipe não pode ficar dentro dela mesma nem de uma das subequipes dela."
)

// Entidade do catálogo de ConferirIds: equipes da empresa (a RLS esconde as de outra empresa).
var entidadeEquipe = db.RegistrarEntidade("equipes", "equipes", "")

type Service struct {
	db *db.DB
	// Agora existe para os testes fixarem o «hoje» da vigência dos integrantes.
	Agora func() time.Time
}

func New(d *db.DB) *Service { return &Service{db: d, Agora: time.Now} }

// PessoaEquipe é uma pessoa (usuário) numa lista de equipes.
type PessoaEquipe struct {
	UsuarioID uuid.UUID `json:"usuario_id"`
	Nome      string    `json:"nome"`
}

// Equipe é um nó da árvore; a lista vem plana e quem mostra monta a árvore pelo pai_id.
type Equipe struct {
	ID           uuid.UUID      `json:"id"`
	Nome         string         `json:"nome"`
	LojaID       *uuid.UUID     `json:"loja_id"`
	PaiID        *uuid.UUID     `json:"pai_id"`
	Ativa        bool           `json:"ativa"`
	Profundidade int            `json:"profundidade" doc:"Quantas equipes há acima desta (0 = raiz)"`
	Membros      int            `json:"membros" doc:"Integrantes com o papel «membro» (os supervisores vêm em «supervisores»)"`
	Supervisores []PessoaEquipe `json:"supervisores"`
	AtualizadoEm time.Time      `json:"atualizado_em" doc:"Versão da equipe: envie em «versao» ao editar ou mover"`
}

// IntegranteEquipe é uma linha de equipe_membros com o nome da pessoa.
type IntegranteEquipe struct {
	UsuarioID uuid.UUID `json:"usuario_id"`
	Nome      string    `json:"nome"`
	Papel     string    `json:"papel" enum:"membro,supervisor"`
	Desde     *string   `json:"desde" format:"date" doc:"Primeiro dia de vigência (vazio = desde sempre)"`
	Ate       *string   `json:"ate" format:"date" doc:"Último dia de vigência (vazio = sem fim)"`
}

type EquipeDetalhe struct {
	Equipe
	Integrantes []IntegranteEquipe `json:"integrantes"`
}

// UsuarioEquipe é um usuário ativo que pode entrar numa equipe.
type UsuarioEquipe struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

type EquipeInput struct {
	Nome   string     `json:"nome" minLength:"2" maxLength:"80" doc:"Nome da equipe (2 a 80 caracteres), único na empresa"`
	LojaID *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Loja da equipe (opcional)"`
	PaiID  *uuid.UUID `json:"pai_id,omitempty" required:"false" doc:"Equipe de cima; omitido = equipe de primeiro nível"`
	Ativa  *bool      `json:"ativa,omitempty" required:"false" doc:"Omitido = ativa"`
}

// EquipeEdicao troca os dados da equipe: nome, loja e pai são os do corpo (pai_id omitido leva a equipe para o primeiro nível);
// «ativa» omitido mantém o valor atual.
type EquipeEdicao struct {
	edicao.Precondicao
	EquipeInput
}

// MoverEquipe muda só o pai: pai_id nulo ou omitido leva a equipe (com as subequipes) para o primeiro nível.
type MoverEquipe struct {
	edicao.Precondicao
	PaiID *uuid.UUID `json:"pai_id,omitempty" required:"false" doc:"Nova equipe de cima; omitido = primeiro nível"`
}

type IntegranteInput struct {
	UsuarioID uuid.UUID `json:"usuario_id" doc:"Usuário ativo da empresa"`
	Papel     string    `json:"papel" enum:"membro,supervisor"`
	Desde     *string   `json:"desde,omitempty" required:"false" format:"date"`
	Ate       *string   `json:"ate,omitempty" required:"false" format:"date"`
}

func (s *Service) hoje() string { return br.DataEm(s.Agora()) }

func nomeDaEquipe(f apperr.Fields, s string) string {
	nome := strings.TrimSpace(s)
	if n := len([]rune(nome)); n < 2 || n > 80 {
		f.Add("nome", "Informe um nome entre 2 e 80 caracteres.")
	}
	f.SemControle("nome", nome)
	return nome
}

// travarArvore serializa as mudanças da árvore da empresa (a mesma trava do gatilho app_equipes_ciclo).
func travarArvore(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('equipes_fecho:' || app_tenant()::text, 0))`)
	return err
}

// noDaArvore: o comum das telas e do MCP (id, nome, loja, pai, ativa, versão, quantos membros, quantas equipes acima).
const colunasEquipe = `e.id, e.nome, e.loja_id, e.pai_id, e.ativa, e.updated_at,
	(SELECT count(*) FROM equipes_fecho f WHERE f.descendente_id = e.id AND f.ancestral_id <> e.id)::int,
	(SELECT count(*) FROM equipe_membros m WHERE m.equipe_id = e.id AND m.papel = 'membro')::int`

func lerEquipes(ctx context.Context, tx pgx.Tx, onde string, args ...any) ([]Equipe, error) {
	// x:ok sql: predicados fixos de lerEquipes, valores em args
	rows, err := tx.Query(ctx, `SELECT `+colunasEquipe+` FROM equipes e `+onde+` ORDER BY lower(e.nome), e.id`, args...)
	if err != nil {
		return nil, err
	}
	out := []Equipe{}
	porID := map[uuid.UUID]int{}
	for rows.Next() {
		var e Equipe
		if err := rows.Scan(&e.ID, &e.Nome, &e.LojaID, &e.PaiID, &e.Ativa, &e.AtualizadoEm, &e.Profundidade, &e.Membros); err != nil {
			rows.Close()
			return nil, err
		}
		e.Supervisores = []PessoaEquipe{}
		porID[e.ID] = len(out)
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]uuid.UUID, 0, len(out))
	for _, e := range out {
		ids = append(ids, e.ID)
	}
	sup, err := tx.Query(ctx, `SELECT m.equipe_id, u.id, u.nome FROM equipe_membros m JOIN users u ON u.id = m.usuario_id
		WHERE m.papel = 'supervisor' AND m.equipe_id = ANY($1) ORDER BY lower(u.nome), u.id`, ids)
	if err != nil {
		return nil, err
	}
	defer sup.Close()
	for sup.Next() {
		var eq uuid.UUID
		var p PessoaEquipe
		if err := sup.Scan(&eq, &p.UsuarioID, &p.Nome); err != nil {
			return nil, err
		}
		out[porID[eq]].Supervisores = append(out[porID[eq]].Supervisores, p)
	}
	return out, sup.Err()
}

// Listar devolve as equipes da empresa (planas, por nome). geridaPor, quando informado, deixa só as equipes que essa pessoa
// gerencia, direta ou por uma equipe de cima (o mesmo conjunto de GeridasDe).
func (s *Service) Listar(ctx context.Context, geridaPor *uuid.UUID) ([]Equipe, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return nil, err
	}
	var out []Equipe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		if geridaPor == nil {
			out, err = lerEquipes(ctx, tx, `WHERE (e.loja_id IS NULL OR NOT $1::boolean OR e.loja_id = ANY($2))`, restrito, lojas)
			return err
		}
		ids, err := s.GeridasDe(ctx, tx, *geridaPor)
		if err != nil {
			return err
		}
		out, err = lerEquipes(ctx, tx, `WHERE e.id = ANY($1) AND (e.loja_id IS NULL OR NOT $2::boolean OR e.loja_id = ANY($3))`, ids, restrito, lojas)
		return err
	})
	return out, err
}

func (s *Service) detalhe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (EquipeDetalhe, error) {
	eq, err := lerEquipes(ctx, tx, `WHERE e.id = $1`, id)
	if err != nil {
		return EquipeDetalhe{}, err
	}
	if len(eq) == 0 {
		return EquipeDetalhe{}, apperr.NotFound("Equipe")
	}
	if err := perms.RequireLojaOpcional(ctx, tx, eq[0].LojaID); err != nil {
		return EquipeDetalhe{}, err
	}
	d := EquipeDetalhe{Equipe: eq[0], Integrantes: []IntegranteEquipe{}}
	rows, err := tx.Query(ctx, `SELECT m.usuario_id, u.nome, m.papel, to_char(m.desde, 'YYYY-MM-DD'), to_char(m.ate, 'YYYY-MM-DD')
		FROM equipe_membros m JOIN users u ON u.id = m.usuario_id WHERE m.equipe_id = $1 ORDER BY lower(u.nome), u.id, m.papel`, id)
	if err != nil {
		return EquipeDetalhe{}, err
	}
	d.Integrantes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[IntegranteEquipe])
	return d, err
}

func (s *Service) Obter(ctx context.Context, id uuid.UUID) (EquipeDetalhe, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return EquipeDetalhe{}, err
	}
	var d EquipeDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		d, err = s.detalhe(ctx, tx, id)
		return err
	})
	return d, err
}

// Usuarios lista quem pode entrar numa equipe: os usuários ativos da empresa.
func (s *Service) Usuarios(ctx context.Context) ([]UsuarioEquipe, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return nil, err
	}
	var out []UsuarioEquipe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome FROM users WHERE ativo ORDER BY lower(nome), id`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[UsuarioEquipe])
		return err
	})
	if out == nil {
		out = []UsuarioEquipe{}
	}
	return out, err
}

// conferirPaiELoja é o `confere` da equipe: loja e pai são da empresa, a loja é uma a que quem grava tem acesso, e o pai não é a
// própria equipe nem uma descendente dela (id = uuid.Nil na criação, quando não há ciclo possível).
func conferirPaiELoja(ctx context.Context, tx pgx.Tx, f apperr.Fields, id uuid.UUID, loja, pai, paiAtual *uuid.UUID) error {
	if loja != nil {
		if err := db.ConferirIds(ctx, tx, f, "loja_id", db.Lojas, "Loja inválida.", *loja); err != nil {
			return err
		}
		if f["loja_id"] == "" {
			if err := perms.RequireLoja(ctx, tx, *loja); err != nil {
				return err
			}
		}
	}
	if pai == nil {
		return nil
	}
	if err := db.ConferirIds(ctx, tx, f, "pai_id", entidadeEquipe, "Equipe de cima inválida.", *pai); err != nil {
		return err
	}
	if f["pai_id"] != "" {
		return nil
	}
	if paiAtual == nil || *paiAtual != *pai { // manter a equipe de cima que já estava não pede a loja dela
		var lojaPai *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM equipes WHERE id = $1`, *pai).Scan(&lojaPai); err != nil {
			return err
		}
		if err := perms.RequireLojaOpcional(ctx, tx, lojaPai); err != nil {
			return err
		}
	}
	if id == uuid.Nil {
		return nil
	}
	var ciclo bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM equipes_fecho WHERE ancestral_id = $1 AND descendente_id = $2)`, id, *pai).Scan(&ciclo); err != nil {
		return err
	}
	if ciclo {
		f.Add("pai_id", msgCiclo)
	}
	return nil
}

// erroDeGravacao troca o que o banco recusa (nome repetido, ciclo pego pelo gatilho) pelo erro de campo.
func erroDeGravacao(err error) error {
	if db.Violou(err, db.PGEquipeCiclo) {
		return apperr.Invalid(map[string]string{"pai_id": msgCiclo})
	}
	return db.UnicaEmCampo(err, "nome", msgNomeRepetido, "equipes_nome_uq")
}

func (s *Service) Criar(ctx context.Context, in EquipeInput) (EquipeDetalhe, error) {
	if err := perms.Require(ctx, permGerir); err != nil {
		return EquipeDetalhe{}, err
	}
	f := apperr.Fields{}
	nome := nomeDaEquipe(f, in.Nome)
	if err := f.Err(); err != nil {
		return EquipeDetalhe{}, err
	}
	var d EquipeDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarArvore(ctx, tx); err != nil {
			return err
		}
		if err := conferirPaiELoja(ctx, tx, f, uuid.Nil, in.LojaID, in.PaiID, nil); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		ativa := in.Ativa == nil || *in.Ativa
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO equipes (id, nome, loja_id, pai_id, ativa) VALUES ($1, $2, $3, $4, $5)`, id, nome, in.LojaID, in.PaiID, ativa); err != nil {
			return erroDeGravacao(err)
		}
		if err := audit.Log(ctx, tx, entidadeAuditoria, id, "criar", map[string]any{"nome": nome, "pai_id": in.PaiID, "loja_id": in.LojaID}); err != nil {
			return err
		}
		var err error
		d, err = s.detalhe(ctx, tx, id)
		return err
	})
	return d, err
}

// travarEquipe lê a equipe com trava, confere a loja e a versão que a tela leu.
func travarEquipe(ctx context.Context, tx pgx.Tx, id uuid.UUID, versao *time.Time) (nome string, pai *uuid.UUID, ativa bool, err error) {
	var loja *uuid.UUID
	var atual time.Time
	err = tx.QueryRow(ctx, `SELECT nome, loja_id, pai_id, ativa, updated_at FROM equipes WHERE id = $1 FOR NO KEY UPDATE`, id).Scan(&nome, &loja, &pai, &ativa, &atual)
	if err == pgx.ErrNoRows {
		return "", nil, false, apperr.NotFound("Equipe")
	}
	if err != nil {
		return "", nil, false, err
	}
	if err := perms.RequireLojaOpcional(ctx, tx, loja); err != nil {
		return "", nil, false, err
	}
	return nome, pai, ativa, edicao.Conferir(versao, atual)
}

func (s *Service) Atualizar(ctx context.Context, id uuid.UUID, in EquipeEdicao) (EquipeDetalhe, error) {
	if err := perms.Require(ctx, permGerir); err != nil {
		return EquipeDetalhe{}, err
	}
	f := apperr.Fields{}
	nome := nomeDaEquipe(f, in.Nome)
	if err := f.Err(); err != nil {
		return EquipeDetalhe{}, err
	}
	var d EquipeDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarArvore(ctx, tx); err != nil {
			return err
		}
		_, paiAtual, ativa, err := travarEquipe(ctx, tx, id, in.Versao)
		if err != nil {
			return err
		}
		if err := conferirPaiELoja(ctx, tx, f, id, in.LojaID, in.PaiID, paiAtual); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if in.Ativa != nil {
			ativa = *in.Ativa
		}
		if _, err := tx.Exec(ctx, `UPDATE equipes SET nome = $2, loja_id = $3, pai_id = $4, ativa = $5 WHERE id = $1`, id, nome, in.LojaID, in.PaiID, ativa); err != nil {
			return erroDeGravacao(err)
		}
		if err := audit.Log(ctx, tx, entidadeAuditoria, id, "editar", map[string]any{"nome": nome, "pai_id": in.PaiID, "loja_id": in.LojaID, "ativa": ativa}); err != nil {
			return err
		}
		d, err = s.detalhe(ctx, tx, id)
		return err
	})
	return d, err
}

// Mover muda a equipe (com a subárvore) de lugar: o arrastar do computador e o «Mover para…» do toque chamam isto.
func (s *Service) Mover(ctx context.Context, id uuid.UUID, in MoverEquipe) (EquipeDetalhe, error) {
	if err := perms.Require(ctx, permGerir); err != nil {
		return EquipeDetalhe{}, err
	}
	var d EquipeDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarArvore(ctx, tx); err != nil {
			return err
		}
		_, antes, _, err := travarEquipe(ctx, tx, id, in.Versao)
		if err != nil {
			return err
		}
		f := apperr.Fields{}
		if err := conferirPaiELoja(ctx, tx, f, id, nil, in.PaiID, antes); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE equipes SET pai_id = $2 WHERE id = $1`, id, in.PaiID); err != nil {
			return erroDeGravacao(err)
		}
		if err := audit.Log(ctx, tx, entidadeAuditoria, id, "mover", map[string]any{"de": antes, "para": in.PaiID}); err != nil {
			return err
		}
		d, err = s.detalhe(ctx, tx, id)
		return err
	})
	return d, err
}

// Excluir apaga a equipe e os integrantes dela; com subequipes, recusa (mova ou exclua as de baixo antes).
func (s *Service) Excluir(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, permGerir); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarArvore(ctx, tx); err != nil {
			return err
		}
		nome, _, _, err := travarEquipe(ctx, tx, id, nil)
		if err != nil {
			return err
		}
		var filhas int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM equipes WHERE pai_id = $1`, id).Scan(&filhas); err != nil {
			return err
		}
		if filhas > 0 {
			return apperr.Conflict("Esta equipe tem subequipes. Mova ou exclua as subequipes antes.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM equipes WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, entidadeAuditoria, id, "excluir", map[string]any{"nome": nome})
	})
}

func dataDaVigencia(f apperr.Fields, campo string, v *string) *string {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil
	}
	if _, ok := br.DataISO(strings.TrimSpace(*v)); !ok {
		f.Add(campo, "Informe uma data válida (AAAA-MM-DD).")
		return nil
	}
	t := strings.TrimSpace(*v)
	return &t
}

// AdicionarIntegrante põe a pessoa na equipe com o papel (ou ajusta a vigência, se ela já tem esse papel). A mesma pessoa pode ser
// membro e supervisora da mesma equipe; são duas linhas.
func (s *Service) AdicionarIntegrante(ctx context.Context, equipe uuid.UUID, in IntegranteInput) (EquipeDetalhe, error) {
	if err := perms.Require(ctx, permGerir); err != nil {
		return EquipeDetalhe{}, err
	}
	f := apperr.Fields{}
	if in.Papel != PapelMembro && in.Papel != PapelSupervisor {
		f.Add("papel", "Escolha «membro» ou «supervisor».")
	}
	desde := dataDaVigencia(f, "desde", in.Desde)
	ate := dataDaVigencia(f, "ate", in.Ate)
	if desde != nil && ate != nil && *desde > *ate {
		f.Add("ate", "A data final não pode ser anterior à inicial.")
	}
	if err := f.Err(); err != nil {
		return EquipeDetalhe{}, err
	}
	var d EquipeDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, _, _, err := travarEquipe(ctx, tx, equipe, nil); err != nil {
			return err
		}
		if err := db.ConferirIds(ctx, tx, f, "usuario_id", db.Usuarios, "Escolha um usuário ativo da empresa.", in.UsuarioID); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO equipe_membros (equipe_id, usuario_id, papel, desde, ate) VALUES ($1, $2, $3, $4::date, $5::date)
			ON CONFLICT (equipe_id, usuario_id, papel) DO UPDATE SET desde = EXCLUDED.desde, ate = EXCLUDED.ate`, equipe, in.UsuarioID, in.Papel, desde, ate); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, entidadeAuditoria, equipe, "integrante_adicionado", map[string]any{"usuario_id": in.UsuarioID, "papel": in.Papel}); err != nil {
			return err
		}
		var err error
		d, err = s.detalhe(ctx, tx, equipe)
		return err
	})
	return d, err
}

// RemoverIntegrante tira o papel da pessoa na equipe (quem não está lá já está como se tivesse saído: não é erro).
func (s *Service) RemoverIntegrante(ctx context.Context, equipe, usuario uuid.UUID, papel string) (EquipeDetalhe, error) {
	if err := perms.Require(ctx, permGerir); err != nil {
		return EquipeDetalhe{}, err
	}
	if papel != PapelMembro && papel != PapelSupervisor {
		return EquipeDetalhe{}, apperr.Invalid(map[string]string{"papel": "Escolha «membro» ou «supervisor»."})
	}
	var d EquipeDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, _, _, err := travarEquipe(ctx, tx, equipe, nil); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM equipe_membros WHERE equipe_id = $1 AND usuario_id = $2 AND papel = $3`, equipe, usuario, papel)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			if err := audit.Log(ctx, tx, entidadeAuditoria, equipe, "integrante_removido", map[string]any{"usuario_id": usuario, "papel": papel}); err != nil {
				return err
			}
		}
		d, err = s.detalhe(ctx, tx, equipe)
		return err
	})
	return d, err
}

// vigente: o integrante vale hoje (sem data = sempre). $2 é o dia de hoje.
const vigente = `(m.desde IS NULL OR m.desde <= $2::date) AND (m.ate IS NULL OR m.ate >= $2::date)`

// GeridasDe devolve as equipes que a pessoa gerencia (PERM-04, §5.3): toda equipe `e` com um `e'` que ela supervisiona (vigente,
// equipe ativa) e (e', e) no fechamento, ou seja, a equipe dela e todas as de baixo, em qualquer nível. Equipe inativa não conta
// (nem como supervisionada nem como ponto de partida). Rode dentro da transação da empresa.
func (s *Service) GeridasDe(ctx context.Context, tx pgx.Tx, usuario uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT f.descendente_id
		FROM equipe_membros m
		JOIN equipes raiz ON raiz.id = m.equipe_id AND raiz.ativa
		JOIN equipes_fecho f ON f.ancestral_id = m.equipe_id
		JOIN equipes e ON e.id = f.descendente_id AND e.ativa
		WHERE m.usuario_id = $1 AND m.papel = 'supervisor' AND `+vigente, usuario, s.hoje())
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, err
}

// SubordinadosDe devolve os usuários que a pessoa alcança no escopo «equipe»: os integrantes (de qualquer papel, vigentes) das equipes
// que ela gerencia, menos ela mesma. Ordem estável, sem repetição.
func (s *Service) SubordinadosDe(ctx context.Context, tx pgx.Tx, usuario uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT m.usuario_id
		FROM equipe_membros sup
		JOIN equipes raiz ON raiz.id = sup.equipe_id AND raiz.ativa
		JOIN equipes_fecho f ON f.ancestral_id = sup.equipe_id
		JOIN equipes e ON e.id = f.descendente_id AND e.ativa
		JOIN equipe_membros m ON m.equipe_id = e.id
		WHERE sup.usuario_id = $1 AND sup.papel = 'supervisor' AND m.usuario_id <> $1
		  AND (sup.desde IS NULL OR sup.desde <= $2::date) AND (sup.ate IS NULL OR sup.ate >= $2::date)
		  AND `+vigente+`
		ORDER BY 1`, usuario, s.hoje())
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, err
}
