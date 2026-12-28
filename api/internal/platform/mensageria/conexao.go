package mensageria

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/whatsapp"
)

// ConexaoWhatsApp é o estado do número da empresa no provedor e, ao conectar, o QR code para parear.
type ConexaoWhatsApp struct {
	Provedor  string `json:"provedor"`
	Situacao  string `json:"situacao" enum:"conectado,conectando,desconectado,ausente,indisponivel" doc:"indisponivel: o provedor do canal não conecta número (ex.: provedor de teste) ou o canal ainda não existe"`
	Conectado bool   `json:"conectado"`
	QRImagem  string `json:"qr_imagem,omitempty" required:"false" doc:"data:image/png;base64,... (apenas ao conectar)"`
	QRCodigo  string `json:"qr_codigo,omitempty" required:"false" doc:"Código de pareamento, quando o provedor informa"`
}

func (s *Service) canalControle(ctx context.Context) (*canalInterno, ControleInstancia, error) {
	var c *canalInterno
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		c, err = canalDoTipo(ctx, tx, CanalWhatsApp)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if c == nil || c.provedor == "" {
		return nil, nil, apperr.Conflict("Configure o canal de WhatsApp (escolha o provedor) antes de conectar o número.")
	}
	s.mu.RLock()
	ctrl := s.controles[c.provedor]
	s.mu.RUnlock()
	return c, ctrl, nil
}

// EstadoConexao consulta o provedor (sem mexer em nada).
func (s *Service) EstadoConexao(ctx context.Context) (ConexaoWhatsApp, error) {
	if err := s.exigirVer(ctx); err != nil {
		return ConexaoWhatsApp{}, err
	}
	var c *canalInterno
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		c, e = canalDoTipo(ctx, tx, CanalWhatsApp)
		return e
	})
	if err != nil {
		return ConexaoWhatsApp{}, err
	}
	if c == nil {
		return ConexaoWhatsApp{Situacao: "indisponivel"}, nil
	}
	s.mu.RLock()
	ctrl := s.controles[c.provedor]
	s.mu.RUnlock()
	if ctrl == nil || c.instancia == "" {
		return ConexaoWhatsApp{Provedor: c.provedor, Situacao: "indisponivel"}, nil
	}
	est, err := ctrl.EstadoInstancia(ctx, c.instancia)
	if err != nil {
		return ConexaoWhatsApp{}, apperr.Conflict("O servidor de WhatsApp não respondeu agora. Tente novamente em instantes.")
	}
	return ConexaoWhatsApp{Provedor: c.provedor, Situacao: est.Situacao, Conectado: est.Conectado}, nil
}

// Conectar cria a instância da empresa se preciso, deixa o webhook das mensagens recebidas configurado e devolve o QR code.
func (s *Service) Conectar(ctx context.Context) (ConexaoWhatsApp, error) {
	if err := s.exigir(ctx); err != nil {
		return ConexaoWhatsApp{}, err
	}
	c, ctrl, err := s.canalControle(ctx)
	if err != nil {
		return ConexaoWhatsApp{}, err
	}
	if ctrl == nil || c.instancia == "" {
		return ConexaoWhatsApp{}, apperr.Conflict("Este provedor não conecta número. Escolha o provedor «Evolution API».")
	}
	if ok, espera := s.limConectar.permitir(authctx.Atual(ctx).TenantID, s.agora()); !ok {
		return ConexaoWhatsApp{}, apperr.TooManyRequests("Muitos pedidos de conexão em pouco tempo. Aguarde alguns minutos e tente novamente.", espera)
	}
	novo, err := s.reservarInstancia(ctx, c.id)
	if err != nil {
		return ConexaoWhatsApp{}, err
	}
	qr, err := ctrl.ConectarInstancia(ctx, c.instancia)
	if err != nil {
		if novo {
			s.desfazerReserva(ctx, c.id)
		}
		return ConexaoWhatsApp{}, apperr.Conflict("O servidor de WhatsApp não respondeu agora. Tente novamente em instantes.")
	}
	est, err := ctrl.EstadoInstancia(ctx, c.instancia)
	if err != nil {
		est = whatsapp.Estado{Situacao: "conectando"}
	}
	_ = s.db.TxRegistrando(ctx, "mensageria.auditar_conexao", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "canal_mensagem", c.id, "conexao_pedida", map[string]any{"tipo": c.tipo})
	})
	return ConexaoWhatsApp{Provedor: c.provedor, Situacao: est.Situacao, Conectado: est.Conectado, QRImagem: qr.Imagem, QRCodigo: qr.Codigo}, nil
}

// Desconectar sai do WhatsApp (a instância fica, pronta para um novo QR).
func (s *Service) Desconectar(ctx context.Context) (ConexaoWhatsApp, error) {
	if err := s.exigir(ctx); err != nil {
		return ConexaoWhatsApp{}, err
	}
	c, ctrl, err := s.canalControle(ctx)
	if err != nil {
		return ConexaoWhatsApp{}, err
	}
	if ctrl == nil || c.instancia == "" {
		return ConexaoWhatsApp{}, apperr.Conflict("Este provedor não conecta número.")
	}
	if err := ctrl.DesconectarInstancia(ctx, c.instancia); err != nil {
		return ConexaoWhatsApp{}, apperr.Conflict("O servidor de WhatsApp não respondeu agora. Tente novamente em instantes.")
	}
	// o número já saiu no provedor: se a gravação falhar, fica registrada e a tela continua mostrando o estado do provedor
	_ = s.db.TxRegistrando(ctx, "mensageria.marcar_desconectado", func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE msg_canais SET desconectado_em = coalesce(desconectado_em, now()) WHERE id = $1`, c.id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_mensagem", c.id, "desconectado", map[string]any{"tipo": c.tipo})
	})
	return ConexaoWhatsApp{Provedor: c.provedor, Situacao: "desconectado"}, nil
}
