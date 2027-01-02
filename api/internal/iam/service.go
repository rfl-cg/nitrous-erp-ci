// Package iam cuida de empresas, lojas, usuários, sessões, grupos de acesso e chaves de API.
package iam

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"nitrous/api/internal/platform/token"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/implantacao"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/tokens"
	"nitrous/api/internal/platform/turnstile"
	"nitrous/api/internal/seguranca"
)

const (
	accessTTL  = 15 * time.Minute
	refreshTTL = 30 * 24 * time.Hour
	// refreshGraca: por quanto tempo um refresh token já rotado ainda obtém uma sessão nova (navegação que abortou a resposta).
	refreshGraca = 20 * time.Second
	// refreshReusos: quantas vezes o token rotado pode voltar dentro da janela; a seguinte revoga a cadeia.
	refreshReusos = 3
)

const (
	// Login: no máximo loginMaxTentativas tentativas sem acerto por e-mail dentro de loginJanela; o acerto zera.
	loginMaxTentativas = 10
	loginJanela        = 15 * time.Minute
)

type Service struct {
	confirmacao      envioConfirmacao
	senhaEsqueci     *recuperacao        // "esqueci a senha"; nil até ConfigurarRecuperacao
	mensagens        *mensageria.Service // convite de funcionário por WhatsApp (ONB-02); nil = só e-mail
	codigos          *codigosEstado      // códigos por WhatsApp/e-mail; nil = desligado (ConfigurarCodigos)
	adminProduto     []string            // NITROUS_ADMIN_PRODUTO_EMAILS: quem administra a plataforma
	adminWhatsAppLim *limite.Limitador
	codigosPendentes sync.WaitGroup // pedidos de código por WhatsApp em segundo plano
	atendenteAtivo   bool           // WA-02: o atendente por WhatsApp está ligado neste ambiente (ConfigurarAtendente)
	segundaPessoa    SegundaPessoa  // PERM-19: confere o código de gerente de outra pessoa (método «segunda_pessoa»); nil = indisponível

	db     *db.DB
	secret []byte
	// assin dá a chave de cada link ou código assinado pelo iam (SEG-18): subchave por finalidade, com a chave antiga na janela.
	assin assinadores
	// chaves assina e confere os tokens por finalidade (acesso, e-mail pendente); secret segue servindo às demais derivações.
	chaves *tokens.Chaves
	Now    func() time.Time
	loc    *time.Location
	// Sensor recebe os fatos de segurança do login (S-09). Nil: ninguém é avisado. Nunca bloqueia: só conta e agenda.
	Sensor Sensor
	// ipNegado deixa uma linha de auditoria chave.ip_negado por chave e rede por hora (PERM-30b).
	ipNegado *limite.Limitador
	// loginFalha limita o login por e-mail e IP (toda tentativa gasta vaga; o acerto zera) e pelo e-mail inteiro (só senha errada):
	// quem não sabe a senha não consegue travar de fora o dono de um e-mail conhecido, a não ser com muitas falhas vindas de vários
	// IPs. A mesma estrutura limita o portal do contador (SEG-28).
	loginFalha *limite.LoginPar
	senhaFalha *limite.Limitador
	// doisFalha limita as tentativas com código errado da verificação em duas etapas (YT-04); cofre cifra o segredo.
	doisFalha *limite.Limitador
	cofre     *segredo.Cofre
	ultimoIm  atomic.Int64 // último instante (ms) usado num desafio assinado: cada emissão é única
	// sugestaoLimite conta os pedidos de sugestão de permissões com IA por pessoa (CF-12).
	sugestaoLimite *limite.Limitador

	// cupom são os cupons do Nitrous no cadastro (ComCupom); ler por Cupons().
	cupom Cupom

	// CadastroAberto liga o POST /auth/cadastro (empresa nova por quem não tem conta). A produção fecha depois de criar a empresa do dono.
	CadastroAberto bool
	// catalogoCadastro guarda por um minuto o catálogo público de planos (SAAS-04).
	catalogoCadastro catalogoEmMemoria
	// Turnstile (EMP-01) confere o desafio do cadastro público; nil = desligado. cadastroEmail e cadastroCNPJ contam os
	// cadastros por e-mail e por CNPJ numa hora (nil = sem limite; app.go liga pelo ambiente).
	Turnstile                   *turnstile.Verificador
	cadastroEmail, cadastroCNPJ *limite.Limitador
	// reenvioEmail conta os códigos de confirmação enviados por hora ao mesmo endereço (de qualquer conta): sem isto, várias
	// contas descartáveis fariam o sistema encher a caixa de uma pessoa.
	reenvioEmail *limite.Limitador

	// IA é o registro de provedores de IA (sugestão de permissões, CF-12); nil ou vazio = recurso indisponível.
	IA *ai.Registry
	// ComRazao embrulha o provedor no razão de gasto (CD-41): sem ele, a sugestão não chama a IA.
	ComRazao func(ai.Provider) ai.Provider

	// EmpresaBloqueada diz se a empresa foi suspensa ou cancelada pelo dono da plataforma (CD-02): ninguém dela entra nem segue com a
	// sessão aberta. Nil = nenhuma empresa bloqueada. A resposta pode vir de um cache curto, nunca de uma consulta por requisição.
	EmpresaBloqueada func(ctx context.Context, tenant uuid.UUID) bool
}

func NewService(d *db.DB, secret string) *Service {
	loc := br.Local()
	s := &Service{db: d, secret: []byte(secret), assin: novosAssinadores([]byte(secret)), chaves: tokens.Novas(secret, time.Now()), Now: time.Now, loc: loc, loginFalha: limite.NovoLoginPar(loginMaxTentativas, loginJanela, limite.LoginTetoFator), senhaFalha: limite.NovoLimitador(senhaMaxErros, senhaJanela), doisFalha: limite.NovoLimitador(doisMaxErros, doisJanela), sugestaoLimite: limite.NovoLimitador(sugestaoMaxPorMinuto, time.Minute), ipNegado: limiteIPNegado(), CadastroAberto: true}
	s.LimitarDoisFatores(doisMaxErros)
	return s
}

// JanelaCompat define a janela de transição dos tokens assinados com a chave antiga (NITROUS_JWT_COMPAT_MIN): d depois de inicio.
// d <= 0 desliga (só vale a chave por finalidade).
func (s *Service) JanelaCompat(inicio time.Time, d time.Duration) {
	s.chaves.Inicio, s.chaves.Compat = inicio, max(d, 0)
}

// AssinaturaLegada liga ou desliga a janela em que o desafio, o código e o link de e-mail assinados com a chave antiga (antes da
// SEG-18) ainda valem (NITROUS_ASSINATURA_LEGADA). Nasce ligada.
func (s *Service) AssinaturaLegada(sim bool) {
	for _, a := range s.assin.todos() {
		a.AceitarLegado(sim)
	}
}

// LimitarCadastro liga o limite de cadastros por hora para o mesmo e-mail e para o mesmo CNPJ (EMP-01). n <= 0 deixa sem limite.
// A contagem vem depois do desafio, para quem só manda lixo não esgotar o e-mail ou o CNPJ de outra pessoa.
func (s *Service) LimitarCadastro(porEmail, porCNPJ int) {
	s.cadastroEmail, s.cadastroCNPJ, s.reenvioEmail = nil, nil, nil
	if porEmail > 0 {
		s.cadastroEmail = limite.NovoLimitador(porEmail, time.Hour)
		s.cadastroEmail.Teto = 50000
		s.reenvioEmail = limite.NovoLimitador(porEmail, time.Hour)
		s.reenvioEmail.Teto = 50000
	}
	if porCNPJ > 0 {
		s.cadastroCNPJ = limite.NovoLimitador(porCNPJ, time.Hour)
		s.cadastroCNPJ.Teto = 50000
	}
}

// conferirLimiteCadastro registra a tentativa de cadastro do e-mail e do CNPJ; acima do teto, 429 com Retry-After.
func (s *Service) conferirLimiteCadastro(email, cnpj string) error {
	for _, c := range []struct {
		l     *limite.Limitador
		chave string
	}{{s.cadastroEmail, ChaveEmail(email)}, {s.cadastroCNPJ, cnpj}} {
		if c.l == nil || c.chave == "" {
			continue
		}
		if retry, ok := c.l.Permitir(c.chave); !ok {
			return apperr.TooManyRequests("Muitos cadastros com estes dados. Tente novamente mais tarde.", retry)
		}
	}
	return nil
}

// ChaveEmail normaliza o e-mail só para contar limites: caixa baixa, sem o «+etiqueta» e, no Gmail, sem pontos
// (googlemail.com vale gmail.com). O e-mail gravado não muda.
func ChaveEmail(email string) string {
	e := texto.NormalizarEmail(email)
	local, dom, ok := strings.Cut(e, "@")
	if !ok {
		return e
	}
	if i := strings.IndexByte(local, '+'); i > 0 {
		local = local[:i]
	}
	if dom == "googlemail.com" {
		dom = "gmail.com"
	}
	if dom == "gmail.com" {
		local = strings.ReplaceAll(local, ".", "")
	}
	return local + "@" + dom
}

// LimitarLogin troca o limite de tentativas de login sem acerto por e-mail (a janela é fixa). n <= 0 mantém o padrão.
func (s *Service) LimitarLogin(n int) {
	if n > 0 {
		s.loginFalha = limite.NovoLoginPar(n, loginJanela, limite.LoginTetoFator)
	}
}

var argonVagas atomic.Pointer[limite.Semaforo]

func init() { LimitarArgon2(config.Argon2SimultaneasPadrao) }

// LimitarArgon2 define quantos hashes de senha rodam ao mesmo tempo; os demais esperam (com o contexto da requisição).
func LimitarArgon2(n int) {
	if n < 1 {
		n = config.Argon2SimultaneasPadrao
	}
	s := limite.NovoSemaforo(n)
	argonVagas.Store(&s)
}

// LimiteArgon2 devolve quantos hashes de senha rodam ao mesmo tempo agora (a capacidade do semáforo em vigor). Quem aperta o limite
// num teste lê isto antes e o devolve no Cleanup, em vez de supor o padrão: a API sobe com NITROUS_ARGON2_SIMULTANEAS (SEG-29).
func LimiteArgon2() int { return cap(*argonVagas.Load()) }

// VagaArgon2 segura uma vaga do semáforo do Argon2id até chamar libera. Só os testes usam: com a única vaga presa, um login que
// chega ao Argon2id espera (e devolve o erro do contexto), e um que responde 401 antes de conferir a senha não espera (SEG-27).
func VagaArgon2(ctx context.Context) (libera func(), err error) {
	return (*argonVagas.Load()).Adquirir(ctx)
}

type Tokens struct {
	ConfirmacaoEmail *ConfirmacaoEmail `json:"confirmacao_email,omitempty"`
	// Verificacao vem no lugar da sessão quando a senha estava certa mas falta o código da verificação em duas etapas (YT-04).
	Verificacao *VerificacaoPendente `json:"verificacao,omitempty"`
	// RecuperacaoRestantes: quantos códigos de recuperação sobraram, quando a entrada usou um (YT-04).
	RecuperacaoRestantes *int `json:"recuperacao_restantes,omitempty"`
	// CodigosRecuperacao: os códigos novos, só na resposta que acaba de ligar a verificação na entrada (YT-04).
	CodigosRecuperacao []string `json:"codigos_recuperacao,omitempty"`
	// Assinatura: o plano registrado, só na resposta do cadastro que escolheu um (SAAS-04).
	Assinatura   *AssinaturaEscolhida `json:"assinatura,omitempty"`
	AccessToken  string               `json:"access_token"`
	ExpiresIn    int                  `json:"expires_in" doc:"Validade do access token em segundos"`
	RefreshToken string               `json:"refresh_token,omitempty"`
}

// ---------- Senhas ----------

// HashSenha espera uma vaga do semáforo do Argon2id; devolve erro se o contexto terminar antes.
func HashSenha(ctx context.Context, s string) (string, error) {
	libera, err := (*argonVagas.Load()).Adquirir(ctx)
	if err != nil {
		return "", err
	}
	defer libera()
	salt := token.Bytes(16)
	h := argon2.IDKey([]byte(s), salt, 2, 19*1024, 1, 32)
	return fmt.Sprintf("$argon2id$v=19$m=19456,t=2,p=1$%s$%s", base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(h)), nil
}

