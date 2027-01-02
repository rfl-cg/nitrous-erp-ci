package iam

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/totp"
	"nitrous/api/internal/seguranca"
)

// YT-04: verificação em duas etapas (TOTP, RFC 6238) com códigos de recuperação.
//
// Camadas: este arquivo é o service (regras) e o acesso ao banco, com as funções de banco recebendo a transação; o HTTP
// fica em duas_etapas_http.go. O segredo é cifrado com o cofre dos certificados (platform/segredo, AES-256-GCM, tendo
// empresa e usuário como contexto autenticado); os códigos de recuperação ficam só como hash Argon2id, e cada um vale uma vez.
// Chaves de API não passam por aqui; o OAuth do MCP passa (prova de código no consentimento).
const (
	// Tentativas com código errado por pessoa, como o limite do login e o da troca de senha (platform/limite).
	doisMaxErros = 5
	doisJanela   = 5 * time.Minute
	// A pendência da entrada (senha certa, falta o código) vale por poucos minutos.
	desafioTTL = 5 * time.Minute
	// A prova do código para o OAuth do MCP.
	provaOAuthTTL = 10 * time.Minute
	// Códigos de recuperação gerados a cada vez.
	qtdCodigosRecuperacao = 10
	emissorTOTP           = "Nitrous"

	tipoDesafioCodigo     = "codigo"
	tipoDesafioConfigurar = "configurar"
	tipoProvaOAuth        = "oauth"
)

// idChave identifica a chave que cifrou o segredo (primeiro byte do texto cifrado), para girar a chave no futuro sem perder os segredos.
const idChave byte = 1

// rotuloCofre2FA é o rótulo da subchave do segredo da verificação em duas etapas.
const rotuloCofre2FA = "nitrous-2fa"

const msgDoisCodigoNecessario = "Confirme o código da verificação em duas etapas para conectar o aplicativo."

