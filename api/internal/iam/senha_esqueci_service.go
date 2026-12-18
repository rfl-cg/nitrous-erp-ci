package iam

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/texto"
)

const (
	// O link de redefinição vale redefinicaoTTL e só uma vez; pedir outro revoga o anterior.
	redefinicaoTTL = time.Hour
	// No máximo esqueciMaxPedidos pedidos por e-mail dentro de esqueciJanela, existindo o cadastro ou não.
	esqueciMaxPedidos = 5
	esqueciJanela     = time.Hour
)

// MensagemEsqueciSenha é a resposta do pedido de link, igual com ou sem cadastro (não revela quem tem conta).
const MensagemEsqueciSenha = "Se o e-mail estiver cadastrado, enviamos um link para redefinir a senha. Ele vale por 1 hora."

// recuperacao reúne o que o "esqueci a senha" precisa além do banco: e-mail, endereço do app e limite por e-mail.
type recuperacao struct {
	mail            mail.Sender
	appURL          string
	logarLink       bool // sem SMTP, fora de produção: o link vai para o log (nunca em produção)
	pedidoEmail     *limite.Limitador
	convitesEmpresa *limite.Limitador // convites por empresa
	pendentes       sync.WaitGroup    // pedidos em segundo plano (os testes esperam por eles)
}

// AguardarRecuperacao espera os pedidos de link que ainda rodam em segundo plano (uso em testes e no desligamento).
func (s *Service) AguardarRecuperacao() {
	s.codigosPendentes.Wait()
	if s.senhaEsqueci != nil {
		s.senhaEsqueci.pendentes.Wait()
	}
}

// ConfigurarRecuperacao liga o envio do link de redefinição. appURL é o endereço público do app web;
// logarLink só deve ser true fora de produção (com o SMTP desligado, o link aparece no log para facilitar o desenvolvimento).
// maxPedidosEmail <= 0 mantém o padrão.
func (s *Service) ConfigurarRecuperacao(m mail.Sender, appURL string, logarLink bool, maxPedidosEmail int) {
	if maxPedidosEmail <= 0 {
		maxPedidosEmail = esqueciMaxPedidos
	}
	s.senhaEsqueci = &recuperacao{mail: m, appURL: strings.TrimRight(appURL, "/"), logarLink: logarLink, pedidoEmail: limite.NovoLimitador(maxPedidosEmail, esqueciJanela), convitesEmpresa: novoLimitadorConvites()}
}

type EsqueciSenhaInput struct {
	Email string `json:"email" format:"email"`
}

type EsqueciSenhaOut struct {
	Mensagem string `json:"mensagem" doc:"Sempre a mesma, exista o e-mail ou não"`
}

// EsqueciSenha responde sempre igual: depois do limite por e-mail (que conta também os e-mails que não existem),
// responde na hora e faz o resto em segundo plano, para o tempo da resposta não revelar o cadastro. Com cadastro
// ativo cria o link (revogando o anterior) e envia o e-mail; sem cadastro, ou com acesso desativado, não faz nada.
func (s *Service) EsqueciSenha(ctx context.Context, in EsqueciSenhaInput) (EsqueciSenhaOut, error) {
	out := EsqueciSenhaOut{Mensagem: MensagemEsqueciSenha}
	rec := s.senhaEsqueci
	email := texto.NormalizarEmail(in.Email)
	if rec == nil {
		slog.Warn("recuperação de senha: não foi possível enviar, o envio não foi configurado")
		return out, nil
	}
	if espera, ok := rec.pedidoEmail.Permitir(email); !ok {
		return out, apperr.TooManyRequests("Muitos pedidos de redefinição para este e-mail. Aguarde um pouco e tente de novo.", espera)
	}
	rec.pendentes.Add(1)
	jobs.Go(ctx, "recuperação de senha: envio", func() {
		defer rec.pendentes.Done()
		bg, cancela := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancela()
		if err := s.criarLinkSenha(bg, email); err != nil {
			slog.Error("recuperação de senha: falha ao criar o link", "err", err)
			observ.Falha(bg, "recuperação de senha: criar o link", err)
		}
	})
	return out, nil
}

