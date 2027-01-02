package plataforma

// Passkey (WebAuthn) do console do dono (console-55). É um segundo caminho de entrada, DESLIGADO por padrão: o dono liga na tela
// «Passkeys», com o código do aplicativo autenticador. O aplicativo autenticador e os códigos de recuperação continuam valendo, então
// perder a passkey nunca tranca o dono. Registrar exige a sessão do console E um código do aplicativo conferido na própria chamada
// (uso único): uma sessão roubada não acrescenta passkey. A criptografia é da biblioteca go-webauthn (THIRD_PARTY_NOTICES.md).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

const (
	chavePasskey      = "passkey_ligada" // plataforma_config
	passkeyDesafioTTL = 5 * time.Minute
	passkeyMaximo     = 10
	passkeyNomeMax    = 60

	desafioRegistro = "registro"
	desafioEntrada  = "entrada"

	msgPasskeyFalhou   = "Não foi possível entrar com a passkey. Entre com e-mail, senha e o código do aplicativo."
	msgPasskeyRegistro = "Não foi possível registrar a passkey. Comece novamente."
	msgPasskeyMaximo   = "Você já tem o máximo de passkeys. Remova uma antes de registrar outra."
)

// Identidade é o que a passkey precisa do iam: conferir o código do aplicativo autenticador de quem está logado e abrir a sessão de
// quem provou a passkey.
type Identidade interface {
	ProvarCodigoApp(ctx context.Context, codigo string) error
	EntrarComPasskey(ctx context.Context, userID uuid.UUID, antes func(context.Context, pgx.Tx) error) (iam.Tokens, error)
}

// ComIdentidade liga a passkey ao iam (montagem do app).
func (s *Service) ComIdentidade(i Identidade) *Service { s.identidade = i; return s }

// ---------- Tipos ----------

type Passkey struct {
	ID             uuid.UUID  `json:"id"`
	Nome           string     `json:"nome"`
	CriadaEm       time.Time  `json:"criada_em"`
	UsadaEm        *time.Time `json:"usada_em"`
	RevogadaEm     *time.Time `json:"revogada_em" doc:"Preenchida quando a senha ou a verificação em duas etapas foram alteradas: não permite mais o acesso"`
	RevogadaMotivo string     `json:"revogada_motivo,omitempty" enum:"senha,duas-etapas"`
}

// PasskeysContadas é o que o ERP mostra junto de «Encerrar as outras sessões».
type PasskeysContadas struct {
	Total int `json:"total" doc:"Passkeys do console da própria pessoa: as que ainda valem, ou as que acabaram de ser removidas"`
}

type PasskeysConsole struct {
	Ligada     bool      `json:"ligada" doc:"Se a entrada com passkey está ativada (desativada por padrão)"`
	Disponivel bool      `json:"disponivel" doc:"Falso quando o servidor de produção não tem o endereço do console configurado"`
	Itens      []Passkey `json:"itens" doc:"Apenas as passkeys do usuário conectado"`
}

type EstadoPasskey struct {
	Ligada bool `json:"ligada"`
}

// PasskeyDesafio é o que a tela entrega ao navegador (navigator.credentials); o desafio vale uma vez e por poucos minutos.
type PasskeyDesafio struct {
	DesafioID uuid.UUID       `json:"desafio_id"`
	Opcoes    json.RawMessage `json:"opcoes" doc:"publicKey do WebAuthn em JSON (campos binários em base64url)"`
}

type PasskeyRegistroEntrada struct {
	Nome   string `json:"nome" maxLength:"60" doc:"Nome para reconhecer a passkey (ex.: Celular)"`
	Codigo string `json:"codigo" minLength:"1" maxLength:"20" writeOnly:"true" doc:"Código atual do aplicativo autenticador (código de recuperação não é aceito)"`
}

type PasskeyConclusaoEntrada struct {
	DesafioID  uuid.UUID       `json:"desafio_id"`
	Credencial json.RawMessage `json:"credencial" doc:"PublicKeyCredential.toJSON() devolvido pelo navegador"`
}

