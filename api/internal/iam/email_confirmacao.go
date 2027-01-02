package iam

import (
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/platform/tokens"
)

const (
	validadeCodigo       = 15 * time.Minute
	validadeCancelamento = 7 * 24 * time.Hour
)

type envioConfirmacao struct {
	mail        mail.Sender
	appURL      string
	obrigatoria bool
}

func (s *Service) ConfigurarConfirmacao(m mail.Sender, appURL string) {
	s.confirmacao.mail = m
	s.confirmacao.appURL = strings.TrimRight(appURL, "/")
}

func (s *Service) ExigirConfirmacaoEmail(obrigatoria bool) {
	s.confirmacao.obrigatoria = obrigatoria
}

func (s *Service) podeEnviarConfirmacao() bool {
	return s.confirmacao.mail != nil && s.confirmacao.mail.Ativo()
}

type ConfirmacaoEmail struct {
	EmailAtual string    `json:"email_atual,omitempty"`
	Email      string    `json:"email"`
	ExpiraEm   time.Time `json:"expira_em"`
	ReenvioEm  time.Time `json:"reenvio_em"`
	Troca      bool      `json:"troca"`
}

func assinarEmailCom(chave []byte, finalidade, valor string) []byte {
	return segredo.HMAC(chave, []byte(finalidade+":"+valor))
}

func (s *Service) assinarEmail(finalidade, valor string) []byte {
	return assinarEmailCom(s.assin.email.Chave(), finalidade, valor)
}

// emailConfere diz se mac é a assinatura de finalidade:valor (com a subchave ou, na janela, com a chave antiga).
func (s *Service) emailConfere(mac []byte, finalidade, valor string) bool {
	return s.assin.email.Confere(func(k []byte) []byte { return assinarEmailCom(k, finalidade, valor) }, mac)
}

func (s *Service) enviarCodigo(ctx context.Context, msg mail.Msg) {
	if msg.Para == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := s.confirmacao.mail.Enviar(ctx, msg); err != nil {
		slog.ErrorContext(ctx, "confirmação de e-mail: falha no envio", "err", err)
	}
}

func (s *Service) janelaCodigo(ctx context.Context, tx pgx.Tx, uid uuid.UUID, agora time.Time, imediato bool) (time.Time, error) {
	var reenvio time.Time
	rows, err := tx.Query(ctx, `SELECT criado_em FROM email_codigos
		WHERE user_id = $1 AND criado_em > $2 ORDER BY criado_em DESC LIMIT 5`, uid, agora.Add(-time.Hour))
	if err != nil {
		return reenvio, err
	}
	envios, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return reenvio, err
	}
	if len(envios) == 5 {
		return envios[4].Add(time.Hour), nil
	}
	if !imediato && len(envios) > 0 {
		return envios[0].Add(time.Minute), nil
	}
	return reenvio, nil
}

// O chamador já travou o usuário. O histórico da última hora mantém o limite mesmo após cancelar a troca.
func (s *Service) conferirLimiteCodigo(ctx context.Context, tx pgx.Tx, uid uuid.UUID, agora time.Time, imediato bool) error {
	if !s.podeEnviarConfirmacao() {
		return apperr.Conflict("O envio de e-mails está indisponível.")
	}
	reenvio, err := s.janelaCodigo(ctx, tx, uid, agora, imediato)
	if err != nil {
		return err
	}
	if reenvio.After(agora) {
		return apperr.TooManyRequests("Aguarde para pedir outro código.", reenvio.Sub(agora))
	}
	return nil
}

