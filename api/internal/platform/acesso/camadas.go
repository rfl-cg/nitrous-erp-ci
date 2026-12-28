package acesso

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
)

// Camadas de permissão da pessoa (PERM-22, permissoes-v2.md §5.2 e §5.4): o grupo principal, grupos adicionais (papel, complemento ou
// restrição) e os ajustes individuais tri-estado (herda = sem linha, liga, desliga). O resultado vale para a pessoa só nos módulos em modo
// «ativo» (§25.3); em «sombra» só se compara e em «compat» nada disto é lido.
//
// Ordem de força, da mais forte para a mais fraca:
//
//	restrição da empresa/loja (a vir) > grupo de restrição > ajuste individual > grupos papel/complemento
//
// Cada camada só pode negar o que a de cima concede, nunca conceder o que a de cima nega. Dentro de uma camada o resultado não depende
// da ordem dos grupos nem dos ajustes (P2); acrescentar uma concessão nunca restringe (P3); a negação de uma restrição vence qualquer
// concessão ou ajuste (P4); e a negação de um papel vence as concessões dos outros grupos, só o ajuste «liga» a desfaz.

// TipoGrupo é o tipo de um grupo de acesso (grupos_acesso.tipo).
type TipoGrupo string

const (
	TipoPapel       TipoGrupo = "papel"       // o grupo clássico: concessões se unem
	TipoComplemento TipoGrupo = "complemento" // conjunto pequeno somado a um papel («Pode emitir NF-e»): concessões se unem
	TipoRestricao   TipoGrupo = "restricao"   // só negações: valem sempre
)

// Valido diz se é um dos três tipos do spec.
func (t TipoGrupo) Valido() bool { return t == TipoPapel || t == TipoComplemento || t == TipoRestricao }

// Efeitos de um ajuste individual (usuario_ajustes.efeito). «Herda» é não ter ajuste.
const (
	AjusteLiga    = "liga"
	AjusteDesliga = "desliga"
)

// Códigos dos motivos da visão efetiva e da explicação (estáveis: viram chave de tradução e de métrica).
const (
	MotivoNegadaRestricao = "permissao.negada_restricao" // um grupo de restrição nega
	MotivoNegadaGrupo     = "permissao.negada_grupo"     // um grupo papel ou complemento nega
	MotivoAjusteLiga      = "permissao.ajuste_liga"      // o ajuste individual liga
	MotivoAjusteDesliga   = "permissao.ajuste_desliga"   // o ajuste individual desliga
)

// GrupoCamada é um grupo da pessoa como o motor o lê.
type GrupoCamada struct {
	Contexto  ContextoGrupo `json:"contexto"`
	ID        uuid.UUID     `json:"id"`
	Nome      string        `json:"nome"`
	Tipo      TipoGrupo     `json:"tipo"`
	Principal bool          `json:"principal"` // o grupo de users.grupo_id
	Concede   []string      `json:"concede"`
	Nega      []string      `json:"nega"`
}

// AjusteCamada é um ajuste individual por ação.
type AjusteCamada struct {
	Acao   string `json:"acao"`
	Efeito string `json:"efeito"` // AjusteLiga ou AjusteDesliga
	Motivo string `json:"motivo,omitempty"`
}

// Camadas é a configuração nova de uma pessoa, antes de compilar.
type Camadas struct {
	Grupos  []GrupoCamada
	Ajustes []AjusteCamada
}

// OrigemRegra diz de onde veio uma decisão da visão efetiva.
type OrigemRegra struct {
	Tipo  string    `json:"tipo"` // «grupo», «ajuste» ou vazio (nada concede)
	ID    uuid.UUID `json:"id,omitempty"`
	Nome  string    `json:"nome,omitempty"`
	Grupo TipoGrupo `json:"grupo_tipo,omitempty"` // o tipo do grupo, quando a origem é um grupo
	Regra string    `json:"regra,omitempty"`      // a chave ou o curinga que casou
}