type PasskeyChaveEntrada struct {
	Ligada bool   `json:"ligada"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300" doc:"Motivo (registrado na auditoria)"`
	Codigo string `json:"codigo,omitempty" required:"false" maxLength:"20" writeOnly:"true" doc:"Código do aplicativo autenticador; obrigatório para ativar"`
}

type PasskeyApagarEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

type dadosDesafio struct {
	Sessao  webauthn.SessionData `json:"sessao"`
	Familia uuid.UUID            `json:"familia,omitzero"`
	Nome    string               `json:"nome,omitempty"`
	Vinculo vinculo              `json:"vinculo,omitzero"`
}

type passkeyUsuario struct {
	id          uuid.UUID
	email, nome string
	credenciais []webauthn.Credential
}

func (u passkeyUsuario) WebAuthnID() []byte                         { return u.id[:] }
func (u passkeyUsuario) WebAuthnName() string                       { return u.email }
func (u passkeyUsuario) WebAuthnDisplayName() string                { return u.nome }
func (u passkeyUsuario) WebAuthnCredentials() []webauthn.Credential { return u.credenciais }

// ---------- Configuração do WebAuthn ----------

// passkeyDisponivel diz se dá para usar passkey neste servidor: em produção o endereço do console tem de estar configurado, porque é
// ele que amarra a passkey (RP ID e origem).
func (s *Service) passkeyDisponivel() bool { return s.cfg.Host != "" || s.env != "prod" }

// webAuthn monta o conferidor. Com NITROUS_CONSOLE_HOST, o RP ID é o host e a única origem aceita é https://host, seja o que for que
// a requisição diga. Sem host (dev, CI e testes; nunca em produção), só vale a origem da própria máquina (localhost).
func (s *Service) webAuthn(origem string) (*webauthn.WebAuthn, error) {
	rpID, origens := s.cfg.Host, []string{"https://" + s.cfg.Host}
	if rpID == "" {
		u, err := url.Parse(origem)
		if s.env == "prod" || err != nil || u.Hostname() != "localhost" {
			return nil, apperr.Conflict("A passkey não está disponível neste endereço. Use o aplicativo autenticador.")
		}
		rpID, origens = "localhost", []string{origem}
	}
	residente := true
	return webauthn.New(&webauthn.Config{
		RPID: rpID, RPDisplayName: "Nitrous · Plataforma", RPOrigins: origens,
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: &residente, UserVerification: protocol.VerificationRequired},
	})
}

func (s *Service) passkeyLigada(ctx context.Context, tx pgx.Tx) (bool, error) {
	var v string
	err := tx.QueryRow(ctx, `SELECT valor FROM plataforma_config WHERE chave = $1`, chavePasskey).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return v == "1", err
}

// EstadoPasskey é público: a tela de entrada só oferece a passkey quando ela está ligada.
func (s *Service) EstadoPasskey(ctx context.Context) (EstadoPasskey, error) {
	var out EstadoPasskey
	if !s.passkeyDisponivel() {
		return out, nil
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		out.Ligada, err = s.passkeyLigada(ctx, tx)
		return err
	})
	return out, err
}

func (s *Service) exigePasskeyLigada(ctx context.Context, erro error) error {
	e, err := s.EstadoPasskey(ctx)
	if err != nil {
		return err
	}
	if !e.Ligada {
		return erro
	}
	return nil
}

// ---------- Desafios ----------

func (s *Service) guardarDesafio(ctx context.Context, tipo string, uid uuid.UUID, d dadosDesafio) (uuid.UUID, error) {
	b, err := json.Marshal(d)
	if err != nil {
		return uuid.Nil, err
	}
	var usuario *uuid.UUID
	if uid != uuid.Nil {
		usuario = &uid
	}
	id := uuid.Must(uuid.NewV7())
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM plataforma_passkey_desafios WHERE expira_em <= $1`, s.Now()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO plataforma_passkey_desafios (id, tipo, user_id, dados, expira_em) VALUES ($1,$2,$3,$4,$5)`,
			id, tipo, usuario, b, s.Now().Add(passkeyDesafioTTL))
		return err
	})
	return id, err
}