// ConfereSenha devolve erro só quando o contexto termina antes de haver vaga; senha errada é (false, nil).
func ConfereSenha(ctx context.Context, hash, s string) (bool, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 {
		return false, nil
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false, nil // hash sem digest: nenhuma senha confere (DUP-123)
	}
	libera, err := (*argonVagas.Load()).Adquirir(ctx)
	if err != nil {
		return false, err
	}
	defer libera()
	got := argon2.IDKey([]byte(s), salt, 2, 19*1024, 1, uint32(len(want)))
	return token.Igual(string(got), string(want)), nil
}

// SenhaPreparada é uma senha nova já validada e com o hash calculado fora da transação (o Argon2id espera vaga
// no semáforo e não pode segurar conexão do pool). Zero = não trocar a senha.
type SenhaPreparada struct {
	Definida bool   // veio uma senha
	Curta    bool   // veio, mas com menos de 8 caracteres (o hash não é calculado)
	hash     string // vazio se não definida ou curta
}

func PrepararSenha(ctx context.Context, s string) (SenhaPreparada, error) {
	if s == "" {
		return SenhaPreparada{}, nil
	}
	if len(s) < 8 {
		return SenhaPreparada{Definida: true, Curta: true}, nil
	}
	h, err := HashSenha(ctx, s)
	return SenhaPreparada{Definida: true, hash: h}, err
}

// HashFalso é conferido quando o e-mail não existe, para o login levar o mesmo tempo com e sem cadastro. É calculado uma
// vez só e é seguro chamar de várias goroutines; o login do contador (contabilidade) usa este mesmo (SEG-26).
// A subida o aquece (AquecerHashFalso): sem isso o primeiro login com e-mail inexistente calcula o hash e depois o confere,
// levando o dobro dos seguintes (SEG-27).
func HashFalso() string { return hashFalso() }

// hashFalso é variável (não exportada) só para o teste do pacote trocar o cálculo por um contador (veja novoHashFalso).
var hashFalso = novoHashFalso(func() string {
	h, _ := HashSenha(context.Background(), "senha-que-ninguem-tem")
	return h
})

// novoHashFalso devolve o hash falso preguiçoso e calculado uma única vez a partir de calcula.
func novoHashFalso(calcula func() string) func() string { return sync.OnceValue(calcula) }

// AquecerHashFalso calcula o hash falso em segundo plano (com o pânico contido) para que nenhum login o calcule na hora.
// Chame uma vez na subida, depois de LimitarArgon2; o canal fecha quando o hash está pronto (quem não precisa esperar ignora).
func AquecerHashFalso(ctx context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	jobs.Go(ctx, "aquecer-hash-falso", func() {
		defer close(pronto)
		HashFalso()
	})
	return pronto
}

func validaSenha(f apperr.Fields, campo, s string) {
	if len(s) < 8 {
		f.Add(campo, "Use pelo menos 8 caracteres.")
	}
}

func sha(s string) string { return token.HashHex(s) }

func randToken(n int) string { return token.URL(n) }

// ---------- Tokens ----------

type claims struct {
	App                string   `json:"app,omitempty"`
	Familia            string   `json:"fid,omitempty"`
	EmailNaoConfirmado bool     `json:"email_pendente,omitempty"`
	TenantID           string   `json:"tid"`
	LojaID             string   `json:"lid"`
	Nome               string   `json:"nome"`
	Perms              []string `json:"perms"`
	// Restrito: aparelho ainda não confiável numa empresa que exige (PERM-20): a sessão só lê. Recalculado a cada renovação.
	Restrito bool `json:"rst,omitempty"`
	jwt.RegisteredClaims
}

// idDoToken lê um id de claim: vazio vale uuid.Nil e ok; texto que não é id volta ok=false (ROB-74).
func idDoToken(v string) (uuid.UUID, bool) {
	if v == "" {
		return uuid.Nil, true
	}
	id, err := uuid.Parse(v)
	return id, err == nil
}

