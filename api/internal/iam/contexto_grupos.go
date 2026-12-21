package iam

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// Edição do contexto por grupo e das redes conhecidas (PERM-21, §15). A conferência a cada requisição está em contexto.go.

// RedeConhecida é uma rede da empresa («Rede da loja Centro»): CIDRs ou IPs soltos, da empresa toda ou de uma loja.
type RedeConhecida struct {
	ID       uuid.UUID  `json:"id"`
	Nome     string     `json:"nome"`
	CIDRs    []string   `json:"cidrs"`
	LojaID   *uuid.UUID `json:"loja_id,omitempty"`
	CriadoEm time.Time  `json:"criado_em"`
}

// RedeConhecidaInput cria uma rede conhecida.
type RedeConhecidaInput struct {
	Nome   string     `json:"nome" minLength:"2" maxLength:"80"`
	CIDRs  []string   `json:"cidrs" minItems:"1" maxItems:"50" doc:"CIDRs (200.10.10.0/24) ou IPs soltos" `
	LojaID *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Rede de uma loja; vazio = da empresa toda"`
}

// ContextoDoGrupo é o contexto salvo de um grupo.
type ContextoDoGrupo struct {
	GrupoID  uuid.UUID            `json:"grupo_id"`
	Grupo    string               `json:"grupo"`
	Contexto acesso.ContextoGrupo `json:"contexto"`
	EmVigor  bool                 `json:"em_vigor" doc:"Só vale com o módulo «config» em «ativo»; em outro modo fica guardado e ignorado"`
}

func (s *Service) emVigorContexto(ctx context.Context) bool {
	return acesso.ModoSessoes(authctx.Atual(ctx).AcessoModos) == acesso.ModoAtivo
}

// ListarRedesConhecidas lista as redes da empresa.
func (s *Service) ListarRedesConhecidas(ctx context.Context) ([]RedeConhecida, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return nil, err
	}
	out := []RedeConhecida{}
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, cidrs, loja_id, criado_em FROM redes_conhecidas ORDER BY nome, id`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[RedeConhecida])
		return err
	})
	return out, err
}

// CriarRedeConhecida cadastra uma rede. Todo CIDR é conferido (um texto inválido recusa a rede inteira).
func (s *Service) CriarRedeConhecida(ctx context.Context, in RedeConhecidaInput) (RedeConhecida, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return RedeConhecida{}, err
	}
	nome := strings.TrimSpace(in.Nome)
	f := apperr.Fields{}
	if utf8.RuneCountInString(nome) < 2 {
		f["nome"] = "Informe o nome da rede."
	}
	if len(in.CIDRs) == 0 || len(in.CIDRs) > 50 {
		return RedeConhecida{}, apperr.InvalidMsg("Informe de 1 a 50 endereços.")
	}
	if slices.ContainsFunc(in.CIDRs, func(ip string) bool { return utf8.RuneCountInString(ip) > 64 }) {
		return RedeConhecida{}, apperr.InvalidMsg("Cada endereço pode ter até 64 caracteres.")
	}
	if _, inv := acesso.ParseRedes(in.CIDRs); len(inv) > 0 {
		f["cidrs"] = "Endereço ou rede inválido: " + strings.Join(inv, ", ")
	}
	var out RedeConhecida
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.LojaID != nil {
			if err := perms.RequireLoja(ctx, tx, *in.LojaID); err != nil {
				return err
			}
			if err := db.ConferirIds(ctx, tx, f, "loja_id", db.Lojas, "A loja não existe.", *in.LojaID); err != nil {
				return err
			}
		}
		if len(f) > 0 {
			return f.Err()
		}
		err := tx.QueryRow(ctx, `INSERT INTO redes_conhecidas (nome, cidrs, loja_id) VALUES ($1, $2, $3) RETURNING id, nome, cidrs, loja_id, criado_em`,
			nome, in.CIDRs, in.LojaID).Scan(&out.ID, &out.Nome, &out.CIDRs, &out.LojaID, &out.CriadoEm)
		if err != nil {
			return db.UnicaEmConflito(err, "Já existe uma rede com esse nome.")
		}
		return audit.Log(ctx, tx, "rede_conhecida", out.ID, "criada", map[string]any{"nome": out.Nome, "cidrs": out.CIDRs})
	})
	return out, err
}

// ExcluirRedeConhecida apaga uma rede. Se isso deixasse quem apaga fora das redes que o grupo dele exige, a exclusão é recusada.
func (s *Service) ExcluirRedeConhecida(ctx context.Context, id uuid.UUID) error {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja *uuid.UUID
		if err := tx.QueryRow(ctx, `DELETE FROM redes_conhecidas WHERE id=$1 RETURNING loja_id`, id).Scan(&loja); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Rede")
			}
			return err
		}
		if loja != nil {
			if err := perms.RequireLoja(ctx, tx, *loja); err != nil {
				return err
			}
		}
		if err := s.naoSeTrancar(ctx, tx); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "rede_conhecida", id, "excluida", nil)
	})
}

// ObterContextoGrupo lê o contexto de um grupo.
func (s *Service) ObterContextoGrupo(ctx context.Context, id uuid.UUID) (ContextoDoGrupo, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return ContextoDoGrupo{}, err
	}
	out := ContextoDoGrupo{GrupoID: id, EmVigor: s.emVigorContexto(ctx)}
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT nome, contexto FROM grupos_acesso WHERE id = $1`, id).Scan(&out.Grupo, &raw); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Grupo")
			}
			return err
		}
		return json.Unmarshal(raw, &out.Contexto)
	})
	return out, err
}