func (s *Service) criarCodigo(ctx context.Context, tx pgx.Tx, tid, uid uuid.UUID, destino string, imediato bool) (mail.Msg, error) {
	now := s.Now()
	if err := s.conferirLimiteCodigo(ctx, tx, uid, now, imediato); err != nil {
		return mail.Msg{}, err
	}
	type emissao struct {
		ID   uuid.UUID
		Hash []byte
	}
	rows, err := tx.Query(ctx, `SELECT id, codigo_hash FROM email_codigos WHERE user_id = $1 AND criado_em > $2`, uid, now.Add(-time.Hour))
	if err != nil {
		return mail.Msg{}, err
	}
	recentes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[emissao])
	if err != nil {
		return mail.Msg{}, err
	}
	var codigo string
	for {
		codigo = token.Codigo(6, "0123456789")
		repetido := false
		for _, anterior := range recentes {
			repetido = repetido || s.emailConfere(anterior.Hash, "codigo-email", anterior.ID.String()+":"+codigo)
		}
		if !repetido {
			break
		}
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `DELETE FROM email_codigos WHERE user_id = $1 AND criado_em <= $2`, uid, now.Add(-time.Hour)); err != nil {
		return mail.Msg{}, err
	}
	if err := encerrarCodigo(ctx, tx, uid); err != nil {
		return mail.Msg{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO email_codigos (id, tenant_id, user_id, destino, codigo_hash, criado_em, expira_em)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`, id, uid, destino, s.assinarEmail("codigo-email", id.String()+":"+codigo), now, now.Add(validadeCodigo)); err != nil {
		return mail.Msg{}, err
	}
	payload := tid.String() + "." + uid.String() + "." + id.String()
	token := s.tokenEmail("link-email", payload)
	link := s.confirmacao.appURL + "/confirmar-email?token=" + url.QueryEscape(token)
	aviso := "O código e o botão valem por 15 minutos e só podem ser usados uma vez. Se você não solicitou isto, ignore este e-mail."
	return mail.Msg{
		Para: destino, Assunto: codigo + " é o seu código do Nitrous ERP",
		Corpo: "Confirme seu e-mail no Nitrous ERP\n\nSeu código: " + codigo + "\n\nOu abra " + link + " e escolha «Confirmar e-mail».\n\n" + aviso,
		HTML:  `<main style="max-width:480px;margin:auto;padding:24px;font-family:Arial,sans-serif;color:#172333"><strong>Nitrous ERP</strong><h1>Confirme seu e-mail</h1><p>Digite este código na tela de confirmação:</p><p style="background:#f1f4f8;padding:16px;text-align:center;font-size:28px;letter-spacing:8px"><strong>` + codigo + `</strong></p><p><a style="display:inline-block;background:#156348;color:white;padding:12px 18px;border-radius:8px" href="` + html.EscapeString(link) + `">Confirmar e-mail</a></p><p>` + aviso + `</p></main>`,
	}, nil
}

func encerrarCodigo(ctx context.Context, tx pgx.Tx, uid uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE email_codigos SET encerrado = true WHERE user_id = $1 AND NOT encerrado`, uid)
	return err
}

func (s *Service) estadoEmail(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (*ConfirmacaoEmail, error) {
	var st ConfirmacaoEmail
	var confirmado bool
	var emailAtual string
	err := tx.QueryRow(ctx, `SELECT email_confirmado, coalesce(email_pendente, email), (email_confirmado AND email_pendente IS NOT NULL), email
		FROM users WHERE id = $1`, uid).Scan(&confirmado, &st.Email, &st.Troca, &emailAtual)
	if err != nil || (confirmado && !st.Troca) {
		return nil, err
	}
	if st.Troca {
		st.EmailAtual = emailAtual
	}
	err = tx.QueryRow(ctx, `SELECT expira_em FROM email_codigos WHERE user_id = $1 AND NOT encerrado AND destino = $2`, uid, st.Email).Scan(&st.ExpiraEm)
	if err != nil && err != pgx.ErrNoRows {
		return nil, err
	}
	st.ReenvioEm, err = s.janelaCodigo(ctx, tx, uid, s.Now(), false)
	return &st, err
}

func (s *Service) EstadoEmail(ctx context.Context) (*ConfirmacaoEmail, error) {
	p := authctx.Atual(ctx)
	var st *ConfirmacaoEmail
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		st, err = s.estadoEmail(ctx, tx, p.UserID)
		if p.EmailNaoConfirmado && st != nil && st.Troca {
			st = nil
		}
		return err
	})
	return st, err
}

