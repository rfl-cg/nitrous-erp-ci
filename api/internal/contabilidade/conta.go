package contabilidade

import (
	"context"
	"errors"
	"log/slog"
	"nitrous/api/internal/platform/token"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/tokens"
	"nitrous/api/internal/platform/totp"
)

const (
	// PrefixoToken distingue o token do contador dos tokens de usuário, chave de API e OAuth.
	PrefixoToken    = "nct_"
	contaTTL        = 8 * time.Hour
	empresaTTL      = 15 * time.Minute
	desafioTTL      = 5 * time.Minute
	conviteValeDias = 7
	emissor2FA      = "Nitrous ERP"
)

type ctdClaims struct {
	Tipo string `json:"typ"` // conta, empresa ou desafio
	Tid  string `json:"tid,omitempty"`
	SV   int    `json:"sv"` // versão da sessão da conta: «sair» a incrementa
	Nome string `json:"nome,omitempty"`
	jwt.RegisteredClaims
}

func (s *Service) assinar(c ctdClaims) (string, error) {
	c.Audience = jwt.ClaimStrings{tokens.Aud(tokens.Contador)} // chave e «aud» próprios do portal do contador (SEG-13)
	return s.chaves.Assinar(tokens.Contador, c)
}

func (s *Service) ler(token string) (ctdClaims, error) {
	var c ctdClaims
	_, err := s.chaves.Ler(strings.TrimPrefix(token, PrefixoToken), &c, tokens.Contador, s.Now)
	return c, err
}

func hashDe(s string) string { return token.HashHex(s) }

func sorteio(n int) string { return token.Hex(n) }

// ---------- Verificação de cada requisição ----------

// Verify valida o token do contador (conta ou empresa) e devolve o principal. O JWT identifica a sessão; o banco é a fonte do acesso
// AGORA: a conta precisa estar ativa, com a 2FA ligada e sem sessões revogadas, e o vínculo da empresa precisa estar conectado.
// Vínculo revogado = 403 na hora (as operações do portal marcam MetaAcessoRevogado403).
func (s *Service) Verify(ctx context.Context, token string) (authctx.Principal, error) {
	c, err := s.ler(token)
	if err != nil || (c.Tipo != "conta" && c.Tipo != "empresa") {
		return authctx.Principal{}, apperr.Unauthorized("Token inválido.")
	}
	cid, err := uuid.Parse(c.Subject)
	if err != nil {
		return authctx.Principal{}, apperr.Unauthorized("Token inválido.")
	}
	var ativo, dois bool
	var nome string
	var versao int
	if err := s.db.Sys.QueryRow(ctx, `SELECT ativo, totp_ativo, nome, sessao_versao FROM contador_contas WHERE id = $1`, cid).Scan(&ativo, &dois, &nome, &versao); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return authctx.Principal{}, apperr.Unauthorized(apperr.MsgSessaoExpirada)
		}
		return authctx.Principal{}, err
	}
	if !ativo || !dois || c.SV != versao {
		return authctx.Principal{}, apperr.Unauthorized(apperr.MsgSessaoExpirada)
	}
	p := authctx.Principal{Tipo: "contador", Canal: "portal", ContadorID: cid, Nome: nome}
	if c.Tipo == "conta" {
		return p, nil
	}
	tid, err := uuid.Parse(c.Tid)
	if err != nil {
		return authctx.Principal{}, apperr.Unauthorized("Token inválido.")
	}
	var vid uuid.UUID
	var escopos []string
	var lojas []uuid.UUID
	var empresa string
	err = s.db.Sys.QueryRow(ctx, `SELECT vinculo_id, escopos, lojas, empresa FROM contab_acesso($1, $2)`, cid, tid).Scan(&vid, &escopos, &lojas, &empresa)
	if errors.Is(err, pgx.ErrNoRows) {
		return authctx.Principal{}, apperr.Forbidden("O acesso a esta empresa foi encerrado pela empresa.")
	}
	if err != nil {
		return authctx.Principal{}, err
	}
	p.TenantID, p.Perms = tid, permissoesDe(escopos)
	p.TodasLojas, p.LojasPermitidas = len(lojas) == 0, lojas
	return p, nil
}

// ---------- Login e duas etapas ----------

type ContadorLoginInput struct {
	Email string `json:"email" format:"email"`
	Senha string `json:"senha" minLength:"1"`
}