var reCodigoRecuperacao = regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`)

// ComCofre liga o cofre do segredo da verificação em duas etapas: uma subchave (HKDF, rótulo "nitrous-2fa") da chave dos
// certificados, para que a rotação de uma não dependa da outra (veja docs/PRODUCAO.md). Cofre nulo deixa o recurso indisponível.
func (s *Service) ComCofre(c *segredo.Cofre) {
	s.cofre = nil
	if c == nil {
		return
	}
	k, err := c.Derivar(rotuloCofre2FA)
	if err != nil {
		slog.Error("2fa: não foi possível derivar a chave", "err", err)
		return
	}
	s.cofre = k
}

// LimitarDoisFatores troca o limite de tentativas com código errado por pessoa, em memória (a janela é fixa). n <= 0 mantém o padrão.
// O bloqueio persistente (tabela usuario_2fa_falhas) vale além dele.
func (s *Service) LimitarDoisFatores(n int) {
	if n > 0 {
		s.doisFalha = limite.NovoLimitador(n, doisJanela)
		s.doisFalha.Agora = func() time.Time { return s.Now() } // o relógio do serviço (os testes o trocam)
	}
}

// AvisarCofreAusente registra um aviso na subida quando o cofre não existe mas já há segredos de duas etapas gravados: ninguém
// conseguiria entrar com o código.
func (s *Service) AvisarCofreAusente(ctx context.Context) {
	if s.cofre != nil {
		return
	}
	var n int
	if err := s.db.Sys.QueryRow(ctx, `SELECT count(*) FROM usuario_2fa`).Scan(&n); err == nil && n > 0 {
		slog.WarnContext(ctx, "2fa: há segredos gravados mas o cofre (NITROUS_FISCAL_KEY) não está disponível; ninguém com a verificação ativada consegue entrar", "usuarios", n)
	}
}

// ---------- Tipos ----------

// VerificacaoPendente diz ao navegador o que falta para entrar: digitar o código (já ligada) ou ligar a verificação (grupo que exige).
type VerificacaoPendente struct {
	Tipo     string `json:"tipo" enum:"codigo,configurar" doc:"codigo: digite o código do aplicativo autenticador ou de recuperação; configurar: o grupo exige e a pessoa ainda não ativou"`
	Desafio  string `json:"desafio" doc:"Comprovante da senha certa; vale por alguns minutos e só serve nas rotas /auth/2fa"`
	ExpiraEm int    `json:"expira_em" doc:"Validade do desafio em segundos"`
	Email    string `json:"email"`
	Grupo    string `json:"grupo,omitempty" doc:"Nome do grupo que exige a verificação (tipo configurar)"`
	// Metodos diz o que a pessoa pode usar no tipo codigo: app (aplicativo autenticador ou código de recuperação) e/ou enviado
	// (código por WhatsApp ou e-mail, pedido por POST /auth/2fa/codigo/entrada).
	Metodos []string `json:"metodos,omitempty" enum:"app,enviado" doc:"Métodos disponíveis para o código (tipo codigo)"`
	Canal   string   `json:"canal,omitempty" enum:"whatsapp,email" doc:"Canal do código enviado; exibido apenas após a senha correta"`
	Destino string   `json:"destino,omitempty" doc:"Celular ou e-mail mascarado que recebe o código enviado; exibido apenas após a senha correta"`
}

// DuasEtapasEstado é o que a janela da conta mostra.
type DuasEtapasEstado struct {
	Ativada           bool       `json:"ativada"`
	AtivadaEm         *time.Time `json:"ativada_em"`
	CodigosRestantes  int        `json:"codigos_restantes" doc:"Códigos de recuperação ainda sem uso"`
	CodigosTotal      int        `json:"codigos_total"`
	ExigidaPeloGrupo  bool       `json:"exigida_pelo_grupo"`
	Grupo             string     `json:"grupo"`
	GrupoPrivilegiado bool       `json:"grupo_privilegiado" doc:"O grupo tem permissões de administração ou de contador: o aplicativo autenticador é fortemente recomendado"`
	CodigoAtivo       bool       `json:"codigo_ativo" doc:"O código enviado por WhatsApp ou e-mail está ativado como segundo fator"`
	CelularVerificado bool       `json:"celular_verificado"`
	Canal             string     `json:"canal" enum:"whatsapp,email" doc:"Canal preferido dos códigos enviados"`
}

// DuasEtapasConfig é o que o aplicativo autenticador precisa: o QR carrega a URI; a chave serve para digitar.
type DuasEtapasConfig struct {
	Segredo          string `json:"segredo" doc:"Chave em base32"`
	SegredoFormatado string `json:"segredo_formatado" doc:"A mesma chave em grupos de quatro letras, para digitar"`
	URI              string `json:"uri" doc:"Endereço otpauth:// que o QR code carrega"`
	Conta            string `json:"conta"`
}

// DuasEtapasCodigosOut traz os códigos de recuperação, que só aparecem nesta resposta.
type DuasEtapasCodigosOut struct {
	Codigos []string `json:"codigos"`
}

// DuasEtapasProva é o comprovante do código para conectar um aplicativo pelo OAuth do MCP.
type DuasEtapasProva struct {
	Prova    string `json:"prova"`
	ExpiraEm int    `json:"expira_em" doc:"Validade em segundos"`
}

type DuasEtapasCodigoInput struct {
	Codigo string `json:"codigo" minLength:"1" maxLength:"20" writeOnly:"true" doc:"Código de 6 dígitos do aplicativo autenticador ou código de recuperação (XXXX-XXXX)"`
}

type DuasEtapasProvaInput struct {
	Codigo        string `json:"codigo" minLength:"1" maxLength:"20" writeOnly:"true"`
	ClientID      string `json:"client_id" minLength:"1" maxLength:"100" doc:"client_id do pedido OAuth"`
	CodeChallenge string `json:"code_challenge" minLength:"1" maxLength:"200" doc:"code_challenge (PKCE) do pedido OAuth"`
	Metodo        string `json:"metodo,omitempty" required:"false" enum:"app,enviado" doc:"app (padrão) ou enviado: código recebido por WhatsApp ou e-mail (POST /auth/2fa/codigo/enviar)"`
}

type DuasEtapasVerificarInput struct {
	Desafio string `json:"desafio" minLength:"1" maxLength:"2000" writeOnly:"true"`
	Codigo  string `json:"codigo" minLength:"1" maxLength:"20" writeOnly:"true"`
	Metodo  string `json:"metodo,omitempty" required:"false" enum:"app,enviado" doc:"app (padrão): aplicativo ou código de recuperação; enviado: código recebido por WhatsApp ou e-mail"`
}

type DuasEtapasDesafioInput struct {
	Desafio string `json:"desafio" minLength:"1" maxLength:"2000" writeOnly:"true"`
}

// ---------- Desafio e prova (assinados) ----------

type desafioClaims struct {
	Tipo   string `json:"tp"`
	Tenant string `json:"tid"`
	Loja   string `json:"lid,omitempty"`
	// Im é o instante da emissão em milissegundos, único por emissão: o desafio e a prova valem uma vez só (o banco guarda o último usado).
	Im int64 `json:"im"`
	// Sf é a impressão da senha atual: trocar a senha invalida o que foi emitido antes.
	Sf string `json:"sf,omitempty"`
	// Cid e Ch amarram a prova do OAuth ao aplicativo e ao desafio PKCE do pedido.
	Cid string `json:"cid,omitempty"`
	Ch  string `json:"ch,omitempty"`
	jwt.RegisteredClaims
}

// desafioInfo é o desafio já conferido (assinatura, validade e finalidade).
type desafioInfo struct {
	tenant, uid, loja uuid.UUID
	tipo, sf, cid, ch string
	im                int64
}

// impressaoSenha identifica a senha atual sem guardá-la: um HMAC do hash, truncado, com a chave dada (a do desafio).
func impressaoSenha(chave []byte, senhaHash string) string {
	return segredo.HMACHex(chave, []byte("sf:"+senhaHash))[:16]
}

// proximoIm devolve um instante em ms sempre maior que o anterior emitido por esta instância.
func (s *Service) proximoIm() int64 {
	for {
		ant := s.ultimoIm.Load()
		n := max(s.Now().UnixMilli(), ant+1)
		if s.ultimoIm.CompareAndSwap(ant, n) {
			return n
		}
	}
}

func (s *Service) assinarDesafio(tipo string, tenant, uid, loja uuid.UUID, ttl time.Duration, senhaHash, cid, ch string) (string, error) {
	now := s.Now()
	c := desafioClaims{Tipo: tipo, Tenant: tenant.String(), Im: s.proximoIm(), Cid: cid, Ch: ch,
		RegisteredClaims: jwt.RegisteredClaims{Subject: uid.String(), Audience: jwt.ClaimStrings{"nitrous-2fa"}, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl))}}
	if senhaHash != "" {
		c.Sf = impressaoSenha(s.assin.desafio.Chave(), senhaHash)
	}
	if loja != uuid.Nil {
		c.Loja = loja.String()
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.assin.desafio.Chave())
}

// lerDesafio confere assinatura, validade e finalidade (tipos: codigo, configurar, oauth).
func (s *Service) lerDesafio(token string, tipos ...string) (*desafioInfo, error) {
	invalido := apperr.Unauthorized(apperr.MsgVerificacaoExpirada)
	var c desafioClaims
	opc := []jwt.ParserOption{jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(s.Now), jwt.WithAudience("nitrous-2fa")}
	_, e := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return s.assin.desafio.Chave(), nil }, opc...)
	if ant := s.assin.desafio.Antiga(); e != nil && errors.Is(e, jwt.ErrTokenSignatureInvalid) && ant != nil {
		c = desafioClaims{} // desafio emitido antes da SEG-18 (chave sem subchave), ainda na janela
		_, e = jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return ant, nil }, opc...)
	}
	if e != nil {
		return nil, invalido
	}
	uid, e1 := uuid.Parse(c.Subject)
	tenant, e2 := uuid.Parse(c.Tenant)
	if !slices.Contains(tipos, c.Tipo) || e1 != nil || e2 != nil {
		return nil, invalido
	}
	loja, ok := idDoToken(c.Loja) // vazio vale loja zero (desafio sem loja); texto que não é id é desafio inválido (ROB-74)
	if !ok {
		return nil, invalido
	}
	return &desafioInfo{tenant: tenant, uid: uid, loja: loja, tipo: c.Tipo, sf: c.Sf, cid: c.Cid, ch: c.Ch, im: c.Im}, nil
}

// desafioVivo confere o que a assinatura não mostra: a senha não mudou desde a emissão, nenhuma sessão da pessoa foi revogada
// depois dela (troca de senha, redefinição, «sair de todos os aparelhos») e o desafio ainda não foi usado.
func (s *Service) desafioVivo(ctx context.Context, tx pgx.Tx, d *desafioInfo) error {
	var senhaHash string
	var ultimo int64
	var revogada bool
	err := tx.QueryRow(ctx, `SELECT u.senha_hash, coalesce((SELECT ultimo_desafio_ms FROM usuario_2fa_estado WHERE user_id = u.id), 0),
		EXISTS (SELECT 1 FROM refresh_tokens WHERE user_id = u.id AND revoked_at >= $3 AND rotated_at IS NULL)
		FROM users u WHERE u.id = $1 AND u.tenant_id = $2`, d.uid, d.tenant, time.UnixMilli(d.im)).Scan(&senhaHash, &ultimo, &revogada)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.Unauthorized(apperr.MsgVerificacaoExpirada)
	}
	if err != nil {
		return err
	}
	if d.sf == "" || !s.assin.desafio.Confere(func(k []byte) []byte { return []byte(impressaoSenha(k, senhaHash)) }, []byte(d.sf)) || revogada || (d.tipo != tipoProvaOAuth && d.im <= ultimo) {
		return apperr.Unauthorized(apperr.MsgVerificacaoExpirada)
	}
	return nil
}

// consumirMarca grava o instante do desafio (ou da prova) usado; falha se um igual ou mais novo já foi usado (uso único).
func consumirMarca(ctx context.Context, tx pgx.Tx, tenant, uid uuid.UUID, coluna string, im int64) error {
	// coluna vem só das duas constantes abaixo.
	// x:ok sql: coluna vem só das constantes colunaProva e colunaDesafio (os dois chamadores); valores em $1 a $3
	tag, err := tx.Exec(ctx, `INSERT INTO usuario_2fa_estado (tenant_id, user_id, `+coluna+`) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET `+coluna+` = EXCLUDED.`+coluna+` WHERE usuario_2fa_estado.`+coluna+` < EXCLUDED.`+coluna, tenant, uid, im)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperr.Unauthorized(apperr.MsgVerificacaoExpirada)
	}
	return nil
}

const (
	colunaDesafio = "ultimo_desafio_ms"
	colunaProva   = "ultima_prova_ms"
)

// novaPendencia monta o que o login devolve no lugar da sessão.
func (s *Service) novaPendencia(tipo, grupo string, u usuarioSessao, loja uuid.UUID) (*VerificacaoPendente, error) {
	d, err := s.assinarDesafio(tipo, u.tenantID, u.id, loja, desafioTTL, u.senhaHash, "", "")
	if err != nil {
		return nil, err
	}
	return &VerificacaoPendente{Tipo: tipo, Desafio: d, ExpiraEm: int(desafioTTL.Seconds()), Email: u.email, Grupo: grupo}, nil
}

// ---------- Banco ----------

// rodar abre a transação certa: com a empresa (nitrous_app, RLS) ou sem ela (nitrous_sys, na entrada).
type rodar func(context.Context, func(pgx.Tx) error) error

func contextoSegredo(tenant, uid uuid.UUID) string {
	return "2fa:" + tenant.String() + ":" + uid.String()
}

// verificacaoExigida diz o que a entrada pede depois da senha: "codigo" (ligada), "configurar" (o grupo exige e ainda não ligou) ou "".
// O código enviado (WhatsApp ou e-mail) sozinho vale como segundo fator só quando o grupo não exige o aplicativo: com o aplicativo exigido e sem ele ligado, pede-se
// configurar o aplicativo, mesmo que a pessoa já receba códigos enviados.
func (s *Service) verificacaoExigida(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (tipo, grupo string, err error) {
	var app, porWhatsApp, exige bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = u.id AND ativada_em IS NOT NULL),
		EXISTS (SELECT 1 FROM usuario_celular WHERE user_id = u.id AND codigo_2fa_em IS NOT NULL), g.exige_2fa, g.nome
		FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, uid).Scan(&app, &porWhatsApp, &exige, &grupo); err != nil {
		return "", "", err
	}
	switch {
	case app:
		return tipoDesafioCodigo, grupo, nil
	case exige:
		return tipoDesafioConfigurar, grupo, nil
	case porWhatsApp:
		return tipoDesafioCodigo, grupo, nil
	}
	return "", grupo, nil
}

// metodosEntrada diz com o que a pessoa pode provar o segundo fator na entrada e para onde vai o código enviado (mascarado).
func (s *Service) metodosEntrada(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (metodos []string, canal, destino string, err error) {
	l, err := carregarCelular(ctx, tx, uid)
	if err != nil {
		return nil, "", "", err
	}
	if l.appLigado {
		metodos = append(metodos, "app")
	}
	if l.codigo2fa != nil && !l.appLigado && !l.appExige && prontoParaCodigo(l) == nil && s.CodigosDisponivel() {
		metodos = append(metodos, "enviado")
		canal, destino = s.destinoDaEntrada(l)
	}
	return metodos, canal, destino, nil
}

// segredoDe lê e decifra o segredo; ativando=true lê o ainda não ativado, false só o ativado.
func (s *Service) segredoDe(ctx context.Context, tx pgx.Tx, tenant, uid uuid.UUID, ativando bool) (seg string, ultimoPasso int64, err error) {
	var cifrado []byte
	err = tx.QueryRow(ctx, `SELECT segredo, ultimo_passo FROM usuario_2fa WHERE user_id = $1 AND tenant_id = $2 AND (ativada_em IS NULL) = $3 FOR UPDATE`,
		uid, tenant, ativando).Scan(&cifrado, &ultimoPasso)
	if err != nil {
		return "", 0, err
	}
	if s.cofre == nil {
		return "", 0, segredo.ErrNaoConfigurado
	}
	if len(cifrado) < 2 || cifrado[0] != idChave {
		return "", 0, errors.New("segredo de duas etapas com chave desconhecida")
	}
	b, err := s.cofre.Decifrar(cifrado[1:], contextoSegredo(tenant, uid))
	if err != nil {
		return "", 0, err
	}
	return string(b), ultimoPasso, nil
}

// gravarSegredo sorteia um segredo novo e o guarda como configuração pendente (troca a pendente que houver).
func (s *Service) gravarSegredo(ctx context.Context, tx pgx.Tx, tenant, uid uuid.UUID) (string, error) {
	seg, err := totp.NovoSegredo()
	if err != nil {
		return "", err
	}
	cifrado, err := s.cofre.Cifrar([]byte(seg), contextoSegredo(tenant, uid))
	if err != nil {
		return "", err
	}
	cifrado = append([]byte{idChave}, cifrado...)
	tag, err := tx.Exec(ctx, `INSERT INTO usuario_2fa (tenant_id, user_id, segredo) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET segredo = EXCLUDED.segredo, criada_em = now(), ultimo_passo = 0 WHERE usuario_2fa.ativada_em IS NULL`, tenant, uid, cifrado)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", apperr.Conflict("A verificação em duas etapas já está ativada.")
	}
	return seg, nil
}

// configDe monta o que o aplicativo autenticador precisa.
func configDe(seg, email string) DuasEtapasConfig {
	return DuasEtapasConfig{Segredo: seg, SegredoFormatado: totp.Formatar(seg), URI: totp.URI(emissorTOTP, email, seg), Conta: emissorTOTP + " · " + email}
}

// confirmaTOTP confere o código no segredo e, se vale, anota o passo (um código vale uma vez só).
func (s *Service) confirmaTOTP(ctx context.Context, tx pgx.Tx, tenant, uid uuid.UUID, codigo string, ativando bool) (bool, error) {
	seg, ultimo, err := s.segredoDe(ctx, tx, tenant, uid, ativando)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	passo, ok := totp.Conferir(seg, codigo, s.Now())
	if !ok || passo <= ultimo {
		return false, nil
	}
	_, err = tx.Exec(ctx, `UPDATE usuario_2fa SET ultimo_passo = $3 WHERE user_id = $1 AND tenant_id = $2`, uid, tenant, passo)
	return err == nil, err
}

// normalizaRecuperacao aceita XXXX-XXXX com ou sem hífen e espaços, em maiúsculas ou minúsculas.
func normalizaRecuperacao(c string) (string, bool) {
	c = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(c))
	if len(c) != 8 {
		return "", false
	}
	c = c[:4] + "-" + c[4:]
	return c, reCodigoRecuperacao.MatchString(c)
}

type codigoSalvo struct {
	id   uuid.UUID
	hash string
}

// usaRecuperacao procura o código entre os que sobraram e o gasta (uma vez só, mesmo com duas tentativas ao mesmo tempo).
// O Argon2id roda fora da transação.
func (s *Service) usaRecuperacao(ctx context.Context, run rodar, tenant, uid uuid.UUID, codigo string) (restantes int, ok bool, err error) {
	norm, valido := normalizaRecuperacao(codigo)
	if !valido {
		return 0, false, nil
	}
	var salvos []codigoSalvo
	if err = run(ctx, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `SELECT id, hash FROM usuario_2fa_codigos WHERE user_id = $1 AND tenant_id = $2 AND usado_em IS NULL ORDER BY created_at, id`, uid, tenant)
		if e != nil {
			return e
		}
		salvos, e = pgx.CollectRows(rows, func(r pgx.CollectableRow) (c codigoSalvo, e error) { e = r.Scan(&c.id, &c.hash); return })
		return e
	}); err != nil {
		return 0, false, err
	}
	var achado *codigoSalvo
	for i := range salvos { // confere todos, sem parar no primeiro: o tempo não revela a posição
		certo, e := ConfereSenha(ctx, salvos[i].hash, norm)
		if e != nil {
			return 0, false, e
		}
		if certo && achado == nil {
			achado = &salvos[i]
		}
	}
	if achado == nil {
		return 0, false, nil
	}
	err = run(ctx, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE usuario_2fa_codigos SET usado_em = now() WHERE id = $1 AND tenant_id = $2 AND usado_em IS NULL`, achado.id, tenant)
		if e != nil {
			return e
		}
		ok = tag.RowsAffected() == 1
		if ok {
			return tx.QueryRow(ctx, `SELECT count(*)::int FROM usuario_2fa_codigos WHERE user_id = $1 AND tenant_id = $2 AND usado_em IS NULL`, uid, tenant).Scan(&restantes)
		}
		return nil
	})
	return restantes, ok, err
}