func (s *Service) editarConfirmacao(ctx context.Context, tx pgx.Tx, tid, uid uuid.UUID, novo, senhaAtual string, cancelar bool) (mail.Msg, error) {
	var ativo, confirmado bool
	var emailAtual, senhaHash string
	if err := tx.QueryRow(ctx, `SELECT ativo, email_confirmado, email, senha_hash FROM users WHERE id = $1 FOR NO KEY UPDATE`, uid).Scan(&ativo, &confirmado, &emailAtual, &senhaHash); err != nil {
		return mail.Msg{}, err
	}
	p := authctx.Atual(ctx)
	if p.EmailNaoConfirmado && confirmado {
		return mail.Msg{}, apperr.EmailNaoConfirmado()
	}
	st, err := s.estadoEmail(ctx, tx, uid)
	if err != nil {
		return mail.Msg{}, err
	}
	if cancelar {
		if st == nil {
			return mail.Msg{}, apperr.Conflict("Não há alteração de e-mail pendente.")
		}
		return mail.Msg{}, cancelarTroca(ctx, tx, uid)
	}
	if !ativo {
		return mail.Msg{}, apperr.Forbidden("O acesso está desativado.")
	}
	destino := novo
	if destino == "" {
		if st == nil {
			return mail.Msg{}, apperr.Conflict("Não há e-mail para confirmar.")
		}
		destino = st.Email
	} else {
		destino = texto.NormalizarEmail(novo)
		if err := s.conferirLimiteCodigo(ctx, tx, uid, s.Now(), true); err != nil {
			return mail.Msg{}, err
		}
		if p.UserID == uid {
			if err := s.conferirSenhaTrocaEmail(ctx, uid, senhaHash, senhaAtual); err != nil {
				return mail.Msg{}, err
			}
		}
		if destino == emailAtual || (st != nil && destino == st.Email) {
			return mail.Msg{}, apperr.InvalidMsg("Informe um e-mail diferente ou escolha reenviar o código.")
		}
		// Durante o cadastro, só verificamos a unicidade depois de provar acesso ao novo
		// endereço. A resposta e o estado pendente são iguais para qualquer destino.
		if confirmado {
			var ocupado bool
			if err := s.db.Sys.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE lower(email) = $1 AND id <> $2)`, destino, uid).Scan(&ocupado); err != nil {
				return mail.Msg{}, err
			}
			if ocupado {
				return mail.Msg{}, apperr.Invalid(map[string]string{"email": emailJaCadastrado})
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET email_pendente = $2 WHERE id = $1`, uid, destino); err != nil {
			return mail.Msg{}, err
		}
		// o endereço nunca vai para o histórico (REG-06A)
		if err := audit.Log(ctx, tx, "usuario", uid, "email_troca_solicitada", nil); err != nil {
			return mail.Msg{}, err
		}
	}
	return s.criarCodigo(ctx, tx, tid, uid, destino, novo != "")
}

func cancelarTroca(ctx context.Context, tx pgx.Tx, uid uuid.UUID) error {
	var pendente bool
	var nome string
	if err := tx.QueryRow(ctx, `WITH antes AS (SELECT email_pendente IS NOT NULL AS pendente FROM users WHERE id = $1 FOR NO KEY UPDATE)
		UPDATE users SET email_pendente = NULL, email_troca_id = NULL, email_troca_expira_em = NULL FROM antes WHERE users.id = $1
		RETURNING antes.pendente, users.nome`, uid).Scan(&pendente, &nome); err != nil {
		return err
	}
	if err := encerrarCodigo(ctx, tx, uid); err != nil || !pendente {
		return err
	}
	return audit.Log(comNomeDoTitular(ctx, uid, nome), tx, "usuario", uid, "email_troca_cancelada", nil)
}