func (s *Service) Verify(ctx context.Context, token string) (authctx.Principal, error) {
	var c claims
	pendente := false
	_, err := s.chaves.Ler(token, &c, tokens.Acesso, s.Now)
	if err != nil && errors.Is(err, jwt.ErrTokenSignatureInvalid) {
		// o token de e-mail pendente tem chave e «aud» próprios (só serve nas rotas de confirmação)
		var cp claims
		if _, e := s.chaves.Ler(token, &cp, tokens.EmailPendente, s.Now); e == nil {
			c, err, pendente = cp, nil, true
		} else if !errors.Is(e, jwt.ErrTokenSignatureInvalid) {
			err = e
		}
	}
	if pendente {
		c.EmailNaoConfirmado = true
	}
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			// quem tinha sessão e deixou o token vencer (o app renova): não é tentativa de acesso
			return authctx.Principal{}, apperr.UnauthorizedCode(apperr.CodigoSessaoLegitima, "Token inválido.")
		}
		return authctx.Principal{}, apperr.Unauthorized("Token inválido.")
	}
	// ROB-74: campo que veio e não é id é token defeituoso (nós o assinamos): 401, nunca o usuário zero seguindo adiante.
	// Vazio segue como antes (LojaID e Familia faltam em token antigo; Familia, também no de e-mail pendente).
	uid, ok1 := idDoToken(c.Subject)
	tid, ok2 := idDoToken(c.TenantID)
	lid, ok3 := idDoToken(c.LojaID)
	familia, ok4 := idDoToken(c.Familia)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return authctx.Principal{}, apperr.Unauthorized("Token inválido.")
	}
	// O JWT identifica a sessão; o banco continua sendo a fonte do acesso atual (mesma conferência dos tokens OAuth).
	// Uma consulta só, direto no pool: sem transação explícita e sem segurar conexão além da leitura.
	// A loja inativada não derruba a sessão aberta: a guarda de gravação da CF-02 responde 409 e o resto segue (trocar de loja, /auth/me, leituras).
	// PEN01-F01/F02/M1: a conferência da família viva vai na mesma consulta do usuário (uma ida ao banco por requisição)
	atual, err := s.acessoDaSessao(ctx, s.db.Sys, uid, lid, false, c.Familia != "", familia, acesso.CanalWeb)
	if err == nil {
		err = s.comDelegacoes(ctx, s.db.Sys, &atual) // PERM-25: reavaliada a cada requisição (P7)
	}
	if err != nil {
		if atual.temFunc && atual.encerrar && !s.dentroDoHorario(atual) {
			s.encerrarSessoesDe(ctx, []uuid.UUID{atual.id}) // fora do horário e com «encerrar sessões»: a pessoa precisa entrar de novo
		}
		return authctx.Principal{}, err
	}
	if atual.tenantID != tid {
		return authctx.Principal{}, apperr.Unauthorized("Token inválido.")
	}
	if c.EmailNaoConfirmado {
		// O token de e-mail pendente não tem família de refresh token; a revogação dele é «sair de todos os aparelhos» depois de emitido
		// (logout geral, troca ou redefinição de senha, reuso de refresh token): uma revogação já vencida, de cabeça de família.
		var revogado bool
		if err := s.db.Sys.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM refresh_tokens WHERE user_id = $1 AND rotated_at IS NULL
			AND revoked_at IS NOT NULL AND revoked_at <= statement_timestamp() AND revoked_at > $2
		)`, uid, c.IssuedAt.Time).Scan(&revogado); err != nil {
			return authctx.Principal{}, err
		}
		if revogado {
			return authctx.Principal{}, apperr.UnauthorizedCode(apperr.CodigoSessaoLegitima, apperr.MsgSessaoExpirada)
		}
	} else if !atual.familiaViva || (c.Familia == "" && atual.sessoesRevogadas) {
		// Logout, troca de senha, mudança de 2FA e desativação revogam a família: o access token deixa de valer na hora (antes, até os 15 min).
		// Tokens antigos sem «fid» seguem valendo até vencer, salvo quando a troca de e-mail revogou as sessões (regra de antes da família).
		return authctx.Principal{}, apperr.UnauthorizedCode(apperr.CodigoSessaoLegitima, apperr.MsgSessaoExpirada)
	}
	p := authctx.Principal{SoCampo: atual.campo || c.App == "campo" && acesso.ModoSessoes(atual.acessoModos) == acesso.ModoAtivo, ContextoNega: atual.contextoNega, FamiliaSessao: familia, TenantID: tid, UserID: uid, LojasDe: uid, LojaID: lid, Nome: atual.nome, Tipo: "usuario", Perms: atual.perms, PermsNega: atual.permsNega, PermsNovas: atual.permsNovas, PoliticaVersao: atual.politicaVersao, AcessoVersao: atual.acessoVersao, AcessoModos: atual.acessoModos, AcessoRedeRLS: atual.acessoRede, Campos: atual.campos, PerfilIA: atual.perfilIA,
		EmailNaoConfirmado: c.EmailNaoConfirmado || !atual.emailConfirmado, AparelhoRestrito: c.Restrito, Delegacao: atual.delegacao}
	if atual.aparelhoID != nil {
		p.AparelhoID = *atual.aparelhoID
	}
	p = s.comEmergencia(p, atual)
	return acesso.Anexar(p), nil
}

// comEmergencia (PERM-26, permissoes-v2.md §19) entrega à sessão de tela em emergência o «*», todas as lojas e nenhuma camada nova: sem
// negações, sem restrição de campo, tudo em compat (então escopo, limites e contexto não são lidos). Fica de fora, de propósito: a RLS por
// empresa, as invariantes de plataforma (a aprovação do próprio pedido, a chave de API e o OAuth, que nunca passam por aqui) e a
// confirmação de e-mail e a restrição de aparelho, que não são regra de política. Vencida, a emergência deixa de valer na hora.
func (s *Service) comEmergencia(p authctx.Principal, u usuarioSessao) authctx.Principal {
	if p.AparelhoRestrito || p.EmailNaoConfirmado || p.FamiliaSessao == uuid.Nil || u.emergenciaFamilia == nil || *u.emergenciaFamilia != p.FamiliaSessao || u.emergenciaID == nil || u.emergenciaAte == nil || !u.emergenciaAte.After(s.Now()) {
		return p
	}
	p.EmergenciaID = *u.emergenciaID
	p.Delegacao = nil // a emergência já entrega «*»; nada é atribuído a uma delegação
	p.Perms, p.PermsNega, p.PermsNovas = []string{"*"}, nil, nil
	p.AcessoModos, p.AcessoRedeRLS, p.Campos = nil, false, nil
	p.TodasLojas = true
	return p
}

type sessao struct {
	userID, tenantID, lojaID uuid.UUID
	nome                     string
	perms                    []string
	modos                    map[string]string // acesso_config.modo da empresa (PERM-20); nil = tudo compat
}

// emitir cria a sessão (access token + refresh token). familia é a família do refresh token (RFC 9700 §4.14.2): a renovação herda a
// do token que a originou; uuid.Nil abre uma família nova (login, cadastro), que leva o id do próprio token.
//
// expira é o fim de vida da família: a renovação herda o do token original, então uma sessão não se estende além de refreshTTL
// contados do login. Zero abre um prazo novo (login, cadastro).
func (s *Service) emitir(ctx context.Context, tx pgx.Tx, ss sessao, familia uuid.UUID, pai *uuid.UUID, expira time.Time) (Tokens, error) {
	now := s.Now()
	id := uuid.Must(uuid.NewV7())
	if familia == uuid.Nil {
		familia = id
	}
	// O servidor escolhe o aplicativo no login (inclusive 2FA) e preserva o corte da família na rotação.
	app := ""
	if acesso.ModoSessoes(ss.modos) == acesso.ModoAtivo && !ehDono(ss.perms) {
		u, err := s.carregar(ctx, tx, "u.id = $1", ss.userID)
		if err != nil {
			return Tokens{}, err
		}
		if err := s.contextoAtual(ctx, tx, &u, ss.lojaID, acesso.CanalWeb); err != nil {
			return Tokens{}, err
		}
		if u.campo { // o corte acompanha o grupo a cada rotação: grupo que deixou de ser «só campo» solta a sessão
			app = "campo"
		}
	}
	// PERM-20: o aparelho da sessão, o bloqueio e as regras da empresa, antes de assinar o token
	var ap aparelhoSessao
	var err error
	if pai == nil {
		ap, err = s.aoAbrirSessao(ctx, tx, ss, familia)
	} else {
		ap, err = s.aoRenovarSessao(ctx, tx, ss, *pai)
	}
	if err != nil {
		return Tokens{}, err
	}
	c := claims{App: app, Familia: familia.String(), TenantID: ss.tenantID.String(), LojaID: ss.lojaID.String(), Nome: ss.nome, Perms: ss.perms, Restrito: ap.restrita,
		RegisteredClaims: jwt.RegisteredClaims{Subject: ss.userID.String(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(accessTTL)), Audience: jwt.ClaimStrings{tokens.Aud(tokens.Acesso)}}}
	at, err := s.chaves.Assinar(tokens.Acesso, c)
	if err != nil {
		return Tokens{}, err
	}
	rt := randToken(32)
	if expira.IsZero() {
		expira = now.Add(refreshTTL)
	}
	aparelho, rede := aparelhoDaRequisicao(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO refresh_tokens (id, tenant_id, user_id, token_hash, loja_id, expires_at, family_id, parent_id, aparelho, ip_rede, ultimo_uso_em, aparelho_id, app) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		id, ss.tenantID, ss.userID, sha(rt), ss.lojaID, expira, familia, pai, aparelho, rede, now, ap.id, app)
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccessToken: at, ExpiresIn: int(accessTTL.Seconds()), RefreshToken: rt}, nil
}

// ---------- Cadastro da empresa ----------

type CadastroInput struct {
	Empresa string `json:"empresa" minLength:"2" maxLength:"120" doc:"Nome da empresa"`
	Loja    string `json:"loja,omitempty" maxLength:"120" doc:"Nome da primeira loja (padrão: nome da empresa)"`
	CNPJ    string `json:"cnpj,omitempty"`
	Nome    string `json:"nome" minLength:"2" maxLength:"120" doc:"Nome do administrador"`
	Email   string `json:"email" format:"email"`
	Senha   string `json:"senha" minLength:"1"`
	// TurnstileToken é a resposta do desafio da Cloudflare; só é exigido quando o servidor tem o Turnstile ligado.
	TurnstileToken string `json:"turnstile_token,omitempty" maxLength:"2048" doc:"Resposta do desafio Turnstile (exigida só quando /auth/opcoes informa turnstile_site_key)"`
	// Escolha do plano (SAAS-04): ignorada quando /auth/opcoes não informa escolha_de_plano. O valor nunca vem do cliente.
	Plano       string   `json:"plano,omitempty" maxLength:"32" doc:"Código do plano de /auth/planos"`
	Ciclo       string   `json:"ciclo,omitempty" maxLength:"10" doc:"mensal (padrão) ou anual"`
	Servicos    []string `json:"servicos,omitempty" maxItems:"500" doc:"Códigos dos serviços a contratar à parte"`
	CodigoCupom string   `json:"cupom,omitempty" maxLength:"40" doc:"Cupom do Nitrous"`
	// chaveRepeticao é o cabeçalho Idempotency-Key do reenvio (só com a escolha de plano ligada); corpoRepeticao, o resumo do envio.
	chaveRepeticao, corpoRepeticao string
}

var gruposPadrao = []struct {
	nome  string
	perms []string
}{
	{"Administração", []string{"*"}},
	{"Vendedor", []string{"cadastros.clientes.ver", "cadastros.clientes.criar", "cadastros.clientes.editar", "cadastros.fornecedores.ver", "cadastros.transportadoras.ver", "cadastros.funcionarios.ver", "cadastros.auxiliares.ver", "itens.produtos.ver", "itens.servicos.ver", "estoque.movimentacoes.ver",
		"vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.ver", "vendas.vendas.criar", "vendas.vendas.editar", "vendas.comissoes.ver", "vendas.devolucoes.ver", "vendas.devolucoes.criar", "vendas.vales.ver", "agenda.ver", "agenda.editar"}},
}

const emailJaCadastrado = "Este e-mail já tem cadastro. Entre com ele ou use outro."

// novaEmpresa são os dados com que a empresa nasce. Quem cria é uma só: criarEmpresaTx (cadastro público, grupo econômico e console do dono).
type novaEmpresa struct {
	Empresa, Loja, RazaoSocial string
	CNPJ                       string // só dígitos (br.DocCNPJ); vazio = sem CNPJ
	Nome, Email, SenhaHash     string
	EmailFuncionario           any // e-mail da ficha de funcionário (nil no grupo econômico: o e-mail técnico não vai para a ficha)
	Confirmado                 bool
	Plano                      string // vazio = padrão do banco (essencial)
	TesteDias                  int    // 0 = dias configurados pelo dono (app_teste_dias)
	Fiscal                     *DadosFiscaisLoja
	PeloConsole                bool // criada pelo dono no console
}

// criarEmpresaTx cria, na transação do nitrous_app, a empresa, a primeira loja, o administrador e os cadastros iniciais.
func (s *Service) criarEmpresaTx(ctx context.Context, tx pgx.Tx, n novaEmpresa) (tid, lid, uid uuid.UUID, err error) {
	tid, lid, uid = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tenants (id, nome, primeiro_acesso_user_id, situacao, plano, teste_ate)
			VALUES ($1,$2,$3,'teste', COALESCE(NULLIF($4,''), 'essencial'), now() + make_interval(days => COALESCE(NULLIF($5::int, 0), app_teste_dias())))`,
		tid, strings.TrimSpace(n.Empresa), uid, n.Plano, n.TesteDias); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lojas (id, tenant_id, nome, razao_social, cnpj) VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''))`,
		lid, tid, strings.TrimSpace(n.Loja), strings.TrimSpace(n.RazaoSocial), n.CNPJ); err != nil {
		return tid, lid, uid, err
	}
	// A configuração nasce com a empresa: sem ela, a primeira pessoa criaria a linha dentro de uma transação longa e travaria os cadastros concorrentes (I-13).
	if _, err := tx.Exec(ctx, `INSERT INTO tenant_config (tenant_id) VALUES ($1) ON CONFLICT DO NOTHING`, tid); err != nil {
		return tid, lid, uid, err
	}
	// PERM-02: toda empresa nasce com a linha de acesso_config (modo compat). Sem a linha, o motor também vale compat.
	if _, err := tx.Exec(ctx, `INSERT INTO acesso_config (tenant_id) VALUES ($1) ON CONFLICT DO NOTHING`, tid); err != nil {
		return tid, lid, uid, err
	}
	var adminGrupo uuid.UUID
	for i, g := range gruposPadrao {
		gid := uuid.Must(uuid.NewV7())
		if i == 0 {
			adminGrupo = gid
		}
		if _, err := tx.Exec(ctx, `INSERT INTO grupos_acesso (id, tenant_id, nome, permissoes, sistema) VALUES ($1,$2,$3,$4,$5)`, gid, tid, g.nome, g.perms, i == 0); err != nil {
			return tid, lid, uid, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO users (id, tenant_id, email, senha_hash, nome, grupo_id, email_confirmado) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		uid, tid, texto.NormalizarEmail(n.Email), n.SenhaHash, strings.TrimSpace(n.Nome), adminGrupo, n.Confirmado); err != nil {
		return tid, lid, uid, translateUnique(err) // dois cadastros do mesmo e-mail ao mesmo tempo: a restrição única barra o segundo
	}
	if _, err := tx.Exec(ctx, `INSERT INTO user_lojas (tenant_id, user_id, loja_id) VALUES ($1,$2,$3)`, tid, uid, lid); err != nil {
		return tid, lid, uid, err
	}
	cod, err := numeracao.ProximoCadastro(ctx, tx, numeracao.Funcionario)
	if err != nil {
		return tid, lid, uid, err
	}
	fid := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO funcionarios (id, tenant_id, codigo, nome, email, user_id, created_by) VALUES ($1,$2,$3,$4,$5,$6,$6)`,
		fid, tid, cod, strings.TrimSpace(n.Nome), n.EmailFuncionario, uid); err != nil {
		return tid, lid, uid, err
	}
	// INSERT … SELECT do funcionário do usuário: uma instrução só, por isso não usa db.FuncionarioDoUsuario
	if _, err := tx.Exec(ctx, `INSERT INTO funcionario_lojas (tenant_id, funcionario_id, loja_id) VALUES ($1,$2,$3)`, tid, fid, lid); err != nil {
		return tid, lid, uid, err
	}
	for _, n := range []string{"Telefone", "E-mail", "WhatsApp", "Facebook", "Skype"} {
		if _, err := tx.Exec(ctx, `INSERT INTO tipos_contato (id, tenant_id, nome) VALUES ($1,$2,$3)`, uuid.Must(uuid.NewV7()), tid, n); err != nil {
			return tid, lid, uid, err
		}
	}
	for _, n := range []string{"Comercial", "Residencial", "Entrega", "Cobrança"} {
		if _, err := tx.Exec(ctx, `INSERT INTO tipos_endereco (id, tenant_id, nome) VALUES ($1,$2,$3)`, uuid.Must(uuid.NewV7()), tid, n); err != nil {
			return tid, lid, uid, err
		}
	}
	for i, u := range [][2]string{{"Unidade", "UN"}, {"Caixa", "CX"}, {"Quilograma", "KG"}, {"Litro", "LT"}, {"Pacote", "PCT"}, {"Fardo", "FD"}, {"Dúzia", "DZ"}, {"Metro", "M"}} {
		if _, err := tx.Exec(ctx, `INSERT INTO unidades (id, tenant_id, nome, sigla, padrao) VALUES ($1,$2,$3,$4,$5)`, uuid.Must(uuid.NewV7()), tid, u[0], u[1], i == 0); err != nil {
			return tid, lid, uid, err
		}
	}
	tpid := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO tabelas_preco (id, tenant_id, nome, lucro_pct, padrao) VALUES ($1,$2,'Varejo',30,true)`, tpid, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tabela_preco_lojas (tenant_id, tabela_id, loja_id) VALUES ($1,$2,$3)`, tid, tpid, lid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_estoque($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_motivos_perda_estoque($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_vendas($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_financeiro($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_fiscal($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_vales($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_devolucao_financeiro($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_devolucao_compra_financeiro($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_credito_cliente_financeiro($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if _, err := tx.Exec(ctx, `SELECT app_seed_pro_labore($1)`, tid); err != nil {
		return tid, lid, uid, err
	}
	if err := gravarFiscalLoja(ctx, tx, lid, n.Fiscal); err != nil {
		return tid, lid, uid, err
	}
	// a primeira loja entra no histórico como as demais («loja criada»). No cadastro, quem a criou é o próprio administrador
	// (ainda sem sessão); pelo console do dono, o sistema: o dono não é pessoa desta empresa.
	autor := authctx.Principal{TenantID: tid, UserID: uid, Nome: strings.TrimSpace(n.Nome), Tipo: "usuario", Canal: authctx.Atual(ctx).Canal}
	if n.PeloConsole {
		autor = authctx.Principal{TenantID: tid, Nome: "Console do Nitrous", Tipo: "sistema", Canal: "console"}
	}
	if err := audit.LogSys(ctx, tx, autor, "loja", lid, "criada"); err != nil {
		return tid, lid, uid, err
	}
	return tid, lid, uid, nil
}

// conferirEmailLivre recusa o e-mail que já tem cadastro em qualquer empresa (leitura entre empresas, pelo nitrous_sys).
func (s *Service) conferirEmailLivre(ctx context.Context, email string) error {
	var existe bool
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE lower(email)=lower($1))`, email).Scan(&existe)
	}); err != nil {
		return err
	}
	if existe {
		return apperr.Invalid(map[string]string{"email": emailJaCadastrado})
	}
	return nil
}

// Cadastrar cria a empresa, a primeira loja e o administrador. Roda como nitrous_app dentro da empresa nova
// (app.tenant_id definido aqui): o único acesso entre empresas é a conferência do e-mail, feita antes pelo nitrous_sys.
func (s *Service) Cadastrar(ctx context.Context, in CadastroInput) (Tokens, error) {
	if !s.CadastroAberto {
		return Tokens{}, apperr.Forbidden("O cadastro de novas empresas está fechado neste servidor. Solicite um convite ao administrador.")
	}
	// O desafio é só do cadastro público: a empresa criada por quem já tem conta (grupo econômico) não passa por ele.
	if err := s.Turnstile.Verificar(ctx, in.TurnstileToken, authctx.IP(ctx)); err != nil {
		return Tokens{}, err
	}
	ligada, err := s.escolhaDePlano(ctx)
	if err != nil {
		return Tokens{}, err
	}
	if !ligada {
		in.semEscolha()
	}
	if err := conferirRepeticao(in.chaveRepeticao); err != nil {
		return Tokens{}, err
	}
	if in.chaveRepeticao != "" {
		in.corpoRepeticao = resumoDoEnvio(in)
	}
	if tk, achou, err := s.retomarCadastro(ctx, in); achou || err != nil {
		return tk, err
	}
	tk, err := s.cadastrar(ctx, in, nil)
	if err != nil {
		// dois envios iguais ao mesmo tempo: o que perdeu a disputa encontra a conta que o outro acabou de criar
		if repetido, achou, errRepetido := s.retomarCadastro(ctx, in); achou {
			return repetido, errRepetido
		}
	}
	return tk, err
}

// cadastrar é o corpo do cadastro. membro != nil (EMP-02, grupo econômico) cria a empresa para uma pessoa que já tem conta: o
// administrador nasce como usuário-membro (e-mail técnico, senha bloqueada, sem sessão nem e-mail de confirmação) e membro.depois
// roda na mesma transação, já dentro da empresa nova.
func (s *Service) cadastrar(ctx context.Context, in CadastroInput, membro *novoMembro) (Tokens, error) {
	f := apperr.Fields{}
	if membro == nil {
		validaSenha(f, "senha", in.Senha)
	} else {
		in.Email = membro.email
	}
	f.SemControle("empresa", in.Empresa, "loja", in.Loja, "nome", in.Nome)
	cnpj := br.DocCNPJ(in.CNPJ)
	if cnpj != "" && !br.ValidCNPJ(in.CNPJ) {
		f.Add("cnpj", "CNPJ inválido.")
	}
	if membro == nil {
		conferirEscolha(f, &in)
	}
	if err := f.Err(); err != nil {
		return Tokens{}, err
	}
	if membro == nil { // os tetos por e-mail e CNPJ são do cadastro público
		if err := s.conferirLimiteCadastro(in.Email, cnpj); err != nil {
			return Tokens{}, err
		}
	}
	if strings.TrimSpace(in.Loja) == "" {
		in.Loja = in.Empresa
	}
	senhaHash, err := senhaDoCadastro(ctx, in.Senha, membro)
	if err != nil {
		return Tokens{}, err
	}
	if err := s.conferirEmailLivre(ctx, in.Email); err != nil {
		return Tokens{}, err
	}
	var tk Tokens
	var msg mail.Msg
	var assinatura *AssinaturaEscolhida
	confirmado := membro != nil || !s.podeEnviarConfirmacao()
	if membro == nil && confirmado && s.confirmacao.obrigatoria {
		return Tokens{}, apperr.Conflict("O envio de e-mails está indisponível.")
	}
	if membro == nil && confirmado && s.confirmacao.mail != nil {
		slog.WarnContext(ctx, "confirmação de e-mail indisponível: cadastro criado confirmado")
	}
	err = s.db.AppTx(ctx, func(tx pgx.Tx) error {
		n := novaEmpresa{Empresa: in.Empresa, Loja: in.Loja, CNPJ: cnpj, Nome: in.Nome, Email: in.Email, EmailFuncionario: emailFuncionario(in.Email, membro),
			SenhaHash: senhaHash, Confirmado: confirmado}
		if membro == nil && in.Plano != "" {
			var err error
			if assinatura, err = montarEscolha(ctx, tx, in); err != nil {
				return err
			}
			n.Plano = assinatura.Plano
		}
		tid, lid, uid, err := s.criarEmpresaTx(ctx, tx, n)
		if err != nil {
			return err
		}
		if membro != nil {
			return membro.depois(ctx, tx, tid, uid, lid)
		}
		if assinatura != nil {
			if err := s.registrarEscolha(ctx, tx, in, cnpj, assinatura); err != nil {
				return err
			}
		}
		if err := s.guardarRepeticao(ctx, tx, in.chaveRepeticao, in.corpoRepeticao, uid); err != nil {
			return err
		}
		ss := sessao{userID: uid, tenantID: tid, lojaID: lid, nome: strings.TrimSpace(in.Nome), perms: []string{"*"}}
		if !confirmado {
			msg, err = s.criarCodigo(ctx, tx, tid, uid, texto.NormalizarEmail(in.Email), true)
			if err != nil {
				return err
			}
			tk, err = s.sessaoConfirmacao(ctx, tx, ss)
			return err
		}
		tk, err = s.emitir(ctx, tx, ss, uuid.Nil, nil, time.Time{})
		return err
	})
	if err == nil {
		s.enviarCodigo(ctx, msg)
		tk.Assinatura = assinatura
	}
	return tk, err
}

// ---------- Login / sessão ----------

type usuarioSessao struct {
	campo             bool
	contextoNega      []string
	email             string
	emailConfirmado   bool
	emailPendente     bool
	sessoesRevogadas  bool
	aparelhoID        *uuid.UUID
	familiaViva       bool // só em carregarSessao: a família do refresh token da sessão segue viva (true quando não se pediu a conferência)
	id, tenantID      uuid.UUID
	nome, senhaHash   string
	ativo, funcAtivo  bool
	perms             []string
	permsNega         []string            // PERM-22: as ações que as camadas novas negam por cima de perms (módulos em «ativo»); nil na empresa em compat
	permsNovas        *authctx.PermsNovas // PERM-22: o que a configuração nova daria, para o modo sombra comparar; nil fora do sombra
	grade             string              // horários de acesso (grade.go); só vale com temFunc
	encerrar          bool                // encerrar as sessões ao sair do horário
	ips               []string
	politicaVersao    int64             // tenant_config.politica_versao (0 se a empresa ainda não tem a linha)
	acessoVersao      int64             // users.acesso_versao; as duas chaveiam o cache da política compilada (platform/acesso)
	acessoModos       map[string]string // acesso_config.modo da empresa (só os módulos em sombra ou ativo; nil = tudo compat, PERM-02)
	acessoRede        bool              // acesso_config.rede_rls: a rede de segurança em RLS da empresa (PERM-07)
	emergenciaFamilia *uuid.UUID
	emergenciaID      *uuid.UUID        // PERM-26: o acesso de emergência da pessoa (users.emergencia_id), se houver
	emergenciaAte     *time.Time        // e até quando vale (users.emergencia_ate)
	campos            map[string]string // restrições de campo em vigor (politica_campos, PERM-17); nil = vê tudo o que já via
	temFunc           bool
	temLoja           bool // só em carregarSessao
	perfilIA          *acesso.PerfilIA
	delegacao         *authctx.Delegacao // PERM-25: só na sessão de tela, depois de comDelegacoes
}

// consultador é o que a leitura do usuário precisa: serve tanto a transação quanto o pool.
type consultador interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const colunasUsuario = `u.email, u.email_confirmado, u.email_pendente IS NOT NULL, u.email_troca_revogou_sessoes, u.id, u.tenant_id, u.nome, u.senha_hash, u.ativo, g.permissoes,
	f.ativo, f.horario_grade, f.encerrar_fora_horario, coalesce(f.ips, ARRAY[]::text[]), coalesce(tc.politica_versao, 0), u.acesso_versao, coalesce(ac.modo, '{}'::jsonb), coalesce(ac.rede_rls, false), u.emergencia_id, u.emergencia_ate,u.emergencia_familia`
const origemUsuario = ` FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id
	LEFT JOIN funcionarios f ON f.user_id = u.id AND f.deleted_at IS NULL
	LEFT JOIN tenant_config tc ON tc.tenant_id = u.tenant_id
	LEFT JOIN acesso_config ac ON ac.tenant_id = u.tenant_id`

func (s *Service) carregar(ctx context.Context, q consultador, where string, arg any) (usuarioSessao, error) {
	// x:ok sql: where é literal passado pelos chamadores do pacote (constantes); arg em $1
	return lerUsuario(q.QueryRow(ctx, `SELECT `+colunasUsuario+origemUsuario+` WHERE `+where, arg))
}

// carregarSessao lê usuário, grupo, horário e lojas ativas numa consulta só (a de cada requisição autenticada).
// temLoja diz se a loja da sessão ainda é uma das lojas do usuário (só as ativas, quando exigeAtiva).
func (s *Service) carregarSessao(ctx context.Context, q consultador, uid, lid uuid.UUID, exigeAtiva, confereFamilia bool, familia uuid.UUID) (usuarioSessao, error) {
	return lerUsuario(q.QueryRow(ctx, `SELECT `+colunasUsuario+`,
		EXISTS (SELECT 1 FROM user_lojas ul JOIN lojas l ON l.id = ul.loja_id WHERE ul.user_id = u.id AND ul.loja_id = $2 AND (l.ativo OR NOT $3)),
		(NOT $4 OR EXISTS (SELECT 1 FROM refresh_tokens r WHERE r.user_id = u.id AND r.family_id = $5 AND r.expires_at > $6
			AND (r.revoked_at IS NULL OR r.revoked_at > statement_timestamp()))),
 (SELECT r.aparelho_id FROM refresh_tokens r WHERE r.user_id=u.id AND r.family_id=$5 AND r.rotated_at IS NULL LIMIT 1)`+
		origemUsuario+` WHERE u.id = $1`, uid, lid, exigeAtiva, confereFamilia, familia, s.Now()), true)
}

func lerUsuario(row pgx.Row, comLoja ...bool) (usuarioSessao, error) {
	var u usuarioSessao
	var fAtivo *bool
	var grade *string
	var encerrar *bool
	var modos []byte
	dest := []any{&u.email, &u.emailConfirmado, &u.emailPendente, &u.sessoesRevogadas, &u.id, &u.tenantID, &u.nome, &u.senhaHash, &u.ativo, &u.perms, &fAtivo, &grade, &encerrar, &u.ips, &u.politicaVersao, &u.acessoVersao, &modos, &u.acessoRede, &u.emergenciaID, &u.emergenciaAte, &u.emergenciaFamilia}
	if len(comLoja) > 0 {
		dest = append(dest, &u.temLoja, &u.familiaViva, &u.aparelhoID)
	}
	if err := row.Scan(dest...); err != nil {
		return u, err
	}
	u.acessoModos = acesso.LerModos(modos)
	if fAtivo != nil {
		u.temFunc, u.funcAtivo = true, *fAtivo
		u.grade, u.encerrar = *grade, *encerrar
	}
	return u, nil
}

// dentroDoHorario aplica as regras de "Horários de acesso" do funcionário: a faixa de meia hora do dia da semana
// (fuso da empresa) precisa estar marcada na grade. Quem não é funcionário (o dono) não tem limite.
func (s *Service) dentroDoHorario(u usuarioSessao) bool {
	if !u.temFunc {
		return true
	}
	return GradePermite(u.grade, s.Now().In(s.loc))
}

func (s *Service) checarAcesso(ctx context.Context, u usuarioSessao) error {
	livre := chaveLivreDoContexto(ctx, u)
	if !livre && !semListaDeIP(ctx) && !IPPermitido(u.ips, authctx.IP(ctx)) {
		return apperr.ForbiddenCode("ip_negado", "Acesso negado: seu IP não está na lista permitida do funcionário.")
	}
	if !u.ativo || (u.temFunc && !u.funcAtivo) {
		return apperr.Unauthorized("Seu acesso está desativado. Fale com o administrador.")
	}
	if !livre && !s.dentroDoHorario(u) {
		return apperr.Unauthorized("Seu acesso não é permitido neste dia ou horário.")
	}
	if s.EmpresaBloqueada != nil && s.EmpresaBloqueada(ctx, u.tenantID) {
		return apperr.Unauthorized("O acesso desta empresa está suspenso. Fale com o suporte do Nitrous.")
	}
	return nil
}

type LoginInput struct {
	Email  string    `json:"email" format:"email"`
	Senha  string    `json:"senha" minLength:"1"`
	LojaID uuid.UUID `json:"loja_id,omitempty" required:"false"`
}

// Login limita as tentativas por e-mail: cada tentativa gasta uma vaga antes de conferir a senha (a senha certa
// durante o bloqueio também recebe 429) e o acerto devolve todas. Os e-mails que não existem contam igual,
// para o limite não revelar quais cadastros existem.
// Sensor é o que o login informa ao módulo de alertas de segurança (S-09). As chamadas só contam e voltam na hora.
type Sensor interface {
	LoginFalhou(ctx context.Context, email string)
	LoginBloqueado(ctx context.Context, email string)
	Entrou(ctx context.Context, tenant, uid uuid.UUID, nome string, perfis []string)
}

func (s *Service) Login(ctx context.Context, in LoginInput) (Tokens, error) {
	email := texto.NormalizarEmail(in.Email)
	ip := authctx.IP(ctx)
	if espera, ok := s.loginFalha.Permitir(email, ip); !ok {
		if s.Sensor != nil {
			s.Sensor.LoginBloqueado(ctx, in.Email)
		}
		return Tokens{}, apperr.TooManyRequests("Muitas tentativas de entrar com este e-mail. Aguarde alguns minutos e tente novamente.", espera)
	}
	// O Argon2id roda fora de qualquer transação: esperar vaga no semáforo não segura conexão do pool.
	var u usuarioSessao
	existe := true
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = s.carregar(ctx, tx, "lower(u.email) = lower($1)", strings.TrimSpace(in.Email))
		if err == pgx.ErrNoRows {
			existe = false
			return nil
		}
		return err
	})
	if err != nil {
		return Tokens{}, err
	}
	hash := u.senhaHash
	if !existe {
		hash = HashFalso() // e-mail inexistente gasta o mesmo tempo que senha errada
	}
	certa, err := ConfereSenha(ctx, hash, in.Senha)
	if err != nil {
		return Tokens{}, err
	}
	if !existe || !certa {
		if s.Sensor != nil {
			s.Sensor.LoginFalhou(ctx, in.Email)
		}
		if existe {
			// Só o usuário que errou (nunca a senha nem o e-mail digitado); e-mail inexistente não tem empresa onde gravar.
			if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
				return audit.LogSys(ctx, tx, atorSessao(u.tenantID, u.id, uuid.Nil, u.nome), "sessao", u.id, "login_falhou")
			}); err != nil {
				slog.ErrorContext(ctx, "auditoria do acesso", "err", err)
			}
		}
		s.loginFalha.ErroDeSenha(email) // só a senha errada conta para o teto do e-mail inteiro
		return Tokens{}, apperr.Unauthorized("E-mail ou senha incorretos.")
	}
	s.loginFalha.Zerar(email, ip)
	var tk Tokens
	var lojaLogin uuid.UUID
	var pendente *VerificacaoPendente
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// relê com trava: a troca de senha ou a desativação feita enquanto o Argon2id rodava vale para esta sessão
		atual, err := s.carregar(ctx, tx, "u.id = $1 FOR UPDATE OF u", u.id)
		if err != nil || atual.senhaHash != u.senhaHash || atual.email != u.email {
			return apperr.Unauthorized("E-mail ou senha incorretos.")
		}
		u = atual
		if err := s.checarAcesso(ctx, u); err != nil {
			return err
		}
		loja, err := s.lojaDaEntrada(ctx, tx, u.id, in.LojaID)
		if err != nil {
			return err
		}
		lojaLogin = loja
		// YT-04: com a verificação em duas etapas ligada (ou exigida pelo grupo) a senha certa ainda não abre sessão
		tipo, grupo, err := s.verificacaoExigida(ctx, tx, u.id)
		if err != nil {
			return err
		}
		if tipo != "" {
			pendente, err = s.novaPendencia(tipo, grupo, u, loja)
			if err != nil {
				return err
			}
			if tipo == tipoDesafioCodigo {
				pendente.Metodos, pendente.Canal, pendente.Destino, err = s.metodosEntrada(ctx, tx, u.id)
			}
			return err
		}
		tk, err = s.emitirEntrada(ctx, tx, u, loja)
		return err
	})
	if err != nil {
		return tk, err
	}
	if pendente != nil {
		return Tokens{Verificacao: pendente}, nil
	}
	return s.posEntrada(ctx, u, lojaLogin, tk)
}

// lojaDaEntrada escolhe a loja da sessão: a pedida (que tem de ser do usuário) ou a primeira ativa.
func (s *Service) lojaDaEntrada(ctx context.Context, tx pgx.Tx, uid, pedida uuid.UUID) (uuid.UUID, error) {
	lojas, err := perms.LojasAtivasDoUsuario(ctx, tx, uid)
	if err != nil {
		return uuid.Nil, err
	}
	if len(lojas) == 0 {
		return uuid.Nil, apperr.Unauthorized("Você não tem acesso a nenhuma loja ativa.")
	}
	if pedida == uuid.Nil {
		return lojas[0], nil
	}
	if !slices.Contains(lojas, pedida) {
		return uuid.Nil, apperr.SemAcessoLoja()
	}
	return pedida, nil
}

// emitirEntrada abre a sessão do login (já com senha, e código quando exigido). E-mail ainda não confirmado não abre sessão
// aqui: posEntrada cuida da confirmação.
func (s *Service) emitirEntrada(ctx context.Context, tx pgx.Tx, u usuarioSessao, loja uuid.UUID) (Tokens, error) {
	if !u.emailConfirmado {
		return Tokens{}, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET ultimo_login = now() WHERE id = $1`, u.id); err != nil {
		return Tokens{}, err
	}
	tk, err := s.emitir(ctx, tx, sessao{u.id, u.tenantID, loja, u.nome, u.perms, u.acessoModos}, uuid.Nil, nil, time.Time{})
	if err != nil {
		return Tokens{}, err
	}
	return tk, audit.LogSys(ctx, tx, atorSessao(u.tenantID, u.id, loja, u.nome), "sessao", u.id, "login")
}

// posEntrada acrescenta ao login o que depende do e-mail: confirmar o cadastro ou avisar de uma troca pendente.
func (s *Service) posEntrada(ctx context.Context, u usuarioSessao, loja uuid.UUID, tk Tokens) (Tokens, error) {
	if s.Sensor != nil && tk.AccessToken != "" {
		s.Sensor.Entrou(ctx, u.tenantID, u.id, u.nome, u.perms)
	}
	if !u.emailConfirmado {
		return s.entrarParaConfirmar(ctx, sessao{u.id, u.tenantID, loja, u.nome, u.perms, u.acessoModos}, u)
	}
	if u.emailPendente {
		err := s.db.Tx(atorUsuario(ctx, u.tenantID, u.id, u.nome), func(tx pgx.Tx) error {
			var err error
			tk.ConfirmacaoEmail, err = s.estadoEmail(ctx, tx, u.id)
			return err
		})
		return tk, err
	}
	return tk, nil
}

// atorSessao é o principal dos registros de acesso (login, logout, renovação): o próprio usuário, na loja da sessão quando há.
func atorSessao(tenant, uid, loja uuid.UUID, nome string) authctx.Principal {
	return authctx.Principal{TenantID: tenant, UserID: uid, LojaID: loja, Nome: nome, Tipo: "usuario", Canal: "api"}
}

// revogarFamilia revoga todos os refresh tokens vigentes da família (revoked_at NULL ou ainda no futuro, que é o rotado em janela) e
// devolve quantos eram. Trava as linhas em ordem de id: duas revogações concorrentes da mesma família não se travam uma na outra.
func revogarFamilia(ctx context.Context, tx pgx.Tx, familia uuid.UUID) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = statement_timestamp() WHERE id IN (
			SELECT id FROM refresh_tokens WHERE family_id = $1 AND (revoked_at IS NULL OR revoked_at > statement_timestamp()) ORDER BY id FOR UPDATE)`, familia)
	return tag.RowsAffected(), err
}

func (s *Service) Refresh(ctx context.Context, rt string, novaLoja uuid.UUID) (Tokens, error) {
	var tk Tokens
	reuso := false
	var foraDoHorario error
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var uid, loja, familia, pai uuid.UUID
		var expira time.Time
		// trava o usuário (exclusivo, sem a chave) antes do token: a troca de senha e o logout travam o usuário e depois revogam, na mesma ordem.
		// Exclusivo porque as renovações do mesmo usuário precisam se serializar: com FOR SHARE, a detecção de reuso não enxergava o
		// sucessor ainda não confirmado de uma renovação legítima concorrente e o deixava vivo.
		if err := tx.QueryRow(ctx, `SELECT user_id FROM refresh_tokens WHERE token_hash = $1`, sha(rt)).Scan(&uid); err != nil {
			return apperr.Unauthorized(apperr.MsgSessaoExpirada)
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, uid); err != nil {
			return err
		}
		// A hora da instrução é posterior à trava: now() ainda teria a hora do início da transação,
		// anterior a uma revogação confirmada enquanto esperávamos. O UPDATE abre a janela
		// no primeiro uso e confere e conta os reusos na mesma instrução.
		var usos int
		err := tx.QueryRow(ctx, `UPDATE refresh_tokens SET rotated_at = COALESCE(rotated_at, statement_timestamp()),
				reuse_count = reuse_count + CASE WHEN revoked_at IS NULL THEN 0 ELSE 1 END,
				revoked_at = COALESCE(revoked_at, statement_timestamp() + make_interval(secs => $2))
			WHERE token_hash = $1 AND expires_at > statement_timestamp()
			AND (revoked_at IS NULL OR (rotated_at IS NOT NULL AND revoked_at > statement_timestamp() AND reuse_count < $3))
			RETURNING id, loja_id, family_id, reuse_count, expires_at`, sha(rt), refreshGraca.Seconds(), refreshReusos).Scan(&pai, &loja, &familia, &usos, &expira)
		if err != nil {
			// Token rotado que não vale mais (passou da janela ou estourou o teto de reusos): reuso do refresh token, sinal de cópia.
			// Revoga a família inteira, incluindo os sucessores, e confirma a revogação: o erro sai depois da transação, que não pode ser desfeita.
			var tenant uuid.UUID
			var nome string
			e2 := tx.QueryRow(ctx, `SELECT r.tenant_id, r.loja_id, r.family_id, u.nome FROM refresh_tokens r JOIN users u ON u.id = r.user_id
				WHERE r.token_hash = $1 AND r.rotated_at IS NOT NULL AND r.expires_at > statement_timestamp()`, sha(rt)).Scan(&tenant, &loja, &familia, &nome)
			if e2 != nil {
				return apperr.Unauthorized(apperr.MsgSessaoExpirada)
			}
			n, e3 := revogarFamilia(ctx, tx, familia)
			if e3 != nil {
				return e3
			}
			// só registra quando havia sessão viva a derrubar (a família já revogada pelo logout não é um incidente novo)
			if n > 0 {
				if e5 := RevogarMembrosDaPessoa(ctx, tx, uid); e5 != nil {
					return e5
				}
				if e4 := audit.LogSys(ctx, tx, atorSessao(tenant, uid, loja, nome), "sessao", uid, "sessao_reuso_excedido"); e4 != nil {
					return e4
				}
			}
			reuso = true
			return nil
		}
		emJanela := usos > 0
		u, err := s.carregar(ctx, tx, "u.id = $1", uid)
		if err != nil {
			return apperr.Unauthorized(apperr.MsgSessaoExpirada)
		}
		if err := s.checarAcesso(ctx, u); err != nil {
			if u.temFunc && u.encerrar && !s.dentroDoHorario(u) {
				// «encerrar sessões fora do horário»: derruba todas as sessões da pessoa e confirma a revogação (o erro sai depois da transação)
				if _, e := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = statement_timestamp() WHERE user_id = $1 AND (revoked_at IS NULL OR revoked_at > statement_timestamp())`, uid); e != nil {
					return e
				}
				if e := RevogarMembrosDaPessoa(ctx, tx, uid); e != nil {
					return e
				}
				foraDoHorario = err
				return nil
			}
			return err
		}
		if !u.emailConfirmado {
			return apperr.EmailNaoConfirmado()
		}
		lojas, err := perms.LojasAtivasDoUsuario(ctx, tx, uid)
		if err != nil {
			return err
		}
		if novaLoja != uuid.Nil {
			loja = novaLoja
		}
		ok := false
		for _, l := range lojas {
			ok = ok || l == loja
		}
		if !ok {
			if novaLoja != uuid.Nil || len(lojas) == 0 {
				return apperr.SemAcessoLoja()
			}
			loja = lojas[0]
		}
		acao := "sessao_renovada"
		if emJanela {
			// Substitui a resposta perdida e revoga os descendentes caso o sucessor
			// anterior tenha sido rotacionado, para encerrar o ramo inteiro.
			if _, err := tx.Exec(ctx, `WITH RECURSIVE anteriores(id) AS (
				SELECT id FROM refresh_tokens WHERE parent_id = $1
				UNION ALL
				SELECT r.id FROM refresh_tokens r JOIN anteriores a ON r.parent_id = a.id
			)
			UPDATE refresh_tokens SET revoked_at = statement_timestamp()
			WHERE id IN (SELECT id FROM anteriores)
				AND (revoked_at IS NULL OR revoked_at > statement_timestamp())`, pai); err != nil {
				return err
			}
			acao = "sessao_renovada_reuso"
		}
		tk, err = s.emitir(ctx, tx, sessao{u.id, u.tenantID, loja, u.nome, u.perms, u.acessoModos}, familia, &pai, expira)
		if err != nil {
			return err
		}
		return audit.LogSys(ctx, tx, atorSessao(u.tenantID, u.id, loja, u.nome), "sessao", u.id, acao)
	})
	if err == nil && reuso {
		return Tokens{}, apperr.Unauthorized(apperr.MsgSessaoExpirada)
	}
	if err == nil && foraDoHorario != nil {
		return Tokens{}, foraDoHorario
	}
	return tk, err
}

