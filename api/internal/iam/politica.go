package iam

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/seguranca"
)

// Rascunho, impacto, publicação e versões da política de acesso (PERM-24, docs/modulos/permissoes-v2.md §24.1): editar não muda nada na
// hora; o rascunho do administrador mostra o impacto («3 pessoas perdem vendas.vendas.excluir») e a publicação aplica tudo junto, grava uma
// versão (com o diff e a cadeia de hash) e avisa quem administra. Restaurar é publicar o snapshot antigo como versão nova: o histórico nunca
// se apaga. A conta do impacto é a do simulador (acesso.Diferenciar): a prévia e o que vale depois de publicar nunca divergem (P8).
//
// O PUT /grupos-acesso/{id} continua gravando na hora, como sempre (a tela de hoje); rascunho e publicação são o caminho novo e opcional.
// A versão guarda o estado dos grupos (nome, tipo, permissões, negações, descrição e a exigência de duas etapas); alcance, limites, campos e
// contexto têm editor e versionamento próprios e ficam de fora do snapshot (formato 1).

const (
	codigoRascunhoDesatualizado = "rascunho_desatualizado"
	codigoPublicacaoPropria     = "publicacao_propria"
	codigoPoliticaBloqueada     = "politica_bloqueada"
	formatoSnapshot             = 1
	maxGruposRascunho           = 200
	maxPessoasImpacto           = 5000
)

// ---- Tipos (nomes únicos no OpenAPI) ----

// PoliticaGrupo é o estado de um grupo na política: o que o snapshot guarda e o diff compara.
type PoliticaGrupo struct {
	ID              uuid.UUID `json:"id"`
	Nome            string    `json:"nome"`
	Tipo            string    `json:"tipo" enum:"papel,complemento,restricao"`
	Permissoes      []string  `json:"permissoes"`
	Negadas         []string  `json:"negadas"`
	Descricao       *string   `json:"descricao"`
	ExigeDuasEtapas bool      `json:"exige_duas_etapas"`
	Sistema         bool      `json:"sistema"`
}

// PoliticaSnapshot é a política inteira numa versão.
type PoliticaSnapshot struct {
	Formato int             `json:"formato"`
	Grupos  []PoliticaGrupo `json:"grupos"`
}

// PoliticaGrupoDiff é o que mudou num grupo, em listas e em frases prontas para a tela.
type PoliticaGrupoDiff struct {
	GrupoID            uuid.UUID `json:"grupo_id"`
	Nome               string    `json:"nome"`
	Adicionadas        []string  `json:"adicionadas"`
	Removidas          []string  `json:"removidas"`
	NegadasAdicionadas []string  `json:"negadas_adicionadas"`
	NegadasRemovidas   []string  `json:"negadas_removidas"`
	Linhas             []string  `json:"linhas" doc:"O diff em frases: «Vendedor: + vendas.vendas.excluir»"`
}

// PoliticaVersao é uma versão publicada (sem o snapshot).
type PoliticaVersao struct {
	Versao         int64               `json:"versao"`
	Motivo         *string             `json:"motivo"`
	Autor          string              `json:"autor"`
	AutorID        uuid.UUID           `json:"autor_id"`
	Revisor        *string             `json:"revisor"`
	PublicadaEm    time.Time           `json:"publicada_em"`
	RestauraVersao *int64              `json:"restaura_versao"`
	Hash           string              `json:"hash" doc:"sha256 encadeado com a versão anterior, em hexadecimal"`
	Diff           []PoliticaGrupoDiff `json:"diff"`
}

// PoliticaVersaoDetalhe é a versão com o snapshot inteiro.
type PoliticaVersaoDetalhe struct {
	PoliticaVersao
	Snapshot PoliticaSnapshot `json:"snapshot"`
}

// PoliticaRascunhoGrupo é um grupo do rascunho: o estado desejado e a versão do grupo quando entrou (para detectar edição por cima).
type PoliticaRascunhoGrupo struct {
	PoliticaGrupo
	Base time.Time `json:"base" doc:"atualizado_em do grupo quando entrou no rascunho"`
}

// PoliticaRascunho é o rascunho de um administrador, com o diff contra o que vale hoje.
type PoliticaRascunho struct {
	ID             uuid.UUID               `json:"id"`
	Existe         bool                    `json:"existe"`
	AutorID        uuid.UUID               `json:"autor_id"`
	Autor          string                  `json:"autor"`
	Proprio        bool                    `json:"proprio" doc:"É o rascunho do usuário conectado"`
	Estado         string                  `json:"estado" enum:"rascunho,aguardando_revisao"`
	RestauraVersao *int64                  `json:"restaura_versao"`
	Grupos         []PoliticaRascunhoGrupo `json:"grupos"`
	Diff           []PoliticaGrupoDiff     `json:"diff"`
	Desatualizados []string                `json:"desatualizados" doc:"Grupos que mudaram depois de entrarem no rascunho (a publicação recusa)"`
	AtualizadoEm   time.Time               `json:"atualizado_em"`
	QuatroMaos     bool                    `json:"quatro_maos" doc:"A empresa exige que outra pessoa publique"`
}

// PoliticaRascunhoGrupoInput é um grupo pedido no rascunho.
type PoliticaRascunhoGrupoInput struct {
	GrupoID         uuid.UUID `json:"grupo_id"`
	Nome            string    `json:"nome" minLength:"2" maxLength:"80"`
	Tipo            string    `json:"tipo,omitempty" required:"false" enum:"papel,complemento,restricao"`
	Permissoes      []string  `json:"permissoes" maxItems:"1000"`
	Negadas         []string  `json:"negadas,omitempty" required:"false" maxItems:"1000"`
	Descricao       *string   `json:"descricao,omitempty" required:"false" maxLength:"300"`
	ExigeDuasEtapas *bool     `json:"exige_duas_etapas,omitempty" required:"false"`
}

// PoliticaRascunhoInput troca o rascunho inteiro pela lista (vazia = descarta o rascunho).
type PoliticaRascunhoInput struct {
	Grupos []PoliticaRascunhoGrupoInput `json:"grupos" maxItems:"200"`
}