// Desafio é o passo entre a senha e a sessão: a 2FA é obrigatória para o contador, sem exceção.
type ContadorDesafio struct {
	Estado          string `json:"estado" enum:"verificar,configurar" doc:"verificar: solicite o código do aplicativo; configurar: primeiro acesso, ative a verificação em duas etapas"`
	ContadorDesafio string `json:"desafio" doc:"Vale 5 minutos; vai nas rotas de 2FA"`
}

type ContadorSessao struct {
	AccessToken string   `json:"access_token" doc:"Token do contador (prefixo nct_), vale 8 horas; troque por um token de empresa em /contador/empresas/{id}/sessao"`
	ExpiresIn   int      `json:"expires_in"`
	Codigos     []string `json:"codigos_recuperacao,omitempty" doc:"Só na primeira ativação da 2FA: armazene-os, pois não serão exibidos novamente"`
	Nome        string   `json:"nome"`
}

type contaLinha struct {
	id                uuid.UUID
	email, hash, nome string
	ativo, doisAtivo  bool
	cifrado           []byte
	ultimoPasso       int64
	recuperacao       []string
	versao            int
}

const colunasConta = `id, email, senha_hash, nome, ativo, totp_ativo, totp_cifrado, totp_ultimo_passo, recuperacao_hashes, sessao_versao`

func lerConta(row pgx.Row) (c contaLinha, err error) {
	err = row.Scan(&c.id, &c.email, &c.hash, &c.nome, &c.ativo, &c.doisAtivo, &c.cifrado, &c.ultimoPasso, &c.recuperacao, &c.versao)
	return
}

func (s *Service) novoDesafio(c contaLinha) (ContadorDesafio, error) {
	estado := "verificar"
	if !c.doisAtivo {
		estado = "configurar"
	}
	t, err := s.assinar(ctdClaims{Tipo: "desafio", RegisteredClaims: jwt.RegisteredClaims{Subject: c.id.String(), IssuedAt: jwt.NewNumericDate(s.Now()),
		ExpiresAt: jwt.NewNumericDate(s.Now().Add(desafioTTL)), ID: sorteio(8)}})
	return ContadorDesafio{Estado: estado, ContadorDesafio: t}, err
}

// Login confere e-mail e senha. A senha certa ainda não abre sessão: devolve o desafio da 2FA.
func (s *Service) Login(ctx context.Context, in ContadorLoginInput) (ContadorDesafio, error) {
	ip := authctx.IP(ctx)
	if espera, ok := s.loginFalha.Permitir(in.Email, ip); !ok {
		return ContadorDesafio{}, apperr.TooManyRequests("Muitas tentativas de acesso com este e-mail. Aguarde alguns minutos e tente novamente.", espera)
	}
	c, err := lerConta(s.db.Sys.QueryRow(ctx, `SELECT `+colunasConta+` FROM contador_contas WHERE lower(email) = lower($1)`, strings.TrimSpace(in.Email)))
	existe := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ContadorDesafio{}, err
	}
	hash := c.hash
	if !existe {
		hash = iam.HashFalso() // o mesmo hash falso do login da empresa (SEG-26)
	}
	certa, err := iam.ConfereSenha(ctx, hash, in.Senha)
	if err != nil {
		return ContadorDesafio{}, err
	}
	if !existe || !certa {
		s.loginFalha.ErroDeSenha(in.Email) // só a senha errada conta para o teto do e-mail inteiro
	}
	if !existe || !certa || !c.ativo {
		return ContadorDesafio{}, apperr.Unauthorized("E-mail ou senha incorretos.")
	}
	s.loginFalha.Zerar(in.Email, ip)
	return s.novoDesafio(c)
}

func (s *Service) contaDoDesafio(ctx context.Context, desafio string) (contaLinha, error) {
	cl, err := s.ler(desafio)
	if err != nil || cl.Tipo != "desafio" {
		return contaLinha{}, apperr.Unauthorized("A verificação expirou. Entre novamente com e-mail e senha.")
	}
	id, _ := uuid.Parse(cl.Subject)
	c, err := lerConta(s.db.Sys.QueryRow(ctx, `SELECT `+colunasConta+` FROM contador_contas WHERE id = $1`, id))
	if err != nil || !c.ativo {
		return contaLinha{}, apperr.Unauthorized("A verificação expirou. Entre novamente com e-mail e senha.")
	}
	return c, nil
}