// Logout encerra a sessão do token apresentado: revoga a família inteira, mesmo que o token já tenha sido rotado (a resposta da
// renovação se perdeu) ou esteja só na janela de graça, para que nenhum sucessor continue vivo.
func (s *Service) Logout(ctx context.Context, rt string) error {
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var tenant, uid, loja, familia uuid.UUID
		var nome string
		err := tx.QueryRow(ctx, `SELECT r.tenant_id, r.user_id, r.loja_id, r.family_id, u.nome FROM refresh_tokens r JOIN users u ON u.id = r.user_id
			WHERE r.token_hash = $1`, sha(rt)).Scan(&tenant, &uid, &loja, &familia, &nome)
		if err == pgx.ErrNoRows {
			return nil // token desconhecido: nada a registrar
		}
		if err != nil {
			return err
		}
		// trava o usuário antes de revogar (mesma ordem da troca de senha): uma renovação em voo termina antes, ou vê a revogação
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, uid); err != nil {
			return err
		}
		n, err := revogarFamilia(ctx, tx, familia)
		if err != nil {
			return err
		}
		if n == 0 {
			return nil // a família já estava revogada
		}
		return audit.LogSys(ctx, tx, atorSessao(tenant, uid, loja, nome), "sessao", uid, "logout")
	})
}