// PoliticaPublicarInput leva o motivo da publicação.
type PoliticaPublicarInput struct {
	Motivo string `json:"motivo" minLength:"3" maxLength:"500" doc:"Aparece no histórico de versões"`
}

// PoliticaPublicacao é o resultado de publicar: a versão criada, ou o rascunho enviado à revisão (publicação a quatro mãos).
type PoliticaPublicacao struct {
	Publicada bool            `json:"publicada"`
	Estado    string          `json:"estado" enum:"publicada,aguardando_revisao"`
	Versao    *PoliticaVersao `json:"versao"`
}

// PoliticaAviso é um aviso de conflito do editor (§24.2). «bloqueia» impede publicar.
type PoliticaAviso struct {
	Codigo   string `json:"codigo" enum:"trancamento,escalada,permissao_sem_leitura"`
	Texto    string `json:"texto"`
	Bloqueia bool   `json:"bloqueia"`
}

// PoliticaImpactoPessoa é o que uma pessoa ganha e perde com a mudança, pela regra em vigor.
type PoliticaImpactoPessoa struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Ganha []string  `json:"ganha"`
	Perde []string  `json:"perde"`
}

// PoliticaImpacto é o impacto de um rascunho (ou de uma restauração) sobre as pessoas ativas da empresa.
type PoliticaImpacto struct {
	Pessoas      []PoliticaImpactoPessoa `json:"pessoas" doc:"Apenas os usuários cujo acesso muda"`
	TotalPessoas int                     `json:"total_pessoas"`
	Resumo       []string                `json:"resumo" doc:"Frases prontas: «3 pessoas perdem vendas.vendas.excluir»"`
	Avisos       []PoliticaAviso         `json:"avisos"`
	Bloqueia     bool                    `json:"bloqueia"`
	Diff         []PoliticaGrupoDiff     `json:"diff"`
}

// PoliticaConfig é a configuração de publicação da empresa.
type PoliticaConfig struct {
	QuatroMaos bool `json:"quatro_maos" doc:"Outra pessoa que administra os grupos precisa publicar o rascunho (ou confirmar a restauração)"`
}

// ---- Leitura do estado ----

func normLista(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func lerGruposPolitica(ctx context.Context, tx pgx.Tx) ([]PoliticaGrupo, error) {
	rows, err := tx.Query(ctx, `SELECT id, nome, tipo, permissoes, negadas, descricao, exige_2fa, sistema FROM grupos_acesso ORDER BY nome, id`)
	if err != nil {
		return nil, err
	}
	l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[PoliticaGrupo])
	for i := range l {
		l[i].Permissoes, l[i].Negadas = normLista(l[i].Permissoes), normLista(l[i].Negadas)
	}
	return l, err
}

func porID(l []PoliticaGrupo) map[uuid.UUID]PoliticaGrupo {
	m := make(map[uuid.UUID]PoliticaGrupo, len(l))
	for _, g := range l {
		m[g.ID] = g
	}
	return m
}

func rotuloAcao(chave string) string {
	if i, ok := acesso.Info(acesso.Acao(chave)); ok && i.Nome != "" {
		return chave + " (" + i.Nome + ")"
	}
	return chave
}

// diffGrupo compara dois estados do mesmo grupo; o segundo valor é falso quando nada mudou.
func diffGrupo(antes, depois PoliticaGrupo) (PoliticaGrupoDiff, bool) {
	d := PoliticaGrupoDiff{GrupoID: depois.ID, Nome: depois.Nome, Linhas: []string{}}
	d.Adicionadas, d.Removidas = diffPerms(antes.Permissoes, depois.Permissoes)
	d.NegadasAdicionadas, d.NegadasRemovidas = diffPerms(antes.Negadas, depois.Negadas)
	d.Adicionadas, d.Removidas = normLista(d.Adicionadas), normLista(d.Removidas)
	d.NegadasAdicionadas, d.NegadasRemovidas = normLista(d.NegadasAdicionadas), normLista(d.NegadasRemovidas)
	slices.Sort(d.Adicionadas)
	slices.Sort(d.Removidas)
	slices.Sort(d.NegadasAdicionadas)
	slices.Sort(d.NegadasRemovidas)
	nome := depois.Nome
	if antes.Nome != depois.Nome {
		d.Linhas = append(d.Linhas, fmt.Sprintf("«%s» foi renomeado para «%s»", antes.Nome, depois.Nome))
	}
	if antes.Tipo != depois.Tipo {
		d.Linhas = append(d.Linhas, fmt.Sprintf("%s: tipo %s → %s", nome, antes.Tipo, depois.Tipo))
	}
	for _, k := range d.Adicionadas {
		d.Linhas = append(d.Linhas, nome+": + "+rotuloAcao(k))
	}
	for _, k := range d.Removidas {
		d.Linhas = append(d.Linhas, nome+": − "+rotuloAcao(k))
	}
	for _, k := range d.NegadasAdicionadas {
		d.Linhas = append(d.Linhas, nome+": passa a negar "+rotuloAcao(k))
	}
	for _, k := range d.NegadasRemovidas {
		d.Linhas = append(d.Linhas, nome+": deixa de negar "+rotuloAcao(k))
	}
	if antes.ExigeDuasEtapas != depois.ExigeDuasEtapas {
		d.Linhas = append(d.Linhas, nome+": verificação em duas etapas "+map[bool]string{true: "passa a ser exigida", false: "deixa de ser exigida"}[depois.ExigeDuasEtapas])
	}
	if ptrTexto(antes.Descricao) != ptrTexto(depois.Descricao) {
		d.Linhas = append(d.Linhas, nome+": descrição alterada")
	}
	return d, len(d.Linhas) > 0
}

