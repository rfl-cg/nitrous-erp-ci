package iam

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/implantacao"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
)

const (
	// O convite vale mais que o link de "esqueci a senha": a pessoa pode abrir o e-mail só no dia seguinte.
	conviteTTL = 7 * 24 * time.Hour
	// No máximo conviteMaxPorHora convites por empresa por hora: uma conta invadida não vira disparador de e-mail.
	conviteMaxPorHora = 30
)

// pendentePrimeiroAcesso diz se o assistente de boas-vindas deve abrir para este usuário: só o dono da empresa criada
// por "Criar conta", e só até ele concluir ou escolher "Fazer depois".
func pendentePrimeiroAcesso(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (bool, error) {
	var pendente bool
	err := tx.QueryRow(ctx, `SELECT coalesce(primeiro_acesso_user_id = $1 AND primeiro_acesso_em IS NULL, false) FROM tenants WHERE id = app_tenant()`, userID).Scan(&pendente)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return pendente, err
}

type EncerrarPrimeiroAcessoInput struct {
	Acao string `json:"acao" enum:"concluir,dispensar" doc:"concluir: terminou o passo a passo; dispensar: \"Fazer depois\""`
}

// EncerrarPrimeiroAcesso grava que o assistente terminou (ou foi dispensado), para ele não abrir de novo sozinho.
// Só o dono da empresa nova ou quem tem "*" encerra; repetir não muda nada (a primeira ação vale).
func (s *Service) EncerrarPrimeiroAcesso(ctx context.Context, in EncerrarPrimeiroAcessoInput) error {
	p, err := perms.Principal(ctx)
	if err != nil {
		return err
	}
	if in.Acao != "concluir" && in.Acao != "dispensar" {
		return apperr.Invalid(map[string]string{"acao": "Use concluir ou dispensar."})
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var dono *uuid.UUID
		var encerrado bool
		if err := tx.QueryRow(ctx, `SELECT primeiro_acesso_user_id, primeiro_acesso_em IS NOT NULL FROM tenants WHERE id = app_tenant() FOR UPDATE`).Scan(&dono, &encerrado); err != nil {
			return err
		}
		// nada pendente nesta empresa (empresa antiga, ou assistente já encerrado): não há o que gravar
		if dono == nil || encerrado {
			return nil
		}
		if !p.Can("*") && *dono != p.UserID {
			return apperr.Forbidden("Só quem criou a empresa encerra o primeiro acesso.")
		}
		tag, err := tx.Exec(ctx, `UPDATE tenants SET primeiro_acesso_em = now(), primeiro_acesso_acao = $1 WHERE id = app_tenant() AND primeiro_acesso_user_id IS NOT NULL AND primeiro_acesso_em IS NULL`, in.Acao)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return audit.Log(ctx, tx, "empresa", p.TenantID, "primeiro_acesso_"+in.Acao, nil)
	})
}

type RenomearEmpresaInput struct {
	Nome string `json:"nome" minLength:"2" maxLength:"120"`
}