func (s *Service) contextoSegredo(id uuid.UUID) string { return "contador-2fa:" + id.String() }

type ContadorConfig2FA struct {
	Chave string `json:"chave" doc:"Chave para digitar no aplicativo autenticador"`
	URI   string `json:"uri" doc:"otpauth:// do QR code"`
}

// ConfigurarDuasEtapas sorteia o segredo (ainda desligado) e devolve a chave e o QR. Conta que já tem 2FA não reconfigura aqui.
func (s *Service) ConfigurarDuasEtapas(ctx context.Context, desafio string) (ContadorConfig2FA, error) {
	c, err := s.contaDoDesafio(ctx, desafio)
	if err != nil {
		return ContadorConfig2FA{}, err
	}
	if c.doisAtivo {
		return ContadorConfig2FA{}, apperr.Conflict("A verificação em duas etapas já está ativada nesta conta.")
	}
	seg, err := totp.NovoSegredo()
	if err != nil {
		return ContadorConfig2FA{}, err
	}
	cif, err := s.cofre.Cifrar([]byte(seg), s.contextoSegredo(c.id))
	if err != nil {
		return ContadorConfig2FA{}, err
	}
	if _, err := s.db.Sys.Exec(ctx, `UPDATE contador_contas SET totp_cifrado = $2 WHERE id = $1 AND NOT totp_ativo`, c.id, cif); err != nil {
		return ContadorConfig2FA{}, err
	}
	return ContadorConfig2FA{Chave: totp.Formatar(seg), URI: totp.URI(emissor2FA, c.email, seg)}, nil
}

type Contador2FAInput struct {
	ContadorDesafio string `json:"desafio"`
	Codigo          string `json:"codigo" minLength:"1" doc:"Código de 6 dígitos do aplicativo ou código de recuperação"`
}

// VerificarDuasEtapas fecha a entrada: com a 2FA ligada confere o código (ou um de recuperação); na primeira vez confirma o
// primeiro código, liga a 2FA e devolve os códigos de recuperação. Só aqui nasce o token do contador.
func (s *Service) VerificarDuasEtapas(ctx context.Context, in Contador2FAInput) (ContadorSessao, error) {
	c, err := s.contaDoDesafio(ctx, in.ContadorDesafio)
	if err != nil {
		return ContadorSessao{}, err
	}
	chave := c.id.String()
	if espera, ok := s.doisFalha.Permitir(chave); !ok {
		return ContadorSessao{}, apperr.TooManyRequests("Muitas tentativas com código errado. Aguarde alguns minutos.", espera)
	}
	errCodigo := apperr.Invalid(map[string]string{"codigo": "Código incorreto ou vencido."})
	var seg string
	if len(c.cifrado) > 0 {
		b, err := s.cofre.Decifrar(c.cifrado, s.contextoSegredo(c.id))
		if err != nil {
			return ContadorSessao{}, err
		}
		seg = string(b)
	}
	var codigos []string
	if !c.doisAtivo {
		if seg == "" {
			return ContadorSessao{}, apperr.Conflict("Inicie antes a configuração da verificação em duas etapas.")
		}
		passo, ok := totp.Conferir(seg, in.Codigo, s.Now())
		if !ok {
			return ContadorSessao{}, errCodigo
		}
		claros, hashes, err := s.codigosRecuperacao(ctx)
		if err != nil {
			return ContadorSessao{}, err
		}
		tag, err := s.db.Sys.Exec(ctx, `UPDATE contador_contas SET totp_ativo = true, totp_ultimo_passo = $2, recuperacao_hashes = $3 WHERE id = $1 AND NOT totp_ativo`, c.id, passo, hashes)
		if err != nil {
			return ContadorSessao{}, err
		}
		if tag.RowsAffected() == 0 {
			return ContadorSessao{}, errCodigo
		}
		codigos = claros
	} else if passo, ok := totp.Conferir(seg, in.Codigo, s.Now()); ok {
		// um código vale uma vez só: o passo precisa ser maior que o último aceito (UPDATE condicional, sem corrida)
		tag, err := s.db.Sys.Exec(ctx, `UPDATE contador_contas SET totp_ultimo_passo = $2 WHERE id = $1 AND totp_ultimo_passo < $2`, c.id, passo)
		if err != nil {
			return ContadorSessao{}, err
		}
		if tag.RowsAffected() == 0 {
			return ContadorSessao{}, errCodigo
		}
	} else if ok, err := s.usarRecuperacao(ctx, c, in.Codigo); err != nil {
		return ContadorSessao{}, err
	} else if !ok {
		return ContadorSessao{}, errCodigo
	}
	s.doisFalha.Zerar(chave)
	if _, err := s.db.Sys.Exec(ctx, `UPDATE contador_contas SET ultimo_login = now() WHERE id = $1`, c.id); err != nil {
		return ContadorSessao{}, err
	}
	return s.emitirConta(c.id, c.nome, c.versao, codigos)
}