// resultadoCodigo diz como o código valeu.
type resultadoCodigo struct {
	Recuperacao bool
	Restantes   int // códigos de recuperação que sobraram, quando foi um deles
}

func (s *Service) conferirCodigo(ctx context.Context, run rodar, tenant, uid uuid.UUID, codigo string, entrada bool) (resultadoCodigo, error) {
	if s.cofre == nil {
		return resultadoCodigo{}, segredo.ErrNaoConfigurado
	}
	limpo := strings.NewReplacer(" ", "", "-", "").Replace(codigo)
	var res resultadoCodigo
	err := s.tentativa(ctx, run, tenant, uid, entrada, func() (bool, error) {
		if br.DigitosExatos(limpo, totp.Digitos) {
			var ok bool
			err := run(ctx, func(tx pgx.Tx) error {
				var e error
				ok, e = s.confirmaTOTP(ctx, tx, tenant, uid, limpo, false)
				return e
			})
			return ok, err
		}
		var ok bool
		var err error
		res.Restantes, ok, err = s.usaRecuperacao(ctx, run, tenant, uid, codigo)
		res.Recuperacao = ok
		return ok, err
	})
	return res, err
}

// Bloqueio por código errado, gravado no banco (sobrevive a deploy e vale para qualquer instância). Os erros dentro da «janela
// curta» (desde o último acerto, no máximo 24 h) escalam: 5 → 15 min, 10 → 1 h; 20 erros em 24 h travam até redefinir a senha
// («Esqueci a senha») ou uma redefinição por quem administra os grupos. Um acerto zera só a janela curta, nunca a contagem de 24 h.
const (
	falhasBloqueio15m = 5
	falhasBloqueio1h  = 10
	falhasTravar24h   = 20
)