// EnviarLinkSenha envia agora o link de redefinição (o mesmo do «esqueci a senha», que também serve de convite) para o e-mail de um
// usuário ativo. Serve ao console do dono (reenviar o convite ao administrador). Sem envio configurado, devolve erro.
func (s *Service) EnviarLinkSenha(ctx context.Context, email string) error {
	if s.senhaEsqueci == nil || s.senhaEsqueci.mail == nil || !s.senhaEsqueci.mail.Ativo() {
		return apperr.Conflict("O envio de e-mails está indisponível.")
	}
	return s.criarLinkSenha(ctx, texto.NormalizarEmail(email))
}

// criarLinkSenha localiza o usuário (leitura entre empresas, como o login) e grava o link e a auditoria como
// nitrous_app, na empresa dele.
func (s *Service) criarLinkSenha(ctx context.Context, email string) error {
	var uid, tid uuid.UUID
	var para, nome string
	var ativo bool
	var funcAtivo *bool
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT u.id, u.tenant_id, u.email, u.nome, u.ativo, f.ativo
			FROM users u LEFT JOIN funcionarios f ON f.user_id = u.id AND f.deleted_at IS NULL
			WHERE lower(u.email) = $1 LIMIT 1`, email).Scan(&uid, &tid, &para, &nome, &ativo, &funcAtivo)
	})
	if err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	if !ativo || (funcAtivo != nil && !*funcAtivo) {
		return nil
	}
	if mail.Invalido(para) {
		return nil // usuário-membro do grupo econômico: o e-mail técnico não recebe link
	}
	token := randToken(32)
	ctx = atorUsuario(ctx, tid, uid, nome)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := gravarLinkSenha(ctx, tx, uid, token, s.Now().Add(redefinicaoTTL), false); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "usuario", uid, "senha_redefinicao_solicitada", nil)
	})
	if err != nil {
		return err
	}
	s.senhaEsqueci.enviarLink(ctx, para, nome, token)
	return nil
}

// gravarLinkSenha grava o link de redefinição (só o hash do token) do usuário, que vale até expira e só uma vez. Trava o usuário
// (sem barrar o INSERT de refresh token): dois pedidos juntos viram um só link válido. convite marca o link do convite (PrepararConvite,
// criação de empresa pelo console), que a tela de senha trata como primeiro acesso.
func gravarLinkSenha(ctx context.Context, tx pgx.Tx, uid uuid.UUID, token string, expira time.Time, convite bool) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, uid); err != nil {
		return err
	}
	if err := RevogarLinksSenha(ctx, tx, uid); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO senha_redefinicoes (id, tenant_id, user_id, token_hash, expires_at, convite) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
		uuid.Must(uuid.NewV7()), uid, sha(token), expira, convite)
	return err
}

func isNotFound(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind == apperr.KindNotFound
}

// RevogarLinksSenha invalida os links de redefinição ainda pendentes do usuário. Quem muda o e-mail, a senha ou o
// acesso de um usuário chama isto na mesma transação: o link pedido antes não pode valer depois.
func RevogarLinksSenha(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE senha_redefinicoes SET revogado_em = now() WHERE user_id = $1 AND usado_em IS NULL AND revogado_em IS NULL`, userID)
	return err
}

// atorUsuario faz o usuário constar como autor do próprio evento nos fluxos anônimos (esqueci e redefinir a senha).
func atorUsuario(ctx context.Context, tid, uid uuid.UUID, nome string) context.Context {
	return authctx.With(ctx, authctx.Principal{TenantID: tid, UserID: uid, Nome: nome, Tipo: "usuario", Canal: "api"})
}

// enviarLink é chamado pelo trabalho em segundo plano da recuperação. O token nunca vai para o log em produção.
func (r *recuperacao) enviarLink(ctx context.Context, para, nome, token string) {
	link := r.appURL + "/redefinir-senha?token=" + url.QueryEscape(token)
	if r.mail == nil || !r.mail.Ativo() {
		slog.Warn("recuperação de senha: não foi possível enviar o e-mail (envio desligado: NITROUS_SMTP_ADDR vazio)")
		if r.logarLink {
			slog.Info("recuperação de senha: link de redefinição (só fora de produção)", "link", link)
		}
		return
	}
	corpo := "Olá, " + nome + "!\n\n" +
		"Recebemos um pedido para redefinir a senha da sua conta no Nitrous ERP. Para escolher uma senha nova, abra o link abaixo:\n\n" +
		link + "\n\n" +
		"O link vale por 1 hora e só pode ser usado uma vez. Se você não pediu isso, ignore este e-mail: a sua senha continua a mesma.\n"
	if err := r.mail.Enviar(ctx, mail.Msg{Para: para, Assunto: "Redefinir a senha do Nitrous ERP", Corpo: corpo}); err != nil && !errors.Is(err, mail.ErrEnderecoSuprimido) {
		slog.Error("recuperação de senha: falha ao enviar o e-mail", "err", err)
	}
}