func ptrTexto(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// diffEstados compara a política inteira (só os grupos que existem dos dois lados e mudaram), na ordem do estado novo.
func diffEstados(antes map[uuid.UUID]PoliticaGrupo, depois []PoliticaGrupo) []PoliticaGrupoDiff {
	out := []PoliticaGrupoDiff{}
	for _, g := range depois {
		a, ok := antes[g.ID]
		if !ok {
			continue
		}
		if d, mudou := diffGrupo(a, g); mudou {
			out = append(out, d)
		}
	}
	return out
}

// ---- Rascunho ----

type rascunhoLinha struct {
	ID             uuid.UUID
	Autor          uuid.UUID
	AutorNome      string
	Estado         string
	RestauraVersao *int64
	Motivo         *string
	Grupos         []PoliticaRascunhoGrupo
	AtualizadoEm   time.Time
}

const sqlRascunho = `SELECT r.id, r.autor_id, coalesce(u.nome, ''), r.estado, r.restaura_versao, r.motivo, r.grupos, r.atualizado_em
	FROM politica_rascunhos r LEFT JOIN users u ON u.id = r.autor_id`

func lerRascunhoLinha(row pgx.Row) (rascunhoLinha, error) {
	var r rascunhoLinha
	var raw []byte
	if err := row.Scan(&r.ID, &r.Autor, &r.AutorNome, &r.Estado, &r.RestauraVersao, &r.Motivo, &raw, &r.AtualizadoEm); err != nil {
		return r, err
	}
	if err := json.Unmarshal(raw, &r.Grupos); err != nil {
		return r, err
	}
	for i := range r.Grupos {
		r.Grupos[i].Permissoes, r.Grupos[i].Negadas = normLista(r.Grupos[i].Permissoes), normLista(r.Grupos[i].Negadas)
	}
	return r, nil
}

func quatroMaos(ctx context.Context, tx pgx.Tx) (bool, error) {
	var v bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT publicacao_quatro_maos FROM tenant_config WHERE tenant_id = app_tenant()), false)`).Scan(&v)
	return v, err
}

// montarRascunho completa a linha com o diff contra o que vale hoje e os grupos que mudaram depois de entrar.
func montarRascunho(ctx context.Context, tx pgx.Tx, r rascunhoLinha) (PoliticaRascunho, error) {
	atuais, err := lerGruposPolitica(ctx, tx)
	if err != nil {
		return PoliticaRascunho{}, err
	}
	mapa := porID(atuais)
	// a versão de cada grupo (atualizado_em) não está em PoliticaGrupo: lê à parte, para comparar com a base
	versoes, err := versoesDosGrupos(ctx, tx)
	if err != nil {
		return PoliticaRascunho{}, err
	}
	qm, err := quatroMaos(ctx, tx)
	if err != nil {
		return PoliticaRascunho{}, err
	}
	out := PoliticaRascunho{ID: r.ID, Existe: true, AutorID: r.Autor, Autor: r.AutorNome, Proprio: r.Autor == authctx.Atual(ctx).UserID, Estado: r.Estado,
		RestauraVersao: r.RestauraVersao, Grupos: r.Grupos, Diff: []PoliticaGrupoDiff{}, Desatualizados: []string{}, AtualizadoEm: r.AtualizadoEm, QuatroMaos: qm}
	depois := make([]PoliticaGrupo, 0, len(r.Grupos))
	for _, g := range r.Grupos {
		depois = append(depois, g.PoliticaGrupo)
		if v, ok := versoes[g.ID]; ok && !g.Base.IsZero() && !v.Equal(g.Base) {
			out.Desatualizados = append(out.Desatualizados, g.Nome)
		}
	}
	out.Diff = diffEstados(mapa, depois)
	return out, nil
}

func versoesDosGrupos(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]time.Time, error) {
	rows, err := tx.Query(ctx, `SELECT id, coalesce(updated_at, created_at) FROM grupos_acesso`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]time.Time{}
	for rows.Next() {
		var id uuid.UUID
		var t time.Time
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, rows.Err()
}

func rascunhoVazio(ctx context.Context) PoliticaRascunho {
	return PoliticaRascunho{Estado: "rascunho", Grupos: []PoliticaRascunhoGrupo{}, Diff: []PoliticaGrupoDiff{}, Desatualizados: []string{}, AutorID: authctx.Atual(ctx).UserID, Proprio: true}
}

// ObterRascunho devolve o rascunho de quem consulta (Existe=false quando não há).
func (s *Service) ObterRascunho(ctx context.Context) (PoliticaRascunho, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaRascunho{}, err
	}
	out := rascunhoVazio(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := lerRascunhoLinha(tx.QueryRow(ctx, sqlRascunho+` WHERE r.autor_id = $1`, authctx.Atual(ctx).UserID))
		if err == pgx.ErrNoRows {
			out.QuatroMaos, err = quatroMaos(ctx, tx)
			return err
		}
		if err != nil {
			return err
		}
		out, err = montarRascunho(ctx, tx, r)
		return err
	})
	return out, err
}

// ObterRascunhoDe lê o rascunho de qualquer administrador (a revisão a quatro mãos abre o do colega).
func (s *Service) ObterRascunhoDe(ctx context.Context, id uuid.UUID) (PoliticaRascunho, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaRascunho{}, err
	}
	var out PoliticaRascunho
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := lerRascunhoLinha(tx.QueryRow(ctx, sqlRascunho+` WHERE r.id = $1`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Rascunho")
		}
		if err != nil {
			return err
		}
		out, err = montarRascunho(ctx, tx, r)
		return err
	})
	return out, err
}

// ListarRevisoes lista os rascunhos de outras pessoas que esperam a confirmação de quem consulta (publicação a quatro mãos).
func (s *Service) ListarRevisoes(ctx context.Context) ([]PoliticaRascunho, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return nil, err
	}
	out := []PoliticaRascunho{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, sqlRascunho+` WHERE r.estado = 'aguardando_revisao' AND r.autor_id <> $1 ORDER BY r.atualizado_em, r.id`, authctx.Atual(ctx).UserID)
		if err != nil {
			return err
		}
		var ids []rascunhoLinha
		for rows.Next() {
			r, err := lerRascunhoLinha(rows)
			if err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range ids {
			m, err := montarRascunho(ctx, tx, r)
			if err != nil {
				return err
			}
			out = append(out, m)
		}
		return nil
	})
	return out, err
}

// SalvarRascunho troca o rascunho de quem pede pela lista. Cada grupo passa pelas mesmas recusas do PUT /grupos-acesso (ninguém escreve
// permissão que não tem, restrição só nega, «*» não se nega); o grupo Administração não entra. Lista vazia descarta o rascunho.
func (s *Service) SalvarRascunho(ctx context.Context, in PoliticaRascunhoInput) (PoliticaRascunho, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaRascunho{}, err
	}
	out := rascunhoVazio(ctx)
	f := apperr.Fields{}
	if len(in.Grupos) > maxGruposRascunho {
		return out, apperr.Invalid(map[string]string{"grupos": "Muitos grupos no rascunho."})
	}
	validados := make([]GrupoInput, len(in.Grupos))
	vistos := map[uuid.UUID]bool{}
	for i, g := range in.Grupos {
		if vistos[g.GrupoID] {
			f.Add("grupos", "Cada grupo entra uma vez só no rascunho.")
		}
		vistos[g.GrupoID] = true
		gi := GrupoInput{Nome: g.Nome, Permissoes: g.Permissoes, Negadas: g.Negadas, Tipo: g.Tipo, Descricao: g.Descricao, ExigeDuasEtapas: g.ExigeDuasEtapas}
		negadas, err := validarGrupoInput(ctx, gi)
		if err != nil {
			return out, err
		}
		gi.Negadas = negadas
		if gi.Tipo != "" && !acesso.TipoGrupo(gi.Tipo).Valido() {
			f.Add("grupos", "Escolha papel, complemento ou restrição.")
		}
		if gi.Tipo == string(acesso.TipoRestricao) && len(gi.Permissoes) > 0 {
			f.Add("grupos", "Um grupo de restrição só nega: tire as permissões dele e use as negações.")
		}
		validados[i] = gi
	}
	if len(f) > 0 {
		return out, f.Err()
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		autor := authctx.Atual(ctx).UserID
		ids := make([]uuid.UUID, 0, len(in.Grupos))
		for _, g := range in.Grupos {
			ids = append(ids, g.GrupoID)
		}
		if err := db.ConferirIds(ctx, tx, f, "grupos", db.GruposAcesso, "Algum grupo escolhido não existe.", ids...); err != nil {
			return err
		}
		if len(f) > 0 {
			return f.Err()
		}
		if len(in.Grupos) == 0 {
			var descartado uuid.UUID
			err := tx.QueryRow(ctx, `DELETE FROM politica_rascunhos WHERE autor_id = $1 RETURNING id`, autor).Scan(&descartado)
			switch {
			case err == pgx.ErrNoRows:
				err = nil // não havia rascunho: nada a registrar
			case err == nil:
				err = audit.Log(ctx, tx, "politica", descartado, "rascunho_descartado", nil)
			}
			if err == nil {
				out.QuatroMaos, err = quatroMaos(ctx, tx)
			}
			return err
		}
		atuais, err := lerGruposPolitica(ctx, tx)
		if err != nil {
			return err
		}
		mapa := porID(atuais)
		versoes, err := versoesDosGrupos(ctx, tx)
		if err != nil {
			return err
		}
		// a base de um grupo que já estava no rascunho se mantém: é a versão que a pessoa viu quando começou a editá-lo
		anterior := map[uuid.UUID]PoliticaRascunhoGrupo{}
		if r, err := lerRascunhoLinha(tx.QueryRow(ctx, sqlRascunho+` WHERE r.autor_id = $1 FOR UPDATE OF r`, autor)); err == nil {
			for _, g := range r.Grupos {
				anterior[g.ID] = g
			}
		} else if err != pgx.ErrNoRows {
			return err
		}
		grupos := make([]PoliticaRascunhoGrupo, 0, len(in.Grupos))
		for i, g := range in.Grupos {
			atual := mapa[g.GrupoID]
			if atual.Sistema {
				return apperr.Conflict("O grupo Administração não pode ser alterado.")
			}
			gi := validados[i]
			tipo := gi.Tipo
			if tipo == "" {
				tipo = atual.Tipo
			}
			exige := atual.ExigeDuasEtapas
			if g.ExigeDuasEtapas != nil {
				exige = *g.ExigeDuasEtapas
			}
			negadas := atual.Negadas
			if gi.Negadas != nil {
				negadas = gi.Negadas
			}
			desc := atual.Descricao
			if g.Descricao != nil {
				d := strings.TrimSpace(*g.Descricao)
				desc = &d
				if d == "" {
					desc = nil
				}
			}
			base := versoes[g.GrupoID]
			if a, ok := anterior[g.GrupoID]; ok {
				base = a.Base
			}
			grupos = append(grupos, PoliticaRascunhoGrupo{Base: base, PoliticaGrupo: PoliticaGrupo{ID: g.GrupoID, Nome: strings.TrimSpace(g.Nome), Tipo: tipo,
				Permissoes: normLista(g.Permissoes), Negadas: normLista(negadas), Descricao: desc, ExigeDuasEtapas: exige}})
		}
		raw, err := json.Marshal(grupos)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		if err := tx.QueryRow(ctx, `INSERT INTO politica_rascunhos (id, tenant_id, autor_id, grupos) VALUES ($1, app_tenant(), $2, $3)
			ON CONFLICT (tenant_id, autor_id) DO UPDATE SET grupos = EXCLUDED.grupos, estado = 'rascunho', restaura_versao = NULL, atualizado_em = now()
			RETURNING id`, id, autor, raw).Scan(&id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "politica", id, "rascunho_salvo", map[string]any{"grupos": len(grupos)}); err != nil {
			return err
		}
		r, err := lerRascunhoLinha(tx.QueryRow(ctx, sqlRascunho+` WHERE r.autor_id = $1`, autor))
		if err != nil {
			return err
		}
		out, err = montarRascunho(ctx, tx, r)
		return err
	})
	return out, err
}

// DescartarRascunho apaga o rascunho de quem pede.
func (s *Service) DescartarRascunho(ctx context.Context) error {
	_, err := s.SalvarRascunho(ctx, PoliticaRascunhoInput{Grupos: []PoliticaRascunhoGrupoInput{}})
	return err
}

// ---- Impacto ----

type pessoaCamadas struct {
	ID   uuid.UUID
	Nome string
	Cam  acesso.Camadas
}

// pessoasAptas lê as pessoas ativas (e que não estejam inativas no cadastro de funcionários) com as camadas de cada uma.
func (s *Service) pessoasAptas(ctx context.Context, tx pgx.Tx) ([]pessoaCamadas, error) {
	rows, err := tx.Query(ctx, `SELECT u.id, u.nome FROM users u
		WHERE u.ativo AND NOT EXISTS (SELECT 1 FROM funcionarios f WHERE f.user_id = u.id AND f.deleted_at IS NULL AND NOT f.ativo)
		ORDER BY u.nome, u.id LIMIT $1`, maxPessoasImpacto)
	if err != nil {
		return nil, err
	}
	var out []pessoaCamadas
	for rows.Next() {
		var p pessoaCamadas
		if err := rows.Scan(&p.ID, &p.Nome); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	agora := s.Now()
	for i := range out {
		cam, _, err := acesso.LerCamadas(ctx, tx, out[i].ID, agora)
		if err != nil {
			return nil, err
		}
		out[i].Cam = cam
	}
	return out, nil
}

// impactoDe calcula o impacto de trocar os grupos pelo estado dado: quem ganha e perde o quê, e os avisos (§24.2). É a mesma conta do
// simulador (acesso.Diferenciar sobre as camadas da pessoa), sem gravar nada.
func (s *Service) impactoDe(ctx context.Context, tx pgx.Tx, novos []PoliticaGrupo) (PoliticaImpacto, error) {
	out := PoliticaImpacto{Pessoas: []PoliticaImpactoPessoa{}, Resumo: []string{}, Avisos: []PoliticaAviso{}, Diff: []PoliticaGrupoDiff{}}
	atuais, err := lerGruposPolitica(ctx, tx)
	if err != nil {
		return out, err
	}
	mapa := porID(atuais)
	estados := make(map[uuid.UUID]acesso.EstadoGrupo, len(novos))
	for _, g := range novos {
		estados[g.ID] = acesso.EstadoGrupo{ID: g.ID, Nome: g.Nome, Tipo: acesso.TipoGrupo(g.Tipo), Permissoes: g.Permissoes, Negadas: g.Negadas}
	}
	out.Diff = diffEstados(mapa, novos)
	pessoas, err := s.pessoasAptas(ctx, tx)
	if err != nil {
		return out, err
	}
	modos := authctx.Atual(ctx).AcessoModos
	temAdmin := false
	perdem := map[string][]string{}
	ganham := map[string][]string{}
	for _, p := range pessoas {
		depois := acesso.CompilarCamadas(p.Cam.ComEstados(estados))
		if depois.EmVigor(acaoAdministrarGrupo, modos) {
			temAdmin = true
		}
		if !p.Cam.TemGrupo(estados) {
			continue
		}
		d := acesso.Diferenciar(acesso.CompilarCamadas(p.Cam), depois, modos)
		if d.Vazia() {
			continue
		}
		out.Pessoas = append(out.Pessoas, PoliticaImpactoPessoa{ID: p.ID, Nome: p.Nome, Ganha: d.Ganha, Perde: d.Perde})
		for _, k := range d.Perde {
			perdem[k] = append(perdem[k], p.Nome)
		}
		for _, k := range d.Ganha {
			ganham[k] = append(ganham[k], p.Nome)
		}
	}
	out.TotalPessoas = len(out.Pessoas)
	out.Resumo = append(resumoImpacto(perdem, "perde"), resumoImpacto(ganham, "ganha")...)
	if !temAdmin {
		out.Avisos = append(out.Avisos, PoliticaAviso{Codigo: "trancamento", Bloqueia: true,
			Texto: "A publicação deixaria a empresa sem ninguém que administre os grupos de acesso. Mantenha pelo menos uma pessoa ativa com essa permissão."})
	}
	for _, g := range novos {
		if !perms.PodeConceder(ctx, g.Permissoes) {
			out.Avisos = append(out.Avisos, PoliticaAviso{Codigo: "escalada", Bloqueia: true, Texto: "O grupo «" + g.Nome + "» concede permissões que você mesmo não tem."})
		}
		for _, k := range g.Permissoes {
			if base, ok := strings.CutSuffix(k, ".editar"); ok && !coberta(g.Permissoes, base+".ver") {
				out.Avisos = append(out.Avisos, PoliticaAviso{Codigo: "permissao_sem_leitura", Texto: "O grupo «" + g.Nome + "» concede " + k + " sem " + base + ".ver: a pessoa edita o que não consegue abrir."})
			}
		}
	}
	for _, a := range out.Avisos {
		out.Bloqueia = out.Bloqueia || a.Bloqueia
	}
	return out, nil
}

// coberta diz se a lista de concessões cobre a chave (exata, «modulo.*» ou «*»).
func coberta(concede []string, chave string) bool {
	for _, c := range concede {
		if c == "*" || c == chave || (strings.HasSuffix(c, ".*") && strings.HasPrefix(chave, strings.TrimSuffix(c, "*"))) {
			return true
		}
	}
	return false
}

// resumoImpacto agrupa «N pessoas perdem X»: as dez ações com mais gente, as outras ficam no detalhe por pessoa.
func resumoImpacto(porAcao map[string][]string, verbo string) []string {
	chaves := make([]string, 0, len(porAcao))
	for k := range porAcao {
		chaves = append(chaves, k)
	}
	slices.SortFunc(chaves, func(a, b string) int {
		if c := len(porAcao[b]) - len(porAcao[a]); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	if len(chaves) > 10 {
		chaves = chaves[:10]
	}
	out := make([]string, 0, len(chaves))
	for _, k := range chaves {
		n := len(porAcao[k])
		v := "perde"
		if verbo == "ganha" {
			v = "ganha"
		}
		if n > 1 {
			v = map[string]string{"perde": "perdem", "ganha": "ganham"}[verbo]
		}
		out = append(out, strconv.Itoa(n)+" "+map[bool]string{true: "pessoa", false: "pessoas"}[n == 1]+" "+v+" "+k)
	}
	return out
}

// ImpactoRascunho calcula o impacto do rascunho (de quem pede, ou o do id informado).
func (s *Service) ImpactoRascunho(ctx context.Context, id uuid.UUID) (PoliticaImpacto, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaImpacto{}, err
	}
	var out PoliticaImpacto
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		var r rascunhoLinha
		var err error
		if id == uuid.Nil {
			r, err = lerRascunhoLinha(tx.QueryRow(ctx, sqlRascunho+` WHERE r.autor_id = $1`, authctx.Atual(ctx).UserID))
		} else {
			r, err = lerRascunhoLinha(tx.QueryRow(ctx, sqlRascunho+` WHERE r.id = $1`, id))
		}
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Rascunho")
		}
		if err != nil {
			return err
		}
		novos := make([]PoliticaGrupo, len(r.Grupos))
		for i, g := range r.Grupos {
			novos[i] = g.PoliticaGrupo
		}
		out, err = s.impactoDe(ctx, tx, novos)
		return err
	})
	return out, err
}

// ---- Publicação ----

func hashVersao(anterior []byte, versao int64, snapshot []byte) []byte {
	h := sha256.New()
	h.Write(anterior)
	h.Write([]byte("|" + strconv.FormatInt(versao, 10) + "|"))
	h.Write(snapshot)
	return h.Sum(nil)
}

// entradaPolitica é um grupo a aplicar numa publicação: Base zero = sem conferir a versão (restauração).
type entradaPolitica struct {
	PoliticaGrupo
	Base time.Time
}

// aplicarPolitica grava os grupos, cria a versão e avisa. Roda na transação do chamador, sob o trinco da empresa (uma publicação por vez).
// Tudo ou nada: qualquer recusa (poder de conceder, edição por cima, administração trancada) desfaz o conjunto.
func (s *Service) aplicarPolitica(ctx context.Context, tx pgx.Tx, entradas []entradaPolitica, motivo string, autor uuid.UUID, revisor *uuid.UUID, restaura *int64) (PoliticaVersao, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('politica_versoes:' || app_tenant()::text, 0))`); err != nil {
		return PoliticaVersao{}, err
	}
	antes, err := lerGruposPolitica(ctx, tx)
	if err != nil {
		return PoliticaVersao{}, err
	}
	mapaAntes := porID(antes)
	for _, e := range entradas {
		g, ok := mapaAntes[e.ID]
		if !ok {
			return PoliticaVersao{}, apperr.Conflict("O grupo «" + e.Nome + "» não existe mais.")
		}
		if g.Sistema {
			return PoliticaVersao{}, apperr.Conflict("O grupo Administração não pode ser alterado.")
		}
		gi := GrupoInput{Nome: e.Nome, Permissoes: e.Permissoes, Negadas: normLista(e.Negadas), Tipo: e.Tipo, Descricao: e.Descricao, ExigeDuasEtapas: &e.ExigeDuasEtapas}
		if e.Descricao == nil {
			vazio := ""
			gi.Descricao = &vazio // o estado desejado é «sem descrição»
		}
		if !e.Base.IsZero() {
			b := e.Base
			gi.Versao = &b
		}
		negadas, err := validarGrupoInput(ctx, gi)
		if err != nil {
			return PoliticaVersao{}, err
		}
		if _, err := s.salvarGrupoTx(ctx, tx, e.ID, gi, negadas); err != nil {
			if ae, ok := apperr.As(err); ok && ae.Code == edicao.CodigoVersaoDesatualizada {
				return PoliticaVersao{}, apperr.ConflictCode(codigoRascunhoDesatualizado, "O grupo «"+g.Nome+"» mudou depois que o rascunho foi escrito. Descarte o rascunho e refaça a partir da versão atual.")
			}
			return PoliticaVersao{}, err
		}
	}
	if err := s.exigirEmpresaDestrancada(ctx, tx); err != nil {
		return PoliticaVersao{}, err
	}
	depois, err := lerGruposPolitica(ctx, tx)
	if err != nil {
		return PoliticaVersao{}, err
	}
	diff := diffEstados(mapaAntes, depois)
	if len(diff) == 0 {
		return PoliticaVersao{}, apperr.ConflictCode("politica_sem_mudanca", "Nada muda: a política em vigor já é essa.")
	}
	snap, err := json.Marshal(PoliticaSnapshot{Formato: formatoSnapshot, Grupos: depois})
	if err != nil {
		return PoliticaVersao{}, err
	}
	rawDiff, err := json.Marshal(diff)
	if err != nil {
		return PoliticaVersao{}, err
	}
	var versao int64
	var hashAnt []byte
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(versao), 0) + 1, (SELECT hash FROM politica_versoes ORDER BY versao DESC LIMIT 1) FROM politica_versoes`).Scan(&versao, &hashAnt); err != nil {
		return PoliticaVersao{}, err
	}
	hash := hashVersao(hashAnt, versao, snap)
	var em time.Time
	if err := tx.QueryRow(ctx, `INSERT INTO politica_versoes (tenant_id, versao, snapshot, diff, motivo, autor_id, revisor_id, restaura_versao, hash)
		VALUES (app_tenant(), $1, $2, $3, NULLIF(btrim($4), ''), $5, $6, $7, $8) RETURNING publicada_em`, versao, snap, rawDiff, motivo, autor, revisor, restaura, hash).Scan(&em); err != nil {
		return PoliticaVersao{}, err
	}
	detalhe := map[string]any{"versao": versao, "grupos": len(diff), "motivo": motivo}
	if restaura != nil {
		detalhe["restaura_versao"] = *restaura
	}
	if err := audit.Log(ctx, tx, "politica", uuid.Must(uuid.NewV7()), "versao_publicada", detalhe); err != nil {
		return PoliticaVersao{}, err
	}
	linhas := []string{}
	for _, d := range diff {
		linhas = append(linhas, d.Linhas...)
	}
	texto := fmt.Sprintf("A política de acesso foi publicada (versão %d): %s.", versao, resumo(linhas))
	if _, err := seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.PermissaoAlterada, Chave: "politica:" + strconv.FormatInt(versao, 10), Titulo: "Política de acesso publicada (versão " + strconv.FormatInt(versao, 10) + ")",
		Texto: texto, Detalhe: map[string]any{"versao": versao, "diff": linhas}, IP: authctx.IP(ctx)}); err != nil {
		return PoliticaVersao{}, err
	}
	nomeAutor, _, _ := db.NomeDe(ctx, tx, "users", autor)
	v := PoliticaVersao{Versao: versao, Autor: nomeAutor, AutorID: autor, PublicadaEm: em, RestauraVersao: restaura, Hash: hex.EncodeToString(hash), Diff: diff}
	if motivo != "" {
		v.Motivo = &motivo
	}
	if revisor != nil {
		n, _, _ := db.NomeDe(ctx, tx, "users", *revisor)
		v.Revisor = &n
	}
	return v, nil
}

// PublicarRascunho publica o rascunho. Sem a opção a quatro mãos, só quem o escreveu publica. Com ela, o autor só o envia à revisão e outra
// pessoa que administra os grupos confirma (a publicação grava os dois nomes).
func (s *Service) PublicarRascunho(ctx context.Context, id uuid.UUID, in PoliticaPublicarInput) (PoliticaPublicacao, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaPublicacao{}, err
	}
	motivo := strings.TrimSpace(in.Motivo)
	if n := len([]rune(motivo)); n < 3 || n > 500 {
		return PoliticaPublicacao{}, apperr.Invalid(map[string]string{"motivo": "Informe o motivo da publicação (de 3 a 500 caracteres)."})
	}
	eu := authctx.Atual(ctx).UserID
	var out PoliticaPublicacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := lerRascunhoLinha(tx.QueryRow(ctx, sqlRascunho+` WHERE r.id = $1 FOR UPDATE OF r`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Rascunho")
		}
		if err != nil {
			return err
		}
		qm, err := quatroMaos(ctx, tx)
		if err != nil {
			return err
		}
		var revisor *uuid.UUID
		switch {
		case qm && r.Autor == eu && r.Estado != "aguardando_revisao":
			if _, err := tx.Exec(ctx, `UPDATE politica_rascunhos SET estado = 'aguardando_revisao', motivo = $2, atualizado_em = now() WHERE id = $1`, id, motivo); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "politica", id, "revisao_solicitada", map[string]any{"motivo": motivo}); err != nil {
				return err
			}
			out = PoliticaPublicacao{Estado: "aguardando_revisao"}
			return nil
		case qm && r.Autor == eu:
			return apperr.ForbiddenCode(codigoPublicacaoPropria, "A empresa exige que outra pessoa que administra os grupos confirme a publicação.")
		case qm && r.Estado != "aguardando_revisao":
			return apperr.Conflict("O rascunho ainda não foi enviado para a revisão.")
		case qm:
			revisor = &eu
		case r.Autor != eu:
			return apperr.ForbiddenCode(codigoPublicacaoPropria, "Só quem escreveu o rascunho o publica.")
		}
		entradas := make([]entradaPolitica, len(r.Grupos))
		for i, g := range r.Grupos {
			entradas[i] = entradaPolitica(g)
		}
		v, err := s.aplicarPolitica(ctx, tx, entradas, motivo, r.Autor, revisor, r.RestauraVersao)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM politica_rascunhos WHERE id = $1`, id); err != nil {
			return err
		}
		out = PoliticaPublicacao{Publicada: true, Estado: "publicada", Versao: &v}
		return nil
	})
	return out, err
}