// RenomearEmpresa muda o nome da empresa (o que aparece nos e-mails); o primeiro acesso confirma o nome digitado no cadastro.
func (s *Service) RenomearEmpresa(ctx context.Context, in RenomearEmpresaInput) (string, error) {
	if err := perms.Require(ctx, "config.empresa"); err != nil {
		return "", err
	}
	nome := strings.TrimSpace(in.Nome)
	if n := len([]rune(nome)); n < 2 || n > 120 {
		return "", apperr.Invalid(map[string]string{"nome": "Informe um nome entre 2 e 120 caracteres."})
	}
	if apperr.TemControle(nome) {
		return "", apperr.Invalid(map[string]string{"nome": apperr.MsgControle})
	}
	p := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE tenants SET nome = $1 WHERE id = app_tenant()`, nome); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "empresa", p.TenantID, "renomeada", map[string]string{"nome": nome})
	})
	return nome, err
}

// PrepararConvite cria, na transação de quem cadastrou o usuário, o link de uso único para ele definir a própria senha
// (a mesma tabela e o mesmo resgate do "esqueci a senha"; vale conviteTTL). Devolve a função que envia o e-mail, que o
// chamador roda só depois do commit, para nenhum e-mail sair de um cadastro desfeito. Sem envio ativo, recusa antes de
// criar qualquer coisa: senão o usuário nasceria com um link que ninguém recebe.
func (s *Service) PrepararConvite(ctx context.Context, tx pgx.Tx, userID uuid.UUID, nome, email string) (func(), error) {
	rec := s.senhaEsqueci
	if rec == nil || rec.mail == nil || !rec.mail.Ativo() {
		return nil, apperr.Conflict("convite por e-mail indisponível: configure o envio de e-mails")
	}
	empresa, token, err := s.criarLinkConvite(ctx, tx, rec, userID, map[string]string{"email": email})
	if err != nil {
		return nil, err
	}
	p := authctx.Atual(ctx)
	return func() { rec.enviarConvite(ctx, email, nome, p.Nome, empresa, token) }, nil
}

// ConfigurarConviteWhatsApp liga o convite de funcionário pelo WhatsApp da empresa (ONB-02).
func (s *Service) ConfigurarConviteWhatsApp(m *mensageria.Service) { s.mensagens = m }

// PrepararConviteWhatsApp é o PrepararConvite com o link enviado pelo WhatsApp da empresa, pela fila da mensageria. A
// mensagem é «da equipe»: não vai para a caixa de conversas, a fila não devolve o texto e o relatório do titular (LGPD) o
// omite (origem «convite»). Recusa antes de gravar se o número não serve ou o canal não manda texto a quem não escreveu.
// A função devolvida enfileira depois do commit e devolve o erro, para quem convidou saber que o link não saiu.
func (s *Service) PrepararConviteWhatsApp(ctx context.Context, tx pgx.Tx, userID uuid.UUID, nome, email, numero string) (func() error, error) {
	rec := s.senhaEsqueci
	if rec == nil || s.mensagens == nil {
		return nil, apperr.Conflict("O convite por WhatsApp não está disponível neste servidor.")
	}
	destino, err := whatsapp.Normalizar(numero)
	if err != nil {
		return nil, apperr.Invalid(map[string]string{"acesso.convidar_whatsapp": "Informe um celular com DDD."})
	}
	livre, err := mensageria.EnviaTextoLivre(ctx, tx, mensageria.CanalWhatsApp)
	if err != nil {
		return nil, err
	}
	if !livre {
		return nil, apperr.Invalid(map[string]string{"acesso.convidar_whatsapp": "Conecte o WhatsApp da empresa para convidar por ele (o WhatsApp oficial não envia o primeiro contato). Ou convide por e-mail."})
	}
	empresa, token, err := s.criarLinkConvite(ctx, tx, rec, userID, map[string]string{"email": email, "canal": "whatsapp", "destino": whatsapp.Mascarar(destino)})
	if err != nil {
		return nil, err
	}
	p := authctx.Atual(ctx)
	texto := rec.textoConviteWhatsApp(nome, p.Nome, empresa, email, token)
	return func() error {
		// o pedido pode acabar antes do envio; a fila entrega em segundo plano
		_, err := s.mensagens.Enfileirar(context.WithoutCancel(ctx), mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeEquipe,
			Destino: destino, Texto: texto, Chave: "convite:" + sha(token), Origem: "convite", OrigemID: &userID, Nome: nome})
		if err != nil {
			slog.ErrorContext(ctx, "convite: falha ao enfileirar o WhatsApp", "err", err)
		}
		return err
	}, nil
}

// criarLinkConvite é a parte comum dos dois convites: limite por empresa, link de uso único e auditoria.
func (s *Service) criarLinkConvite(ctx context.Context, tx pgx.Tx, rec *recuperacao, userID uuid.UUID, detalhe map[string]string) (empresa, token string, err error) {
	p := authctx.Atual(ctx)
	if espera, ok := rec.convitesEmpresa.Permitir(p.TenantID.String()); !ok {
		return "", "", apperr.TooManyRequests("Muitos convites enviados em pouco tempo. Aguarde um pouco e tente novamente.", espera)
	}
	if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&empresa); err != nil {
		return "", "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET email_confirmado = false WHERE id = $1`, userID); err != nil {
		return "", "", err
	}
	token = randToken(32)
	if err := gravarLinkSenha(ctx, tx, userID, token, s.Now().Add(conviteTTL), true); err != nil {
		return "", "", err
	}
	// ONB-03: quem entra por convite (e-mail ou WhatsApp) cai no fluxo curto no primeiro acesso
	if err := implantacao.AbrirConvidado(ctx, tx, userID); err != nil {
		return "", "", err
	}
	return empresa, token, audit.Log(ctx, tx, "usuario", userID, "convite_enviado", detalhe)
}