func (s *Service) conferirSenhaTrocaEmail(ctx context.Context, uid uuid.UUID, hash, senha string) error {
	chave := uid.String()
	if espera, ok := s.senhaFalha.Permitir(chave); !ok {
		return apperr.TooManyRequests("Muitas tentativas com a senha atual. Aguarde alguns minutos e tente novamente.", espera)
	}
	if senha == "" {
		return apperr.Invalid(map[string]string{"senha_atual": "Informe a senha atual."})
	}
	certa, err := ConfereSenha(ctx, hash, senha)
	if err != nil {
		return err
	}
	if !certa {
		return apperr.Invalid(map[string]string{"senha_atual": "Senha atual incorreta."})
	}
	s.senhaFalha.Zerar(chave)
	return nil
}

// PrepararTrocaEmail roda na transação da ficha. O envio começa após o commit.
func (s *Service) PrepararTrocaEmail(ctx context.Context, tx pgx.Tx, uid uuid.UUID, novo, senhaAtual string) (func(), error) {
	p := authctx.Atual(ctx)
	msg, err := s.editarConfirmacao(ctx, tx, p.TenantID, uid, novo, senhaAtual, false)
	if err != nil {
		return nil, err
	}
	var email string
	var confirmado bool
	if err := tx.QueryRow(ctx, `SELECT email, email_confirmado FROM users WHERE id = $1`, uid).Scan(&email, &confirmado); err != nil {
		return nil, err
	}
	var aviso mail.Msg
	if confirmado {
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `UPDATE users SET email_troca_id = $2, email_troca_expira_em = $3 WHERE id = $1`,
			uid, id, s.Now().Add(validadeCancelamento)); err != nil {
			return nil, err
		}
		payload := p.TenantID.String() + "." + uid.String() + "." + id.String()
		link := s.confirmacao.appURL + "/cancelar-troca-email?token=" + url.QueryEscape(s.tokenEmail("cancelar-troca-email", payload))
		aviso = mail.Msg{Para: email, Assunto: "Foi solicitada uma alteração do e-mail de acesso",
			Corpo: "Foi solicitada uma alteração do e-mail de acesso à sua conta do Nitrous ERP. O endereço atual permanece válido até a confirmação. Você tem 7 dias para cancelar a alteração enquanto ela estiver pendente.\n\nNão fui eu — cancelar a alteração: " + link,
			HTML:  `<p>Foi solicitada uma alteração do e-mail de acesso à sua conta do Nitrous ERP. O endereço atual permanece válido até a confirmação. Você tem 7 dias para cancelar a alteração enquanto ela estiver pendente.</p><p><a href="` + html.EscapeString(link) + `">Não fui eu — cancelar a alteração</a></p>`}
	}
	return func() {
		s.enviarCodigo(ctx, aviso)
		s.enviarCodigo(ctx, msg)
	}, nil
}

func (s *Service) AlterarCodigoEmail(ctx context.Context, novo, senhaAtual string) (*ConfirmacaoEmail, error) {
	p := authctx.Atual(ctx)
	var msg mail.Msg
	var st *ConfirmacaoEmail
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if novo != "" && !p.EmailNaoConfirmado {
			return apperr.Forbidden("Altere seu e-mail na ficha de funcionário.")
		}
		msg, err = s.editarConfirmacao(ctx, tx, p.TenantID, p.UserID, novo, senhaAtual, false)
		if err != nil {
			return err
		}
		if s.reenvioEmail != nil && msg.Para != "" {
			if retry, ok := s.reenvioEmail.Permitir(ChaveEmail(msg.Para)); !ok {
				return apperr.TooManyRequests("Muitos códigos enviados a este e-mail. Tente novamente mais tarde.", retry)
			}
		}
		st, err = s.estadoEmail(ctx, tx, p.UserID)
		return err
	})
	if err == nil {
		s.enviarCodigo(ctx, msg)
	}
	return st, err
}