func (s *Service) emitirConta(id uuid.UUID, nome string, versao int, codigos []string) (ContadorSessao, error) {
	t, err := s.assinar(ctdClaims{Tipo: "conta", SV: versao, RegisteredClaims: jwt.RegisteredClaims{Subject: id.String(), IssuedAt: jwt.NewNumericDate(s.Now()),
		ExpiresAt: jwt.NewNumericDate(s.Now().Add(contaTTL)), ID: sorteio(8)}})
	return ContadorSessao{AccessToken: PrefixoToken + t, ExpiresIn: int(contaTTL.Seconds()), Codigos: codigos, Nome: nome}, err
}

const qtdRecuperacao = 8

func (s *Service) codigosRecuperacao(ctx context.Context) (claros, hashes []string, err error) {
	const alfabeto = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	for range qtdRecuperacao {
		b := token.Codigo(8, alfabeto)
		c := b[:4] + "-" + b[4:]
		h, e := iam.HashSenha(ctx, c)
		if e != nil {
			return nil, nil, e
		}
		claros, hashes = append(claros, c), append(hashes, h)
	}
	return claros, hashes, nil
}

func (s *Service) usarRecuperacao(ctx context.Context, c contaLinha, codigo string) (bool, error) {
	codigo = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(codigo))
	if len(codigo) != 8 {
		return false, nil
	}
	codigo = codigo[:4] + "-" + codigo[4:]
	for i, h := range c.recuperacao {
		ok, err := iam.ConfereSenha(ctx, h, codigo)
		if err != nil {
			return false, err
		}
		if ok {
			// consome: remove só esse hash (condicional, para dois usos simultâneos não passarem os dois)
			tag, err := s.db.Sys.Exec(ctx, `UPDATE contador_contas SET recuperacao_hashes = array_remove(recuperacao_hashes, $2) WHERE id = $1 AND $2 = ANY(recuperacao_hashes)`, c.id, c.recuperacao[i])
			return err == nil && tag.RowsAffected() == 1, err
		}
	}
	return false, nil
}

// Sair encerra TODAS as sessões do contador (conta e empresas): os tokens emitidos antes deste instante deixam de valer.
func (s *Service) Sair(ctx context.Context) error {
	p, err := contador(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Sys.Exec(ctx, `UPDATE contador_contas SET sessao_versao = sessao_versao + 1 WHERE id = $1`, p.ContadorID)
	return err
}

// ---------- Convite: ver e aceitar ----------

type ContadorConviteInfo struct {
	Empresa     string    `json:"empresa"`
	Nome        string    `json:"nome" doc:"Nome do contador, como a empresa o convidou"`
	Email       string    `json:"email"`
	Expira      time.Time `json:"expira"`
	ContaExiste bool      `json:"conta_existe" doc:"Já há conta de contador com este e-mail: apenas a senha é solicitada"`
	Escopos     []string  `json:"escopos"`
}

type conviteLinha struct {
	vinculo, tenant      uuid.UUID
	email, nome, empresa string
	expira               time.Time
	escopos              []string
}

func (s *Service) resolverConvite(ctx context.Context, token string) (conviteLinha, error) {
	var c conviteLinha
	err := s.db.Sys.QueryRow(ctx, `SELECT vinculo_id, tenant_id, email_convidado, nome, empresa, expira, escopos FROM contab_convite($1)`, hashDe(token)).
		Scan(&c.vinculo, &c.tenant, &c.email, &c.nome, &c.empresa, &c.expira, &c.escopos)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.expira.After(s.Now())) {
		return c, apperr.NotFound("Convite")
	}
	return c, err
}