// ---------- Me / lojas / grupos ----------

type Loja struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	CNPJ  string    `json:"cnpj,omitempty"`
	Ativo bool      `json:"ativo"`
	// Ordem só vem nas listas (ListarLojas e Me).
	Ordem int `json:"ordem,omitempty" required:"false" readOnly:"true" doc:"Número de 1 a 8 que dá a cor da marca de quem não tem logomarca; igual para qualquer pessoa. Lojas criadas em sequência recebem números sequenciais; não diz quantas lojas a empresa tem"`
}

// sqlOrdemDaLoja dá a cor (1 a 8) pela ordem de criação entre todas as lojas da empresa (a consulta chama a tabela de `l`); loja não se
// apaga, só se inativa. A volta começa num ponto que muda de empresa para empresa: a posição crua contaria, a quem só vê uma loja,
// quantas foram criadas antes dela.
const sqlOrdemDaLoja = `(((SELECT count(*) FROM lojas a WHERE (a.created_at, a.id) <= (l.created_at, l.id)) - 1 + ('x' || substr(md5(l.tenant_id::text), 1, 4))::bit(16)::int) % 8 + 1)`

type Me struct {
	SoCampo       bool      `json:"so_campo,omitempty" required:"false"`
	IPAtual       string    `json:"ip_atual" readOnly:"true"`
	UserID        uuid.UUID `json:"user_id"`
	FuncionarioID uuid.UUID `json:"funcionario_id"`
	Nome          string    `json:"nome"`
	Email         string    `json:"email"`
	GrupoID       uuid.UUID `json:"grupo_id" doc:"Grupo de acesso da pessoa (as situações de pedido que bloqueiam o grupo)"`
	Empresa       string    `json:"empresa"`
	LojaAtual     Loja      `json:"loja_atual"`
	Lojas         []Loja    `json:"lojas"`
	Permissoes    []string  `json:"permissoes"`
	// PermissoesNegadas: ações que as camadas novas de acesso (grupos de restrição, ajustes, PERM-22) negam apesar de «permissoes» as cobrir.
	// Vazio em toda empresa em modo compatível. A tela esconde o que estiver aqui.
	PermissoesNegadas []string `json:"permissoes_negadas,omitempty" required:"false"`
	// CreditoOculto (PERM-17): a pessoa não vê dados de crédito; a tela esconde o que é só crédito.
	CreditoOculto bool `json:"credito_oculto,omitempty" required:"false"`
	// AparelhoRestrito (PERM-20): aparelho ainda não confiável, só leitura. AparelhoConfirmavel: a própria pessoa pode confiar nele com o 2FA.
	AparelhoRestrito    bool `json:"aparelho_restrito,omitempty" required:"false"`
	AparelhoConfirmavel bool `json:"aparelho_confirmavel,omitempty" required:"false"`
	// EmergenciaAte (PERM-26): a pessoa está em acesso de emergência até este instante; a tela mostra a faixa vermelha.
	EmergenciaAte *time.Time `json:"emergencia_ate,omitempty" required:"false"`
	// Delegacoes (PERM-25): o que a pessoa está atendendo agora por delegação de outra; a tela mostra a faixa.
	Delegacoes        []DelegacaoFaixa `json:"delegacoes,omitempty" required:"false" maxItems:"50"`
	PrimeiroAcesso    bool             `json:"primeiro_acesso" doc:"Apenas para o dono de uma empresa nova: o primeiro acesso ainda não foi concluído nem dispensado"`
	DuasEtapas        bool             `json:"duas_etapas" doc:"A verificação em duas etapas está ativada nesta conta"`
	DuasEtapasExigida bool             `json:"duas_etapas_exigida" doc:"O grupo de acesso da pessoa exige a verificação em duas etapas"`
	// ConvitePendente (ONB-03): entrou por convite e ainda não passou pelo fluxo curto; a tela abre nele uma vez por entrada.
	ConvitePendente bool `json:"convite_pendente,omitempty" required:"false"`
	// HorarioEncerraEm: quando termina a janela de horário em que a pessoa está. Só vem com «Encerrar sessões fora do horário» ligado
	// e quando a janela tem fim (grade que nunca fecha não tem). A tela avisa 10 minutos antes.
	HorarioEncerraEm *time.Time `json:"horario_encerra_em,omitempty" required:"false"`
	// EmpresasGrupo: quantas empresas ativas a pessoa tem no grupo econômico (EMP-02). Só vem a partir de 2: a tela mostra o seletor.
	EmpresasGrupo int `json:"empresas_grupo,omitempty" required:"false"`
	// Suporte (CD-17): a sessão é um acesso de suporte, só leitura; a tela mostra a faixa e o prazo.
	Suporte *SuporteFaixa `json:"suporte,omitempty" required:"false"`
}