// gastarDesafio apaga o desafio e o devolve: vale uma vez só, mesmo que a conferência depois falhe. ok=false: não existe, venceu, é
// de outro tipo ou de outra pessoa.
func (s *Service) gastarDesafio(ctx context.Context, id uuid.UUID, tipo string, uid uuid.UUID) (d dadosDesafio, ok bool, err error) {
	var usuario *uuid.UUID
	if uid != uuid.Nil {
		usuario = &uid
	}
	var b []byte
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `DELETE FROM plataforma_passkey_desafios WHERE id = $1 AND tipo = $2 AND user_id IS NOT DISTINCT FROM $3 AND expira_em > $4 RETURNING dados`,
			id, tipo, usuario, s.Now()).Scan(&b)
		if errors.Is(err, pgx.ErrNoRows) { // aqui dentro: o SysTx troca ErrNoRows por «não encontrado»
			return nil
		}
		return err
	})
	if err != nil || b == nil {
		return d, false, err
	}
	return d, true, json.Unmarshal(b, &d)
}

// credenciaisDe lê as credenciais da pessoa; travar=true segura as linhas até o fim da transação (contador).
func credenciaisDe(ctx context.Context, tx pgx.Tx, uid uuid.UUID, travar bool) ([]webauthn.Credential, error) {
	q := `SELECT credencial FROM plataforma_passkeys WHERE user_id = $1 AND revogada_em IS NULL ORDER BY id`
	if travar {
		q += ` FOR UPDATE`
	}
	rows, err := tx.Query(ctx, q, uid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c webauthn.Credential, err error) {
		var b []byte
		if err = r.Scan(&b); err == nil {
			err = json.Unmarshal(b, &c)
		}
		return
	})
}

// ---------- Lista, registro, remoção e a chave (sessão do console) ----------