// ---- Versões ----

func (s *Service) lerVersoes(ctx context.Context, tx pgx.Tx, versao *int64) ([]PoliticaVersaoDetalhe, error) {
	rows, err := tx.Query(ctx, `SELECT v.versao, v.motivo, v.autor_id, coalesce(a.nome, ''), r.nome, v.publicada_em, v.restaura_versao, v.hash, v.diff, v.snapshot
		FROM politica_versoes v LEFT JOIN users a ON a.id = v.autor_id LEFT JOIN users r ON r.id = v.revisor_id
        WHERE ($1::bigint IS NULL OR v.versao = $1) ORDER BY v.versao DESC LIMIT 200`, versao)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PoliticaVersaoDetalhe
	for rows.Next() {
		var d PoliticaVersaoDetalhe
		var hash, diff, snap []byte
		if err := rows.Scan(&d.Versao, &d.Motivo, &d.AutorID, &d.Autor, &d.Revisor, &d.PublicadaEm, &d.RestauraVersao, &hash, &diff, &snap); err != nil {
			return nil, err
		}
		d.Hash = hex.EncodeToString(hash)
		if err := json.Unmarshal(diff, &d.Diff); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(snap, &d.Snapshot); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListarVersoes lista as versões publicadas, da mais nova para a mais antiga, com o diff de cada uma.
func (s *Service) ListarVersoes(ctx context.Context) ([]PoliticaVersao, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return nil, err
	}
	out := []PoliticaVersao{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := s.lerVersoes(ctx, tx, nil)
		for _, d := range l {
			out = append(out, d.PoliticaVersao)
		}
		return err
	})
	return out, err
}

