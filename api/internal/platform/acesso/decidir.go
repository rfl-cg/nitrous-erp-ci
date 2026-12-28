package acesso

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso/casar"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// Mensagens que o legado já devolvia (zero mudança de comportamento).
const (
	MsgSemLogin     = "Faça login para continuar."
	MsgSemPermissao = apperr.MsgSemPermissao
)

type Efeito int

const (
	Negar Efeito = iota
	Permitir
	PermitirComObrigacoes // reservado: nenhuma obrigação existe no modo compatível
)

func (e Efeito) String() string {
	switch e {
	case Permitir:
		return "permitir"
	case PermitirComObrigacoes:
		return "permitir_com_obrigacoes"
	}
	return "negar"
}

// Recurso é o «r» da pergunta ⟨S, a, r, c⟩. No modo compatível nenhum atributo é lido; o campo existe para os escopos e limites das próximas tarefas.
type Recurso struct {
	Dominio  Dominio
	ID       uuid.UUID
	LojaID   uuid.UUID
	DonoFunc uuid.UUID
	DonoUser uuid.UUID
}

// Pergunta é ⟨a, r⟩; o sujeito e o contexto vêm da política compilada e do ctx.
type Pergunta struct {
	Acao    Acao
	Recurso Recurso
}

// Obrigacao e Aviso nascem vazios: nenhuma regra os produz no modo compatível.
type Obrigacao struct{ Tipo string }
type Aviso struct{ Codigo, Texto string }

// Motivo explica uma parte da decisão. Os códigos são estáveis (viram chave de tradução e de métrica).
type Motivo struct {
	Codigo string // «permissao.concedida», «permissao.ausente»
	Acao   Acao
	Origem string // «grupo», «escopo», «vinculo»
	Regra  string // a concessão que casou («*», «vendas.*», a própria chave)
}

const (
	MotivoConcedida = "permissao.concedida"
	MotivoAusente   = "permissao.ausente"
	MotivoNegada    = "permissao.negada" // uma camada nova (restrição, negação de grupo ou ajuste «desliga») nega o que foi concedido (PERM-22)
	MotivoSemLogin  = "sujeito.ausente"
)

// Decisao é a resposta do motor. ID só é preenchido quando alguém pede a explicação (Explicar): decisão permitida no caminho quente não gera UUID.
type Decisao struct {
	ID         uuid.UUID
	Efeito     Efeito
	Obrigacoes []Obrigacao
	Avisos     []Aviso
	Motivos    []Motivo
}

// Decidir é puro (sem E/S). Passos do spec §6.4: invariantes, emergência, contexto, permissão, escopo, limites e obrigações;
// no modo compatível só a permissão decide, e os demais passos não têm regras para aplicar.
func (c *Compilada) Decidir(p Pergunta) Decisao {
	if regra := c.concede(string(p.Acao)); regra != "" {
		return Decisao{Efeito: Permitir, Motivos: []Motivo{{Codigo: MotivoConcedida, Acao: p.Acao, Origem: c.origem, Regra: regra}}}
	}
	if c.negada(string(p.Acao)) && c.tem(string(p.Acao)) {
		return Decisao{Efeito: Negar, Motivos: []Motivo{{Codigo: MotivoNegada, Acao: p.Acao, Origem: "camada"}}}
	}
	return Decisao{Efeito: Negar, Motivos: []Motivo{{Codigo: MotivoAusente, Acao: p.Acao, Origem: c.origem}}}
}

// Pode diz se a ação é concedida (sem alocar), no mesmo formato do legado.
func (c *Compilada) Pode(acao string) bool { return c.pode(acao) }

// ---- Modo legado e observador (testes) ----

var (
	legado     atomic.Bool
	observador atomic.Pointer[func(ctx context.Context, acao string, exigida bool)]
)

// ForcarLegado e Observar são ganchos de teste (a varredura de equivalência e a derivação das ações das rotas vivem em outro pacote, então
// não cabem em _test.go nem em build tag sem mudar a CI); o custo em produção é um atomic.Load por decisão.
//
// ForcarLegado faz o motor responder pela implementação antiga (authctx.Principal.Can). Existe só para a varredura de equivalência
// e para o modo sombra (PERM-02); o padrão é o motor.
func ForcarLegado(v bool) { legado.Store(v) }

// Observar registra uma função chamada a cada ação consultada (exigida=true em Exigir/Require; false em Pode/Has), nil desliga.
// Usada pelos testes que derivam a ação de cada rota.
func Observar(f func(ctx context.Context, acao string, exigida bool)) {
	if f == nil {
		observador.Store(nil)
		return
	}
	observador.Store(&f)
}

func observar(ctx context.Context, acao string, exigida bool) {
	if f := observador.Load(); f != nil {
		(*f)(ctx, acao, exigida)
	}
}

// ---- Caminho dos services ----

// compiladaDe devolve a política compilada do principal: a anexada na autenticação, se ainda for a dele, ou uma compilação
// (em cache pelo conteúdo) para o principal montado à mão.
func compiladaDe(p authctx.Principal) *Compilada {
	if c, ok := p.Politica.(*Compilada); ok && c.dele(p) {
		return c
	}
	return cache.obter(p)
}