func (r *recuperacao) linkConvite(token string) string {
	return r.appURL + "/redefinir-senha?token=" + url.QueryEscape(token) + "&convite=1"
}

func (r *recuperacao) textoConviteWhatsApp(nome, convidante, empresa, email, token string) string {
	nome, convidante, empresa = apperr.LimpaControle(nome), apperr.LimpaControle(convidante), apperr.LimpaControle(empresa)
	quem := "Você foi convidado"
	if convidante != "" {
		quem = convidante + " convidou você"
	}
	return "Olá, " + nome + "! " + quem + " para usar o Nitrous ERP da empresa " + empresa + ".\n\nCrie sua senha e entre com o e-mail " + texto.MascararEmailASCII(email) + ":\n" +
		r.linkConvite(token) + "\n\nO link vale por 7 dias e só pode ser usado uma vez. Se você não esperava este convite, ignore."
}

// mensagemConvite monta o e-mail do convite. O link nunca vai para o log (nem fora de produção).
func (r *recuperacao) mensagemConvite(para, nome, convidante, empresa, token string) mail.Msg {
	nome, convidante, empresa = apperr.LimpaControle(nome), apperr.LimpaControle(convidante), apperr.LimpaControle(empresa)
	link := r.linkConvite(token)
	quem := "Você foi convidado"
	if convidante != "" {
		quem = convidante + " convidou você"
	}
	corpo := "Olá, " + nome + "!\n\n" +
		quem + " para usar o Nitrous ERP da empresa " + empresa + ". Para escolher a sua senha e entrar, abra o link abaixo:\n\n" +
		link + "\n\n" +
		"O link vale por 7 dias e só pode ser usado uma vez. Se você não esperava este convite, ignore este e-mail.\n"
	return mail.Msg{Para: para, Assunto: "Convite para o Nitrous ERP — " + empresa, Corpo: corpo}
}

// enviarConvite manda o e-mail do convite em segundo plano.
func (r *recuperacao) enviarConvite(ctx context.Context, para, nome, convidante, empresa, token string) {
	msg := r.mensagemConvite(para, nome, convidante, empresa, token)
	r.pendentes.Add(1)
	ctx = context.WithoutCancel(ctx) // o pedido pode acabar antes do envio; os valores (observ, empresa) seguem
	jobs.Go(ctx, "convite: envio do e-mail", func() {
		defer r.pendentes.Done()
		ctx, cancela := context.WithTimeout(ctx, 30*time.Second)
		defer cancela()
		if err := r.mail.Enviar(ctx, msg); err != nil {
			slog.ErrorContext(ctx, "convite: falha ao enviar o e-mail", "err", err)
		}
	})
}

func novoLimitadorConvites() *limite.Limitador {
	return limite.NovoLimitador(conviteMaxPorHora, time.Hour)
}