// Veredito é a decisão de uma ação pelas camadas novas, com o motivo e a origem.
type Veredito struct {
	Permitido bool        `json:"permitido"`
	Codigo    string      `json:"codigo"`
	Origem    OrigemRegra `json:"origem"`
}

type grupoCompilado struct {
	GrupoCamada
	concede, nega conjunto
}

// Efetivas são as camadas compiladas. Imutáveis; seguras para uso concorrente.
type Efetivas struct {
	grupos  []grupoCompilado // ordem canônica (nome, id): a origem citada não depende da ordem de entrada
	ajustes map[string]AjusteCamada
	uniao   conjunto // concessões de papéis e complementos, mais as chaves ligadas por ajuste
}

// CompilarCamadas compila as camadas. Grupo repetido vale uma vez (o principal prevalece); grupo de restrição nunca concede.
func CompilarCamadas(c Camadas) *Efetivas {
	e := &Efetivas{ajustes: make(map[string]AjusteCamada, len(c.Ajustes))}
	visto := map[uuid.UUID]int{}
	for _, g := range c.Grupos {
		if i, ok := visto[g.ID]; ok {
			if g.Principal && !e.grupos[i].Principal {
				e.grupos[i].Principal = true
			}
			continue
		}
		if !g.Tipo.Valido() {
			g.Tipo = TipoPapel
		}
		if g.Tipo == TipoRestricao {
			g.Concede = nil
		}
		visto[g.ID] = len(e.grupos)
		e.grupos = append(e.grupos, grupoCompilado{GrupoCamada: g, concede: novoConjunto(g.Concede), nega: novoConjunto(semCuringaTotal(g.Nega))})
	}
	slices.SortFunc(e.grupos, func(a, b grupoCompilado) int {
		return cmp.Or(strings.Compare(a.Nome, b.Nome), strings.Compare(a.ID.String(), b.ID.String()))
	})
	var uniao []string
	for _, g := range e.grupos {
		uniao = append(uniao, g.Concede...)
	}
	for _, a := range c.Ajustes {
		if a.Acao == "" || a.Acao == "*" || (a.Efeito != AjusteLiga && a.Efeito != AjusteDesliga) {
			continue
		}
		e.ajustes[a.Acao] = a
		if a.Efeito == AjusteLiga {
			uniao = append(uniao, a.Acao)
		}
	}
	e.uniao = novoConjunto(uniao)
	return e
}

// semCuringaTotal tira «*» de uma lista de negações: não se nega tudo (invariante 6, §5.6).
func semCuringaTotal(l []string) []string {
	if !slices.Contains(l, "*") {
		return l
	}
	return slices.DeleteFunc(slices.Clone(l), func(s string) bool { return s == "*" })
}

// Decidir aplica a álgebra do §5.4 a uma ação.
func (e *Efetivas) Decidir(acao string) Veredito {
	recurso, impressao := strings.CutSuffix(acao, sufixoImprimir)
	if !impressao {
		return e.porRegra(acao)
	}
	// PERM-18b: «.imprimir» nasce do «.ver». A negação explícita vence; fora ela, vale o veredito de «.ver» quando ninguém fala de
	// «.imprimir» ou quando a pessoa nem pode ver (toda impressão exige a leitura). Simulador, visão da pessoa, prévia, explicação e
	// bloqueio saem daqui.
	v, negada := e.negaImpressao(acao)
	if negada {
		return v
	}
	if ver := e.porRegra(recurso + ".ver"); !ver.Permitido || v.Codigo == MotivoAusente {
		return ver
	}
	return v
}

const sufixoImprimir = ".imprimir"

// negaImpressao diz se alguma camada tira explicitamente a impressão (restrição, ajuste ou grupo): é o que entra em PermsNega.
func (e *Efetivas) negaImpressao(acao string) (Veredito, bool) {
	v := e.porRegra(acao)
	return v, !v.Permitido && v.Codigo != MotivoAusente
}

