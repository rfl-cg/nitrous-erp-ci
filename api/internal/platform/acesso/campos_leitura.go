package acesso

// Leitura de politica_campos (PERM-17): só a empresa com o módulo de alguma classe em sombra ou ativo paga a consulta, e só quando a versão
// da política muda (gatilho da migration 1621) ou uma vigência de grupo vira. Em sombra só compara e grava a divergência.

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// sqlCampos: as linhas da empresa, da pessoa e dos grupos dela. O filtro por tenant_id é explícito porque a consulta de sessão roda como
// nitrous_sys, que lê entre empresas.
const sqlCampos = `SELECT coalesce((SELECT jsonb_agg(jsonb_build_object('sujeito_tipo', p.sujeito_tipo, 'sujeito_id', p.sujeito_id, 'classe', p.classe, 'modo', p.modo))
	FROM politica_campos p WHERE p.tenant_id = $1 AND (p.sujeito_tipo = 'empresa'
		OR (p.sujeito_tipo = 'usuario' AND p.sujeito_id = $2) OR (p.sujeito_tipo = 'grupo' AND p.sujeito_id = ANY($3)))), '[]'::jsonb)`

type linhaCampo struct {
	RegraCampo
	SujeitoID uuid.UUID `json:"sujeito_id"`
}

// LerRegrasCampo lê as regras que valem para a pessoa. O segundo valor é o próximo instante em que uma vigência de grupo vira (nil = nenhum).
func LerRegrasCampo(ctx context.Context, q consultaUma, tenant, usuario uuid.UUID, agora time.Time) ([]RegraCampo, *time.Time, error) {
	cam, proximo, err := LerCamadas(ctx, q, usuario, agora)
	if err != nil {
		return nil, nil, err
	}
	tipos := make(map[uuid.UUID]TipoGrupo, len(cam.Grupos))
	ids := make([]uuid.UUID, 0, len(cam.Grupos))
	for _, g := range cam.Grupos {
		tipos[g.ID] = g.Tipo
		ids = append(ids, g.ID)
	}
	var raw []byte
	if err := q.QueryRow(ctx, sqlCampos, tenant, usuario, ids).Scan(&raw); err != nil {
		return nil, nil, err
	}
	var linhas []linhaCampo
	if err := json.Unmarshal(raw, &linhas); err != nil {
		return nil, nil, err
	}
	out := make([]RegraCampo, 0, len(linhas))
	for _, l := range linhas {
		r := l.RegraCampo
		if r.SujeitoTipo == SujeitoGrupo {
			r.GrupoTipo = tipos[l.SujeitoID]
		}
		out = append(out, r)
	}
	return out, proximo, nil
}

type entradaCampos struct {
	cfg        map[string]string // o configurado (antes do filtro por modo)
	posto, ate time.Time
}

var cacheCampos = struct {
	mu sync.Mutex
	m  map[chaveProjecao]entradaCampos
}{m: map[chaveProjecao]entradaCampos{}}

// algumCampoForaDoCompat diz se o módulo de alguma classe está em sombra ou ativo.
func algumCampoForaDoCompat(modos map[string]string) bool {
	for _, c := range classesCampo {
		if ModoEm(modos, c.LigaEm) != ModoCompat {
			return true
		}
	}
	return false
}

// CamposDaPessoa devolve as restrições de campo EM VIGOR para a pessoa (só das classes cujo módulo está «ativo»; nil = nada restrito). Nas
// classes em «sombra» compara com «ver» (o que vale hoje) e grava a divergência, sem aplicar.
func CamposDaPessoa(ctx context.Context, q consultaUma, p authctx.Principal, usuario uuid.UUID, agora time.Time) (map[string]string, error) {
	if len(p.AcessoModos) == 0 || forcarCompat.Load() || usuario == uuid.Nil || !algumCampoForaDoCompat(p.AcessoModos) {
		return nil, nil
	}
	k := chaveProjecao{p.TenantID, usuario, p.PoliticaVersao, p.AcessoVersao, impressaoModos(p.AcessoModos), 0}
	cacheCampos.mu.Lock()
	e, ok := cacheCampos.m[k]
	cacheCampos.mu.Unlock()
	if !ok || !agora.Before(e.ate) || agora.Before(e.posto) {
		regras, proximo, err := LerRegrasCampo(ctx, q, p.TenantID, usuario, agora)
		if err != nil {
			return nil, err
		}
		e = entradaCampos{cfg: ResolverCampos(regras), posto: agora, ate: agora.Add(prazoProjecao)}
		if proximo != nil && proximo.Before(e.ate) {
			e.ate = *proximo
		}
		cacheCampos.mu.Lock()
		if len(cacheCampos.m) >= tamanhoCacheProjecao {
			clear(cacheCampos.m)
		}
		cacheCampos.m[k] = e
		cacheCampos.mu.Unlock()
	}
	var out map[string]string
	for classe, modo := range e.cfg {
		modulo := ModuloDaClasse(classe)
		switch ModoEm(p.AcessoModos, modulo) {
		case ModoAtivo:
			if out == nil {
				out = map[string]string{}
			}
			out[classe] = modo
		case ModoSombra:
			registrarDivergencia(p, modulo, Acao("campo."+classe), true, false, MotivoSombraMaisRestrita)
		}
	}
	return out, nil
}