// SalvarContextoGrupo troca o contexto de um grupo. Recusa o que trancaria a empresa (grade inválida, rede exigida sem nenhuma rede cadastrada)
// ou quem salva: o contexto novo precisa deixar quem salva entrar agora, por este canal e por este IP.
func (s *Service) SalvarContextoGrupo(ctx context.Context, id uuid.UUID, novo acesso.ContextoGrupo) (ContextoDoGrupo, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return ContextoDoGrupo{}, err
	}
	f := apperr.Fields{}
	if novo.Grade != "" && !GradeValida(novo.Grade) {
		f["contexto.grade"] = "A grade precisa ter 336 posições (7 dias × 48 faixas de meia hora) com 0 ou 1."
	}
	for _, c := range novo.NegaCanais {
		if c != acesso.CanalMCP {
			f["contexto.nega_canais"] = "Só o canal «mcp» (agentes de IA) pode ser negado."
		}
	}
	if len(novo.Apps) > 0 && (len(novo.Apps) != 1 || novo.Apps[0] != "campo") {
		f["contexto.apps"] = "O único aplicativo restrito é o Modo vendedor."
	}
	for _, acao := range novo.Acoes {
		if _, ok := acesso.Info(acesso.Acao(acao)); !ok {
			f["contexto.acoes"] = "Escolha ações do catálogo de permissões."
		}
	}
	if len(f) > 0 {
		return ContextoDoGrupo{}, f.Err()
	}
	novo.Acoes = slices.Compact(slices.Sorted(slices.Values(novo.Acoes)))
	novo.NegaCanais = slices.Compact(slices.Sorted(slices.Values(novo.NegaCanais)))
	if novo.Vazio() {
		novo = acesso.ContextoGrupo{}
	}
	raw, err := json.Marshal(novo)
	if err != nil {
		return ContextoDoGrupo{}, err
	}
	if len(raw) > 3500 {
		return ContextoDoGrupo{}, apperr.InvalidMsg("Reduza o número de ações desta regra.")
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var atuais []string
		var anterior acesso.ContextoGrupo
		if err := tx.QueryRow(ctx, `SELECT permissoes,contexto FROM grupos_acesso WHERE id=$1 FOR UPDATE`, id).Scan(&atuais, &anterior); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Grupo")
			}
			return err
		}
		if !perms.PodeConceder(ctx, atuais) || !perms.PodeConceder(ctx, anterior.Acoes) {
			return apperr.Forbidden(msgSemPoder)
		}
		if novo.SoRedesConhecidas || novo.SoRedeLoja {
			// O motor só considera redes sem loja para a regra da empresa.
			var empresa, loja bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM redes_conhecidas WHERE loja_id IS NULL),
				EXISTS (SELECT 1 FROM redes_conhecidas WHERE loja_id IS NOT NULL)`).Scan(&empresa, &loja); err != nil {
				return err
			}
			if novo.SoRedesConhecidas && !empresa {
				f["contexto.so_redes_conhecidas"] = "Cadastre uma rede da empresa sem vinculá-la a uma loja."
			}
			if novo.SoRedeLoja && !loja {
				f["contexto.so_rede_loja"] = "Cadastre uma rede vinculada a uma loja."
			}
			if len(f) > 0 {
				return f.Err()
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE grupos_acesso SET contexto = $2 WHERE id = $1`, id, raw)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Grupo")
		}
		if err := s.naoSeTrancar(ctx, tx); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "grupo_acesso", id, "contexto_alterado", map[string]any{"contexto": novo})
	})
	if err != nil {
		return ContextoDoGrupo{}, err
	}
	return s.ObterContextoGrupo(ctx, id)
}