func (s *Service) Passkeys(ctx context.Context) (PasskeysConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return PasskeysConsole{}, err
	}
	out := PasskeysConsole{Disponivel: s.passkeyDisponivel(), Itens: []Passkey{}}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		ligada, err := s.passkeyLigada(ctx, tx)
		if err != nil {
			return err
		}
		out.Ligada = ligada && out.Disponivel
		if err := s.revisarPasskeys(ctx, tx, d.UserID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, criada_em, usada_em, revogada_em, coalesce(revogada_motivo, '')
			FROM plataforma_passkeys WHERE user_id = $1 ORDER BY criada_em, id`, d.UserID)
		if err != nil {
			return err
		}
		itens, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p Passkey, err error) {
			err = r.Scan(&p.ID, &p.Nome, &p.CriadaEm, &p.UsadaEm, &p.RevogadaEm, &p.RevogadaMotivo)
			return
		})
		out.Itens = append(out.Itens, itens...)
		return err
	})
	return out, err
}

// IniciarPasskey confere o código do aplicativo e devolve as opções do navigator.credentials.create.
func (s *Service) IniciarPasskey(ctx context.Context, origem string, in PasskeyRegistroEntrada) (PasskeyDesafio, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return PasskeyDesafio{}, err
	}
	if err := s.exigePasskeyLigada(ctx, apperr.ConflictCode("passkey-desligada", "Ative a entrada com passkey antes de registrar uma.")); err != nil {
		return PasskeyDesafio{}, err
	}
	nome := strings.TrimSpace(in.Nome)
	if n := utf8.RuneCountInString(nome); n < 1 || n > passkeyNomeMax || apperr.TemControle(nome) {
		return PasskeyDesafio{}, apperr.Invalid(map[string]string{"nome": "Dê um nome à passkey, com até 60 caracteres."})
	}
	wa, err := s.webAuthn(origem)
	if err != nil {
		return PasskeyDesafio{}, err
	}
	u := passkeyUsuario{id: d.UserID, email: d.Email, nome: d.Nome}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := s.revisarPasskeys(ctx, tx, d.UserID); err != nil {
			return err
		}
		u.credenciais, err = credenciaisDe(ctx, tx, d.UserID, false)
		return err
	}); err != nil {
		return PasskeyDesafio{}, err
	}
	if len(u.credenciais) >= passkeyMaximo {
		return PasskeyDesafio{}, apperr.Conflict(msgPasskeyMaximo)
	}
	// o código vem por último: um erro de preenchimento não gasta o código
	if err := s.identidade.ProvarCodigoApp(ctx, in.Codigo); err != nil {
		return PasskeyDesafio{}, err
	}
	excluir := make([]protocol.CredentialDescriptor, 0, len(u.credenciais))
	for _, c := range u.credenciais {
		excluir = append(excluir, c.Descriptor())
	}
	criacao, sessao, err := wa.BeginRegistration(u, webauthn.WithExclusions(excluir))
	if err != nil {
		return PasskeyDesafio{}, err
	}
	opcoes, err := json.Marshal(criacao.Response)
	if err != nil {
		return PasskeyDesafio{}, err
	}
	var v vinculo
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		v, err = vinculoDe(ctx, tx, d.UserID)
		return err
	}); err != nil {
		return PasskeyDesafio{}, err
	}
	id, err := s.guardarDesafio(ctx, desafioRegistro, d.UserID, dadosDesafio{Sessao: *sessao, Familia: d.Familia, Nome: nome, Vinculo: v})
	return PasskeyDesafio{DesafioID: id, Opcoes: opcoes}, err
}

// ConcluirPasskey confere a resposta do autenticador e guarda a credencial. O desafio só existe depois do código do aplicativo e só a
// mesma sessão o conclui.
func (s *Service) ConcluirPasskey(ctx context.Context, origem string, in PasskeyConclusaoEntrada) (Passkey, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return Passkey{}, err
	}
	if err := s.exigePasskeyLigada(ctx, apperr.ConflictCode("passkey-desligada", "A entrada com passkey está desativada.")); err != nil {
		return Passkey{}, err
	}
	wa, err := s.webAuthn(origem)
	if err != nil {
		return Passkey{}, err
	}
	des, ok, err := s.gastarDesafio(ctx, in.DesafioID, desafioRegistro, d.UserID)
	if err != nil {
		return Passkey{}, err
	}
	if !ok || des.Familia != d.Familia {
		return Passkey{}, apperr.ConflictCode("desafio-expirado", msgPasskeyRegistro)
	}
	resposta, err := protocol.ParseCredentialCreationResponseBytes(in.Credencial)
	if err != nil {
		return Passkey{}, apperr.InvalidCausa(msgPasskeyRegistro, err)
	}
	cred, err := wa.CreateCredential(passkeyUsuario{id: d.UserID, email: d.Email, nome: d.Nome}, des.Sessao, resposta)
	if err != nil {
		slog.WarnContext(ctx, "console: registro de passkey recusado", "err", err)
		return Passkey{}, apperr.InvalidCausa(msgPasskeyRegistro, err)
	}
	b, err := json.Marshal(cred)
	if err != nil {
		return Passkey{}, err
	}
	p := Passkey{ID: uuid.Must(uuid.NewV7()), Nome: des.Nome}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// com a pessoa travada: a troca de senha e outra conclusão esperam a vez
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, d.UserID); err != nil {
			return err
		}
		v, err := vinculoDe(ctx, tx, d.UserID)
		if err != nil {
			return err
		}
		if !bytes.Equal(v.Senha, des.Vinculo.Senha) || !v.DuasEtapas.Equal(des.Vinculo.DuasEtapas) {
			return apperr.ConflictCode("desafio-expirado", msgPasskeyRegistro)
		}
		if err := s.revisarPasskeys(ctx, tx, d.UserID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM plataforma_passkeys WHERE user_id = $1 AND revogada_em IS NULL`, d.UserID).Scan(&n); err != nil {
			return err
		}
		if n >= passkeyMaximo {
			return apperr.Conflict(msgPasskeyMaximo)
		}
		err = tx.QueryRow(ctx, `INSERT INTO plataforma_passkeys (id, user_id, credencial_id, nome, credencial, criada_em, vinculo_senha, vinculo_2fa)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (credencial_id) DO NOTHING RETURNING criada_em`,
			p.ID, d.UserID, cred.ID, p.Nome, b, s.Now(), v.Senha, v.DuasEtapas).Scan(&p.CriadaEm)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("Esta passkey já está registrada.")
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "passkey.registrar", AlvoTipo: "passkey", AlvoNome: p.Nome})
	})
	if err == nil {
		s.avisarPasskey(ctx, d, "Passkey adicionada no console do Nitrous", "A passkey «"+p.Nome+"» foi adicionada à sua entrada no console.")
	}
	return p, err
}