// SuporteFaixa é o que a faixa do acesso de suporte mostra.
type SuporteFaixa struct {
	Ate time.Time `json:"ate"`
}

func (s *Service) Me(ctx context.Context) (Me, error) {
	p := authctx.Atual(ctx)
	var m Me
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var fid *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT u.id, u.nome, u.email, u.grupo_id, t.nome, (SELECT id FROM funcionarios WHERE user_id = u.id)
			FROM users u JOIN tenants t ON t.id = u.tenant_id WHERE u.id = $1`, p.UserID).Scan(&m.UserID, &m.Nome, &m.Email, &m.GrupoID, &m.Empresa, &fid); err != nil {
			return err
		}
		if fid != nil {
			m.FuncionarioID = *fid
		}
		if fid != nil {
			var grade string
			var encerrar bool
			if err := tx.QueryRow(ctx, `SELECT horario_grade, encerrar_fora_horario FROM funcionarios WHERE id = $1`, *fid).Scan(&grade, &encerrar); err != nil {
				return err
			}
			if fim, ok := GradeFimDaJanela(grade, s.Now().In(s.loc)); ok && encerrar {
				m.HorarioEncerraEm = &fim
			}
		}
		var err error
		if m.PrimeiroAcesso, err = pendentePrimeiroAcesso(ctx, tx, p.UserID); err != nil {
			return err
		}
		if m.ConvitePendente, err = implantacao.ConvitePendente(ctx, tx, p.UserID); err != nil {
			return err
		}
		if m.AparelhoRestrito = p.AparelhoRestrito; m.AparelhoRestrito {
			pol, err := politicaDeSessao(ctx, tx, p.UserID)
			if err != nil {
				return err
			}
			m.AparelhoConfirmavel = pol.ConfiarCom2FA
		}
		if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = u.id AND ativada_em IS NOT NULL), g.exige_2fa
			FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, p.UserID).Scan(&m.DuasEtapas, &m.DuasEtapasExigida); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT l.id, l.nome, coalesce(l.cnpj,''), l.ativo, `+sqlOrdemDaLoja+` FROM user_lojas ul JOIN lojas l ON l.id = ul.loja_id WHERE ul.user_id = $1 AND l.ativo ORDER BY l.nome`, p.UserID)
		if err != nil {
			return err
		}
		m.Lojas, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Loja])
		for _, l := range m.Lojas {
			if l.ID == p.LojaID {
				m.LojaAtual = l
			}
		}
		return err
	})
	m.SoCampo = p.SoCampo
	m.IPAtual = authctx.IP(ctx)
	if p.EmergenciaID != uuid.Nil {
		m.EmergenciaAte = s.emergenciaAte(ctx, p.UserID)
	}
	m.Permissoes = p.Perms
	m.Delegacoes = faixasDelegacao(p)
	m.PermissoesNegadas = p.PermsNega
	m.CreditoOculto = acesso.Restrito(ctx, acesso.ClasseCredito)
	if p.Suporte != nil { // CD-17: a pessoa mostrada é o suporte, sem os dados nem os avisos da conta do administrador
		m.Suporte, m.Nome, m.Email = &SuporteFaixa{Ate: p.Suporte.Ate}, p.Nome, ""
		m.PrimeiroAcesso, m.DuasEtapas, m.DuasEtapasExigida, m.HorarioEncerraEm, m.ConvitePendente = false, false, false, nil, false
	} else if err == nil {
		m.EmpresasGrupo = s.contarEmpresasGrupo(ctx, p.UserID)
	}
	return m, err
}

func (s *Service) ListarLojas(ctx context.Context) ([]Loja, error) {
	var out []Loja
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ids, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT l.id, l.nome, coalesce(l.cnpj,''), l.ativo, `+sqlOrdemDaLoja+` FROM lojas l WHERE l.ativo AND (NOT $1 OR l.id=ANY($2::uuid[])) ORDER BY l.nome`, restrito, ids)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Loja])
		return err
	})
	return out, err
}

type LojaInput struct {
	Nome string `json:"nome" minLength:"2" maxLength:"120"`
	CNPJ string `json:"cnpj,omitempty"`
}

func (s *Service) CriarLoja(ctx context.Context, in LojaInput) (Loja, error) {
	if err := perms.Require(ctx, "config.lojas"); err != nil {
		return Loja{}, err
	}
	nome, err := nomeDaLoja(in.Nome)
	if err != nil {
		return Loja{}, err
	}
	cnpj := br.DocCNPJ(in.CNPJ)
	if cnpj != "" && !br.ValidCNPJ(in.CNPJ) {
		return Loja{}, apperr.Invalid(map[string]string{"cnpj": "CNPJ inválido."})
	}
	p := authctx.Atual(ctx)
	l := Loja{ID: uuid.Must(uuid.NewV7()), Nome: nome, CNPJ: cnpj, Ativo: true}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := planos.ChecarLimite(ctx, tx, planos.Lojas); err != nil { // limite do plano (EMP-04)
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO lojas (id, tenant_id, nome, cnpj) VALUES ($1, app_tenant(), $2, NULLIF($3,''))`, l.ID, l.Nome, cnpj); err != nil {
			return err
		}
		// a tabela de preço padrão passa a valer também na loja nova
		if _, err := tx.Exec(ctx, `INSERT INTO tabela_preco_lojas (tenant_id, tabela_id, loja_id) SELECT app_tenant(), id, $1 FROM tabelas_preco WHERE padrao`, l.ID); err != nil {
			return err
		}
		// a tabela padrão mudou de lojas: avança a versão de quem a tiver aberta (O-06c)
		if _, err := tx.Exec(ctx, `UPDATE tabelas_preco SET updated_at = now() WHERE padrao`); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "loja", l.ID, "criada", nil); err != nil {
			return err
		}
		// quem cria a loja ganha acesso a ela
		if p.UserID != uuid.Nil {
			// A loja também entra na ficha do funcionário que a cadastrou.
			if _, err := tx.Exec(ctx, `UPDATE funcionarios SET updated_at=updated_at WHERE user_id=$1 AND deleted_at IS NULL`, p.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO user_lojas (tenant_id, user_id, loja_id) VALUES (app_tenant(), $1, $2)`, p.UserID, l.ID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO funcionario_lojas (tenant_id, funcionario_id, loja_id) SELECT app_tenant(), id, $2 FROM funcionarios WHERE user_id = $1`, p.UserID, l.ID)
			return err
		}
		return nil
	})
	return l, err
}