// ObterVersao devolve uma versão com o snapshot.
func (s *Service) ObterVersao(ctx context.Context, versao int64) (PoliticaVersaoDetalhe, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaVersaoDetalhe{}, err
	}
	var out PoliticaVersaoDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := s.lerVersoes(ctx, tx, &versao)
		if err != nil {
			return err
		}
		if len(l) == 0 {
			return apperr.NotFound("Versão da política")
		}
		out = l[0]
		return nil
	})
	return out, err
}

// ImpactoVersao diz o que mudaria para as pessoas se a versão fosse restaurada agora (o «impacto» da restauração).
func (s *Service) ImpactoVersao(ctx context.Context, versao int64) (PoliticaImpacto, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaImpacto{}, err
	}
	var out PoliticaImpacto
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		l, err := s.lerVersoes(ctx, tx, &versao)
		if err != nil {
			return err
		}
		if len(l) == 0 {
			return apperr.NotFound("Versão da política")
		}
		atuais, err := lerGruposPolitica(ctx, tx)
		if err != nil {
			return err
		}
		out, err = s.impactoDe(ctx, tx, gruposRestauraveis(l[0].Snapshot, porID(atuais)))
		return err
	})
	return out, err
}

// gruposRestauraveis são os grupos do snapshot que ainda existem e não são o de sistema: o resto não se restaura.
func gruposRestauraveis(snap PoliticaSnapshot, atuais map[uuid.UUID]PoliticaGrupo) []PoliticaGrupo {
	out := []PoliticaGrupo{}
	for _, g := range snap.Grupos {
		if a, ok := atuais[g.ID]; ok && !a.Sistema && !g.Sistema {
			g.Permissoes, g.Negadas = normLista(g.Permissoes), normLista(g.Negadas)
			out = append(out, g)
		}
	}
	return out
}