// RemoverPasskey apaga uma passkey de quem está logado. Sempre pode (mesmo com a chave desligada): o aplicativo continua valendo.
func (s *Service) RemoverPasskey(ctx context.Context, id uuid.UUID, motivo string) error {
	d, err := s.Dono(ctx)
	if err != nil {
		return err
	}
	motivo, err = motivoObrigatorio(motivo)
	if err != nil {
		return err
	}
	var nome string
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `DELETE FROM plataforma_passkeys WHERE id = $1 AND user_id = $2 RETURNING nome`, id, d.UserID).Scan(&nome)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Passkey")
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "passkey.remover", AlvoTipo: "passkey", AlvoNome: nome, Motivo: motivo})
	})
	if err == nil {
		s.avisarPasskey(ctx, d, "Passkey removida do console do Nitrous", "A passkey «"+nome+"» foi removida da sua entrada no console.")
	}
	return err
}

// LigarPasskey é a chave geral. Ligar pede o código do aplicativo; desligar não (só tira um caminho de entrada).
func (s *Service) LigarPasskey(ctx context.Context, in PasskeyChaveEntrada) (PasskeysConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return PasskeysConsole{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return PasskeysConsole{}, err
	}
	valor, acao := "0", "passkey.desligar"
	if in.Ligada {
		if !s.passkeyDisponivel() {
			return PasskeysConsole{}, apperr.Conflict("Configure o endereço do console (NITROUS_CONSOLE_HOST) antes de ativar a passkey.")
		}
		if err := s.identidade.ProvarCodigoApp(ctx, in.Codigo); err != nil {
			return PasskeysConsole{}, err
		}
		valor, acao = "1", "passkey.ligar"
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, chavePasskey, valor); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: acao, AlvoTipo: "config", AlvoNome: "Entrada com passkey", Motivo: motivo})
	}); err != nil {
		return PasskeysConsole{}, err
	}
	estado := "ligada"
	if !in.Ligada {
		estado = "desligada"
	}
	// a chave vale para a plataforma inteira: todos os donos ficam sabendo
	s.enviarAviso(ctx, s.donos, "console: aviso de passkey", "Entrada com passkey "+estado+" no console do Nitrous",
		s.corpoAvisoPasskey(ctx, "", "A entrada com passkey do console foi "+estado+" por "+d.Email+"."))
	return s.Passkeys(ctx)
}

// ---------- Entrada (sem sessão) ----------

// IniciarEntradaPasskey é público; desligada, a rota responde como se não existisse.
func (s *Service) IniciarEntradaPasskey(ctx context.Context, origem string) (PasskeyDesafio, error) {
	if err := s.exigePasskeyLigada(ctx, naoEncontrado()); err != nil {
		return PasskeyDesafio{}, err
	}
	wa, err := s.webAuthn(origem)
	if err != nil {
		return PasskeyDesafio{}, err
	}
	// sem e-mail: o autenticador diz de quem é (passkey descobrível); nada revela quem tem passkey
	pedido, sessao, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return PasskeyDesafio{}, err
	}
	opcoes, err := json.Marshal(pedido.Response)
	if err != nil {
		return PasskeyDesafio{}, err
	}
	id, err := s.guardarDesafio(ctx, desafioEntrada, uuid.Nil, dadosDesafio{Sessao: *sessao})
	return PasskeyDesafio{DesafioID: id, Opcoes: opcoes}, err
}

