// Package authctx define quem está fazendo a requisição (usuário ou chave de API) e suas permissões.
package authctx

import (
	"context"
	"net"
	"slices"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso/casar"
	"nitrous/api/internal/platform/texto"
)

// SessaoSuporte (CD-17) marca o principal de um acesso de suporte: só leitura, com prazo, e cada consulta registrada.
type SessaoSuporte struct {
	ID uuid.UUID
	// Ator é o dono da plataforma que está na sessão. O UserID do principal é o do administrador cujo ponto de vista ela usa: as
	// trilhas usam este.
	Ator uuid.UUID
	Ate  time.Time
	// Registrar grava a consulta; falhou, a consulta não é atendida.
	Registrar func(ctx context.Context, operacao, caminho string) error
}

type Principal struct {
	// Suporte (CD-17) só vem no acesso de suporte (Tipo "suporte"): as transações viram somente leitura.
	Suporte *SessaoSuporte
	// Delegacao (PERM-25): as delegações vigentes recebidas pela pessoa e as permissões que ela tem por conta própria. Nil fora da empresa
	// com a delegação ligada ou sem delegação vigente.
	Delegacao          *Delegacao
	SoCampo            bool
	ContextoNega       []string
	PodeSimularAcesso  bool // Somente simular_acesso no MCP, sem conceder administração de grupos à chave.
	EmailNaoConfirmado bool
	// AparelhoRestrito: sessão de aparelho ainda não confiável numa empresa que exige (PERM-20); só lê.
	AparelhoID       uuid.UUID // aparelho da família autenticada, nunca o cookie
	AparelhoRestrito bool
	FamiliaSessao    uuid.UUID
	TenantID         uuid.UUID
	UserID           uuid.UUID // vazio quando é chave de API
	LojaID           uuid.UUID
	Nome             string
	Tipo             string // "usuario", "chave_api", "oauth" ou "contador" (conta global do portal da Contabilidade, CT-01)
	Canal            string // "api" ou "mcp"
	APIKeyID         uuid.UUID
	Perms            []string
	// Automacao: chave de API com o escopo «automacao» (CON-06). Só serve às rotas de /automacao; o MCP a recusa.
	Automacao bool
	// EmergenciaID é o acesso de emergência em vigor da pessoa (PERM-26): preenchido só na sessão de tela (nunca em chave de API nem OAuth) e só
	// enquanto vale. Com ele, o iam já entregou Perms «*» e nenhuma camada nova; toda requisição vira linha da trilha com emergencia = true.
	EmergenciaID uuid.UUID
	// Politica é a política compilada deste principal (*acesso.Compilada), anexada pelo iam a cada autenticação. Fica opaca aqui
	// porque o pacote acesso importa o authctx. Vazia (principal montado à mão), o acesso compila a partir de Perms.
	Politica any
	// PoliticaVersao e AcessoVersao são as versões da política da empresa e da pessoa lidas na consulta de sessão (chave do cache, PERM-01).
	PoliticaVersao, AcessoVersao int64
	// AcessoModos é o modo do motor por módulo da empresa (acesso_config.modo: «compat», «sombra» ou «ativo»), lido na consulta de
	// sessão (PERM-02). Vazio = tudo em compat, que é o caso de toda empresa que nunca mexeu. Nunca altere o mapa no lugar.
	AcessoModos map[string]string
	PerfilIA    any
	// PermsNega são as ações (chaves exatas, ordenadas) que as camadas novas negam apesar de Perms as cobrir, nos módulos em modo «ativo»
	// (PERM-22). Vazio (o caso de toda empresa em compat) = nenhuma negação. Nunca altere a lista no lugar. Can, o motor de acesso e o
	// PodeConceder a respeitam; «*» nunca entra aqui (não se nega tudo).
	PermsNega []string
	// Campos são as restrições de campo em vigor da pessoa (PERM-17): classe → «revelar», «mascarar» ou «ocultar», lidas na consulta de
	// sessão. Vazio (toda empresa em compat) = vê tudo o que já via. Nunca altere o mapa no lugar.
	Campos map[string]string
	// PermsNovas é o que a configuração nova daria à pessoa, para o modo sombra comparar com a decisão em vigor (PERM-22). Nil fora do sombra.
	PermsNovas *PermsNovas
	// AcessoRedeRLS liga a rede de segurança em RLS da empresa (acesso_config.rede_rls, PERM-07): com o escopo «ativo», a transação do principal
	// recebe as variáveis que as policies restritivas da migration 1605 leem. Falso (o padrão) = nenhuma variável, nenhuma mudança.
	AcessoRedeRLS bool
	// LojasDe é o usuário cujas lojas (user_lojas) valem para este principal: o próprio usuário, ou o criador da
	// chave de API. TodasLojas vale quando esse usuário tem "*" (as permissões da chave/OAuth já vêm filtradas
	// pelo escopo, então o "*" do criador não aparece em Perms).
	// ATENÇÃO: para Tipo "chave_api" é o criador da chave; DonoID() e as regras de venda e de segurança (desconto máximo,
	// grupo bloqueado, própria comissão) dependem disso. Não troque o valor sem rever quem chama DonoID().
	LojasDe    uuid.UUID
	TodasLojas bool
	// Beneficiario é a pessoa original de uma re-execução do MCP (PERM-30, §23.2): o aprovador de um pedido do agente executa a ferramenta
	// com as permissões dele, mas o limite, o consumo e o escopo de registro contam contra quem pediu. Vazio em toda outra chamada.
	Beneficiario uuid.UUID
	// ContadorID é a conta global do contador (Tipo "contador"); UserID fica vazio. LojasPermitidas vale só para ele: as lojas do
	// vínculo (vazio com TodasLojas = todas). Com TenantID vazio é a sessão da carteira, sem empresa.
	ContadorID      uuid.UUID
	LojasPermitidas []uuid.UUID
	// ForaDoPlano (SAAS-03): permissão → nome do serviço que o plano não cobre; o perms.Require a recusa. Preenchido só na autenticação e só
	// com o bloqueio de serviços ativado. Nil no caso de sempre. Nunca altere o mapa no lugar.
	ForaDoPlano map[string]string
	// SemCustos esconde custo, lucro e margem mesmo que as permissões os liberem (relatório enviado a quem não pode vê-los, como o contador).
	SemCustos bool
}

