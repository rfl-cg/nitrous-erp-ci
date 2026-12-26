package acesso

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/token"
)

// RetencaoPadraoDias é a retenção do histórico de IA quando nenhuma camada define (ia.retencao_dias, §23.14).
const RetencaoPadraoDias = 90

type RegraIA struct {
	Tipo      string            `json:"sujeito_tipo"`
	ID        uuid.UUID         `json:"sujeito_id"`
	Modulos   []string          `json:"modulos"`
	Negados   []string          `json:"modulos_negados"`
	Propor    []string          `json:"propor"`
	SemPropor []string          `json:"propor_negados"`
	Canais    []string          `json:"canais"`
	SemCanais []string          `json:"canais_negados"`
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
	memo    *memoPerfilIA
}

// memoPerfilIA guarda o perfil já calculado (com o hash) da sessão: o cálculo roda uma vez, não a cada ferramenta.
type memoPerfilIA struct {
	uma sync.Once
	v   *PerfilIA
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
	f := &PerfilIA{regras: rs, memo: &memoPerfilIA{}}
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
		f.Dias = RetencaoPadraoDias
	}
	for _, m := range ModulosIA() {
		if m.Fixo || f.permite(string(m.Chave), false) {
			f.Modulos = append(f.Modulos, string(m.Chave))
		}
	}
	return f
}

// Canais de IA do §23.12 (app, voz, whatsapp, mcp).
const (
	CanalIAApp      = "app"
	CanalIAVoz      = "voz"
	CanalIAWhatsApp = "whatsapp"
	CanalIAMCP      = "mcp"
)

// CanaisIA são os canais pelos quais a IA pode ser usada: o administrador liga ou desliga cada um por perfil.
var CanaisIA = []string{CanalIAApp, CanalIAWhatsApp, CanalIAVoz, CanalIAMCP}

type canalIAKey struct{}

// ComCanalIA marca no contexto o canal de IA definido pelo servidor (nunca pelo corpo da requisição).
func ComCanalIA(ctx context.Context, canal string) context.Context {
	if canal == "" {
		return ctx
	}
	return context.WithValue(ctx, canalIAKey{}, canal)
}

// CanalIADe devolve o canal de IA marcado no contexto, ou «app» quando não houve marcação específica.
func CanalIADe(ctx context.Context) string {
	if c, ok := ctx.Value(canalIAKey{}).(string); ok && c != "" {
		return c
	}
	return CanalIAApp
}

func (f *PerfilIA) permite(k string, proposta bool) bool {
	return f.permiteLista(k, func(r RegraIA) ([]string, []string) {
		if proposta {
			return r.Propor, r.SemPropor
		}
		return r.Modulos, r.Negados
	})
}

// PermiteModulo, PermiteProposta e PermiteCanal dizem o que o perfil libera (para quem edita, conferir que não concede mais do que tem).
func (f *PerfilIA) PermiteModulo(k string) bool   { return f.permite(k, false) }
func (f *PerfilIA) PermiteProposta(k string) bool { return f.permite(k, true) }
func (f *PerfilIA) PermiteCanal(k string) bool {
	return f.permiteLista(k, func(r RegraIA) ([]string, []string) {
		if len(r.Canais) == 0 {
			return nil, r.SemCanais // lista de canais vazia = todos (a tela guarda «Herdar» assim); só os negados restringem
		}
		return r.Canais, r.SemCanais
	})
}

// ExigirCanalIA é a guarda única do canal: a entrada de IA que chama o provedor por um canal que o perfil de IA não libera não roda.
// Em compat nada muda; em sombra registra a divergência sem bloquear; em ativo recusa antes de chamar o provedor.
func ExigirCanalIA(ctx context.Context, canal string) error {
	p := authctx.Atual(ctx)
	modo := ModoEm(p.AcessoModos, "ia")
	if forcarCompat.Load() || modo == ModoCompat {
		return nil
	}
	if modo == ModoSombra {
		if f := perfilDaSessao(p); f != nil && !f.PermiteCanal(canal) {
			registrarDivergencia(p, "ia", Acao("ia.canal:"+canal), true, false, MotivoSombraMaisRestrita)
		}
		return nil
	}
	if f := PerfilIADe(ctx); f != nil && !f.PermiteCanal(canal) {
		MedirRecusaIA("canal", authctx.Atual(ctx).Canal)
		return apperr.ConflictCode("canal_ia_fora_do_perfil", "Seu perfil de IA não libera este canal.")
	}
	return nil
}

