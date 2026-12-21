package iam

import (
	"context"
	"encoding/json"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"maps"
	"net/http"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"slices"
)

// RascunhoPerfilIA é o perfil de IA de um sujeito (empresa, grupo ou pessoa) em edição. Listas vazias não restringem, menos «Modulos» e
// «Propostas» quando «Herda» é falso: aí a lista é o que o sujeito pode (vazia = nada). Nada vale antes de publicar.
type RascunhoPerfilIA struct {
	Versao           int64             `json:"versao" minimum:"0"`
	Herda            bool              `json:"herda"`
	Modulos          []string          `json:"modulos" maxItems:"20"`
	ModulosNegados   []string          `json:"modulos_negados" maxItems:"20" required:"false"`
	Propostas        []string          `json:"propostas" maxItems:"100"`
	PropostasNegadas []string          `json:"propostas_negadas" maxItems:"100" required:"false"`
	Canais           []string          `json:"canais" maxItems:"10" doc:"Canais liberados; vazio = todos" required:"false"`
	CanaisNegados    []string          `json:"canais_negados" maxItems:"10" required:"false"`
	Campos           map[string]string `json:"campos" required:"false" doc:"Modo por classe de campo sensível, só para restringir"`
	Dias             int               `json:"dias" minimum:"0" maximum:"365" doc:"Dias de histórico que o sujeito lê; 0 herda"`
	TetoDia          *int64            `json:"teto_dia,omitempty" minimum:"0" doc:"Só grupo: teto diário de IA do grupo, em micro-dólares"`
	TetoMes          *int64            `json:"teto_mes,omitempty" minimum:"0" doc:"Só grupo: teto mensal de IA do grupo, em micro-dólares"`
	Expurgo          bool              `json:"expurgo" doc:"Só empresa: guarda a escolha de expurgo; hoje não apaga nenhuma conversa" required:"false"`
}
type ClasseCampoIA struct {
	Classe string   `json:"classe"`
	Nome   string   `json:"nome"`
	Modos  []string `json:"modos"`
}
type EditorPerfilIA struct {
	Rascunho    RascunhoPerfilIA  `json:"rascunho"`
	Publicado   bool              `json:"publicado" doc:"Já existe perfil publicado para o sujeito"`
	TemRascunho bool              `json:"tem_rascunho"`
	Catalogo    map[string]string `json:"catalogo"`
	Propostas   map[string]string `json:"propostas"`
	Canais      []string          `json:"canais_catalogo"`
	Classes     []ClasseCampoIA   `json:"classes"`
	Efetivos    []string          `json:"efetivos"`
	Modo        string            `json:"modo" enum:"compat,sombra,ativo" doc:"Modo do motor de IA por perfil nesta empresa: só em «ativo» o perfil publicado vale; em «sombra» só registra o que mudaria; em «compat» nada muda"`
}
type SujeitoPerfilIA struct {
	Tipo string    `query:"sujeito_tipo" enum:"empresa,grupo,usuario" required:"true"`
	ID   uuid.UUID `query:"sujeito_id" format:"uuid" required:"false" doc:"Obrigatório para grupo e pessoa"`
}