// EntrarComPasskey confere a assinatura e abre a sessão. Toda falha responde igual. As condições do console (e-mail na lista de donos,
// conta ativa, verificação em duas etapas ligada) são conferidas de novo aqui e a cada requisição.
func (s *Service) EntrarComPasskey(ctx context.Context, origem string, in PasskeyConclusaoEntrada) (iam.Tokens, error) {
	if err := s.exigePasskeyLigada(ctx, naoEncontrado()); err != nil {
		return iam.Tokens{}, err
	}
	wa, err := s.webAuthn(origem)
	if err != nil {
		return iam.Tokens{}, err
	}
	falhou := apperr.UnauthorizedCode("passkey-recusada", msgPasskeyFalhou)
	des, ok, err := s.gastarDesafio(ctx, in.DesafioID, desafioEntrada, uuid.Nil)
	if err != nil {
		return iam.Tokens{}, err
	}
	if !ok {
		return iam.Tokens{}, falhou
	}
	resposta, err := protocol.ParseCredentialRequestResponseBytes(in.Credencial)
	if err != nil {
		return iam.Tokens{}, falhou
	}
	uid, err := uuid.FromBytes(resposta.Response.UserHandle)
	if err != nil {
		return iam.Tokens{}, falhou
	}
	if err := s.revisarAgora(ctx, uid); err != nil {
		return iam.Tokens{}, err
	}
	var dono Dono
	var nome string
	var guardada []byte
	var clonada bool
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var erroBanco error
		var u passkeyUsuario
		buscar := func(_, userHandle []byte) (webauthn.User, error) {
			if !bytes.Equal(userHandle, uid[:]) {
				return nil, falhou
			}
			var ativo, doisFatores bool
			erroBanco = tx.QueryRow(ctx, `SELECT email, nome, ativo, EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = users.id AND ativada_em IS NOT NULL)
				FROM users WHERE id = $1`, uid).Scan(&u.email, &u.nome, &ativo, &doisFatores)
			if errors.Is(erroBanco, pgx.ErrNoRows) {
				erroBanco = nil
				return nil, falhou
			}
			if erroBanco != nil {
				return nil, erroBanco
			}
			if !ativo || !doisFatores || !s.ehDono(u.email) {
				return nil, falhou
			}
			u.id = uid
			u.credenciais, erroBanco = credenciaisDe(ctx, tx, uid, true)
			return u, erroBanco
		}
		_, cred, err := wa.ValidatePasskeyLogin(buscar, des.Sessao, resposta)
		if erroBanco != nil {
			return erroBanco
		}
		if err != nil {
			slog.WarnContext(ctx, "console: entrada com passkey recusada", "err", err, "ip", authctx.IP(ctx))
			return falhou
		}
		dono = Dono{UserID: u.id, Email: u.email, Nome: u.nome}
		for _, c := range u.credenciais {
			if bytes.Equal(c.ID, cred.ID) {
				guardada = c.ID
			}
		}
		if guardada == nil {
			return falhou
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM plataforma_passkeys WHERE credencial_id = $1`, guardada).Scan(&nome); err != nil {
			return err
		}
		// contador que não andou: pode haver uma cópia da chave. Recusa, mantém o contador guardado e deixa rastro
		if clonada = cred.Authenticator.CloneWarning; clonada {
			return s.auditarTx(ctx, tx, dono, Acao{Nome: "passkey.contador_suspeito", AlvoTipo: "passkey", AlvoNome: nome})
		}
		b, err := json.Marshal(cred)
		if err != nil {
			return err
		}
		// o contador anda mesmo que a sessão seja recusada depois: a mesma assinatura não serve de novo
		_, err = tx.Exec(ctx, `UPDATE plataforma_passkeys SET credencial = $2 WHERE credencial_id = $1`, guardada, b)
		return err
	})
	if err != nil {
		return iam.Tokens{}, err
	}
	if clonada {
		return iam.Tokens{}, falhou
	}
	// «entrar» é gravado na transação da sessão: só existe se a sessão existir
	tk, err := s.identidade.EntrarComPasskey(ctx, dono.UserID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.revisarPasskeys(ctx, tx, dono.UserID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE plataforma_passkeys SET usada_em = $2 WHERE credencial_id = $1 AND revogada_em IS NULL`, guardada, s.Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return falhou
		}
		return s.auditarTx(ctx, tx, dono, Acao{Nome: "passkey.entrar", AlvoTipo: "passkey", AlvoNome: nome})
	})
	if err != nil {
		s.auditarRecusaPasskey(ctx, dono, nome, err)
	}
	return tk, err
}