// RestaurarVersao publica o snapshot antigo como versão nova (o histórico não se apaga). Grupos que não existem mais, ou o de sistema, ficam
// como estão. Com a publicação a quatro mãos ligada, a restauração vira o rascunho de quem pede e espera a confirmação de outra pessoa.
func (s *Service) RestaurarVersao(ctx context.Context, versao int64, in PoliticaPublicarInput) (PoliticaPublicacao, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaPublicacao{}, err
	}
	motivo := strings.TrimSpace(in.Motivo)
	if n := len([]rune(motivo)); n < 3 || n > 500 {
		return PoliticaPublicacao{}, apperr.Invalid(map[string]string{"motivo": "Informe o motivo da restauração (de 3 a 500 caracteres)."})
	}
	eu := authctx.Atual(ctx).UserID
	var out PoliticaPublicacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := s.lerVersoes(ctx, tx, &versao)
		if err != nil {
			return err
		}
		if len(l) == 0 {
			return apperr.NotFound("Versão da política")
		}
		atuais, err := lerGruposPolitica(ctx, tx)
		if err != nil {
			return err
		}
		mapa := porID(atuais)
		restaurar := gruposRestauraveis(l[0].Snapshot, mapa)
		var mudam []PoliticaGrupo
		for _, g := range restaurar {
			if _, mudou := diffGrupo(mapa[g.ID], g); mudou {
				mudam = append(mudam, g)
			}
		}
		if len(mudam) == 0 {
			return apperr.ConflictCode("politica_sem_mudanca", "Nada muda: a política em vigor já é a dessa versão.")
		}
		qm, err := quatroMaos(ctx, tx)
		if err != nil {
			return err
		}
		if qm {
			versoes, err := versoesDosGrupos(ctx, tx)
			if err != nil {
				return err
			}
			grupos := make([]PoliticaRascunhoGrupo, len(mudam))
			for i, g := range mudam {
				grupos[i] = PoliticaRascunhoGrupo{PoliticaGrupo: g, Base: versoes[g.ID]}
			}
			raw, err := json.Marshal(grupos)
			if err != nil {
				return err
			}
			var rascunho uuid.UUID
			if err := tx.QueryRow(ctx, `INSERT INTO politica_rascunhos (id, tenant_id, autor_id, grupos, estado, restaura_versao, motivo) VALUES ($1, app_tenant(), $2, $3, 'aguardando_revisao', $4, $5)
				ON CONFLICT (tenant_id, autor_id) DO UPDATE SET grupos = EXCLUDED.grupos, estado = 'aguardando_revisao', restaura_versao = EXCLUDED.restaura_versao, motivo = EXCLUDED.motivo, atualizado_em = now()
				RETURNING id`,
				uuid.Must(uuid.NewV7()), eu, raw, versao, motivo).Scan(&rascunho); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "politica", rascunho, "revisao_solicitada", map[string]any{"restaura_versao": versao, "motivo": motivo}); err != nil {
				return err
			}
			out = PoliticaPublicacao{Estado: "aguardando_revisao"}
			return nil
		}
		entradas := make([]entradaPolitica, len(mudam))
		for i, g := range mudam {
			entradas[i] = entradaPolitica{PoliticaGrupo: g}
		}
		v, err := s.aplicarPolitica(ctx, tx, entradas, motivo, eu, nil, &versao)
		if err != nil {
			return err
		}
		out = PoliticaPublicacao{Publicada: true, Estado: "publicada", Versao: &v}
		return nil
	})
	return out, err
}