type RedefinirSenhaInput struct {
	Token string `json:"token" minLength:"1" maxLength:"200" writeOnly:"true"`
	Senha string `json:"senha" minLength:"1" writeOnly:"true" doc:"Pelo menos 8 caracteres"`
}

func tokenRedefinicaoInvalido() error {
	return apperr.Invalid(map[string]string{"token": "Este link expirou ou já foi usado. Peça um novo link em \"Esqueci a senha\"."})
}

// RedefinirSenha troca a senha com o link recebido por e-mail. O link vale uma vez só; ao trocar, todas as sessões do
// usuário caem (refresh tokens e conexões OAuth/MCP) e quem estava bloqueado por tentativas de login volta a poder entrar.
// Os access tokens já emitidos valem até expirar (15 min), como na troca de senha feita pelo administrador.
// O Argon2id roda fora da transação, só depois de o link passar numa conferência barata.
func (s *Service) RedefinirSenha(ctx context.Context, in RedefinirSenhaInput) error {
	return s.redefinirSenha(ctx, in, "esqueci_a_senha")
}

// redefinirSenha é o RedefinirSenha com o canal (e-mail ou WhatsApp) que consta na auditoria.
func (s *Service) redefinirSenha(ctx context.Context, in RedefinirSenhaInput, via string) error {
	f := apperr.Fields{}
	validaSenha(f, "senha", in.Senha)
	if err := f.Err(); err != nil {
		return err
	}
	th := sha(in.Token)
	// só a leitura token -> (empresa, usuário) roda como nitrous_sys, pela função app_senha_link; o resto, como nitrous_app
	var uid, tid uuid.UUID
	var expira time.Time
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, user_id, expires_at FROM app_senha_link($1)`, th).Scan(&tid, &uid, &expira)
	})
	if err != nil && !isNotFound(err) {
		return err
	}
	if err != nil || !expira.After(s.Now()) {
		return tokenRedefinicaoInvalido()
	}
	novoHash, err := HashSenha(ctx, in.Senha)
	if err != nil {
		return err
	}
	var email string
	ctx = atorUsuario(ctx, tid, uid, "")
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// o usuário é travado antes do link (mesma ordem do pedido de link e da troca de senha)
		u, err := s.carregar(ctx, tx, "u.id = $1 FOR NO KEY UPDATE OF u", uid)
		if err != nil {
			return tokenRedefinicaoInvalido()
		}
		if !u.ativo || (u.temFunc && !u.funcAtivo) {
			return apperr.Unauthorized("Seu acesso está desativado. Fale com o administrador.")
		}
		tag, err := tx.Exec(ctx, `UPDATE senha_redefinicoes SET usado_em = now()
			WHERE token_hash = $1 AND user_id = $2 AND usado_em IS NULL AND revogado_em IS NULL AND expires_at > $3`, th, uid, s.Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return tokenRedefinicaoInvalido() // outro pedido usou ou revogou o link enquanto o Argon2id rodava
		}
		if err := tx.QueryRow(ctx, `UPDATE users SET senha_hash = $2, email_confirmado = true WHERE id = $1 RETURNING email`, uid, novoHash).Scan(&email); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND (revoked_at IS NULL OR revoked_at > now())`, uid); err != nil {
			return err
		}
		if err := RevogarMembrosDaPessoa(ctx, tx, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE oauth_concessoes SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, uid); err != nil {
			return err
		}
		// recuperar a senha destrava a verificação em duas etapas bloqueada por excesso de tentativas
		if err := liberarDuasEtapas(ctx, tx, uid, false); err != nil {
			return err
		}
		// A recuperação pelo endereço atual encerra qualquer troca iniciada antes da nova senha.
		if !u.emailConfirmado || u.emailPendente {
			if err := cancelarTroca(ctx, tx, uid); err != nil {
				return err
			}
		}
		// qualquer outro link pendente deste usuário deixa de valer
		if err := RevogarLinksSenha(ctx, tx, uid); err != nil {
			return err
		}
		return audit.Log(atorUsuario(ctx, tid, uid, u.nome), tx, "usuario", uid, "senha_redefinida", map[string]string{"via": via})
	})
	if err != nil {
		return err
	}
	s.loginFalha.ZerarEmail(email)
	return nil
}