func (s *Service) GerenciarTrocaFuncionario(ctx context.Context, tx pgx.Tx, id uuid.UUID, cancelar bool) (func(), error) {
	var uid *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT user_id FROM funcionarios WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&uid)
	if err == pgx.ErrNoRows || (err == nil && uid == nil) {
		return nil, apperr.NotFound("Funcionário com acesso")
	}
	if err != nil {
		return nil, err
	}
	p := authctx.Atual(ctx)
	if p.UserID != *uid {
		if err := ExigirPoderSobreUsuario(ctx, tx, *uid); err != nil {
			return nil, err
		}
	}
	var pendente bool
	if err := tx.QueryRow(ctx, `SELECT email_pendente IS NOT NULL FROM users WHERE id = $1`, *uid).Scan(&pendente); err != nil {
		return nil, err
	}
	if !pendente {
		return nil, apperr.Conflict("Não há alteração de e-mail pendente.")
	}
	msg, err := s.editarConfirmacao(ctx, tx, p.TenantID, *uid, "", "", cancelar)
	if err == nil && cancelar {
		_, err = tx.Exec(ctx, `UPDATE funcionarios SET updated_at=updated_at WHERE id=$1`, id)
	}
	return func() { s.enviarCodigo(ctx, msg) }, err
}

func emailCodigoVencido() error {
	return apperr.Conflict("O código expirou ou já foi usado. Solicite um novo código.")
}

func (s *Service) tokenEmail(finalidade, payload string) string {
	return payload + "." + base64.RawURLEncoding.EncodeToString(s.assinarEmail(finalidade, payload))
}

func (s *Service) lerTokenEmail(ctx context.Context, finalidade, token string) (context.Context, uuid.UUID, bool) {
	partes := strings.Split(token, ".")
	if len(partes) != 4 {
		return ctx, uuid.Nil, false
	}
	payload := strings.Join(partes[:3], ".")
	mac, err := base64.RawURLEncoding.DecodeString(partes[3])
	if err != nil || !s.emailConfere(mac, finalidade, payload) {
		return ctx, uuid.Nil, false
	}
	tid, errT := uuid.Parse(partes[0])
	uid, errU := uuid.Parse(partes[1])
	id, errI := uuid.Parse(partes[2])
	if errT != nil || errU != nil || errI != nil {
		return ctx, uuid.Nil, false
	}
	return atorUsuario(ctx, tid, uid, ""), id, true
}

func (s *Service) CancelarTrocaEmailLink(ctx context.Context, token string) error {
	ctx, id, ok := s.lerTokenEmail(ctx, "cancelar-troca-email", token)
	invalido := apperr.Conflict("O link expirou ou a alteração já foi encerrada.")
	if !ok {
		return invalido
	}
	p := authctx.Atual(ctx)
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var vigente bool
		err := tx.QueryRow(ctx, `SELECT coalesce(email_pendente IS NOT NULL AND email_troca_id = $2
			AND email_troca_expira_em > $3, false) FROM users WHERE id = $1 FOR NO KEY UPDATE`,
			p.UserID, id, s.Now()).Scan(&vigente)
		if err == pgx.ErrNoRows || (err == nil && !vigente) {
			return invalido
		}
		if err != nil {
			return err
		}
		return cancelarTroca(ctx, tx, p.UserID)
	})
}

func (s *Service) ConfirmarEmailLink(ctx context.Context, token, refreshAtual string) error {
	ctx, id, ok := s.lerTokenEmail(ctx, "link-email", token)
	if !ok {
		return emailCodigoVencido()
	}
	_, err := s.confirmarEmail(ctx, "", id, refreshAtual)
	return err
}

func (s *Service) ConfirmarEmailCodigo(ctx context.Context, codigo, refreshAtual string) (Tokens, error) {
	return s.confirmarEmail(ctx, codigo, uuid.Nil, refreshAtual)
}