// Convite mostra o convite a quem abriu o link (público: o token é a credencial).
func (s *Service) Convite(ctx context.Context, token string) (ContadorConviteInfo, error) {
	if espera, ok := s.conviteFalha.Permitir("ver:" + hashDe(token)[:12]); !ok {
		return ContadorConviteInfo{}, apperr.TooManyRequests("Muitas tentativas. Aguarde.", espera)
	}
	c, err := s.resolverConvite(ctx, token)
	if err != nil {
		return ContadorConviteInfo{}, err
	}
	var existe bool
	if err := s.db.Sys.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contador_contas WHERE lower(email) = lower($1))`, c.email).Scan(&existe); err != nil {
		return ContadorConviteInfo{}, err
	}
	return ContadorConviteInfo{Empresa: c.empresa, Nome: c.nome, Email: c.email, Expira: c.expira, ContaExiste: existe, Escopos: c.escopos}, nil
}

type ContadorAceitarInput struct {
	Token          string `json:"token" minLength:"10"`
	Senha          string `json:"senha" minLength:"1" doc:"Conta nova: 12 caracteres ou mais. Conta existente: a senha atual"`
	Telefone       string `json:"telefone,omitempty" required:"false" maxLength:"30"`
	Escritorio     string `json:"escritorio,omitempty" required:"false" doc:"Nome do escritório (registro 0100 do SPED); obrigatório na conta nova"`
	CNPJEscritorio string `json:"cnpj_escritorio,omitempty" required:"false" doc:"CNPJ do escritório: entra no «XML autorizados» (autXML) da empresa"`
	CRC            string `json:"crc,omitempty" required:"false"`
	CPF            string `json:"cpf,omitempty" required:"false" doc:"CPF do contador (registro 0100 do SPED); obrigatório na conta nova"`
}

// Aceitar liga o vínculo. Conta nova: cria com senha de 12+ caracteres e os dados do escritório; conta existente: confere a senha.
// Em ambos os casos devolve o desafio da 2FA (nada abre sem ela). O e-mail da conta tem de ser o do convite.
func (s *Service) Aceitar(ctx context.Context, in ContadorAceitarInput) (ContadorDesafio, error) {
	if espera, ok := s.conviteFalha.Permitir("aceitar:" + hashDe(in.Token)[:12]); !ok {
		return ContadorDesafio{}, apperr.TooManyRequests("Muitas tentativas. Aguarde.", espera)
	}
	conv, err := s.resolverConvite(ctx, in.Token)
	if err != nil {
		return ContadorDesafio{}, err
	}
	ip := authctx.IP(ctx)
	if espera, ok := s.loginFalha.Permitir(conv.email, ip); !ok {
		return ContadorDesafio{}, apperr.TooManyRequests("Muitas tentativas com este e-mail. Aguarde alguns minutos.", espera)
	}
	existente, err := lerConta(s.db.Sys.QueryRow(ctx, `SELECT `+colunasConta+` FROM contador_contas WHERE lower(email) = lower($1)`, conv.email))
	existe := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ContadorDesafio{}, err
	}
	var novoHash string
	var f apperr.Fields = apperr.Fields{}
	if existe {
		ok, err := iam.ConfereSenha(ctx, existente.hash, in.Senha)
		if err != nil {
			return ContadorDesafio{}, err
		}
		if !ok {
			s.loginFalha.ErroDeSenha(conv.email)
		}
		if !ok || !existente.ativo {
			return ContadorDesafio{}, apperr.Unauthorized("Senha incorreta.")
		}
	} else {
		if len(in.Senha) < 12 {
			f.Add("senha", "Use pelo menos 12 caracteres.")
		}
		if strings.TrimSpace(in.Escritorio) == "" {
			f.Add("escritorio", "Informe o nome do escritório.")
		}
		if d := br.Digits(in.CPF); !br.ValidCPF(d) {
			f.Add("cpf", "CPF inválido.")
		}
		if err := f.Err(); err != nil {
			return ContadorDesafio{}, err
		}
	}
	cnpj := cnpjDoEscritorio(f, in.CNPJEscritorio)
	texto.Cabe(f, "telefone", in.Telefone, texto.MaxTelefone, "O telefone")
	if err := f.Err(); err != nil {
		return ContadorDesafio{}, err
	}
	if !existe {
		if novoHash, err = iam.HashSenha(ctx, in.Senha); err != nil {
			return ContadorDesafio{}, err
		}
	}
	var conta contaLinha = existente
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if !existe {
			conta = contaLinha{id: uuid.Must(uuid.NewV7()), email: conv.email, nome: conv.nome, ativo: true}
			if _, err := tx.Exec(ctx, `INSERT INTO contador_contas (id, email, senha_hash, nome, telefone, escritorio, cnpj_escritorio, crc, cpf) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
				conta.id, strings.ToLower(conv.email), novoHash, conv.nome, strings.TrimSpace(in.Telefone), strings.TrimSpace(in.Escritorio), cnpj, strings.TrimSpace(in.CRC), br.Digits(in.CPF)); err != nil {
				return err
			}
		} else if cnpj != "" {
			// o escritório pode ter mudado de CNPJ desde o último convite: vale o informado agora
			if _, err := tx.Exec(ctx, `UPDATE contador_contas SET cnpj_escritorio = $2 WHERE id = $1`, conta.id, cnpj); err != nil {
				return err
			}
		}
		var vid, tid uuid.UUID
		err := tx.QueryRow(ctx, `SELECT vinculo_id, tenant_id FROM contab_aceitar($1, $2)`, hashDe(in.Token), conta.id).Scan(&vid, &tid)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Convite")
		}
		return err
	})
	if err != nil {
		return ContadorDesafio{}, err
	}
	s.loginFalha.Zerar(conv.email, ip)
	s.aposAceite(ctx, conv, conta)
	return s.novoDesafio(conta)
}