type key struct{}

func With(ctx context.Context, p Principal) context.Context { return context.WithValue(ctx, key{}, p) }

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(key{}).(Principal)
	return p, ok
}

// Atual devolve o Principal do contexto, ou o valor zero se não houver (o mesmo que `p, _ := From(ctx)`).
// Quem precisa saber se havia sessão usa From.
func Atual(ctx context.Context) Principal {
	p, _ := From(ctx)
	return p
}

// PermsNovas é a projeção «concede e nega» da configuração nova de uma pessoa (camadas do PERM-22): as concessões (com curinga) e as chaves
// exatas negadas por cima delas. Só o modo sombra lê.
type PermsNovas struct {
	Concede []string
	Nega    []string // ordenada
}

// Negacoes monta uma lista de PermsNega: junta, ordena e tira repetidas, sempre numa cópia, porque Can faz busca binária. É a única
// forma de montar ou somar negações (quem só repassa a lista pronta não precisa dela). Sem negação nenhuma, devolve nil.
func Negacoes(lista []string, mais ...string) []string {
	if len(lista)+len(mais) == 0 {
		return nil
	}
	out := append(append(make([]string, 0, len(lista)+len(mais)), lista...), mais...)
	slices.Sort(out)
	return slices.Compact(out)
}

// Can verifica uma permissão no formato "modulo.recurso.acao". Aceita curingas: "*" e "cadastros.*".
func (p Principal) Can(perm string) bool {
	if len(p.PermsNega) > 0 {
		if _, negada := slices.BinarySearch(p.PermsNega, perm); negada {
			return false
		}
	}
	for _, g := range p.Perms {
		if casar.Concessao(g, perm) {
			return true
		}
	}
	return false
}

// AtorDaTrilha é quem as trilhas registram: no acesso de suporte (CD-17) é o dono, nunca o administrador.
func (p Principal) AtorDaTrilha() uuid.UUID {
	if p.Suporte != nil {
		return p.Suporte.Ator
	}
	return p.AtorID()
}

// AtorID devolve o identificador gravado na auditoria.
func (p Principal) AtorID() uuid.UUID {
	if p.Tipo == "chave_api" {
		return p.APIKeyID
	}
	if p.Tipo == "contador" {
		return p.ContadorID
	}
	return p.UserID
}

// DonoID é a pessoa por trás do principal, para as regras que valem para o funcionário (desconto máximo, regras de
// venda, própria comissão e metas): o usuário (sessão e OAuth) ou o criador da chave de API (LojasDe). Vazio nos demais
// (contador). Não substitui UserID nem AtorID: a auditoria segue gravando a chave.
func (p Principal) DonoID() uuid.UUID {
	if p.Tipo == "chave_api" {
		return p.LojasDe
	}
	return p.UserID
}