// ---- Configuração ----

// ObterConfigPolitica lê a configuração de publicação da empresa.
func (s *Service) ObterConfigPolitica(ctx context.Context) (PoliticaConfig, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaConfig{}, err
	}
	var out PoliticaConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out.QuatroMaos, err = quatroMaos(ctx, tx)
		return err
	})
	return out, err
}

// SalvarConfigPolitica liga ou desliga a publicação a quatro mãos. Ligar exige pelo menos duas pessoas que administram os grupos (senão
// ninguém conseguiria publicar).
func (s *Service) SalvarConfigPolitica(ctx context.Context, in PoliticaConfig) (PoliticaConfig, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaConfig{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.QuatroMaos {
			pessoas, err := s.pessoasAptas(ctx, tx)
			if err != nil {
				return err
			}
			modos := authctx.Atual(ctx).AcessoModos
			n := 0
			for _, p := range pessoas {
				if acesso.CompilarCamadas(p.Cam).EmVigor(acaoAdministrarGrupo, modos) {
					n++
				}
			}
			if n < 2 {
				return apperr.Conflict("Para publicar a quatro mãos a empresa precisa de pelo menos duas pessoas que administram os grupos.")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tenant_config (tenant_id, publicacao_quatro_maos) VALUES (app_tenant(), $1)
			ON CONFLICT (tenant_id) DO UPDATE SET publicacao_quatro_maos = EXCLUDED.publicacao_quatro_maos`, in.QuatroMaos); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "politica", uuid.Must(uuid.NewV7()), "quatro_maos_alterado", map[string]any{"quatro_maos": in.QuatroMaos})
	})
	return in, err
}