func normIA(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
func (r *RascunhoPerfilIA) normalizar() {
	r.Modulos, r.ModulosNegados, r.Propostas = normIA(r.Modulos), normIA(r.ModulosNegados), normIA(r.Propostas)
	r.PropostasNegadas, r.Canais, r.CanaisNegados = normIA(r.PropostasNegadas), normIA(r.Canais), normIA(r.CanaisNegados)
	if r.Campos == nil {
		r.Campos = map[string]string{}
	}
}
func (s *Service) catalogosIA(out *EditorPerfilIA) {
	out.Catalogo, out.Propostas, out.Efetivos = map[string]string{}, map[string]string{}, []string{}
	out.Canais = slices.Clone(acesso.CanaisIA)
	out.Classes = []ClasseCampoIA{}
	for _, m := range acesso.ModulosIA() {
		if !m.Fixo {
			out.Catalogo[string(m.Chave)] = m.Nome
		}
	}
	for _, e := range acesso.EntradasIA(acesso.IATipoProposta) {
		out.Propostas[string(e.Modulo)+"."+e.Nome] = e.Nome
	}
	for _, c := range acesso.CatalogoClasses() {
		out.Classes = append(out.Classes, ClasseCampoIA{c.Classe, c.Nome, c.Modos})
	}
}

// validarPerfilIA confere o rascunho contra os catálogos e contra o que quem edita tem: ninguém concede módulo ou proposta que o próprio
// perfil de IA não libera, nem canal que o próprio perfil não usa.
func validarPerfilIA(ctx context.Context, tipo string, r *RascunhoPerfilIA, cat *EditorPerfilIA, pub *RascunhoPerfilIA) error {
	f := apperr.Fields{}
	conf := func(campo string, itens []string, ok func(string) bool, msg string) {
		vistos := map[string]bool{}
		for _, m := range itens {
			if !ok(m) {
				f.Add(campo, msg)
				return
			}
			if vistos[m] {
				f.Add(campo, "Há item repetido na lista.")
				return
			}
			vistos[m] = true
		}
	}
	mod := func(m string) bool { return cat.Catalogo[m] != "" }
	prop := func(m string) bool { return cat.Propostas[m] != "" }
	can := func(m string) bool { return slices.Contains(cat.Canais, m) }
	conf("modulos", r.Modulos, mod, "Módulo de IA desconhecido.")
	conf("modulos_negados", r.ModulosNegados, mod, "Módulo de IA desconhecido.")
	conf("propostas", r.Propostas, prop, "Proposta desconhecida.")
	conf("propostas_negadas", r.PropostasNegadas, prop, "Proposta desconhecida.")
	conf("canais", r.Canais, can, "Canal de IA desconhecido.")
	conf("canais_negados", r.CanaisNegados, can, "Canal de IA desconhecido.")
	for _, c := range slices.Sorted(maps.Keys(r.Campos)) {
		m := r.Campos[c]
		info, ok := acesso.InfoDaClasse(c)
		if !ok {
			f.Add("campos", "Classe de campo desconhecida.")
		} else if !slices.Contains(info.Modos, m) {
			f.Add("campos", "«"+info.Nome+"» não aceita este modo.")
		}
	}
	if (r.TetoDia != nil || r.TetoMes != nil) && tipo != "grupo" {
		f.Add("teto_dia", "O teto de IA é só do grupo.")
	}
	if r.Expurgo && tipo != "empresa" {
		f.Add("expurgo", "O expurgo é só da empresa.")
	}
	if r.Herda && (len(r.Modulos) > 0 || len(r.Propostas) > 0) {
		f.Add("herda", "Para herdar, deixe módulos e propostas vazios.")
	}
	if err := f.Err(); err != nil {
		return err
	}
	if ator := acesso.PerfilIADe(ctx); ator != nil {
		for _, m := range r.Modulos {
			if !ator.PermiteModulo(m) {
				return apperr.ForbiddenCode("ia_acima_do_seu", "Você não pode liberar um módulo de IA que o seu perfil não tem.")
			}
		}
		//ordem:ok RascunhoPerfilIA.Propostas é []string, só o catálogo usa um mapa.
		for _, m := range r.Propostas {
			if !ator.PermiteProposta(m) {
				return apperr.ForbiddenCode("ia_acima_do_seu", "Você não pode liberar uma proposta de IA que o seu perfil não tem.")
			}
		}
		for _, m := range r.Canais {
			if !ator.PermiteCanal(m) {
				return apperr.ForbiddenCode("ia_acima_do_seu", "Você não pode liberar um canal de IA que o seu perfil não usa.")
			}
		}
		// «Herdar» e tirar bloqueio também abrem: o que ficou liberado a mais do que o perfil publicado tem de caber no perfil de quem edita
		if k, ok := ampliaPerfilIA(tipo, pub, r, cat, ator); !ok {
			return apperr.ForbiddenCode("ia_acima_do_seu", "Você não pode abrir "+k+" que o seu perfil de IA não tem: herdar ou tirar um bloqueio libera o que está fechado hoje.")
		}
	}
	return nil
}

// abreIA diz se a linha do perfil deixa k liberado: bloqueio vence; sem lista («Herdar») libera tudo, menos na pessoa, onde herdar só
// repassa o que vem de cima; com lista, só o que está nela.
func abreIA(tipo string, herda bool, lista, negados []string, k string) bool {
	if slices.Contains(negados, k) {
		return false
	}
	if herda {
		return tipo != "usuario"
	}
	return slices.Contains(lista, k)
}

// ampliaPerfilIA compara o rascunho com o perfil publicado do mesmo sujeito (sem perfil publicado, o ponto de partida é «Herdar», sem
// bloqueio) e confere, para cada módulo, proposta ou canal que passou a ficar liberado, que quem edita também o tem. Devolve o que
// não cabe (para a mensagem) e false.
func ampliaPerfilIA(tipo string, pub, r *RascunhoPerfilIA, cat *EditorPerfilIA, ator *acesso.PerfilIA) (string, bool) {
	ant := RascunhoPerfilIA{Herda: true}
	if pub != nil {
		ant = *pub
	}
	for _, k := range slices.Sorted(maps.Keys(cat.Catalogo)) {
		if abreIA(tipo, r.Herda, r.Modulos, r.ModulosNegados, k) && !abreIA(tipo, ant.Herda, ant.Modulos, ant.ModulosNegados, k) && !ator.PermiteModulo(k) {
			return "o módulo «" + cat.Catalogo[k] + "»", false
		}
	}
	for _, k := range slices.Sorted(maps.Keys(cat.Propostas)) {
		if abreIA(tipo, r.Herda, r.Propostas, r.PropostasNegadas, k) && !abreIA(tipo, ant.Herda, ant.Propostas, ant.PropostasNegadas, k) && !ator.PermiteProposta(k) {
			return "a proposta «" + cat.Propostas[k] + "»", false
		}
	}
	for _, k := range cat.Canais {
		if abreIA(tipo, len(r.Canais) == 0, r.Canais, r.CanaisNegados, k) && !abreIA(tipo, len(ant.Canais) == 0, ant.Canais, ant.CanaisNegados, k) && !ator.PermiteCanal(k) {
			return "o canal «" + k + "»", false
		}
	}
	return "", true
}

// lerPublicadoIA devolve o perfil publicado do sujeito no formato do rascunho (ok=false quando não há).
func lerPublicadoIA(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID) (RascunhoPerfilIA, bool, error) {
	var r RascunhoPerfilIA
	var mods, props []string
	var campos []byte
	var dias *int
	err := tx.QueryRow(ctx, `SELECT modulos,modulos_negados,propor,propor_negados,canais,canais_negados,campos,retencao_dias,teto_grupo_dia,teto_grupo_mes
		FROM politica_ia WHERE sujeito_tipo=$1 AND sujeito_id=$2`, tipo, id).Scan(&mods, &r.ModulosNegados, &props, &r.PropostasNegadas, &r.Canais, &r.CanaisNegados, &campos, &dias, &r.TetoDia, &r.TetoMes)
	if err == pgx.ErrNoRows {
		r.Herda = true
		r.normalizar()
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	r.Herda = mods == nil && props == nil
	r.Modulos, r.Propostas = mods, props
	if dias != nil {
		r.Dias = *dias
	}
	if err := db.DecodificarJSON(campos, &r.Campos, "politica_ia.campos"); err != nil {
		return r, false, err
	}
	r.normalizar()
	return r, true, nil
}

func (s *Service) sujeitoPerfilIA(ctx context.Context, tx pgx.Tx, in SujeitoPerfilIA) (uuid.UUID, error) {
	var ref *uuid.UUID
	if in.ID != uuid.Nil {
		ref = &in.ID
	}
	id, _, err := sujeitoCampos(ctx, tx, in.Tipo, ref)
	if err != nil {
		return id, err
	}
	if in.Tipo == "usuario" {
		err = guardaAcessoPessoa(ctx, tx, id)
	}
	return id, err
}

// EditarPerfilIA lê o editor (novo == nil) ou guarda o rascunho com conferência de versão. Não publica.
func (s *Service) EditarPerfilIA(ctx context.Context, in SujeitoPerfilIA, novo *RascunhoPerfilIA) (EditorPerfilIA, error) {
	var out EditorPerfilIA
	s.catalogosIA(&out)
	out.Modo = string(acesso.ModoEm(authctx.Atual(ctx).AcessoModos, "ia"))
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		id := uuid.Nil
		var err error
		if novo != nil || in.Tipo == "usuario" {
			if id, err = s.sujeitoPerfilIA(ctx, tx, in); err != nil {
				return err
			}
		} else if id, _, err = sujeitoCampos(ctx, tx, in.Tipo, refID(in.ID)); err != nil {
			return err
		}
		if in.Tipo == "usuario" {
			p := authctx.Atual(ctx)
			if f, err := acesso.LerPerfilIA(ctx, tx, p.TenantID, id, p.LojaID, s.Now()); err == nil {
				out.Efetivos = f.Modulos
			} else {
				return err
			}
		}
		if novo != nil {
			novo.normalizar()
			pub, _, err := lerPublicadoIA(ctx, tx, in.Tipo, id)
			if err != nil {
				return err
			}
			if err := validarPerfilIA(ctx, in.Tipo, novo, &out, &pub); err != nil {
				return err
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
		pub, publicado, perr := lerPublicadoIA(ctx, tx, in.Tipo, id)
		if perr != nil {
			return perr
		}
		out.Publicado = publicado
		if in.Tipo == "empresa" {
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT ia_expurgo FROM acesso_config),false)`).Scan(&pub.Expurgo); err != nil {
				return err
			}
		}
		if err == pgx.ErrNoRows {
			out.Rascunho = pub
			return nil
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(b, &out.Rascunho); err != nil {
			return err
		}
		out.Rascunho.Versao, out.TemRascunho = v, true
		out.Rascunho.normalizar()
		return nil
	})
	return out, err
}
func refID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

type PublicarPerfilIAInput struct {
	Versao int64 `json:"versao" minimum:"1" doc:"Versão do rascunho que a pessoa revisou; se mudou, a publicação é recusada"`
}

// PublicarPerfilIA grava o rascunho em politica_ia numa transação só: confere a versão, o poder de quem publica, audita e apaga o rascunho.
// O expurgo (empresa) só guarda a escolha: nada apaga conversa.
func (s *Service) PublicarPerfilIA(ctx context.Context, in SujeitoPerfilIA, versao int64) (EditorPerfilIA, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return EditorPerfilIA{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		id, err := s.sujeitoPerfilIA(ctx, tx, in)
		if err != nil {
			return err
		}
		var b []byte
		var v int64
		err = tx.QueryRow(ctx, `SELECT dados,versao FROM politica_ia_rascunhos WHERE sujeito_tipo=$1 AND sujeito_id=$2 FOR UPDATE`, in.Tipo, id).Scan(&b, &v)
		if err == pgx.ErrNoRows {
			return apperr.Conflict("Não há rascunho para publicar.")
		}
		if err != nil {
			return err
		}
		if v != versao {
			return apperr.Conflict("O rascunho mudou desde que você o revisou. Recarregue para revisar.")
		}
		var r RascunhoPerfilIA
		if err = json.Unmarshal(b, &r); err != nil {
			return err
		}
		r.normalizar()
		var cat EditorPerfilIA
		s.catalogosIA(&cat)
		pub, _, err := lerPublicadoIA(ctx, tx, in.Tipo, id)
		if err != nil {
			return err
		}
		if err = validarPerfilIA(ctx, in.Tipo, &r, &cat, &pub); err != nil {
			return err
		}
		var mods, props any
		if !r.Herda {
			mods, props = r.Modulos, r.Propostas
		}
		var dias any
		if r.Dias > 0 {
			dias = r.Dias
		}
		campos, _ := json.Marshal(r.Campos)
		if _, err = tx.Exec(ctx, `INSERT INTO politica_ia(sujeito_tipo,sujeito_id,modulos,modulos_negados,propor,propor_negados,canais,canais_negados,campos,retencao_dias,teto_grupo_dia,teto_grupo_mes)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			ON CONFLICT(tenant_id,sujeito_tipo,sujeito_id) DO UPDATE SET modulos=excluded.modulos,modulos_negados=excluded.modulos_negados,propor=excluded.propor,propor_negados=excluded.propor_negados,
			canais=excluded.canais,canais_negados=excluded.canais_negados,campos=excluded.campos,retencao_dias=excluded.retencao_dias,teto_grupo_dia=excluded.teto_grupo_dia,teto_grupo_mes=excluded.teto_grupo_mes`,
			in.Tipo, id, mods, r.ModulosNegados, props, r.PropostasNegadas, r.Canais, r.CanaisNegados, campos, dias, r.TetoDia, r.TetoMes); err != nil {
			return err
		}
		if in.Tipo == "empresa" {
			if _, err = tx.Exec(ctx, `INSERT INTO acesso_config(tenant_id,ia_expurgo) VALUES(app_tenant(),$1) ON CONFLICT(tenant_id) DO UPDATE SET ia_expurgo=excluded.ia_expurgo`, r.Expurgo); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `DELETE FROM politica_ia_rascunhos WHERE sujeito_tipo=$1 AND sujeito_id=$2`, in.Tipo, id); err != nil {
			return err
		}
		dados := map[string]any{"sujeito_tipo": in.Tipo, "versao_rascunho": v, "perfil": r}
		if err = audit.Log(ctx, tx, "politica_ia", id, "publicado", dados); err != nil {
			return err
		}
		if in.Tipo == "usuario" {
			return alertarAcessoPessoa(ctx, tx, id, "perfis de IA")
		}
		return nil
	})
	if err != nil {
		return EditorPerfilIA{}, err
	}
	return s.EditarPerfilIA(ctx, in, nil)
}
func (s *Service) registrarPerfilIA(api huma.API) {
	op := func(id, metodo, caminho string) huma.Operation {
		return huma.Operation{OperationID: id, Method: metodo, Path: caminho, Summary: "Perfil de IA: rascunho e publicação", Tags: []string{"Configurações"}, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, acaoAdministrarGrupo)}
	}
	huma.Register(api, op("ler-perfil-ia", http.MethodGet, "/acesso/ia"), func(ctx context.Context, in *SujeitoPerfilIA) (*struct{ Body EditorPerfilIA }, error) {
		o, e := s.EditarPerfilIA(ctx, *in, nil)
		return &struct{ Body EditorPerfilIA }{o}, httpapi.Err(ctx, e)
	})
	huma.Register(api, op("rascunho-perfil-ia", http.MethodPut, "/acesso/ia"), func(ctx context.Context, in *struct {
		SujeitoPerfilIA
		Body RascunhoPerfilIA
	}) (*struct{ Body EditorPerfilIA }, error) {
		o, e := s.EditarPerfilIA(ctx, in.SujeitoPerfilIA, &in.Body)
		return &struct{ Body EditorPerfilIA }{o}, httpapi.Err(ctx, e)
	})
	huma.Register(api, op("publicar-perfil-ia", http.MethodPost, "/acesso/ia/publicar"), func(ctx context.Context, in *struct {
		SujeitoPerfilIA
		Body PublicarPerfilIAInput
	}) (*struct{ Body EditorPerfilIA }, error) {
		o, e := s.PublicarPerfilIA(ctx, in.SujeitoPerfilIA, in.Body.Versao)
		return &struct{ Body EditorPerfilIA }{o}, httpapi.Err(ctx, e)
	})
}