func (s *Service) revogarSessoesTrocaEmail(ctx context.Context, tx pgx.Tx, p authctx.Principal, refreshAtual string) error {
	familia := p.FamiliaSessao
	if familia == uuid.Nil && refreshAtual != "" {
		err := tx.QueryRow(ctx, `SELECT family_id FROM refresh_tokens WHERE user_id = $1 AND token_hash = $2
			AND expires_at > $3 AND (revoked_at IS NULL OR revoked_at > statement_timestamp())`,
			p.UserID, sha(refreshAtual), s.Now()).Scan(&familia)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = statement_timestamp()
		WHERE user_id = $1 AND family_id <> $2 AND (revoked_at IS NULL OR revoked_at > statement_timestamp())`, p.UserID, familia); err != nil {
		return err
	}
	if err := RevogarMembrosDaPessoa(ctx, tx, p.UserID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE oauth_concessoes SET revoked_at = statement_timestamp() WHERE user_id = $1 AND revoked_at IS NULL`, p.UserID)
	return err
}

// comNomeDoTitular completa o nome de quem age pela própria conta sem sessão (link do e-mail, redefinição de senha), para o
// histórico não mostrar o usuário em branco. Quem já tem nome (a própria sessão ou um administrador) fica como está.
func comNomeDoTitular(ctx context.Context, uid uuid.UUID, nome string) context.Context {
	if p := authctx.Atual(ctx); p.Nome == "" && p.UserID == uid {
		p.Nome = nome
		return authctx.With(ctx, p)
	}
	return ctx
}

func (s *Service) confirmarEmail(ctx context.Context, codigo string, linkID uuid.UUID, refreshAtual string) (Tokens, error) {
	p := authctx.Atual(ctx)
	var tk Tokens
	var recusado error
	var aviso mail.Msg
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// A ficha também trava primeiro o funcionário, depois o usuário.
		// FOR UPDATE: precisa do bloqueio da ficha (não só do id), por isso não usa db.FuncionarioDoUsuario
		if _, err := tx.Exec(ctx, `SELECT id FROM funcionarios WHERE user_id = $1 AND deleted_at IS NULL FOR UPDATE`, p.UserID); err != nil {
			return err
		}
		u, err := s.carregar(ctx, tx, "u.id = $1 FOR NO KEY UPDATE OF u", p.UserID)
		if err == pgx.ErrNoRows {
			return emailCodigoVencido()
		}
		if err != nil {
			return err
		}
		if p.EmailNaoConfirmado && u.emailConfirmado {
			return apperr.EmailNaoConfirmado()
		}
		if !u.ativo || (u.temFunc && !u.funcAtivo) {
			return apperr.Forbidden("Seu acesso está desativado.")
		}
		var id uuid.UUID
		var destino string
		var hash []byte
		var expira time.Time
		var erros int
		err = tx.QueryRow(ctx, `SELECT id, destino, codigo_hash, expira_em, erros FROM email_codigos
			WHERE user_id = $1 AND NOT encerrado`, p.UserID).Scan(&id, &destino, &hash, &expira, &erros)
		if err == pgx.ErrNoRows {
			return emailCodigoVencido()
		}
		if err != nil {
			return err
		}
		if !expira.After(s.Now()) || (linkID != uuid.Nil && id != linkID) {
			return emailCodigoVencido()
		}
		if linkID == uuid.Nil && !s.emailConfere(hash, "codigo-email", id.String()+":"+codigo) {
			erros++
			recusado = apperr.InvalidMsg(fmt.Sprintf("Código incorreto. Restam %d tentativas.", 5-erros))
			if erros == 5 {
				recusado = apperr.Conflict("O código foi informado incorretamente 5 vezes. Solicite um novo código.")
			}
			_, err := tx.Exec(ctx, `UPDATE email_codigos SET erros = $2, encerrado = $3 WHERE id = $1`, id, erros, erros == 5)
			return err
		}
		if err := encerrarCodigo(ctx, tx, p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET email_confirmado = true, email = $2, email_pendente = NULL,
			email_troca_id = NULL, email_troca_expira_em = NULL,
			email_troca_revogou_sessoes = email_troca_revogou_sessoes OR $3
			WHERE id = $1`, p.UserID, destino, destino != u.email); err != nil {
			return translateUnique(err)
		}
		if destino != u.email {
			if err := s.revogarSessoesTrocaEmail(ctx, tx, p, refreshAtual); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE funcionarios SET email = $2, updated_at = now() WHERE user_id = $1 AND deleted_at IS NULL`, p.UserID, destino); err != nil {
				return err
			}
			if err := RevogarLinksSenha(ctx, tx, p.UserID); err != nil {
				return err
			}
			if u.emailConfirmado {
				aviso = mail.Msg{Para: u.email, Assunto: "Seu e-mail de acesso foi alterado", Corpo: "O e-mail de acesso à sua conta do Nitrous ERP foi alterado. Se você não esperava esta alteração, fale com o suporte."}
			}
		}
		// o reenvio do mesmo endereço já confirmado não muda nada e não entra no histórico
		var acao string
		switch {
		case !u.emailConfirmado:
			acao = "email_confirmado"
		case destino != u.email:
			acao = "email_alterado"
		}
		if acao != "" {
			if err := audit.Log(comNomeDoTitular(ctx, p.UserID, u.nome), tx, "usuario", p.UserID, acao, nil); err != nil {
				return err
			}
		}
		if linkID == uuid.Nil && !u.emailConfirmado && p.EmailNaoConfirmado {
			tk, err = s.emitir(ctx, tx, sessao{u.id, u.tenantID, p.LojaID, u.nome, u.perms, u.acessoModos}, uuid.Nil, nil, time.Time{})
		}
		return err
	})
	if err != nil {
		return Tokens{}, err
	}
	s.enviarCodigo(ctx, aviso)
	return tk, recusado
}