// porRegra aplica a precedência das camadas à chave, sem a herança de «.imprimir».
func (e *Efetivas) porRegra(acao string) Veredito {
	for _, g := range e.grupos { // 1. restrição: nega sempre
		if g.Tipo == TipoRestricao {
			if r := g.nega.cobre(acao); r != "" {
				return Veredito{false, MotivoNegadaRestricao, OrigemRegra{"grupo", g.ID, g.Nome, g.Tipo, r}}
			}
		}
	}
	if a, ok := e.ajustes[acao]; ok { // 2. ajuste individual
		if a.Efeito == AjusteDesliga {
			return Veredito{false, MotivoAjusteDesliga, OrigemRegra{Tipo: "ajuste", Nome: "Ajuste da pessoa", Regra: acao}}
		}
		return Veredito{true, MotivoAjusteLiga, OrigemRegra{Tipo: "ajuste", Nome: "Ajuste da pessoa", Regra: acao}}
	}
	for _, g := range e.grupos { // 3. negação de papel ou complemento
		if g.Tipo != TipoRestricao {
			if r := g.nega.cobre(acao); r != "" {
				return Veredito{false, MotivoNegadaGrupo, OrigemRegra{"grupo", g.ID, g.Nome, g.Tipo, r}}
			}
		}
	}
	for _, g := range e.grupos { // 4. concessão
		if r := g.concede.cobre(acao); r != "" {
			return Veredito{true, MotivoConcedida, OrigemRegra{"grupo", g.ID, g.Nome, g.Tipo, r}}
		}
	}
	return Veredito{Codigo: MotivoAusente}
}

// Pode diz se as camadas concedem a ação.
func (e *Efetivas) Pode(acao string) bool { return e.Decidir(acao).Permitido }

