package iam

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/texto"
)

// Recuperar a senha por código é a alternativa ao link por e-mail. O fluxo seguro e simples: a pessoa digita o e-mail, mostramos sempre a
// mesma mensagem, e SÓ se a conta existe e está ativa enviamos o código: por WhatsApp se ela escolheu esse canal, tem celular
// verificado há mais de «carência» e o número da plataforma está conectado; senão (ou se o WhatsApp falhar) por e-mail, que é tão
// seguro quanto o link. O destino nunca é mostrado nessa tela: quem não provou nada não descobre se há conta nem qual é o celular.

type EsqueciSenhaCodigoInput struct {
	Email string `json:"email" format:"email"`
}

type RedefinirSenhaCodigoInput struct {
	Email  string `json:"email" format:"email"`
	Codigo string `json:"codigo" minLength:"1" maxLength:"12" writeOnly:"true" doc:"Código de 6 dígitos recebido por WhatsApp ou e-mail"`
	Senha  string `json:"senha" minLength:"1" writeOnly:"true" doc:"Pelo menos 8 caracteres"`
}

// EsqueciSenhaCodigo responde sempre igual. Depois dos limites por IP e por e-mail (que contam também e-mails que não existem), responde
// na hora e faz o resto em segundo plano, para o tempo da resposta não revelar o cadastro.
func (s *Service) EsqueciSenhaCodigo(ctx context.Context, in EsqueciSenhaCodigoInput) (EsqueciSenhaOut, error) {
	out := EsqueciSenhaOut{Mensagem: MensagemEsqueciCodigo}
	e := s.codigos
	if e == nil {
		slog.WarnContext(ctx, "recuperação por código: pedido ignorado, o WhatsApp não está configurado")
		return out, nil
	}
	email := texto.NormalizarEmail(in.Email)
	if err := s.limitarIPCodigos(ctx); err != nil {
		return out, err
	}
	if espera, ok := e.esqueciEmail.Permitir(email); !ok {
		return out, apperr.TooManyRequests("Muitos pedidos de código para este e-mail. Aguarde um pouco e tente novamente.", espera)
	}
	s.codigosPendentes.Add(1)
	jobs.Go(ctx, "recuperação por código: envio", func() {
		defer s.codigosPendentes.Done()
		bg, cancela := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
		defer cancela()
		if err := s.enviarCodigoRecuperacao(bg, email); err != nil {
			slog.InfoContext(ctx, "recuperação por código: código não enviado", "motivo", err.Error())
		}
	})
	return out, nil
}

// contaDaRecuperacao acha a conta pelo e-mail e diz se ela pode recuperar a senha por código (conta ativa).
func (s *Service) contaDaRecuperacao(ctx context.Context, email string) (alvo alvoCodigo, pode bool, err error) {
	var ativo bool
	var funcAtivo *bool
	var l linhaCelular
	var numero *string
	var canal *string
	var alterado *time.Time
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT u.id, u.tenant_id, u.nome, u.email, u.ativo, f.ativo, c.numero, c.canal, c.verificado_em, c.alterado_em
			FROM users u LEFT JOIN funcionarios f ON f.user_id = u.id AND f.deleted_at IS NULL
			LEFT JOIN usuario_celular c ON c.user_id = u.id
			WHERE lower(u.email) = $1 LIMIT 1`, email).Scan(&alvo.uid, &alvo.tenant, &alvo.nome, &alvo.email, &ativo, &funcAtivo, &numero, &canal, &l.verificadoEm, &alterado)
	})
	if err != nil {
		if isNotFound(err) || err == pgx.ErrNoRows {
			return alvo, false, nil
		}
		return alvo, false, err
	}
	if !ativo || (funcAtivo != nil && !*funcAtivo) {
		return alvo, false, nil
	}
	if alterado != nil {
		l.alteradoEm = *alterado
	}
	l.canal = canalEmail
	if canal != nil {
		l.canal = *canal
	}
	if numero != nil {
		l.numero = *numero
	}
	l.email, l.nome = alvo.email, alvo.nome
	// o WhatsApp só entra com a carência cumprida; fora isso o código vai por e-mail
	a := s.alvoDe(alvo.tenant, alvo.uid, &l, true)
	alvo.numero = a.numero
	return alvo, true, nil
}

func (s *Service) enviarCodigoRecuperacao(ctx context.Context, email string) error {
	alvo, pode, err := s.contaDaRecuperacao(ctx, email)
	if err != nil {
		return err
	}
	if !pode {
		return apperr.NotFound("conta") // só para o log interno: nada disso chega a quem pediu
	}
	ctx = atorUsuario(ctx, alvo.tenant, alvo.uid, alvo.nome)
	if _, err := s.emitirCodigo(ctx, s.db.SysTx, alvo, codRecuperar, codigoTTL); err != nil {
		return err
	}
	return nil
}

// RedefinirSenhaCodigo troca a senha com o código recebido. Qualquer falha de código (conta inexistente, sem celular, código errado,
// vencido ou esgotado) responde igual. O código só é gasto depois de a senha nova passar na validação; depois disso o fluxo é o mesmo
// do link por e-mail (todas as sessões caem, o bloqueio da verificação em duas etapas sai).
func (s *Service) RedefinirSenhaCodigo(ctx context.Context, in RedefinirSenhaCodigoInput) error {
	e := s.codigos
	if e == nil {
		return codigoErrado()
	}
	f := apperr.Fields{}
	validaSenha(f, "senha", in.Senha)
	if err := f.Err(); err != nil {
		return err
	}
	email := texto.NormalizarEmail(in.Email)
	if err := s.limitarIPCodigos(ctx); err != nil {
		return err
	}
	if espera, ok := e.redefinirEmail.Permitir(email); !ok {
		return apperr.TooManyRequests("Muitas tentativas com este e-mail. Aguarde alguns minutos e tente novamente.", espera)
	}
	alvo, pode, err := s.contaDaRecuperacao(ctx, email)
	if err != nil {
		return err
	}
	nome := alvo.nome
	if !pode {
		return codigoErrado()
	}
	ok, _, err := s.conferirCodigoEnviado(ctx, s.db.SysTx, alvo.tenant, alvo.uid, codRecuperar, in.Codigo)
	if err != nil {
		return err
	}
	if !ok {
		return codigoErrado()
	}
	e.redefinirEmail.Zerar(email)
	// o código vale como o link por e-mail: vira um link de uso imediato e segue o mesmo caminho de redefinição
	token := randToken(32)
	actx := atorUsuario(ctx, alvo.tenant, alvo.uid, nome)
	if err := s.db.Tx(actx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(actx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, alvo.uid); err != nil {
			return err
		}
		if err := RevogarLinksSenha(actx, tx, alvo.uid); err != nil {
			return err
		}
		if _, err := tx.Exec(actx, `INSERT INTO senha_redefinicoes (id, tenant_id, user_id, token_hash, expires_at) VALUES ($1, app_tenant(), $2, $3, $4)`,
			uuid.Must(uuid.NewV7()), alvo.uid, sha(token), s.Now().Add(time.Minute)); err != nil {
			return err
		}
		return audit.Log(actx, tx, "usuario", alvo.uid, "senha_redefinicao_solicitada", map[string]string{"via": "codigo"})
	}); err != nil {
		return err
	}
	return s.redefinirSenha(ctx, RedefinirSenhaInput{Token: token, Senha: in.Senha}, "codigo")
}