// A credencial pendente nunca serve como sessão completa, mesmo depois de confirmar por outro canal.
func (s *Service) sessaoConfirmacao(ctx context.Context, tx pgx.Tx, ss sessao) (Tokens, error) {
	st, err := s.estadoEmail(ctx, tx, ss.userID)
	if err != nil {
		return Tokens{}, err
	}
	now := s.Now()
	c := claims{TenantID: ss.tenantID.String(), LojaID: ss.lojaID.String(), EmailNaoConfirmado: true,
		RegisteredClaims: jwt.RegisteredClaims{Subject: ss.userID.String(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)), Audience: jwt.ClaimStrings{tokens.Aud(tokens.EmailPendente)}}}
	token, err := s.chaves.Assinar(tokens.EmailPendente, c)
	return Tokens{AccessToken: token, ExpiresIn: 3600, ConfirmacaoEmail: st}, err
}

func (s *Service) entrarParaConfirmar(ctx context.Context, ss sessao, anterior usuarioSessao) (Tokens, error) {
	ctx = atorUsuario(ctx, ss.tenantID, ss.userID, ss.nome)
	var tk Tokens
	var msg mail.Msg
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := s.carregar(ctx, tx, "u.id = $1 FOR NO KEY UPDATE OF u", ss.userID)
		if err != nil {
			return err
		}
		if atual.email != anterior.email || atual.senhaHash != anterior.senhaHash || atual.emailConfirmado {
			return apperr.Unauthorized("Entre novamente para continuar.")
		}
		st, err := s.estadoEmail(ctx, tx, ss.userID)
		if err != nil {
			return err
		}
		if s.podeEnviarConfirmacao() {
			msg, err = s.criarCodigo(ctx, tx, ss.tenantID, ss.userID, st.Email, true)
			if e, ok := apperr.As(err); err != nil && (!ok || e.Kind != apperr.KindTooManyRequests) {
				return err
			}
		}
		tk, err = s.sessaoConfirmacao(ctx, tx, ss)
		return err
	})
	if err == nil {
		s.enviarCodigo(ctx, msg)
	}
	return tk, err
}