// Concede é a lista de concessões (com curinga) que as camadas somam, ordenada e sem repetição.
func (e *Efetivas) Concede() []string {
	out := make([]string, 0, len(e.uniao.exatas))
	for k := range e.uniao.exatas {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Projecao é o que o principal recebe das camadas: as concessões, as negações exatas por cima delas e, para o modo sombra, o que a
// configuração nova daria.
type Projecao struct {
	Contexto ContextoCompilado
	Perms    []string
	Nega     []string
	Novas    *authctx.PermsNovas
}

// UniversoDeAcoes é o conjunto de ações que a projeção avalia: o catálogo mais as ações dos ajustes.
func (e *Efetivas) UniversoDeAcoes() []string {
	var out []string
	for _, m := range Catalogo() {
		for _, a := range m.Acoes {
			out = append(out, string(a.Chave))
		}
	}
	for k := range e.ajustes {
		out = append(out, k)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Projetar calcula o que vale para a pessoa em cada módulo (§25.3): a configuração nova nos módulos «ativo» e a compat (as concessões do
// grupo principal, compat) nos demais. Sem nenhum módulo «ativo», Perms é a lista compat e Nega é vazia; com algum, Perms é a união das
// concessões e Nega leva as chaves exatas que a regra em vigor nega (o curinga «*» do administrador continua em Perms: as regras de
// loja e de dono que olham «*» seguem iguais). Novas só vem preenchida quando há módulo em «sombra».
func (e *Efetivas) Projetar(compat []string, modos map[string]string) Projecao {
	ativo, sombra := false, false
	for _, m := range modos {
		ativo = ativo || Modo(m) == ModoAtivo
		sombra = sombra || Modo(m) == ModoSombra
	}
	out := Projecao{Perms: compat}
	if !ativo && !sombra {
		return out
	}
	base := novoConjunto(compat)
	uniao := novoConjunto(append(slices.Clone(e.Concede()), compat...))
	var nega, novaNega []string
	for _, a := range e.UniversoDeAcoes() {
		modo := ModoEm(modos, ModuloDe(Acao(a)))
		// PERM-18b: «.imprimir» não tem concessão própria: só a negação explícita o tira, e só em módulo fora do compat. Vale mesmo
		// que ninguém conceda a chave, senão negar não teria efeito em quem tem as permissões uma a uma.
		if strings.HasSuffix(a, sufixoImprimir) {
			if _, negada := e.negaImpressao(a); negada && modo != ModoCompat {
				novaNega = append(novaNega, a)
				if modo == ModoAtivo {
					nega = append(nega, a)
				}
			}
			continue
		}
		if !uniao.tem(a) {
			continue
		}
		novo := e.Pode(a)
		if !novo {
			novaNega = append(novaNega, a)
		}
		vigor := base.tem(a)
		if modo == ModoAtivo {
			vigor = novo
		}
		if !vigor {
			nega = append(nega, a)
		}
	}
	if sombra {
		out.Novas = &authctx.PermsNovas{Concede: uniao.lista(), Nega: authctx.Negacoes(novaNega)}
	}
	if ativo {
		out.Perms = uniao.lista()
		out.Nega = authctx.Negacoes(nega)
	}
	return out
}

// lista devolve as chaves do conjunto, ordenadas.
func (s conjunto) lista() []string {
	out := make([]string, 0, len(s.exatas))
	for k := range s.exatas {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ImpressaoNegada é a única regra que barra a impressão de um principal (chave «<recurso>.imprimir»): negação explícita com o módulo
// em «ativo». Em «sombra» não barra, mas registra quem perderia a impressão, como as demais permissões.
func ImpressaoNegada(p authctx.Principal, chave string) bool {
	if forcarCompat.Load() {
		return false
	}
	modulo := ModuloDe(Acao(chave))
	switch ModoEm(p.AcessoModos, modulo) {
	case ModoAtivo:
		return slices.Contains(p.PermsNega, chave)
	case ModoSombra:
		if p.PermsNovas != nil && slices.Contains(p.PermsNovas.Nega, chave) {
			registrarDivergencia(p, modulo, Acao(chave), true, false, MotivoSombraMaisRestrita)
		}
	}
	return false
}

// ModoEm devolve o modo de um módulo numa empresa: o do módulo, senão o do «*», senão compat (a mesma regra do motor).
func ModoEm(modos map[string]string, modulo string) Modo {
	if m, ok := modos[modulo]; ok && Modo(m).Valido() {
		return Modo(m)
	}
	if m, ok := modos["*"]; ok && Modo(m).Valido() {
		return Modo(m)
	}
	return ModoCompat
}

// ---- Leitura do banco e cache ----

type consultaUma interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const sqlCamadas = `SELECT jsonb_build_object(
	'grupos', coalesce((SELECT jsonb_agg(jsonb_build_object('id', g.id, 'nome', g.nome, 'tipo', g.tipo, 'principal', x.principal, 'concede', g.permissoes, 'nega', g.negadas, 'contexto', g.contexto))
		FROM (SELECT u.grupo_id, true AS principal FROM users u WHERE u.id = $1
			UNION ALL
			SELECT ug.grupo_id, false FROM usuario_grupos ug WHERE ug.usuario_id = $1
				AND (ug.valido_de IS NULL OR ug.valido_de <= $2) AND (ug.valido_ate IS NULL OR ug.valido_ate > $2)) x
		JOIN grupos_acesso g ON g.id = x.grupo_id), '[]'::jsonb),
	'ajustes', coalesce((SELECT jsonb_agg(jsonb_build_object('acao', a.acao, 'efeito', a.efeito)) FROM usuario_ajustes a WHERE a.usuario_id = $1), '[]'::jsonb),
	'proximo', (SELECT min(t) FROM (
		SELECT valido_de AS t FROM usuario_grupos WHERE usuario_id = $1 AND valido_de > $2
		UNION ALL SELECT valido_ate FROM usuario_grupos WHERE usuario_id = $1 AND valido_ate > $2) v))`

type camadasLidas struct {
	Grupos  []GrupoCamada  `json:"grupos"`
	Ajustes []AjusteCamada `json:"ajustes"`
	Proximo *time.Time     `json:"proximo"`
}

// LerCamadas lê as camadas da pessoa com uma consulta só (serve ao pool do sys e à transação da empresa). O segundo valor é o próximo
// instante em que uma vigência começa ou termina (nil = nenhum): passado ele, o resultado deve ser lido de novo.
func LerCamadas(ctx context.Context, q consultaUma, usuario uuid.UUID, agora time.Time) (Camadas, *time.Time, error) {
	var raw []byte
	if err := q.QueryRow(ctx, sqlCamadas, usuario, agora).Scan(&raw); err != nil {
		return Camadas{}, nil, err
	}
	var l camadasLidas
	if err := json.Unmarshal(raw, &l); err != nil {
		return Camadas{}, nil, err
	}
	return Camadas{Grupos: l.Grupos, Ajustes: l.Ajustes}, l.Proximo, nil
}

type chaveProjecao struct {
	tenant, usuario uuid.UUID
	pv, av          int64
	modos           string
	compat          uint64
}

type entradaProjecao struct {
	proj  Projecao
	ate   time.Time // fim da vigência mais próxima ou o prazo de segurança do cache
	posto time.Time
}

// prazoProjecao é a rede de segurança do cache: mesmo sem mudança de versão, a projeção é lida de novo depois disto.
const prazoProjecao = 5 * time.Minute

const tamanhoCacheProjecao = 4096

var projecoes = struct {
	mu sync.Mutex
	m  map[chaveProjecao]entradaProjecao
}{m: map[chaveProjecao]entradaProjecao{}}

// ProjecaoDaPessoa devolve a projeção das camadas da pessoa para os módulos em sombra ou ativo da empresa, lendo do banco só quando a
// versão (da política da empresa e da pessoa) mudou, uma vigência virou ou o prazo de segurança passou. Empresa sem módulo fora do
// compat, ou com o motor forçado a compat, devolve a lista compat sem ir ao banco.
func ProjecaoDaPessoa(ctx context.Context, q consultaUma, tenant, usuario uuid.UUID, pv, av int64, modos map[string]string, compat []string, agora time.Time) (Projecao, error) {
	if len(modos) == 0 || forcarCompat.Load() {
		return Projecao{Perms: compat}, nil
	}
	k := chaveProjecao{tenant, usuario, pv, av, impressaoModos(modos), impressao(compat)}
	projecoes.mu.Lock()
	if e, ok := projecoes.m[k]; ok && agora.Before(e.ate) && !agora.Before(e.posto) {
		projecoes.mu.Unlock()
		return e.proj, nil
	}
	projecoes.mu.Unlock()
	cam, proximo, err := LerCamadas(ctx, q, usuario, agora)
	if err != nil {
		return Projecao{}, err
	}
	proj := CompilarCamadas(cam).Projetar(compat, modos)
	if ModoSessoes(modos) != ModoCompat {
		if proj.Contexto, err = cam.Contexto(ctx, q, tenant); err != nil {
			return Projecao{}, err
		}
	}
	ate := agora.Add(prazoProjecao)
	if proximo != nil && proximo.Before(ate) {
		ate = *proximo
	}
	projecoes.mu.Lock()
	if len(projecoes.m) >= tamanhoCacheProjecao {
		clear(projecoes.m)
	}
	projecoes.m[k] = entradaProjecao{proj: proj, ate: ate, posto: agora}
	projecoes.mu.Unlock()
	return proj, nil
}

// LimparProjecoes esvazia o cache das projeções (testes).
func LimparProjecoes() {
	projecoes.mu.Lock()
	clear(projecoes.m)
	projecoes.mu.Unlock()
}

// decisorCamadas é o decisor novo padrão do modo sombra: a decisão das camadas de grupo e ajuste (principal.PermsNovas). Sem camadas novas
// na pessoa, devolve a decisão compat (nunca diverge).
func decisorCamadas(p authctx.Principal, q Pergunta) Efeito {
	if p.PermsNovas == nil {
		if compiladaDe(p).pode(string(q.Acao)) {
			return Permitir
		}
		return Negar
	}
	novo := p
	novo.Perms, novo.PermsNega, novo.PermsNovas, novo.Politica = p.PermsNovas.Concede, p.PermsNovas.Nega, nil, nil
	if cache.obter(novo).pode(string(q.Acao)) {
		return Permitir
	}
	return Negar
}

// compat é o conjunto das concessões do grupo principal: o que a pessoa tem hoje, sem as camadas novas.
func (e *Efetivas) compat() conjunto {
	for _, g := range e.grupos {
		if g.Principal {
			return g.concede
		}
	}
	return conjunto{}
}

// compatTem diz se o grupo principal dá a ação; «.imprimir» segue o «.ver».
func (e *Efetivas) compatTem(base conjunto, acao string) bool {
	if recurso, ok := strings.CutSuffix(acao, sufixoImprimir); ok {
		return base.tem(recurso + ".ver")
	}
	return base.tem(acao)
}

// EmVigor diz se a ação vale para a pessoa agora: a regra nova nos módulos «ativo», a compat (grupo principal) nos demais.
func (e *Efetivas) EmVigor(acao string, modos map[string]string) bool {
	if ModoEm(modos, ModuloDe(Acao(acao))) == ModoAtivo {
		return e.Pode(acao)
	}
	return e.compatTem(e.compat(), acao)
}

// AcessoLinhaEfetiva é uma ação da visão efetiva de uma pessoa: o que valia, o que a configuração nova dá e de onde vem.
type AcessoLinhaEfetiva struct {
	Chave      string      `json:"chave"`
	Nome       string      `json:"nome"`
	ModuloNome string      `json:"modulo"`
	Modo       Modo        `json:"modo" doc:"Modo do módulo na empresa: compat, sombra ou ativo"`
	Compat     bool        `json:"compat" doc:"O usuário tem a ação apenas pelo grupo principal (regra anterior às novas camadas)"`
	Novo       bool        `json:"novo" doc:"A pessoa teria a ação com os grupos adicionais, as restrições e os ajustes"`
	EmVigor    bool        `json:"em_vigor" doc:"O que vale hoje: novo nos módulos ativos, compat nos demais"`
	Codigo     string      `json:"codigo" doc:"Motivo estável da decisão nova (permissao.concedida, permissao.negada_restricao…)"`
	Origem     OrigemRegra `json:"origem"`
	Ajuste     string      `json:"ajuste,omitempty" doc:"Ajuste individual da pessoa nesta ação: ativa ou desativa; vazio: herda"`
}

// Visao devolve a visão efetiva de todas as ações do catálogo, na ordem do catálogo (a tela agrupa por módulo).
func (e *Efetivas) Visao(modos map[string]string) []AcessoLinhaEfetiva {
	base := e.compat()
	var out []AcessoLinhaEfetiva
	for _, m := range Catalogo() {
		for _, a := range m.Acoes {
			k := string(a.Chave)
			v := e.Decidir(k)
			modulo := ModuloDe(a.Chave)
			modo := ModoEm(modos, modulo)
			l := AcessoLinhaEfetiva{Chave: k, Nome: a.Nome, ModuloNome: m.Nome, Modo: modo, Compat: e.compatTem(base, k), Novo: v.Permitido, Codigo: v.Codigo, Origem: v.Origem, Ajuste: e.ajustes[k].Efeito}
			l.EmVigor = l.Compat
			if modo == ModoAtivo {
				l.EmVigor = l.Novo
			}
			out = append(out, l)
		}
	}
	return out
}