// cnpjDoEscritorio lê o CNPJ opcional do escritório já como é gravado: sem rótulo, texto em volta nem pontuação. O que não for um
// CNPJ vira erro no campo.
func cnpjDoEscritorio(f apperr.Fields, informado string) string {
	if informado == "" {
		return ""
	}
	cnpj, _ := br.DocDeTexto(informado) // tira o rótulo «CNPJ» e a pontuação
	if !br.ValidCNPJ(cnpj) {
		// Outro texto em volta («… (matriz)», «CNPJ nº …») já era aceito (regra 11). Só passa se os números formarem um CNPJ de 14
		// posições, o que um CNPJ com letras, sozinho, não consegue.
		cnpj = br.Digits(informado)
	}
	if !br.ValidCNPJ(cnpj) {
		f.Add("cnpj_escritorio", "CNPJ inválido.")
	}
	return cnpj
}

// aposAceite roda dentro da empresa (nitrous_app): põe o CNPJ do escritório no «XML autorizados» das lojas, com auditoria, e
// atualiza o resumo. Falha aqui não desfaz o aceite (o vínculo já vale); fica no log.
func (s *Service) aposAceite(ctx context.Context, conv conviteLinha, conta contaLinha) {
	var cnpj string
	// Conta sem CNPJ (ou sem linha) segue sem o «XML autorizados», como antes. O aceite já vale e esta função não devolve erro: erro
	// de banco vai ao log e o fluxo segue com o CNPJ vazio (a auditoria «contador_conectado» ainda roda; ROB-51).
	if _, err := db.Opcional(s.db.Sys.QueryRow(ctx, `SELECT cnpj_escritorio FROM contador_contas WHERE id = $1`, conta.id), &cnpj); err != nil {
		slog.ErrorContext(ctx, "contabilidade: ler o CNPJ do escritório depois do aceite", "vinculo", conv.vinculo, "err", err)
		cnpj = ""
	}
	ctxT := authctx.With(ctx, authctx.Principal{Tipo: "contador", Canal: "portal", ContadorID: conta.id, TenantID: conv.tenant, Nome: conta.nome})
	err := s.db.Tx(ctxT, func(tx pgx.Tx) error {
		var lojas []uuid.UUID
		if cnpj != "" {
			rows, err := tx.Query(ctx, `UPDATE fiscal_lojas SET xml_autorizados = array_append(xml_autorizados, $1::text), updated_at = now()
				WHERE NOT ($1::text = ANY(xml_autorizados)) AND cardinality(xml_autorizados) < 10 RETURNING loja_id`, cnpj)
			if err != nil {
				return err
			}
			lojas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE contab_vinculos SET autxml_cnpj = $2, autxml_lojas = $3 WHERE id = $1`, conv.vinculo, cnpj, lojas); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "contab_vinculo", conv.vinculo, "autxml_adicionado", map[string]any{"cnpj": cnpj, "lojas": len(lojas)}); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "contab_vinculo", conv.vinculo, "contador_conectado", map[string]any{"contador": conta.nome, "email": conv.email})
	})
	if err != nil {
		slog.ErrorContext(ctx, "contabilidade: ajustes depois do aceite", "vinculo", conv.vinculo, "err", err)
	}
}