const msgDoisTravada = "A verificação em duas etapas está bloqueada por excesso de tentativas. Use «Esqueci a senha» ou solicite ao administrador da empresa a redefinição da sua verificação."

func (s *Service) tentativa(ctx context.Context, run rodar, tenant, uid uuid.UUID, entrada bool, fn func() (bool, error)) error {
	if err := s.checarBloqueio(ctx, run, tenant, uid); err != nil {
		return err
	}
	chave := "2fa:" + uid.String()
	if espera, ok := s.doisFalha.Permitir(chave); !ok {
		return apperr.TooManyRequests("Muitas tentativas com código errado. Aguarde alguns minutos e tente novamente.", espera)
	}
	ok, err := fn()
	if err != nil {
		return err
	}
	if !ok {
		return s.registrarFalha(ctx, run, tenant, uid, chave, entrada)
	}
	s.doisFalha.Zerar(chave)
	return run(ctx, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `UPDATE usuario_2fa_falhas SET curta = false WHERE user_id = $1 AND curta`, uid); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `UPDATE usuario_2fa_estado SET bloqueado_ate = NULL WHERE user_id = $1 AND NOT travado`, uid)
		return e
	})
}

func (s *Service) checarBloqueio(ctx context.Context, run rodar, tenant, uid uuid.UUID) error {
	var travado bool
	var ate *time.Time
	err := run(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT travado, bloqueado_ate FROM usuario_2fa_estado WHERE user_id = $1 AND tenant_id = $2`, uid, tenant).Scan(&travado, &ate)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		return e
	})
	if err != nil {
		return err
	}
	if travado {
		return apperr.Forbidden(msgDoisTravada)
	}
	if agora := s.Now(); ate != nil && ate.After(agora) {
		return apperr.TooManyRequests(fmt.Sprintf("Muitas tentativas com código errado. Tente novamente em %s.", texto.Plural(int(ate.Sub(agora).Minutes())+1, "minuto", "minutos")), ate.Sub(agora))
	}
	return nil
}

func (s *Service) registrarFalha(ctx context.Context, run rodar, tenant, uid uuid.UUID, chave string, entrada bool) error {
	agora := s.Now()
	var travou, jaBloqueado, travadoAntes bool
	var ate time.Time
	var email, nome, evento string
	err := run(ctx, func(tx pgx.Tx) error {
		// Trava a linha de estado da pessoa antes de tudo: erros simultâneos se enfileiram aqui, então cada limiar (e a auditoria e
		// o e-mail dele) dispara uma vez só, e quem chega depois do bloqueio o encontra já aplicado.
		if _, e := tx.Exec(ctx, `INSERT INTO usuario_2fa_estado (tenant_id, user_id) VALUES ($1, $2) ON CONFLICT (user_id) DO NOTHING`, tenant, uid); e != nil {
			return e
		}
		var bloqueadoAte *time.Time
		if e := tx.QueryRow(ctx, `SELECT travado, bloqueado_ate FROM usuario_2fa_estado WHERE user_id = $1 AND tenant_id = $2 FOR UPDATE`, uid, tenant).Scan(&travadoAntes, &bloqueadoAte); e != nil {
			return e
		}
		if travadoAntes {
			jaBloqueado = true
			return nil
		}
		if bloqueadoAte != nil && bloqueadoAte.After(agora) {
			jaBloqueado, ate = true, *bloqueadoAte
			return nil
		}
		if _, e := tx.Exec(ctx, `INSERT INTO usuario_2fa_falhas (id, tenant_id, user_id, em) VALUES ($1, $2, $3, $4)`, uuid.Must(uuid.NewV7()), tenant, uid, agora); e != nil {
			return e
		}
		var curta, dia int
		if e := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM usuario_2fa_falhas WHERE user_id = $1 AND curta AND em > $2::timestamptz - interval '24 hours')::int,
			(SELECT count(*) FROM usuario_2fa_falhas WHERE user_id = $1 AND em > $2::timestamptz - interval '24 hours')::int`, uid, agora).Scan(&curta, &dia); e != nil {
			return e
		}
		switch {
		case dia >= falhasTravar24h:
			travou, evento = true, "duas_etapas_travada"
		case curta >= falhasBloqueio1h:
			ate = agora.Add(time.Hour)
			if curta == falhasBloqueio1h {
				evento = "duas_etapas_bloqueada"
			}
		case curta >= falhasBloqueio15m:
			ate = agora.Add(15 * time.Minute)
			if curta == falhasBloqueio15m {
				evento = "duas_etapas_bloqueada"
			}
		}
		if travou || !ate.IsZero() {
			if _, e := tx.Exec(ctx, `UPDATE usuario_2fa_estado SET bloqueado_ate = $3, travado = $4 WHERE user_id = $1 AND tenant_id = $2`, uid, tenant, num.TempoOuNil(ate), travou); e != nil {
				return e
			}
		}
		if evento == "" {
			return nil
		}
		if e := tx.QueryRow(ctx, `SELECT email, nome FROM users WHERE id = $1`, uid).Scan(&email, &nome); e != nil {
			return e
		}
		return audit.LogSys(ctx, tx, atorSessao(tenant, uid, uuid.Nil, nome), "usuario", uid, evento)
	})
	if err != nil {
		return err
	}
	if evento != "" {
		if s.Sensor != nil {
			s.Sensor.LoginBloqueado(ctx, email)
		}
		s.avisarBloqueio(ctx, email, nome, travou, entrada)
	}
	switch {
	case travou || travadoAntes:
		return apperr.Forbidden(msgDoisTravada)
	case jaBloqueado || !ate.IsZero():
		return apperr.TooManyRequests("Código incorreto. Muitas tentativas: aguarde alguns minutos e tente novamente.", max(ate.Sub(agora), time.Minute))
	}
	return s.codigoErrado(chave)
}

