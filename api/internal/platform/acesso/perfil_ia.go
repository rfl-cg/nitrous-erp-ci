package acesso

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"strings"
	"time"
)

type RegraIA struct {
	Tipo      string            `json:"sujeito_tipo"`
	ID        uuid.UUID         `json:"sujeito_id"`
	Modulos   []string          `json:"modulos"`
	Negados   []string          `json:"modulos_negados"`
	Propor    []string          `json:"propor"`
	SemPropor []string          `json:"propor_negados"`
	Campos    map[string]string `json:"campos"`
	Dias      int               `json:"retencao_dias"`
	Dia       *int64            `json:"teto_grupo_dia"`
	Mes       *int64            `json:"teto_grupo_mes"`
	Restricao bool              `json:"-"`
}
type PerfilIA struct {
	Modulos []string  `json:"modulos"`
	Hash    string    `json:"hash"`
	Dias    int       `json:"retencao_dias"`
	Grupos  []RegraIA `json:"-"`
	campos  map[string]string
	regras  []RegraIA
}

func LerPerfilIA(ctx context.Context, q consultaUma, tenant, usuario, loja uuid.UUID, agora time.Time) (*PerfilIA, error) {
	cam, _, err := LerCamadas(ctx, q, usuario, agora)
	if err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	tipos := map[uuid.UUID]TipoGrupo{}
	for _, g := range cam.Grupos {
		ids = append(ids, g.ID)
		tipos[g.ID] = g.Tipo
	}
	var raw []byte
	err = q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(to_jsonb(p) ORDER BY sujeito_tipo,sujeito_id),'[]') FROM politica_ia p WHERE tenant_id=$1 AND
 (sujeito_tipo='empresa' OR (sujeito_tipo='usuario' AND sujeito_id=$2) OR (sujeito_tipo='grupo' AND sujeito_id=ANY($3)) OR (sujeito_tipo='loja' AND sujeito_id=$4))`, tenant, usuario, ids, loja).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var rs []RegraIA
	if err = json.Unmarshal(raw, &rs); err != nil {
		return nil, err
	}
	for i := range rs {
		r := &rs[i]
		if r.Tipo == "grupo" {
			r.Restricao = tipos[r.ID] == TipoRestricao
			delete(tipos, r.ID)
		}
	}
	for _, id := range ids {
		if t, ok := tipos[id]; ok && t != TipoRestricao {
			rs = append(rs, RegraIA{Tipo: "grupo", ID: id})
		}
	}
	return compilarIA(rs), nil
}
func compilarIA(rs []RegraIA) *PerfilIA {
	f := &PerfilIA{regras: rs}
	for _, r := range rs {
		if r.Dias > 0 && (f.Dias == 0 || r.Dias < f.Dias) {
			f.Dias = r.Dias
		}
		f.campos = JuntarCampos(f.campos, r.Campos)
		if r.Tipo == "grupo" && (r.Dia != nil || r.Mes != nil) {
			f.Grupos = append(f.Grupos, r)
		}
	}
	if f.Dias == 0 {
		f.Dias = 90
	}
	for _, m := range ModulosIA() {
		if m.Fixo || f.permite(string(m.Chave), false) {
			f.Modulos = append(f.Modulos, string(m.Chave))
		}
	}
	return f
}
func (f *PerfilIA) permite(k string, proposta bool) bool {
	var papel, concede, liga, nega bool
	for _, r := range f.regras {
		sim, nao := r.Modulos, r.Negados
		if proposta {
			sim, nao = r.Propor, r.SemPropor
		}
		aceita := sim == nil || novoConjunto(sim).tem(k)
		recusa := novoConjunto(nao).tem(k)
		switch {
		case r.Tipo == "usuario":
			if recusa {
				return false
			}
			liga = sim != nil && aceita
		case r.Tipo == "grupo" && !r.Restricao:
			papel = true
			concede = concede || aceita
			nega = nega || recusa
		default:
			if !aceita || recusa {
				return false
			}
		}
	}
	return liga || (!nega && (!papel || concede))
}
func perfilDaSessao(p authctx.Principal) *PerfilIA {
	if c, ok := p.Politica.(*Compilada); ok && c.PerfilIA != nil && c.dele(p) {
		return c.PerfilIA
	}
	f, _ := p.PerfilIA.(*PerfilIA)
	return f
}
func PerfilIADe(ctx context.Context) *PerfilIA {
	p := authctx.Atual(ctx)
	if forcarCompat.Load() || ModoEm(p.AcessoModos, "ia") != ModoAtivo {
		return nil
	}
	f := perfilDaSessao(p)
	if f == nil {
		return &PerfilIA{Dias: 90, regras: []RegraIA{{Tipo: "empresa", Modulos: []string{}}}}
	}
	c := *f
	raw, _ := json.Marshal([]any{f.regras, p.PoliticaVersao, p.AcessoVersao, p.LojaID, p.Perms, p.PermsNega, p.Campos})
	c.Hash = fmt.Sprintf("%x", sha256.Sum256(raw))
	return &c
}
func ExigirFerramentaIA(ctx context.Context, t TipoIA, n string) error {
	p := authctx.Atual(ctx)
	modo := ModoEm(p.AcessoModos, "ia")
	if forcarCompat.Load() || modo == ModoCompat {
		return nil
	}
	f := perfilDaSessao(p)
	e, ok := EntradaDaIA(t, n)
	ok = ok && f != nil && (e.Modulo == IANucleo || f.permite(string(e.Modulo), false))
	if ok && t == IATipoProposta {
		ok = f.permite(string(e.Modulo)+"."+n, true)
	}
	if ok && e.Acao != "*" {
		for _, parte := range strings.Split(e.Acao, "&") {
			tem := false
			for _, a := range strings.Split(parte, "|") {
				tem = tem || Pode(ctx, Acao(a))
			}
			ok = ok && tem
		}
	}
	if ok {
		return nil
	}
	if modo == ModoSombra {
		registrarDivergencia(p, "ia", Acao("ia.ferramenta:"+n), true, false, MotivoSombraMaisRestrita)
		return nil
	}
	return apperr.Forbidden("ferramenta_fora_do_perfil")
}
func MoldarParaIA(ctx context.Context) context.Context {
	f := PerfilIADe(ctx)
	if f == nil {
		return ctx
	}
	p := authctx.Atual(ctx)
	p.Campos = JuntarCampos(p.Campos, f.campos)
	for k, v := range p.Campos {
		if v == CampoRevelar {
			p.Campos = JuntarCampos(p.Campos, map[string]string{k: CampoMascarar})
		}
	}
	return authctx.With(ctx, p)
}
