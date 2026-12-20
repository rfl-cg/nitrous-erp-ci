package iam

import (
	"context"
	"encoding/json"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"net/http"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
)

type RascunhoPerfilIA struct {
	Versao    int64    `json:"versao" minimum:"0"`
	Herda     bool     `json:"herda"`
	Modulos   []string `json:"modulos" maxItems:"20"`
	Propostas []string `json:"propostas" maxItems:"100"`
	Dias      int      `json:"dias" minimum:"0" maximum:"365"`
}
type EditorPerfilIA struct {
	Rascunho  RascunhoPerfilIA  `json:"rascunho"`
	Catalogo  map[string]string `json:"catalogo"`
	Propostas map[string]string `json:"propostas"`
	Efetivos  []string          `json:"efetivos"`
}
type SujeitoPerfilIA struct {
	Tipo string    `query:"sujeito_tipo" enum:"grupo,usuario" required:"true"`
	ID   uuid.UUID `query:"sujeito_id" format:"uuid" required:"true"`
}

func (s *Service) EditarPerfilIA(ctx context.Context, in SujeitoPerfilIA, novo *RascunhoPerfilIA) (EditorPerfilIA, error) {
	out := EditorPerfilIA{Catalogo: map[string]string{}, Propostas: map[string]string{}, Efetivos: []string{}}
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return out, err
	}
	for _, m := range acesso.ModulosIA() {
		if !m.Fixo {
			out.Catalogo[string(m.Chave)] = m.Nome
		}
	}
	for _, e := range acesso.EntradasIA(acesso.IATipoProposta) {
		out.Propostas[string(e.Modulo)+"."+e.Nome] = e.Nome
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		id, _, err := sujeitoCampos(ctx, tx, in.Tipo, &in.ID)
		if err != nil {
			return err
		}
		if in.Tipo == "usuario" {
			p := authctx.Atual(ctx)
			f, err := acesso.LerPerfilIA(ctx, tx, p.TenantID, id, p.LojaID, s.Now())
			if err != nil {
				return err
			}
			out.Efetivos = f.Modulos
		}
		if novo != nil {
			if in.Tipo == "usuario" {
				if err := guardaAcessoPessoa(ctx, tx, id); err != nil {
					return err
				}
			}
			for _, m := range novo.Modulos {
				if out.Catalogo[m] == "" {
					return apperr.InvalidMsg("Módulo de IA desconhecido.")
				}
			}
			for _, n := range novo.Propostas {
				if out.Propostas[n] == "" {
					return apperr.InvalidMsg("Proposta desconhecida.")
				}
			}
			b, err := json.Marshal(novo)
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO politica_ia_rascunhos(sujeito_tipo,sujeito_id,versao,dados) VALUES($1,$2,1,$3) ON CONFLICT(tenant_id,sujeito_tipo,sujeito_id) DO UPDATE SET versao=politica_ia_rascunhos.versao+1,dados=excluded.dados WHERE politica_ia_rascunhos.versao=$4`, in.Tipo, id, b, novo.Versao)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return apperr.Conflict("Outra pessoa alterou o rascunho. Recarregue para revisar.")
			}
			if err := audit.Log(ctx, tx, "politica_ia_rascunhos", id, "rascunho_salvo", map[string]any{"sujeito_tipo": in.Tipo}); err != nil {
				return err
			}
		}
		var b []byte
		var v int64
		err = tx.QueryRow(ctx, `SELECT dados,versao FROM politica_ia_rascunhos WHERE sujeito_tipo=$1 AND sujeito_id=$2`, in.Tipo, id).Scan(&b, &v)
		if err == pgx.ErrNoRows {
			out.Rascunho = RascunhoPerfilIA{Herda: true, Modulos: []string{}, Propostas: []string{}}
			return nil
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(b, &out.Rascunho); err != nil {
			return err
		}
		out.Rascunho.Versao = v
		return nil
	})
	return out, err
}
func (s *Service) registrarPerfilIA(api huma.API) {
	op := func(id, metodo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: metodo, Path: "/acesso/ia", Summary: "Rascunho de perfil de IA", Tags: []string{"Configurações"}, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, acaoAdministrarGrupo)}
	}
	huma.Register(api, op("ler-perfil-ia", http.MethodGet), func(ctx context.Context, in *SujeitoPerfilIA) (*struct{ Body EditorPerfilIA }, error) {
		o, e := s.EditarPerfilIA(ctx, *in, nil)
		return &struct{ Body EditorPerfilIA }{o}, httpapi.Err(ctx, e)
	})
	huma.Register(api, op("rascunho-perfil-ia", http.MethodPut), func(ctx context.Context, in *struct {
		SujeitoPerfilIA
		Body RascunhoPerfilIA
	}) (*struct{ Body EditorPerfilIA }, error) {
		o, e := s.EditarPerfilIA(ctx, in.SujeitoPerfilIA, &in.Body)
		return &struct{ Body EditorPerfilIA }{o}, httpapi.Err(ctx, e)
	})
}