func (s *Service) avisarBloqueio(ctx context.Context, email, nome string, travada, entrada bool) {
	if s.senhaEsqueci == nil || s.senhaEsqueci.mail == nil || !s.senhaEsqueci.mail.Ativo() || email == "" {
		return
	}
	var corpo string
	if entrada {
		corpo = "Olá, " + nome + ".\n\nA senha da sua conta do Nitrous ERP foi digitada corretamente, mas o código da verificação em duas etapas foi informado incorretamente várias vezes."
	} else {
		corpo = "Olá, " + nome + ".\n\nCom a sua conta do Nitrous ERP aberta, o código da verificação em duas etapas foi informado incorretamente várias vezes (ao desativar a verificação, gerar novos códigos ou conectar um aplicativo)."
	}
	corpo += " Por segurança, bloqueamos novas tentativas"
	if travada {
		corpo += " até a sua verificação ser redefinida: use «Esqueci a senha» na tela de entrada ou solicite ao administrador da empresa a redefinição da verificação"
	} else {
		corpo += " por um tempo"
	}
	corpo += ".\n\nSe foi você, aguarde e tente novamente com o código atual do aplicativo (ou um código de recuperação). Se não foi você, altere a sua senha imediatamente"
	if !entrada {
		corpo += " e encerre as sessões nos aparelhos que você não reconhece"
	}
	corpo += ".\n"
	if err := s.senhaEsqueci.mail.Enviar(ctx, mail.Msg{Para: email, Assunto: "Tentativas de código errado na sua conta do Nitrous ERP", Corpo: corpo}); err != nil && !errors.Is(err, mail.ErrEnderecoSuprimido) {
		slog.ErrorContext(ctx, "2fa: falha ao avisar o bloqueio", "err", err)
	}
}

// liberarDuasEtapas tira o bloqueio da pessoa. A redefinição da verificação por quem administra apaga também os erros; a da senha
// os mantém (só fora da janela curta).
func liberarDuasEtapas(ctx context.Context, tx pgx.Tx, uid uuid.UUID, apagarFalhas bool) error {
	if apagarFalhas {
		if _, err := tx.Exec(ctx, `DELETE FROM usuario_2fa_falhas WHERE user_id = $1`, uid); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, `UPDATE usuario_2fa_falhas SET curta = false WHERE user_id = $1 AND curta`, uid); err != nil {
		// recuperar a senha tira o bloqueio, mas os erros ficam: o teto de 24 h continua valendo contra quem tem a senha
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE usuario_2fa_estado SET travado = false, bloqueado_ate = NULL WHERE user_id = $1`, uid)
	return err
}

func (s *Service) codigoErrado(chave string) error {
	n := s.doisFalha.Restam(chave)
	msg := "Código incorreto. Aguarde alguns minutos para tentar novamente."
	switch {
	case n == 1:
		msg = "Código incorreto. Resta 1 tentativa."
	case n > 1:
		msg = fmt.Sprintf("Código incorreto. Restam %d tentativas.", n)
	}
	return apperr.Invalid(map[string]string{"codigo": msg})
}

// gerarCodigos sorteia os códigos de recuperação e os hashes (fora de qualquer transação: o Argon2id espera vaga).
func gerarCodigos(ctx context.Context) (claros, hashes []string, err error) {
	const alfabeto = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // 32 símbolos, sem 0/O/1/I
	for range qtdCodigosRecuperacao {
		b := token.Codigo(8, alfabeto)
		c := b[:4] + "-" + b[4:]
		h, e := HashSenha(ctx, c)
		if e != nil {
			return nil, nil, e
		}
		claros, hashes = append(claros, c), append(hashes, h)
	}
	return claros, hashes, nil
}

// trocarCodigos apaga os códigos de recuperação da pessoa e grava os novos.
func trocarCodigos(ctx context.Context, tx pgx.Tx, tenant, uid uuid.UUID, hashes []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM usuario_2fa_codigos WHERE user_id = $1 AND tenant_id = $2`, uid, tenant); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.Exec(ctx, `INSERT INTO usuario_2fa_codigos (id, tenant_id, user_id, hash) VALUES ($1, $2, $3, $4)`, uuid.Must(uuid.NewV7()), tenant, uid, h); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) ativarSegredo(ctx context.Context, run rodar, tenant, uid uuid.UUID, codigo string, entrada bool, auditar func(context.Context, pgx.Tx) error) ([]string, error) {
	if s.cofre == nil {
		return nil, segredo.ErrNaoConfigurado
	}
	// 1) confere o código (conta como tentativa); só depois de certo vale o trabalho de sortear e hashear os códigos de recuperação
	err := s.tentativa(ctx, run, tenant, uid, entrada, func() (bool, error) {
		var ok bool
		err := run(ctx, func(tx pgx.Tx) error {
			var e error
			ok, e = s.confirmaTOTP(ctx, tx, tenant, uid, strings.NewReplacer(" ", "", "-", "").Replace(codigo), true)
			return e
		})
		return ok, err
	})
	if err != nil {
		return nil, err
	}
	claros, hashes, err := gerarCodigos(ctx)
	if err != nil {
		return nil, err
	}
	// 2) liga e grava os códigos numa transação só
	err = run(ctx, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE usuario_2fa SET ativada_em = now() WHERE user_id = $1 AND tenant_id = $2 AND ativada_em IS NULL`, uid, tenant)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return apperr.Conflict("A verificação em duas etapas já está ativada.")
		}
		if e = trocarCodigos(ctx, tx, tenant, uid, hashes); e != nil {
			return e
		}
		return auditar(ctx, tx)
	})
	if err != nil {
		return nil, err
	}
	return claros, nil
}

// entidadeAuditoria aparece em "Eventos" da ficha do funcionário, quando há ficha; sem ela, fica como evento do usuário.
func entidadeAuditoria(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (string, uuid.UUID, error) {
	fid, ok, err := db.FuncionarioDoUsuario(ctx, tx, uid)
	if err != nil {
		return "", uuid.Nil, err
	}
	if ok {
		return "funcionario", fid, nil
	}
	return "usuario", uid, nil
}

// auditarDe grava o evento na empresa de quem está logado (a transação com RLS).
func auditarDe(ctx context.Context, tx pgx.Tx, uid uuid.UUID, acao string) error {
	ent, id, err := entidadeAuditoria(ctx, tx, uid)
	if err != nil {
		return err
	}
	return audit.Log(ctx, tx, ent, id, acao, nil)
}

// ---------- Serviço da conta (com sessão) ----------

func (s *Service) souUsuario(ctx context.Context) (authctx.Principal, error) {
	p, err := perms.PrincipalUsuario(ctx)
	if err != nil {
		return p, err
	}
	if p.Tipo != "usuario" {
		return p, apperr.Forbidden("Chave de API e acesso de agentes não usam a verificação em duas etapas. Entre pelo navegador.")
	}
	return p, nil
}

// DuasEtapasEstado devolve o estado da verificação de quem está logado.
func (s *Service) DuasEtapasEstado(ctx context.Context) (DuasEtapasEstado, error) {
	var st DuasEtapasEstado
	p, err := s.souUsuario(ctx)
	if err != nil {
		return st, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT g.exige_2fa, g.nome, EXISTS (SELECT 1 FROM unnest(g.permissoes) x WHERE x = '*' OR x LIKE 'config.%' OR x LIKE '%contador%')
			FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, p.UserID).Scan(&st.ExigidaPeloGrupo, &st.Grupo, &st.GrupoPrivilegiado); err != nil {
			return err
		}
		var codigoEm, verEm *time.Time
		if err := tx.QueryRow(ctx, `SELECT c.codigo_2fa_em, c.verificado_em, CASE WHEN c.verificado_em IS NOT NULL THEN c.canal ELSE 'email' END FROM users u LEFT JOIN usuario_celular c ON c.user_id = u.id WHERE u.id = $1`, p.UserID).Scan(&codigoEm, &verEm, &st.Canal); err != nil {
			return err
		}
		st.CodigoAtivo, st.CelularVerificado = codigoEm != nil, verEm != nil
		err := tx.QueryRow(ctx, `SELECT ativada_em FROM usuario_2fa WHERE user_id = $1 AND ativada_em IS NOT NULL`, p.UserID).Scan(&st.AtivadaEm)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		st.Ativada = true
		return tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE usado_em IS NULL)::int, count(*)::int FROM usuario_2fa_codigos WHERE user_id = $1`, p.UserID).Scan(&st.CodigosRestantes, &st.CodigosTotal)
	})
	return st, err
}