// Beneficiado é a pessoa contra quem valem limite, consumo e escopo de registro: o beneficiário da re-execução do MCP (PERM-30) ou, sem ele,
// o DonoID. Segurança, auditoria e «quem pede não aprova» do aprovador continuam no DonoID.
func (p Principal) Beneficiado() uuid.UUID {
	if p.Beneficiario != uuid.Nil {
		return p.Beneficiario
	}
	return p.DonoID()
}

// IP é o endereço resolvido pelo middleware de proxies confiáveis.
type ipKey struct{}

func WithIP(ctx context.Context, ip string) context.Context {
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	return context.WithValue(ctx, ipKey{}, ip)
}
func IP(ctx context.Context) string { ip, _ := ctx.Value(ipKey{}).(string); return ip }

// Aparelho é o identificador aleatório que o navegador guarda (cookie HttpOnly), para reconhecer o aparelho da sessão (PERM-20). Só o
// hash dele vai para o banco.
type aparelhoKey struct{}

func WithAparelho(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, aparelhoKey{}, id)
}
func Aparelho(ctx context.Context) string { id, _ := ctx.Value(aparelhoKey{}).(string); return id }

// UserAgent é o navegador da requisição (só para resumir o aparelho nos alertas de segurança; nunca é gravado inteiro).
type uaKey struct{}

func WithUserAgent(ctx context.Context, ua string) context.Context {
	ua = texto.LimitarBytes(ua, 300)
	return context.WithValue(ctx, uaKey{}, ua)
}
func UserAgent(ctx context.Context) string { ua, _ := ctx.Value(uaKey{}).(string); return ua }

// DelegacaoVigente é uma delegação (permissoes-v2.md §18) em vigor para o principal: as ações que a pessoa herdou de DeID, já conferidas
// com a autoridade do delegante nesta requisição.
type DelegacaoVigente struct {
	ID     uuid.UUID
	DeID   uuid.UUID
	DeNome string
	Fim    time.Time
	Acoes  []string
	// PermsDe são as permissões do próprio delegante nesta requisição (sem delegações): o escopo e os limites das ações delegadas são os dele.
	PermsDe []string
	// Limites próprios da delegação (PERM-25b), chave do catálogo de limites → valor; só apertam os do delegante.
	Limites map[string]string
}

// Delegacao junta as delegações vigentes e o que a pessoa tem sem elas (Proprias), para saber, a cada permissão usada, se ela só existe
// por delegação (trilha via_delegacao). O ponteiro é compartilhado pela requisição inteira.
type Delegacao struct {
	Proprias []string
	Vigentes []DelegacaoVigente
	usada    atomic.Pointer[uuid.UUID]
}

// Marcar registra a delegação usada quando a permissão pedida não é coberta pelas Proprias, mas é coberta por uma delegação vigente.
func (d *Delegacao) Marcar(perm string) {
	if d == nil || d.usada.Load() != nil {
		return
	}
	for _, g := range d.Proprias {
		if casar.Concessao(g, perm) {
			return
		}
	}
	for i := range d.Vigentes {
		for _, g := range d.Vigentes[i].Acoes {
			if casar.Concessao(g, perm) {
				id := d.Vigentes[i].ID
				d.usada.CompareAndSwap(nil, &id)
				return
			}
		}
	}
}

// Usada devolve a delegação que concedeu alguma permissão usada na requisição (uuid.Nil se nenhuma).
func (d *Delegacao) Usada() uuid.UUID {
	if d == nil {
		return uuid.Nil
	}
	if id := d.usada.Load(); id != nil {
		return *id
	}
	return uuid.Nil
}

type chaveKey struct{}

// ComoChave marca a verificação de uma chave de API (PERM-30): servidor de integração, sem o horário e a rede de quem a criou.
func ComoChave(ctx context.Context) context.Context { return context.WithValue(ctx, chaveKey{}, true) }

// EhChave diz se o contexto é o da verificação de uma chave de API.
func EhChave(ctx context.Context) bool { v, _ := ctx.Value(chaveKey{}).(bool); return v }

type chaveEmailDoAccess struct{}

// WithEmailDoAccess guarda o e-mail do JWT do Cloudflare Access já conferido (nunca um cabeçalho cru).
func WithEmailDoAccess(ctx context.Context, email string) context.Context {
	return context.WithValue(ctx, chaveEmailDoAccess{}, email)
}

// EmailDoAccess devolve o e-mail conferido pelo Cloudflare Access, ou vazio.
func EmailDoAccess(ctx context.Context) string {
	s, _ := ctx.Value(chaveEmailDoAccess{}).(string)
	return s
}