// dele confere que a compilada saiu da mesma lista de permissões do principal (mesmo array, mesmo tamanho).
func (c *Compilada) dele(p authctx.Principal) bool {
	if len(c.fonte) != len(p.Perms) || len(c.negaFonte) != len(p.PermsNega) {
		return false
	}
	if len(p.PermsNega) > 0 && &c.negaFonte[0] != &p.PermsNega[0] {
		return false
	}
	return len(p.Perms) == 0 || &c.fonte[0] == &p.Perms[0]
}

// TemPerm responde, para um principal, se ele tem a permissão (o authctx.Principal.Can pelo motor).
func TemPerm(p authctx.Principal, perm string) bool {
	if legado.Load() {
		return p.Can(perm)
	}
	c := compiladaDe(p)
	ok := c.Pode(perm)
	if ok && p.Delegacao != nil {
		p.Delegacao.Marcar(perm) // PERM-25: a trilha sabe se a permissão veio de uma delegação
	}
	if c.modos != nil { // empresa com módulo em sombra ou ativo (PERM-02); as demais não pagam nada
		c.sombrear(p, Acao(perm), ok)
	}
	return ok
}

// Pode diz se o principal do contexto tem a ação, sem erro (ex.: mostrar um botão).
func Pode(ctx context.Context, acao Acao) bool {
	p, ok := authctx.From(ctx)
	if ok {
		observar(ctx, string(acao), false)
	}
	return ok && TemPerm(p, string(acao))
}

// Exigir garante que o principal do contexto pode a ação sobre o recurso. Erro: 401 sem login, 403 sem permissão (mesmas mensagens de sempre).
// tx fica para os escopos e limites que precisam do banco (PERM-05 em diante); hoje não é lido.
func Exigir(ctx context.Context, _ pgx.Tx, acao Acao, r Recurso) (Decisao, error) {
	p, ok := authctx.From(ctx)
	if !ok {
		return Decisao{Efeito: Negar, Motivos: []Motivo{{Codigo: MotivoSemLogin, Acao: acao}}}, apperr.Unauthorized(MsgSemLogin)
	}
	observar(ctx, string(acao), true)
	if legado.Load() {
		if p.Can(string(acao)) {
			return Decisao{Efeito: Permitir}, nil
		}
		return Decisao{Efeito: Negar}, apperr.SemPermissao()
	}
	inicio := time.Now()
	c := compiladaDe(p)
	d := c.Decidir(Pergunta{Acao: acao, Recurso: r})
	if c.modos != nil {
		c.sombrear(p, acao, d.Efeito != Negar)
	}
	contarDecisao(d, acao, p.Canal, inicio) // PERM-31
	if d.Efeito == Negar {
		return d, recusaAcao(p, string(acao))
	}
	return d, nil
}

// ExigirQualquer é o Require da fachada: «a|b» passa se qualquer alternativa passar.
func ExigirQualquer(ctx context.Context, perm string) error {
	p, ok := authctx.From(ctx)
	if !ok {
		return apperr.Unauthorized(MsgSemLogin)
	}
	inicio := time.Now()
	if !strings.Contains(perm, "|") {
		observar(ctx, perm, true)
		ok := TemPerm(p, perm)
		contarPermissao(ok, perm, p.Canal, inicio) // PERM-31
		if ok {
			return nil
		}
		return recusaAcao(p, perm)
	}
	observar(ctx, perm, true)
	var contexto bool
	for _, alt := range strings.Split(perm, "|") {
		contexto = contexto || slices.Contains(p.ContextoNega, alt)
		if TemPerm(p, alt) {
			contarPermissao(true, alt, p.Canal, inicio)
			return nil
		}
	}
	contarPermissao(false, strings.SplitN(perm, "|", 2)[0], p.Canal, inicio)
	if contexto {
		return erroContexto()
	}
	return apperr.SemPermissao()
}

func recusaAcao(p authctx.Principal, acao string) error {
	if slices.Contains(p.ContextoNega, acao) {
		return erroContexto()
	}
	return apperr.SemPermissao()
}

func erroContexto() error {
	return apperr.ForbiddenCode("contexto_negado", "O horário, a rede ou o canal não permite esta ação.")
}

// TemTodas diz se o principal do contexto tem todas as permissões listadas (a base do PodeConceder). Quem concede um curinga («vendas.*»)
// concede cada ação que ele cobre; por isso, com negações nas camadas novas (PERM-22), o curinga que cobre uma ação negada a quem concede
// também é recusado: ninguém dá a outro o que as próprias camadas tiram dele.
func TemTodas(ctx context.Context, concedidas []string) bool {
	p, ok := authctx.From(ctx)
	if !ok {
		return false
	}
	for _, c := range concedidas {
		if !TemPerm(p, c) {
			return false
		}
		for _, k := range p.PermsNega {
			if casar.Concessao(c, k) {
				return false
			}
		}
	}
	return true
}