// IniciarDuasEtapas sorteia o segredo e o devolve para o QR code. Nada vale para entrar até o primeiro código ser confirmado.
func (s *Service) IniciarDuasEtapas(ctx context.Context) (DuasEtapasConfig, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return DuasEtapasConfig{}, err
	}
	if s.cofre == nil {
		return DuasEtapasConfig{}, segredo.ErrNaoConfigurado
	}
	var cfg DuasEtapasConfig
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var email string
		if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, p.UserID).Scan(&email); err != nil {
			return err
		}
		seg, err := s.gravarSegredo(ctx, tx, p.TenantID, p.UserID)
		cfg = configDe(seg, email)
		return err
	})
	return cfg, err
}

// AtivarDuasEtapas confirma o primeiro código, liga a verificação e devolve os códigos de recuperação (só desta vez).
func (s *Service) AtivarDuasEtapas(ctx context.Context, codigo string) (DuasEtapasCodigosOut, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return DuasEtapasCodigosOut{}, err
	}
	claros, err := s.ativarSegredo(ctx, s.db.Tx, p.TenantID, p.UserID, codigo, false, func(ctx context.Context, tx pgx.Tx) error {
		return auditarDe(ctx, tx, p.UserID, "duas_etapas_ligada")
	})
	return DuasEtapasCodigosOut{Codigos: claros}, err
}

// NovosCodigosRecuperacao troca os códigos de recuperação (os antigos deixam de valer); pede um código para confirmar.
func (s *Service) NovosCodigosRecuperacao(ctx context.Context, codigo string) (DuasEtapasCodigosOut, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return DuasEtapasCodigosOut{}, err
	}
	if err := s.exigeLigada(ctx, p.UserID); err != nil {
		return DuasEtapasCodigosOut{}, err
	}
	if _, err := s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, codigo, false); err != nil {
		return DuasEtapasCodigosOut{}, err
	}
	claros, hashes, err := gerarCodigos(ctx)
	if err != nil {
		return DuasEtapasCodigosOut{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := trocarCodigos(ctx, tx, p.TenantID, p.UserID, hashes); err != nil {
			return err
		}
		return auditarDe(ctx, tx, p.UserID, "duas_etapas_codigos_novos")
	})
	return DuasEtapasCodigosOut{Codigos: claros}, err
}

func (s *Service) exigeLigada(ctx context.Context, uid uuid.UUID) error {
	var ligada bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = $1 AND ativada_em IS NOT NULL)`, uid).Scan(&ligada)
	}); err != nil {
		return err
	}
	if !ligada {
		return apperr.Conflict("A verificação em duas etapas não está ativada.")
	}
	return nil
}

// DesligarDuasEtapas desliga a verificação depois de um código. Grupo que exige não deixa.
func (s *Service) DesligarDuasEtapas(ctx context.Context, codigo string) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	var exige bool
	var grupo string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT g.exige_2fa, g.nome FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, p.UserID).Scan(&exige, &grupo)
	}); err != nil {
		return err
	}
	if exige {
		return apperr.Conflict(fmt.Sprintf("O seu grupo %s exige a verificação em duas etapas. Para desativar, fale com o administrador da empresa.", grupo))
	}
	if err := s.exigeLigada(ctx, p.UserID); err != nil {
		return err
	}
	if _, err := s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, codigo, false); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := apagarDuasEtapas(ctx, tx, p.TenantID, p.UserID); err != nil {
			return err
		}
		if err := auditarDe(ctx, tx, p.UserID, "duas_etapas_desligada"); err != nil {
			return err
		}
		return alertarDuasEtapas(ctx, tx, seguranca.DuasEtapasDesligada, p.UserID, p.Nome, "")
	})
}

func apagarDuasEtapas(ctx context.Context, tx pgx.Tx, tenant, uid uuid.UUID) error {
	if _, err := tx.Exec(ctx, `DELETE FROM usuario_2fa_codigos WHERE user_id = $1 AND tenant_id = $2`, uid, tenant); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM usuario_2fa WHERE user_id = $1 AND tenant_id = $2`, uid, tenant)
	return err
}