type Grupo struct {
	AtualizadoEm time.Time `json:"atualizado_em" readOnly:"true"`
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	Permissoes   []string  `json:"permissoes"`
	Sistema      bool      `json:"sistema"`
	// Verificação em duas etapas (YT-04): se o grupo exige, e quantas pessoas do grupo já ligaram.
	ExigeDuasEtapas bool `json:"exige_duas_etapas"`
	ComDuasEtapas   int  `json:"com_duas_etapas" doc:"Pessoas do grupo com a verificação ativada"`
	TotalUsuarios   int  `json:"total_usuarios" doc:"Pessoas no grupo"`
	// Tipo e negações (PERM-22, permissoes-v2 §5.2): papel (clássico), complemento (soma a um papel) ou restrição (só nega). Só valem para
	// a pessoa nos módulos em modo «ativo»; com a empresa em compat o grupo segue sendo só a lista de permissões.
	Tipo      string   `json:"tipo" enum:"papel,complemento,restricao"`
	Negadas   []string `json:"negadas" doc:"Ações negadas por este grupo (curinga de módulo vale, «*» não): vencem as concessões dos outros grupos"`
	Descricao *string  `json:"descricao"`
}

func (s *Service) ListarGrupos(ctx context.Context) ([]Grupo, error) {
	// Quem monta o cadastro de funcionários escolhe o grupo; fora isso, só quem gerencia grupos.
	if err := perms.Require(ctx, "config.grupos|cadastros.funcionarios.ver|cadastros.funcionarios.criar|cadastros.funcionarios.editar"); err != nil {
		return nil, err
	}
	var out []Grupo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT coalesce(g.updated_at, g.created_at), g.id, g.nome, g.permissoes, g.sistema, g.exige_2fa,
			(SELECT count(*) FROM users u JOIN usuario_2fa t ON t.user_id = u.id AND t.ativada_em IS NOT NULL WHERE u.grupo_id = g.id)::int,
			(SELECT count(*) FROM users u WHERE u.grupo_id = g.id)::int, g.tipo, g.negadas, g.descricao
			FROM grupos_acesso g ORDER BY g.sistema DESC, g.nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Grupo])
		return err
	})
	return out, err
}

type GrupoInput struct {
	edicao.Precondicao
	Nome       string   `json:"nome" minLength:"2" maxLength:"80"`
	Permissoes []string `json:"permissoes" maxItems:"1000"`
	// ExigeDuasEtapas liga ou desliga a exigência da verificação em duas etapas; ausente = não muda. Vale no próximo acesso.
	ExigeDuasEtapas *bool `json:"exige_duas_etapas,omitempty" required:"false"`
	// Tipo, Negadas e Descricao (PERM-22): ausentes = não mudam (a tela de hoje não os envia). Grupo de restrição não tem permissões, só negações.
	Tipo      string   `json:"tipo,omitempty" required:"false" enum:"papel,complemento,restricao"`
	Negadas   []string `json:"negadas,omitempty" required:"false" maxItems:"1000"`
	Descricao *string  `json:"descricao,omitempty" required:"false" maxLength:"300"`
}

func (s *Service) SalvarGrupo(ctx context.Context, id uuid.UUID, in GrupoInput) (Grupo, error) {
	negadas, err := validarGrupoInput(ctx, in)
	if err != nil {
		return Grupo{}, err
	}
	var g Grupo
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		g, err = s.salvarGrupoTx(ctx, tx, id, in, negadas)
		return err
	})
	return g, err
}

// validarGrupoInput reúne as recusas que não dependem do banco (permissão para administrar, tamanho das listas, poder de conceder o que se
// escreve) e devolve as negações normalizadas. O rascunho de política (PERM-24) usa o mesmo caminho do PUT /grupos-acesso.
func validarGrupoInput(ctx context.Context, in GrupoInput) ([]string, error) {
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return nil, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "permissoes", len(in.Permissoes), texto.MaxPermissoes, "A lista de permissões") {
		return nil, f.Err()
	}
	if !perms.PodeConceder(ctx, in.Permissoes) {
		return nil, apperr.Forbidden(msgSemPoder)
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "negadas", len(in.Negadas), texto.MaxPermissoes, "A lista de negações") {
		return nil, f.Err()
	}
	return normalizarNegadas(in.Negadas)
}

// salvarGrupoTx cria ou atualiza o grupo dentro da transação do chamador (RLS ativo): a mesma regra para o PUT direto, o rascunho
// publicado e a versão restaurada (PERM-24).
func (s *Service) salvarGrupoTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, in GrupoInput, negadas []string) (Grupo, error) {
	principal := authctx.Atual(ctx)
	g := Grupo{ID: id, Nome: strings.TrimSpace(in.Nome), Permissoes: in.Permissoes, Tipo: string(acesso.TipoPapel), Negadas: []string{}}
	var permsAntes, negadasAntes []string
	tipoAntes := ""
	err := func() error {
		if id != uuid.Nil {
			// quem não tem todas as permissões de um grupo também não o altera (nem para tirar permissões dos outros)
			var atuais []string
			var versao time.Time
			consulta := `SELECT permissoes, coalesce(updated_at, created_at), tipo, negadas FROM grupos_acesso WHERE id = $1`
			if in.Versao != nil {
				consulta += " FOR UPDATE"
			}
			if err := tx.QueryRow(ctx, consulta, id).Scan(&atuais, &versao, &tipoAntes, &negadasAntes); err != nil {
				if err == pgx.ErrNoRows {
					return apperr.NotFound("Grupo de acesso")
				}
				return err
			}
			if !perms.PodeConceder(ctx, atuais) {
				return apperr.Forbidden(msgSemPoder)
			}
			if err := edicao.Conferir(in.Versao, versao); err != nil {
				return err
			}
			permsAntes = atuais
			g.Tipo = tipoAntes
		}
		// PERM-22: tipo e negações. Ausentes, ficam como estão (a tela de hoje não os envia).
		if in.Tipo != "" {
			if !acesso.TipoGrupo(in.Tipo).Valido() {
				return apperr.Invalid(map[string]string{"tipo": "Escolha papel, complemento ou restrição."})
			}
			g.Tipo = in.Tipo
		}
		g.Negadas = negadasAntes
		if g.Negadas == nil {
			g.Negadas = []string{}
		}
		if negadas != nil {
			g.Negadas = negadas
		}
		if g.Tipo == string(acesso.TipoRestricao) && len(in.Permissoes) > 0 {
			return apperr.Invalid(map[string]string{"permissoes": "Um grupo de restrição só nega: tire as permissões dele e use as negações."})
		}
		// negação que sai é afrouxar: quem tira precisa ter a ação que ela negava (§29.2). Deixar de ser restrição também afrouxa: as
		// negações ficam, mas um «liga» individual passa a poder vencê-las; então vale a mesma exigência sobre todas as que ficam.
		if _, tiradas := diffPerms(negadasAntes, g.Negadas); len(tiradas) > 0 && !perms.PodeConceder(ctx, tiradas) {
			return apperr.Forbidden(msgSemPoder)
		}
		if id != uuid.Nil && tipoAntes == string(acesso.TipoRestricao) && g.Tipo != tipoAntes && len(negadasAntes) > 0 && !perms.PodeConceder(ctx, negadasAntes) {
			return apperr.Forbidden(msgSemPoder)
		}
		if id == uuid.Nil {
			g.ID = uuid.Must(uuid.NewV7())
			g.ExigeDuasEtapas = in.ExigeDuasEtapas != nil && *in.ExigeDuasEtapas
			g.Descricao = in.Descricao
			if err := tx.QueryRow(ctx, `INSERT INTO grupos_acesso (id, tenant_id, nome, permissoes, created_by, exige_2fa, tipo, negadas, descricao) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, NULLIF(btrim($8), '')) RETURNING created_at`,
				g.ID, g.Nome, g.Permissoes, principal.UserID, g.ExigeDuasEtapas, g.Tipo, g.Negadas, in.Descricao).Scan(&g.AtualizadoEm); err != nil {
				return err
			}
			return alertarGrupo(ctx, tx, g, nil, true)
		}
		var antes bool
		err := tx.QueryRow(ctx, `UPDATE grupos_acesso n SET nome = $2, permissoes = $3, exige_2fa = coalesce($4, n.exige_2fa), tipo = $5, negadas = $6,
			descricao = CASE WHEN $7::text IS NULL THEN n.descricao ELSE NULLIF(btrim($7), '') END FROM grupos_acesso o
			WHERE n.id = $1 AND o.id = n.id AND NOT n.sistema RETURNING coalesce(n.updated_at, n.created_at), n.exige_2fa, o.exige_2fa, n.descricao`,
			id, g.Nome, g.Permissoes, in.ExigeDuasEtapas, g.Tipo, g.Negadas, in.Descricao).Scan(&g.AtualizadoEm, &g.ExigeDuasEtapas, &antes, &g.Descricao)
		if err == pgx.ErrNoRows {
			return apperr.Conflict("O grupo Administração não pode ser alterado.")
		}
		if err == nil && antes != g.ExigeDuasEtapas {
			acao := "duas_etapas_dispensada"
			if g.ExigeDuasEtapas {
				acao = "duas_etapas_exigida"
			}
			err = audit.Log(ctx, tx, "grupo_acesso", id, acao, nil)
		}
		if err == nil && (tipoAntes != g.Tipo || !slices.Equal(negadasAntes, g.Negadas)) {
			err = audit.Log(ctx, tx, "grupo_acesso", id, "tipo_negadas_alterados", map[string]any{"tipo": g.Tipo, "negadas": g.Negadas})
		}
		if err == nil {
			err = alertarGrupo(ctx, tx, g, permsAntes, false)
		}
		// anti-trancamento (invariante 5): só quem já usa as camadas novas pode ficar sem administrador por uma edição de grupo
		if err == nil && len(principal.AcessoModos) > 0 {
			err = s.exigirEmpresaDestrancada(ctx, tx)
		}
		return err
	}()
	return g, err
}

