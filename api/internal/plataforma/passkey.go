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
)

const (
	chavePasskey      = "passkey_ligada" // plataforma_config
	passkeyDesafioTTL = 5 * time.Minute
	passkeyMaximo     = 10
	passkeyNomeMax    = 60

	desafioRegistro = "registro"
	desafioEntrada  = "entrada"

	msgPasskeyFalhou   = "Não foi possível entrar com a passkey. Entre com e-mail, senha e o código do aplicativo."
	msgPasskeyRegistro = "Não foi possível registrar a passkey. Comece de novo."
)

// Identidade é o que a passkey precisa do iam: conferir o código do aplicativo autenticador de quem está logado e abrir a sessão de
// quem provou a passkey.
type Identidade interface {
	ProvarCodigoApp(ctx context.Context, codigo string) error
	EntrarComPasskey(ctx context.Context, userID uuid.UUID) (iam.Tokens, error)
}

// ComIdentidade liga a passkey ao iam (montagem do app).
func (s *Service) ComIdentidade(i Identidade) *Service { s.identidade = i; return s }

// ---------- Tipos ----------

type Passkey struct {
	ID       uuid.UUID  `json:"id"`
	Nome     string     `json:"nome"`
	CriadaEm time.Time  `json:"criada_em"`
	UsadaEm  *time.Time `json:"usada_em"`
}

type PasskeysConsole struct {
	Ligada     bool      `json:"ligada" doc:"Se a entrada com passkey está ligada (desligada por padrão)"`
	Disponivel bool      `json:"disponivel" doc:"Falso quando o servidor de produção não tem o endereço do console configurado"`
	Itens      []Passkey `json:"itens" doc:"Só as passkeys de quem está logado"`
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
	Codigo string `json:"codigo" minLength:"1" maxLength:"20" writeOnly:"true" doc:"Código atual do aplicativo autenticador (código de recuperação não vale)"`
}

type PasskeyConclusaoEntrada struct {
	DesafioID  uuid.UUID       `json:"desafio_id"`
	Credencial json.RawMessage `json:"credencial" doc:"PublicKeyCredential.toJSON() devolvido pelo navegador"`
}

type PasskeyChaveEntrada struct {
	Ligada bool   `json:"ligada"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300" doc:"Por que (vai para a auditoria)"`
	Codigo string `json:"codigo,omitempty" required:"false" maxLength:"20" writeOnly:"true" doc:"Código do aplicativo autenticador; obrigatório para ligar"`
}

type PasskeyApagarEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

type dadosDesafio struct {
	Sessao  webauthn.SessionData `json:"sessao"`
	Familia uuid.UUID            `json:"familia,omitzero"`
	Nome    string               `json:"nome,omitempty"`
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
	q := `SELECT credencial FROM plataforma_passkeys WHERE user_id = $1 ORDER BY id`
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
		rows, err := tx.Query(ctx, `SELECT id, nome, criada_em, usada_em FROM plataforma_passkeys WHERE user_id = $1 ORDER BY criada_em, id`, d.UserID)
		if err != nil {
			return err
		}
		itens, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p Passkey, err error) {
			err = r.Scan(&p.ID, &p.Nome, &p.CriadaEm, &p.UsadaEm)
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
	if err := s.exigePasskeyLigada(ctx, apperr.ConflictCode("passkey-desligada", "Ligue a entrada com passkey antes de registrar uma.")); err != nil {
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
		u.credenciais, err = credenciaisDe(ctx, tx, d.UserID, false)
		return err
	}); err != nil {
		return PasskeyDesafio{}, err
	}
	if len(u.credenciais) >= passkeyMaximo {
		return PasskeyDesafio{}, apperr.Conflict("Você já tem o máximo de passkeys. Remova uma antes de registrar outra.")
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
	id, err := s.guardarDesafio(ctx, desafioRegistro, d.UserID, dadosDesafio{Sessao: *sessao, Familia: d.Familia, Nome: nome})
	return PasskeyDesafio{DesafioID: id, Opcoes: opcoes}, err
}

// ConcluirPasskey confere a resposta do autenticador e guarda a credencial. O desafio só existe depois do código do aplicativo e só a
// mesma sessão o conclui.
func (s *Service) ConcluirPasskey(ctx context.Context, origem string, in PasskeyConclusaoEntrada) (Passkey, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return Passkey{}, err
	}
	if err := s.exigePasskeyLigada(ctx, apperr.ConflictCode("passkey-desligada", "A entrada com passkey está desligada.")); err != nil {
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
		slog.Warn("console: registro de passkey recusado", "err", err)
		return Passkey{}, apperr.InvalidCausa(msgPasskeyRegistro, err)
	}
	b, err := json.Marshal(cred)
	if err != nil {
		return Passkey{}, err
	}
	p := Passkey{ID: uuid.Must(uuid.NewV7()), Nome: des.Nome}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO plataforma_passkeys (id, user_id, credencial_id, nome, credencial, criada_em) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (credencial_id) DO NOTHING RETURNING criada_em`, p.ID, d.UserID, cred.ID, p.Nome, b, s.Now()).Scan(&p.CriadaEm)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("Esta passkey já está registrada.")
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "passkey.registrar", AlvoTipo: "passkey", AlvoNome: p.Nome})
	})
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
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var nome string
		err := tx.QueryRow(ctx, `DELETE FROM plataforma_passkeys WHERE id = $1 AND user_id = $2 RETURNING nome`, id, d.UserID).Scan(&nome)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Passkey")
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "passkey.remover", AlvoTipo: "passkey", AlvoNome: nome, Motivo: motivo})
	})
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
			return PasskeysConsole{}, apperr.Conflict("Configure o endereço do console (NITROUS_CONSOLE_HOST) antes de ligar a passkey.")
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
	var dono Dono
	var clonada bool
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var erroBanco error
		var u passkeyUsuario
		buscar := func(rawID, userHandle []byte) (webauthn.User, error) {
			uid, err := uuid.FromBytes(userHandle)
			if err != nil {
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
			slog.Warn("console: entrada com passkey recusada", "err", err, "ip", authctx.IP(ctx))
			return falhou
		}
		dono = Dono{UserID: u.id, Email: u.email, Nome: u.nome}
		var nome string
		var guardada []byte
		for _, c := range u.credenciais {
			if bytes.Equal(c.ID, cred.ID) {
				guardada = c.ID
			}
		}
		if guardada == nil {
			return falhou
		}
		// contador que não andou: pode haver uma cópia da chave. Recusa, mantém o contador guardado e deixa rastro
		if clonada = cred.Authenticator.CloneWarning; clonada {
			if err := tx.QueryRow(ctx, `SELECT nome FROM plataforma_passkeys WHERE credencial_id = $1`, guardada).Scan(&nome); err != nil {
				return err
			}
			return s.auditarTx(ctx, tx, dono, Acao{Nome: "passkey.contador_suspeito", AlvoTipo: "passkey", AlvoNome: nome})
		}
		b, err := json.Marshal(cred)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE plataforma_passkeys SET credencial = $2, usada_em = $3 WHERE credencial_id = $1 RETURNING nome`, guardada, b, s.Now()).Scan(&nome); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, dono, Acao{Nome: "passkey.entrar", AlvoTipo: "passkey", AlvoNome: nome})
	})
	if err != nil {
		return iam.Tokens{}, err
	}
	if clonada {
		return iam.Tokens{}, falhou
	}
	return s.identidade.EntrarComPasskey(ctx, dono.UserID)
}