// ConferirCanalMCP unifica o canal «mcp» do perfil de IA (PERM-37, §23.12) com o motor de contexto do §15 (PERM-21):
// quando o perfil de IA nega «mcp», deriva o mesmo veto de contexto (`contexto_negado` / ContextoCanal) que `nega_canais ∋ mcp`.
// Em compat nada muda; em sombra registra a divergência sem bloquear; em ativo bloqueia imediatamente.
func ConferirCanalMCP(p authctx.Principal, f *PerfilIA, loja uuid.UUID) (DecisaoContexto, error) {
	modo := ModoEm(p.AcessoModos, "ia")
	if forcarCompat.Load() || modo == ModoCompat || f == nil || f.PermiteCanal(CanalIAMCP) {
		return DecisaoContexto{}, nil
	}
	if modo == ModoSombra {
		registrarDivergencia(p, "ia", Acao("ia.canal:"+CanalIAMCP), true, false, MotivoSombraMaisRestrita)
		return DecisaoContexto{}, nil
	}
	d, _ := (ContextoCompilado{}).ComCanalNegado(CanalMCP).Avaliar(Requisicao{Canal: CanalMCP}, loja)
	return d, apperr.ForbiddenCode("contexto_negado", d.Texto)
}

// ExigirCanalMCP aplica ConferirCanalMCP ao principal do contexto (defesa em profundidade no servidor MCP).
func ExigirCanalMCP(ctx context.Context) error {
	p := authctx.Atual(ctx)
	f := perfilDaSessao(p)
	if ModoEm(p.AcessoModos, "ia") == ModoAtivo {
		f = PerfilIADe(ctx)
	}
	_, err := ConferirCanalMCP(p, f, p.LojaID)
	return err
}

func (f *PerfilIA) permiteLista(k string, par func(RegraIA) ([]string, []string)) bool {
	var papel, concede, liga, nega bool
	for _, r := range f.regras {
		sim, nao := par(r)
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
		if p.DonoID() == uuid.Nil {
			return nil // job, integração ou link público: o perfil é de pessoa, a IA do sistema não tem perfil
		}
		// pessoa com o módulo em modo ativo e sem perfil carregado: nega tudo (nunca libera por esquecimento)
		return &PerfilIA{Dias: RetencaoPadraoDias, regras: []RegraIA{{Tipo: "empresa", Modulos: []string{}}}}
	}
	calc := func() *PerfilIA {
		c := *f
		raw, _ := json.Marshal([]any{f.regras, p.PoliticaVersao, p.AcessoVersao, p.LojaID, p.Perms, p.PermsNega, p.Campos})
		c.Hash = token.HashHexDe(raw)
		return &c
	}
	if f.memo == nil {
		return calc()
	}
	f.memo.uma.Do(func() { f.memo.v = calc() })
	return f.memo.v
}

// ExigirModuloIA é a guarda única das entradas de IA que não passam por ferramenta (leitura de arquivo, rascunho, resumo): sem o módulo
// no perfil de IA da pessoa, a função não roda e nada vai ao provedor.
func ExigirModuloIA(ctx context.Context, m ModuloIA) error {
	f := PerfilIADe(ctx)
	if f == nil || m == IANucleo || f.permite(string(m), false) {
		return nil
	}
	return apperr.ForbiddenCode("modulo_ia_fora_do_perfil", "Seu perfil de IA não libera esta função.")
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
	if ok && !PodeAcao(ctx, e.Acao) {
		ok = false
	}
	if ok {
		return nil
	}
	if modo == ModoSombra {
		registrarDivergencia(p, "ia", Acao("ia.ferramenta:"+n), true, false, MotivoSombraMaisRestrita)
		return nil
	}
	return apperr.Forbidden(msgFerramentaForaDoPerfil)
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