func (s *Service) ProvaOAuth(ctx context.Context, in DuasEtapasProvaInput) (DuasEtapasProva, error) {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return DuasEtapasProva{}, err
	}
	if in.Metodo == "enviado" {
		if err := s.conferirCodigoDaConta(ctx, p.TenantID, p.UserID, in.Codigo); err != nil {
			return DuasEtapasProva{}, err
		}
	} else {
		if err := s.exigeLigada(ctx, p.UserID); err != nil {
			return DuasEtapasProva{}, err
		}
		if _, err := s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, in.Codigo, false); err != nil {
			return DuasEtapasProva{}, err
		}
	}
	// amarrada ao aplicativo e ao desafio PKCE do pedido: a prova de um pedido não serve a outro
	var senhaHash string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT senha_hash FROM users WHERE id = $1`, p.UserID).Scan(&senhaHash)
	}); err != nil {
		return DuasEtapasProva{}, err
	}
	t, err := s.assinarDesafio(tipoProvaOAuth, p.TenantID, p.UserID, uuid.Nil, provaOAuthTTL, senhaHash, in.ClientID, in.CodeChallenge)
	return DuasEtapasProva{Prova: t, ExpiraEm: int(provaOAuthTTL.Seconds())}, err
}

func (s *Service) conferirProvaOAuth(ctx context.Context, tx pgx.Tx, uid uuid.UUID, prova, clientID, challenge string) error {
	tipo, _, err := s.verificacaoExigida(ctx, tx, uid)
	if err != nil || tipo == "" {
		return err
	}
	negado := apperr.ForbiddenCode("duas-etapas-necessaria", msgDoisCodigoNecessario)
	if tipo == tipoDesafioConfigurar {
		return apperr.ForbiddenCode("duas-etapas-necessaria", "O seu grupo exige a verificação em duas etapas. Ative a verificação no menu da sua conta e conecte o aplicativo novamente.")
	}
	d, e := s.lerDesafio(prova, tipoProvaOAuth)
	if e != nil || d.uid != uid || d.cid != clientID || d.ch != challenge {
		return negado
	}
	if s.desafioVivo(ctx, tx, d) != nil { // senha trocada ou sessão revogada depois da prova
		return negado
	}
	// uso único: a prova gasta no consentimento não serve a outro (a transação do consentimento desfaz se algo falhar depois)
	if consumirMarca(ctx, tx, d.tenant, uid, colunaProva, d.im) != nil {
		return negado
	}
	return nil
}

// RedefinirDuasEtapas desliga a verificação de outra pessoa (perdeu o celular e os códigos): só quem administra os grupos de
// acesso e tem, no mínimo, as permissões dela. A pessoa sai de todos os aparelhos e liga de novo no próximo acesso.
func (s *Service) RedefinirDuasEtapas(ctx context.Context, uid uuid.UUID) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return err
	}
	if uid == p.UserID {
		return apperr.Conflict("A sua própria verificação em duas etapas é desativada pelo menu da conta.")
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var tenant uuid.UUID
		// A entrada em andamento trava esta linha (concluirEntrada): esperar por ela faz RevogarSessoes, abaixo, enxergar a sessão que
		// ela abrir; a que começar depois espera esta transação e já não encontra a verificação (nem a passkey presa a ela).
		if err := tx.QueryRow(ctx, `SELECT tenant_id FROM users WHERE id = $1 FOR NO KEY UPDATE`, uid).Scan(&tenant); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Usuário")
			}
			return err
		}
		if err := ExigirPoderSobreUsuario(ctx, tx, uid); err != nil {
			return err
		}
		var tinha bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = $1) OR EXISTS (SELECT 1 FROM usuario_celular WHERE user_id = $1 AND codigo_2fa_em IS NOT NULL)`, uid).Scan(&tinha); err != nil {
			return err
		}
		if !tinha {
			return apperr.Conflict("Esta pessoa não tem a verificação em duas etapas ativada.")
		}
		if err := apagarDuasEtapas(ctx, tx, tenant, uid); err != nil {
			return err
		}
		// o código enviado também sai: o celular continua cadastrado, mas deixa de ser segundo fator
		if _, err := tx.Exec(ctx, `UPDATE usuario_celular SET codigo_2fa_em = NULL WHERE user_id = $1`, uid); err != nil {
			return err
		}
		if err := RevogarSessoes(ctx, tx, uid); err != nil {
			return err
		}
		if err := RevogarMembrosDaPessoa(ctx, tx, uid); err != nil {
			return err
		}
		// os aplicativos conectados pelo OAuth do MCP também saem (como na redefinição da senha)
		if _, err := tx.Exec(ctx, `UPDATE oauth_concessoes SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, uid); err != nil {
			return err
		}
		if err := liberarDuasEtapas(ctx, tx, uid, true); err != nil {
			return err
		}
		if err := auditarDe(ctx, tx, uid, "duas_etapas_redefinida"); err != nil {
			return err
		}
		return alertarDuasEtapas(ctx, tx, seguranca.DuasEtapasRedefinida, uid, "", p.Nome)
	})
}

// ---------- Entrada (sem sessão ainda) ----------

// VerificarEntrada confere o código (do aplicativo ou de recuperação) de quem acertou a senha e abre a sessão.
func (s *Service) VerificarEntrada(ctx context.Context, in DuasEtapasVerificarInput) (Tokens, error) {
	d, err := s.lerDesafio(in.Desafio, tipoDesafioCodigo)
	if err != nil {
		return Tokens{}, err
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return s.desafioVivo(ctx, tx, d) }); err != nil {
		return Tokens{}, err
	}
	// aparelho bloqueado: recusa antes de gastar o código (um código de recuperação usado numa recusa não volta) e deixa rastro
	if err := s.recusarAparelhoBloqueado(ctx, d); err != nil {
		return Tokens{}, err
	}
	var res resultadoCodigo
	if in.Metodo == "enviado" {
		err = s.verificarCodigoEntrada(ctx, d, in.Codigo)
	} else {
		res, err = s.conferirCodigo(ctx, s.db.SysTx, d.tenant, d.uid, in.Codigo, true)
	}
	if err != nil {
		return Tokens{}, err
	}
	tk, err := s.abrirSessaoVerificada(ctx, d, func(ctx context.Context, tx pgx.Tx, u usuarioSessao) error {
		if !res.Recuperacao {
			return nil
		}
		return audit.LogSys(ctx, tx, atorSessao(u.tenantID, u.id, d.loja, u.nome), "usuario", u.id, "duas_etapas_codigo_recuperacao_usado")
	})
	if err == nil && res.Recuperacao {
		n := res.Restantes
		tk.RecuperacaoRestantes = &n
	}
	return tk, err
}

// ConfigurarEntrada sorteia o segredo de quem entra por um grupo que exige a verificação e ainda não ligou.
func (s *Service) ConfigurarEntrada(ctx context.Context, desafio string) (DuasEtapasConfig, error) {
	d, err := s.lerDesafio(desafio, tipoDesafioConfigurar)
	if err != nil {
		return DuasEtapasConfig{}, err
	}
	if s.cofre == nil {
		return DuasEtapasConfig{}, segredo.ErrNaoConfigurado
	}
	var cfg DuasEtapasConfig
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := s.desafioVivo(ctx, tx, d); err != nil {
			return err
		}
		var email string
		if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE id = $1 AND tenant_id = $2`, d.uid, d.tenant).Scan(&email); err != nil {
			return apperr.Unauthorized(apperr.MsgVerificacaoExpirada)
		}
		tipo, _, err := s.verificacaoExigida(ctx, tx, d.uid)
		if err != nil {
			return err
		}
		if tipo != tipoDesafioConfigurar { // já ligou (ou o grupo deixou de exigir) desde a senha
			return apperr.Conflict("Entre novamente para continuar.")
		}
		seg, err := s.gravarSegredo(ctx, tx, d.tenant, d.uid)
		cfg = configDe(seg, email)
		return err
	})
	return cfg, err
}