// naoSeTrancar confere, depois da mudança e ainda na transação, se quem a fez continua passando pelo contexto dos próprios grupos agora
// (por este canal e por este IP). Quem tem acesso total nunca é cortado. Se não passa, o erro desfaz a mudança.
func (s *Service) naoSeTrancar(ctx context.Context, tx pgx.Tx) error {
	p := authctx.Atual(ctx)
	if p.Can("*") || !s.emVigorContexto(ctx) {
		return nil
	}
	u, err := s.carregar(ctx, tx, "u.id = $1", p.UserID)
	if err != nil {
		return err
	}
	err = s.contextoAtual(ctx, tx, &u, p.LojaID, acesso.CanalWeb)
	if err != nil && apperr.EhInfra(err) {
		return err
	}
	if err != nil || u.campo || slices.Contains(u.contextoNega, acaoAdministrarGrupo) {
		return apperr.ConflictCode("contexto_tranca_voce", "Esta mudança impediria você de administrar os acessos. Peça a outro administrador para fazer a alteração.")
	}
	return nil
}

func (s *Service) registrarContexto(api huma.API) {
	tag := []string{"Configurações"}
	meta := acesso.Declarar(nil, acaoAdministrarGrupo)
	huma.Register(api, huma.Operation{OperationID: "listar-redes-conhecidas", Method: http.MethodGet, Path: "/acesso/redes", Summary: "Redes conhecidas da empresa", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []RedeConhecida }, error) {
			l, err := s.ListarRedesConhecidas(ctx)
			return &struct{ Body []RedeConhecida }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-rede-conhecida", Method: http.MethodPost, Path: "/acesso/redes", DefaultStatus: http.StatusCreated, Summary: "Cadastrar uma rede conhecida", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *struct{ Body RedeConhecidaInput }) (*struct{ Body RedeConhecida }, error) {
			r, err := s.CriarRedeConhecida(ctx, in.Body)
			return &struct{ Body RedeConhecida }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "excluir-rede-conhecida", Method: http.MethodDelete, Path: "/acesso/redes/{id}", DefaultStatus: http.StatusNoContent, Summary: "Excluir uma rede conhecida", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirRedeConhecida(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, huma.Operation{OperationID: "obter-contexto-grupo", Method: http.MethodGet, Path: "/acesso/grupos/{id}/contexto", Summary: "Horário, rede e canal de um grupo", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body ContextoDoGrupo }, error) {
			c, err := s.ObterContextoGrupo(ctx, uuid.MustParse(in.ID))
			return &struct{ Body ContextoDoGrupo }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-contexto-grupo", Method: http.MethodPut, Path: "/acesso/grupos/{id}/contexto", Summary: "Trocar o horário, a rede e o canal de um grupo", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Só vale com o módulo «config» em «ativo». Os cortes da pessoa (horário e IPs do cadastro) continuam valendo por cima; o dono nunca é cortado. Recusa o que deixaria quem salva sem acesso (409 contexto_tranca_voce)."},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body acesso.ContextoGrupo
		}) (*struct{ Body ContextoDoGrupo }, error) {
			c, err := s.SalvarContextoGrupo(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body ContextoDoGrupo }{c}, httpapi.Err(ctx, err)
		})
}
