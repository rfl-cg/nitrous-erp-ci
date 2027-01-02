package iam

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
)

// O código enviado como segundo fator na entrada: só depois de a senha estar certa (o desafio assinado do login prova isso). Por isso aqui
// o destino mascarado já pode aparecer. O código gasta as mesmas tentativas e bloqueios do código do aplicativo (tentativa).

// codigoServeDeSegundoFator confere, na transação, que a pessoa pode usar o código enviado agora: ligado, com por onde receber e grupo
// que não exige aplicativo.
func (s *Service) codigoServeDeSegundoFator(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (*linhaCelular, error) {
	l, err := carregarCelular(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	if l.codigo2fa == nil || l.appExige || l.appLigado || prontoParaCodigo(l) != nil || !s.CodigosDisponivel() {
		return nil, apperr.Conflict("O código por WhatsApp ou e-mail não está disponível para esta conta. Use o aplicativo autenticador.")
	}
	return l, nil
}

// destinoDaEntrada é o destino mascarado que a tela de entrada mostra (a rota decide o canal na hora de enviar).
func (s *Service) destinoDaEntrada(l *linhaCelular) (canal, destino string) {
	if a := s.alvoDe(uuid.Nil, uuid.Nil, l, false); a.numero != "" {
		return canalWhatsApp, whatsapp.Mascarar(a.numero)
	}
	return canalEmail, texto.MascararEmail(l.email)
}

// EnviarCodigoEntrada manda o código de entrada pelo canal escolhido de quem acertou a senha (e por e-mail se o WhatsApp falhar).
func (s *Service) EnviarCodigoEntrada(ctx context.Context, desafio string) (CodigoEnvioOut, error) {
	d, err := s.lerDesafio(desafio, tipoDesafioCodigo)
	if err != nil {
		return CodigoEnvioOut{}, err
	}
	if err := s.limitarIPCodigos(ctx); err != nil {
		return CodigoEnvioOut{}, err
	}
	var l *linhaCelular
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := s.desafioVivo(ctx, tx, d); err != nil {
			return err
		}
		var e error
		l, e = s.codigoServeDeSegundoFator(ctx, tx, d.uid)
		return e
	}); err != nil {
		return CodigoEnvioOut{}, err
	}
	r, err := s.emitirCodigo(ctx, s.db.SysTx, s.alvoDe(d.tenant, d.uid, l, false), codEntrada, codigoTTLEntrada)
	if err != nil {
		return CodigoEnvioOut{}, erroCodigo(err)
	}
	return envioOut(r, codigoTTLEntrada), nil
}

// verificarCodigoEntrada confere o código por WhatsApp da entrada; o erro conta nos mesmos limites do código do aplicativo.
func (s *Service) verificarCodigoEntrada(ctx context.Context, d *desafioInfo, codigo string) error {
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, e := s.codigoServeDeSegundoFator(ctx, tx, d.uid)
		return e
	}); err != nil {
		return err
	}
	return s.tentativa(ctx, s.db.SysTx, d.tenant, d.uid, true, func() (bool, error) {
		ok, _, err := s.conferirCodigoEnviado(ctx, s.db.SysTx, d.tenant, d.uid, codEntrada, codigo)
		return ok, err
	})
}

// conferirCodigoDaConta confere, com a sessão aberta, um código enviado por EnviarCodigoConfirmacao (prova do OAuth do MCP).
func (s *Service) conferirCodigoDaConta(ctx context.Context, tenant, uid uuid.UUID, codigo string) error {
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := s.codigoServeDeSegundoFator(ctx, tx, uid)
		return e
	}); err != nil {
		return err
	}
	return s.tentativa(ctx, s.db.Tx, tenant, uid, false, func() (bool, error) {
		ok, _, err := s.conferirCodigoEnviado(ctx, s.db.Tx, tenant, uid, codConfirmar, codigo)
		return ok, err
	})
}

// CodigosDisponivelOut diz o que o ambiente envia: o código por e-mail sempre; por WhatsApp só com provedor.
type CodigosDisponivelOut struct {
	Disponivel bool `json:"disponivel" doc:"Os códigos (recuperar a senha, segundo fator) estão ativados"`
	WhatsApp   bool `json:"whatsapp" doc:"Há WhatsApp neste ambiente"`
}