// auditarRecusaPasskey registra a passkey que conferiu e mesmo assim não abriu sessão (aparelho bloqueado, horário, IP, empresa).
func (s *Service) auditarRecusaPasskey(ctx context.Context, d Dono, nome string, causa error) {
	motivo := "Falha interna"
	if e, ok := apperr.As(causa); ok {
		motivo = e.Msg
	}
	ctx = context.WithoutCancel(ctx) // o registro sai mesmo que o navegador desista da resposta
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return s.auditarTx(ctx, tx, d, Acao{Nome: "passkey.entrada_recusada", AlvoTipo: "passkey", AlvoNome: nome, Motivo: motivo})
	}); err != nil {
		slog.ErrorContext(ctx, "console: registro da entrada recusada", "err", err)
	}
}

// ---------- Avisos ----------

func (s *Service) corpoAvisoPasskey(ctx context.Context, nome, oQue string) string {
	if nome != "" {
		nome = ", " + nome
	}
	return "Olá" + nome + ".\n\n" + oQue + "\n\nQuando: " + br.DataHoraBRDe(s.Now()) + "\nIP: " + authctx.IP(ctx) + "\nNavegador: " + authctx.UserAgent(ctx) +
		"\n\nSe não foi você, altere a sua senha imediatamente: a alteração revoga todas as passkeys do console. O registro de auditoria do console mantém todas as ações realizadas.\n"
}

func (s *Service) avisarPasskey(ctx context.Context, d Dono, assunto, oQue string) {
	s.enviarAviso(ctx, []string{d.Email}, "console: aviso de passkey", assunto, s.corpoAvisoPasskey(ctx, d.Nome, oQue))
}

// ---------- No ERP, junto de «Encerrar as outras sessões» ----------

// quemTemPasskey é a própria pessoa logada (nunca chave de API). Quem não é dono não tem passkey: vê zero.
func (s *Service) quemTemPasskey(ctx context.Context, tx pgx.Tx) (Dono, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" || p.UserID == uuid.Nil {
		return Dono{}, naoEncontrado()
	}
	d := Dono{UserID: p.UserID}
	return d, tx.QueryRow(ctx, `SELECT email, nome FROM users WHERE id = $1`, p.UserID).Scan(&d.Email, &d.Nome)
}

// MinhasPasskeys conta as passkeys do console da própria pessoa que ainda valem.
func (s *Service) MinhasPasskeys(ctx context.Context) (out PasskeysContadas, err error) {
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		d, err := s.quemTemPasskey(ctx, tx)
		if err != nil {
			return err
		}
		if err := s.revisarPasskeys(ctx, tx, d.UserID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM plataforma_passkeys WHERE user_id = $1 AND revogada_em IS NULL`, d.UserID).Scan(&out.Total)
	})
	return out, err
}

// RemoverMinhasPasskeys tira todas as que ainda valem. Só tira caminhos de entrada: senha, aplicativo e códigos continuam.
func (s *Service) RemoverMinhasPasskeys(ctx context.Context) (out PasskeysContadas, err error) {
	var d Dono
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if d, err = s.quemTemPasskey(ctx, tx); err != nil {
			return err
		}
		if err := s.revisarPasskeys(ctx, tx, d.UserID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `DELETE FROM plataforma_passkeys WHERE user_id = $1 AND revogada_em IS NULL RETURNING nome`, d.UserID)
		if err != nil {
			return err
		}
		nomes, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, n := range nomes {
			if err := s.auditarTx(ctx, tx, d, Acao{Nome: "passkey.remover", AlvoTipo: "passkey", AlvoNome: n, Motivo: "Removidas ao encerrar as sessões no ERP"}); err != nil {
				return err
			}
		}
		out.Total = len(nomes)
		return nil
	})
	if err == nil && out.Total > 0 {
		s.avisarPasskey(ctx, d, "Passkey removida do console do Nitrous", "Todas as suas passkeys do console foram removidas.")
	}
	return out, err
}