// ConfirmarConfiguracaoEntrada liga a verificação na entrada: confere o primeiro código, guarda os códigos de recuperação e abre a sessão.
func (s *Service) ConfirmarConfiguracaoEntrada(ctx context.Context, in DuasEtapasVerificarInput) (Tokens, error) {
	d, err := s.lerDesafio(in.Desafio, tipoDesafioConfigurar)
	if err != nil {
		return Tokens{}, err
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return s.desafioVivo(ctx, tx, d) }); err != nil {
		return Tokens{}, err
	}
	var nome string
	claros, err := s.ativarSegredo(ctx, s.db.SysTx, d.tenant, d.uid, in.Codigo, true, func(ctx context.Context, tx pgx.Tx) error {
		//nome:ok roda em SysTx (sem tenant na sessão): o filtro tenant_id = $2 faz o papel da RLS
		if err := tx.QueryRow(ctx, `SELECT nome FROM users WHERE id = $1 AND tenant_id = $2`, d.uid, d.tenant).Scan(&nome); err != nil {
			return err
		}
		return audit.LogSys(ctx, tx, atorSessao(d.tenant, d.uid, d.loja, nome), "usuario", d.uid, "duas_etapas_ligada")
	})
	if err != nil {
		return Tokens{}, err
	}
	tk, err := s.abrirSessaoVerificada(ctx, d, nil)
	if err == nil {
		tk.CodigosRecuperacao = claros
	}
	return tk, err
}

// abrirSessaoVerificada abre a sessão de quem acabou de provar a senha e o código: relê o usuário (a desativação ou a troca de
// senha feita nesse meio-tempo vale), gasta o desafio (uso único) e segue como o fim do login.
func (s *Service) abrirSessaoVerificada(ctx context.Context, d *desafioInfo, antes func(context.Context, pgx.Tx, usuarioSessao) error) (Tokens, error) {
	return s.concluirEntrada(ctx, d.uid, d.loja, func(ctx context.Context, tx pgx.Tx, u usuarioSessao, err error) error {
		if err != nil || u.tenantID != d.tenant {
			return apperr.Unauthorized(apperr.MsgVerificacaoExpirada)
		}
		if err := s.desafioVivo(ctx, tx, d); err != nil {
			return err
		}
		return consumirMarca(ctx, tx, d.tenant, d.uid, colunaDesafio, d.im)
	}, antes)
}

// concluirEntrada é o fim comum de quem já provou quem é (senha e código, ou passkey): relê a pessoa travada, confere o acesso
// (ativa, horário, IP, empresa), a loja, o aparelho e as regras de sessão, e emite. conferir recebe o resultado da leitura e pode
// recusar; antes (opcional) roda na mesma transação, antes de emitir: se a emissão recusar, o que ele gravou some junto.
func (s *Service) concluirEntrada(ctx context.Context, uid, lojaPedida uuid.UUID,
	conferir func(context.Context, pgx.Tx, usuarioSessao, error) error, antes func(context.Context, pgx.Tx, usuarioSessao) error) (Tokens, error) {
	var u usuarioSessao
	var loja uuid.UUID
	var tk Tokens
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = s.carregar(ctx, tx, "u.id = $1 FOR UPDATE OF u", uid)
		if err := conferir(ctx, tx, u, err); err != nil {
			return err
		}
		if err := s.checarAcesso(ctx, u); err != nil {
			return err
		}
		if loja, err = s.lojaDaEntrada(ctx, tx, u.id, lojaPedida); err != nil {
			return err
		}
		if antes != nil {
			if err := antes(ctx, tx, u); err != nil {
				return err
			}
		}
		tk, err = s.emitirEntrada(ctx, tx, u, loja)
		return err
	})
	if err != nil {
		return Tokens{}, err
	}
	rec, rest := tk.RecuperacaoRestantes, tk.CodigosRecuperacao
	tk, err = s.posEntrada(ctx, u, loja, tk)
	tk.RecuperacaoRestantes, tk.CodigosRecuperacao = rec, rest
	return tk, err
}

// alertarDuasEtapas (S-09): a verificação em duas etapas de uma conta foi desligada pela própria pessoa ou zerada por um administrador.
func alertarDuasEtapas(ctx context.Context, tx pgx.Tx, tipo string, uid uuid.UUID, nome, quem string) error {
	if nome == "" {
		n, achou, err := db.NomeDe(ctx, tx, "users", uid)
		if err == nil && !achou {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		nome = n
	}
	texto := nome + " desativou a própria verificação em duas etapas."
	titulo := "Verificação em duas etapas desativada: " + nome
	if tipo == seguranca.DuasEtapasRedefinida {
		texto = quem + " redefiniu a verificação em duas etapas de " + nome + ". As sessões e os aplicativos conectados dela foram encerrados."
		titulo = "Verificação em duas etapas redefinida: " + nome
	}
	_, err := seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: tipo, Chave: "usuario:" + uid.String(), UserID: uid, Titulo: titulo, Texto: texto,
		IP: authctx.IP(ctx), Detalhe: map[string]any{"conta": nome}})
	return err
}

// ProvarAprovacao aceita somente o autenticador, sem códigos de recuperação.
func (s *Service) ProvarAprovacao(ctx context.Context, codigo string) error {
	p := authctx.Atual(ctx)
	if !br.DigitosExatos(codigo, totp.Digitos) {
		return apperr.InvalidMsg("Informe o código do aplicativo autenticador.")
	}
	_, err := s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, codigo, false)
	return err
}

// ProvarCodigoApp confere o código de 6 dígitos do aplicativo autenticador da pessoa logada (PERM-26: a emergência exige o app; o código de
// recuperação e o código por WhatsApp não valem). Sem a verificação ligada é 403 «duas-etapas-necessaria». O limite de tentativas é o de
// sempre (5 erros bloqueiam por 15 min).
func (s *Service) ProvarCodigoApp(ctx context.Context, codigo string) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	limpo := strings.NewReplacer(" ", "", "-", "").Replace(codigo)
	if !br.DigitosExatos(limpo, totp.Digitos) {
		return apperr.InvalidMsg("Informe o código de 6 dígitos do aplicativo autenticador.")
	}
	if err := s.exigeLigada(ctx, p.UserID); err != nil {
		return apperr.ForbiddenCode("duas-etapas-necessaria", "O acesso de emergência exige a verificação em duas etapas por aplicativo. Ative-a em Minha conta.")
	}
	_, err = s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, limpo, false)
	return err
}