// normalizarNegadas confere e limpa as negações de um grupo: nil = o pedido não trouxe (não muda); «*» não se nega (invariante 6).
func normalizarNegadas(l []string) ([]string, error) {
	if l == nil {
		return nil, nil
	}
	out := make([]string, 0, len(l))
	for _, k := range l {
		k = strings.TrimSpace(k)
		switch {
		case k == "":
			continue
		case k == "*":
			return nil, apperr.Invalid(map[string]string{"negadas": "Não é permitido negar todas as ações: para bloquear uma pessoa, desative-a."})
		case len(k) > 120:
			return nil, apperr.Invalid(map[string]string{"negadas": "Chave de ação longa demais."})
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out, nil
}

// ---------- Usuários de funcionários (usado pelo módulo Cadastros) ----------

// msgSemPoder é a recusa de dar, ou mexer em quem tem, permissão que o próprio usuário não tem.
const msgSemPoder = "Você não pode conceder ou alterar permissões que você mesmo não tem."

// grupoConcedivel devolve as permissões do grupo; recusa (403) se o usuário do contexto não tem todas elas.
func grupoConcedivel(ctx context.Context, tx pgx.Tx, grupoID uuid.UUID) error {
	var gp []string
	var tipo string
	if err := tx.QueryRow(ctx, `SELECT permissoes, tipo FROM grupos_acesso WHERE id = $1`, grupoID).Scan(&gp, &tipo); err != nil {
		if err == pgx.ErrNoRows {
			return apperr.Invalid(map[string]string{"acesso.grupo_id": "Grupo de acesso inválido."})
		}
		return err
	}
	if tipo != string(acesso.TipoPapel) { // complemento e restrição se somam a um papel (PERM-22): não são o grupo principal
		return apperr.Invalid(map[string]string{"acesso.grupo_id": "O grupo principal precisa ser um papel. Complementos e restrições entram como grupos adicionais."})
	}
	if !perms.PodeConceder(ctx, gp) {
		return apperr.Forbidden(msgSemPoder)
	}
	return nil
}

// SalvarUsuario cria ou atualiza o login de um funcionário dentro da transação do chamador (RLS ativo).
// Regras de poder (valem para HTTP e MCP, que passam por aqui):
//   - definir ou trocar o grupo exige "config.grupos" e que o grupo não tenha permissão que quem pede não tem;
//   - trocar e-mail, senha, grupo, situação ou lojas de um usuário cujo grupo tem permissão que quem pede não tem é 403.
//   - as lojas novas de um usuário (inclusive de si mesmo) têm de estar entre as lojas de quem pede, salvo quem tem "*".
//
// A senha vem pronta (PrepararSenha), calculada antes da transação.
func SalvarUsuario(ctx context.Context, tx pgx.Tx, userID *uuid.UUID, email, nome string, senha SenhaPreparada, grupoID uuid.UUID, ativo bool, lojas []uuid.UUID) (uuid.UUID, error) {
	email = texto.NormalizarEmail(email)
	novo := userID == nil || *userID == uuid.Nil
	if novo {
		if err := perms.Require(ctx, "config.grupos"); err != nil {
			return uuid.Nil, apperr.Forbidden("Você não tem permissão para definir o grupo de acesso.")
		}
		if grupoID == uuid.Nil {
			return uuid.Nil, apperr.Invalid(map[string]string{"acesso.grupo_id": "Escolha o grupo de acesso."})
		}
		if err := grupoConcedivel(ctx, tx, grupoID); err != nil {
			return uuid.Nil, err
		}
		if err := lojasConcedidas(ctx, tx, nil, lojas); err != nil {
			return uuid.Nil, err
		}
	} else if err := conferirAlteracao(ctx, tx, *userID, email, senha, grupoID, ativo, lojas); err != nil {
		return uuid.Nil, err
	}
	if novo {
		if !senha.Definida || senha.Curta {
			return uuid.Nil, apperr.Invalid(map[string]string{"acesso.senha": "Defina uma senha inicial com pelo menos 8 caracteres."})
		}
		id := uuid.Must(uuid.NewV7())
		if ativo { // limite de usuários do plano (EMP-04); usuário inativo não conta
			if err := planos.ChecarLimite(ctx, tx, planos.Usuarios); err != nil {
				return uuid.Nil, err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO users (id, tenant_id, email, senha_hash, nome, grupo_id, ativo) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
			id, email, senha.hash, nome, grupoID, ativo); err != nil {
			if e, ok := apperr.As(translateUnique(err)); ok {
				return uuid.Nil, e
			}
			return uuid.Nil, err
		}
		userID = &id
		if err := alertarAdmin(ctx, tx, id, nome, grupoID, uuid.Nil); err != nil {
			return uuid.Nil, err
		}
	} else {
		var emailAntigo string
		var grupoAntigo uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT email, grupo_id FROM users WHERE id = $1`, *userID).Scan(&emailAntigo, &grupoAntigo); err != nil {
			return uuid.Nil, err
		}
		if err := alertarAdmin(ctx, tx, *userID, nome, grupoID, grupoAntigo); err != nil {
			return uuid.Nil, err
		}
		if ativo { // reativar um usuário também respeita o limite do plano (EMP-04)
			var eraAtivo bool
			if err := tx.QueryRow(ctx, `SELECT ativo FROM users WHERE id = $1`, *userID).Scan(&eraAtivo); err != nil {
				return uuid.Nil, err
			}
			if !eraAtivo {
				if err := planos.ChecarLimite(ctx, tx, planos.Usuarios); err != nil {
					return uuid.Nil, err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET email = $2, nome = $3, grupo_id = $4, ativo = $5 WHERE id = $1`, *userID, email, nome, grupoID, ativo); err != nil {
			return uuid.Nil, translateUnique(err)
		}
		// o link de "esqueci a senha" pedido antes de trocar e-mail, senha ou acesso não vale depois
		if !strings.EqualFold(emailAntigo, email) || senha.Definida || !ativo {
			if err := RevogarLinksSenha(ctx, tx, *userID); err != nil {
				return uuid.Nil, err
			}
		}
		if senha.Definida {
			if senha.Curta {
				return uuid.Nil, apperr.Invalid(map[string]string{"acesso.senha": "Use pelo menos 8 caracteres."})
			}
			if _, err := tx.Exec(ctx, `UPDATE users SET senha_hash = $2 WHERE id = $1`, *userID, senha.hash); err != nil {
				return uuid.Nil, err
			}
			if err := RevogarSessoes(ctx, tx, *userID); err != nil {
				return uuid.Nil, err
			}
			if err := RevogarMembrosDaPessoa(ctx, tx, *userID); err != nil {
				return uuid.Nil, err
			}
		}
	}
	if ativo && len(lojas) > 0 {
		// mesma trava da inativação de loja: sem ela, uma inativação concorrente deixaria o usuário só com loja inativa
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text, 902))`); err != nil {
			return uuid.Nil, err
		}
		var ativas int
		// x:ok confere: não confere se os ids são da empresa, exige ao menos uma loja ativa entre eles (ativas == 0)
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM lojas WHERE ativo AND id = ANY($1::uuid[])`, lojas).Scan(&ativas); err != nil {
			return uuid.Nil, err
		}
		if ativas == 0 {
			return uuid.Nil, apperr.Invalid(map[string]string{"lojas": "Conceda acesso a pelo menos uma loja ativa."})
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM user_lojas WHERE user_id = $1`, *userID); err != nil {
		return uuid.Nil, err
	}
	for _, l := range lojas {
		if _, err := tx.Exec(ctx, `INSERT INTO user_lojas (tenant_id, user_id, loja_id) VALUES (app_tenant(), $1, $2)`, *userID, l); err != nil {
			return uuid.Nil, err
		}
	}
	if !ativo {
		if err := RevogarSessoes(ctx, tx, *userID); err != nil {
			return uuid.Nil, err
		}
		if err := RevogarMembrosDaPessoa(ctx, tx, *userID); err != nil {
			return uuid.Nil, err
		}
	}
	return *userID, nil
}

// ExigirPoderSobreUsuario recusa (403) mexer no acesso de um usuário cujo grupo tem permissão que quem pede não tem:
// desativar, excluir, trocar horário. Quem chama já está numa transação com RLS.
func ExigirPoderSobreUsuario(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	var gp []string
	if err := tx.QueryRow(ctx, `SELECT g.permissoes FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, userID).Scan(&gp); err != nil {
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Usuário")
		}
		return err
	}
	if !perms.PodeConceder(ctx, gp) {
		return apperr.Forbidden(msgSemPoder)
	}
	return nil
}

// lojasConcedidas confere que as lojas novas (as que o usuário ainda não tem) estão entre as de quem pede.
// Quem tem "*" não é limitado.
func lojasConcedidas(ctx context.Context, tx pgx.Tx, atuais, novas []uuid.UUID) error {
	p, err := perms.Principal(ctx)
	if err != nil {
		return err
	}
	if p.Can("*") {
		return nil
	}
	var minhas []uuid.UUID
	if p.UserID != uuid.Nil {
		rows, err := tx.Query(ctx, `SELECT loja_id FROM user_lojas WHERE user_id = $1`, p.UserID)
		if err != nil {
			return err
		}
		if minhas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
			return err
		}
	}
	for _, l := range novas {
		if !slices.Contains(atuais, l) && !slices.Contains(minhas, l) {
			return apperr.Forbidden("Você não pode dar acesso a uma loja a que você mesmo não tem acesso.")
		}
	}
	return nil
}

// conferirAlteracao aplica as regras de poder sobre um usuário que já existe.
func conferirAlteracao(ctx context.Context, tx pgx.Tx, userID uuid.UUID, email string, senha SenhaPreparada, grupoID uuid.UUID, ativo bool, lojas []uuid.UUID) error {
	var grupoAtual uuid.UUID
	var emailAtual string
	var ativoAtual bool
	var permsAtuais []string
	if err := tx.QueryRow(ctx, `SELECT u.grupo_id, u.email, u.ativo, g.permissoes FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, userID).
		Scan(&grupoAtual, &emailAtual, &ativoAtual, &permsAtuais); err != nil {
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Usuário")
		}
		return err
	}
	rows, err := tx.Query(ctx, `SELECT loja_id FROM user_lojas WHERE user_id = $1`, userID)
	if err != nil {
		return err
	}
	atuais, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	if err := lojasConcedidas(ctx, tx, atuais, lojas); err != nil {
		return err
	}
	mudaGrupo := grupoID != grupoAtual
	if mudaGrupo {
		if err := perms.Require(ctx, "config.grupos"); err != nil {
			return apperr.Forbidden("Você não tem permissão para trocar o grupo de acesso.")
		}
		if err := grupoConcedivel(ctx, tx, grupoID); err != nil {
			return err
		}
	}
	if perms.PodeConceder(ctx, permsAtuais) {
		return nil
	}
	// o usuário tem mais permissões que quem pede: só dá para mexer no que não muda o acesso dele
	if mudaGrupo || email != emailAtual || senha.Definida || ativo != ativoAtual {
		return apperr.Forbidden(msgSemPoder)
	}
	if len(atuais) != len(lojas) {
		return apperr.Forbidden(msgSemPoder)
	}
	for _, l := range lojas {
		if !slices.Contains(atuais, l) {
			return apperr.Forbidden(msgSemPoder)
		}
	}
	return nil
}

func translateUnique(err error) error {
	return db.UnicaEmCampo(err, "email", "Este e-mail já está sendo usado por outro acesso.", "users_email_uq")
}

// OpcoesEntrada é o que a tela de entrada precisa saber antes de qualquer login.
type OpcoesEntrada struct {
	CadastroAberto   bool   `json:"cadastro_aberto" doc:"false: o servidor não aceita cadastrar empresa nova (POST /auth/cadastro devolve 403)"`
	EscolhaDePlano   bool   `json:"escolha_de_plano,omitempty" doc:"true: o cadastro pergunta o plano (catálogo em /auth/planos)"`
	TurnstileSiteKey string `json:"turnstile_site_key,omitempty" doc:"Chave pública do desafio Turnstile; vazia = o cadastro não exige desafio"`
}

// alertarGrupo (S-09) avisa quem administra que as permissões de um grupo mudaram (ou que há grupo novo). Só as chaves das
// permissões entram no alerta, nunca dados de pessoas.
func alertarGrupo(ctx context.Context, tx pgx.Tx, g Grupo, antes []string, novo bool) error {
	add, rem := diffPerms(antes, g.Permissoes)
	if !novo && len(add) == 0 && len(rem) == 0 {
		return nil
	}
	msg := fmt.Sprintf("O grupo «%s» foi criado com %s.", g.Nome, texto.Plural(len(g.Permissoes), "permissão", "permissões"))
	if !novo {
		msg = fmt.Sprintf("No grupo «%s»: %s a mais e %d a menos.", g.Nome, texto.Plural(len(add), "permissão", "permissões"), len(rem))
		if len(add) > 0 {
			msg += " Novas: " + resumo(add) + "."
		}
	}
	_, err := seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.PermissaoAlterada, Chave: "grupo:" + g.ID.String() + ":" + seguranca.Resumo(strings.Join(add, ",")+"|"+strings.Join(rem, ",")), Texto: msg,
		Titulo: "Permissões do grupo «" + g.Nome + "» alteradas", Detalhe: map[string]any{"grupo": g.Nome, "adicionadas": add, "removidas": rem, "novo": novo}, IP: authctx.IP(ctx)})
	return err
}

func diffPerms(antes, depois []string) (add, rem []string) {
	for _, p := range depois {
		if !slices.Contains(antes, p) {
			add = append(add, p)
		}
	}
	for _, p := range antes {
		if !slices.Contains(depois, p) {
			rem = append(rem, p)
		}
	}
	return add, rem
}

func resumo(l []string) string {
	if len(l) > 8 {
		return strings.Join(l[:8], ", ") + " e mais " + strconv.Itoa(len(l)-8)
	}
	return strings.Join(l, ", ")
}

// alertarAdmin (S-09) avisa quando um usuário novo cai num grupo que administra o sistema, ou quando um existente é promovido a ele.
func alertarAdmin(ctx context.Context, tx pgx.Tx, uid uuid.UUID, nome string, grupoNovo, grupoAntigo uuid.UUID) error {
	if grupoNovo == grupoAntigo {
		return nil
	}
	var nomeGrupo string
	var gp []string
	if err := tx.QueryRow(ctx, `SELECT nome, permissoes FROM grupos_acesso WHERE id = $1`, grupoNovo).Scan(&nomeGrupo, &gp); err != nil {
		return err
	}
	if !(authctx.Principal{Perms: gp}).Can(seguranca.PermAdmin) {
		return nil
	}
	verbo := "criado no grupo"
	if grupoAntigo != uuid.Nil {
		verbo = "passou para o grupo"
	}
	_, err := seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.AdminCriado, Chave: "usuario:" + uid.String(), UserID: uid, IP: authctx.IP(ctx),
		Titulo: "Novo administrador: " + nome, Texto: fmt.Sprintf("%s foi %s «%s», que administra os acessos da empresa.", nome, verbo, nomeGrupo),
		Detalhe: map[string]any{"conta": nome, "grupo": nomeGrupo}})
	return err
}

// emergenciaAte lê até quando vale o acesso de emergência da pessoa (PERM-26); nil se não houver.
func (s *Service) emergenciaAte(ctx context.Context, uid uuid.UUID) *time.Time {
	var ate *time.Time
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT emergencia_ate FROM users WHERE id = $1`, uid).Scan(&ate)
	}); err != nil {
		return nil
	}
	return ate
}
