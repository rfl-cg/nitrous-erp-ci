package iam

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
)

// Administração do número de WhatsApp da PLATAFORMA (WA-01). Há um número só, do dono do produto, que serve a todas as empresas: por isso
// a conexão fica no ambiente (NITROUS_WHATSAPP_*) e não numa tabela por empresa, e a tela é só de quem administra a plataforma
// (NITROUS_ADMIN_PRODUTO_EMAILS), nunca do administrador de uma empresa. Quem está na lista precisa ter o e-mail confirmado.

// ConfigurarAdminProduto define quem administra a plataforma (e-mails em minúsculas).
func (s *Service) ConfigurarAdminProduto(emails []string) {
	s.adminProduto = emails
	s.adminWhatsAppLim = limite.NovoLimitador(10, time.Minute)
}

// ehAdminPlataforma diz se quem está logado administra a plataforma: usuário (não chave de API) com e-mail confirmado na lista.
func (s *Service) ehAdminPlataforma(ctx context.Context) bool {
	if len(s.adminProduto) == 0 {
		return false
	}
	p, err := s.souUsuario(ctx)
	if err != nil || p.EmailNaoConfirmado {
		return false
	}
	var email string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, p.UserID).Scan(&email)
	}); err != nil {
		return false
	}
	return slices.Contains(s.adminProduto, texto.NormalizarEmail(email))
}

// exigeAdminPlataforma é o único portão das rotas /plataforma/whatsapp: quem não administra a plataforma recebe 404 (a rota não
// existe para ele), como no console do dono do produto.
func (s *Service) exigeAdminPlataforma(ctx context.Context) error {
	if _, err := s.souUsuario(ctx); err != nil {
		return err
	}
	if !s.ehAdminPlataforma(ctx) {
		return apperr.NotFound("recurso")
	}
	return nil
}

// PlataformaPassoInput reconfirma a identidade (step-up) para conectar ou desconectar o número: a senha atual e, com o aplicativo
// autenticador ligado, também o código dele.
type PlataformaPassoInput struct {
	SenhaAtual string `json:"senha_atual" minLength:"1" writeOnly:"true"`
	Codigo     string `json:"codigo,omitempty" required:"false" writeOnly:"true" doc:"Código do aplicativo autenticador; obrigatório se ele estiver ativado"`
}

func (s *Service) passoPlataforma(ctx context.Context, in PlataformaPassoInput) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	if err := s.confirmarSenhaAtual(ctx, p, in.SenhaAtual); err != nil {
		return err
	}
	l, err := s.linhaDe(ctx, p.UserID)
	if err != nil {
		return err
	}
	if l.appLigado {
		if strings.TrimSpace(in.Codigo) == "" {
			return apperr.Invalid(map[string]string{"codigo": "Informe o código do aplicativo autenticador."})
		}
		if _, err := s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, in.Codigo, false); err != nil {
			return err
		}
	}
	return nil
}

// WhatsAppPlataformaEstado é o que a tela da plataforma mostra.
type WhatsAppPlataformaEstado struct {
	Disponivel bool   `json:"disponivel" doc:"Há provedor de WhatsApp configurado (NITROUS_WHATSAPP_PROVEDOR)"`
	Provedor   string `json:"provedor"`
	Situacao   string `json:"situacao" enum:"conectado,conectando,desconectado,ausente,indisponivel" doc:"Estado do número; indisponivel = a Evolution não respondeu"`
	Conectado  bool   `json:"conectado"`
}

// WhatsAppPlataformaQR é o pareamento: a imagem do QR code (data URL PNG) e o código de pareamento, quando houver.
type WhatsAppPlataformaQR struct {
	Situacao string `json:"situacao" enum:"conectado,conectando,desconectado,ausente,indisponivel"`
	Imagem   string `json:"imagem" doc:"data:image/png;base64,...; vazio se já está conectado"`
	Codigo   string `json:"codigo" doc:"Código de pareamento (WhatsApp › Aparelhos conectados › Conectar com número), quando houver"`
}

func (s *Service) conexaoWhatsApp() (whatsapp.Conexao, error) {
	if !s.WhatsAppDisponivel() {
		return nil, apperr.Conflict("O WhatsApp não está configurado neste ambiente (NITROUS_WHATSAPP_PROVEDOR).")
	}
	c, ok := s.codigos.prov.(whatsapp.Conexao)
	if !ok {
		return nil, apperr.Conflict("O provedor de WhatsApp deste ambiente não permite conectar pela tela.")
	}
	return c, nil
}

func (s *Service) EstadoWhatsAppPlataforma(ctx context.Context) (WhatsAppPlataformaEstado, error) {
	if err := s.exigeAdminPlataforma(ctx); err != nil {
		return WhatsAppPlataformaEstado{}, err
	}
	if !s.WhatsAppDisponivel() {
		return WhatsAppPlataformaEstado{Situacao: "desconectado"}, nil
	}
	out := WhatsAppPlataformaEstado{Disponivel: true, Provedor: s.codigos.prov.Nome()}
	cx, cancela := context.WithTimeout(ctx, 10*time.Second)
	defer cancela()
	st, err := s.codigos.prov.Estado(cx)
	if err != nil {
		slog.WarnContext(ctx, "whatsapp: estado indisponível na tela da plataforma", "err", err)
		out.Situacao = "indisponivel"
		return out, nil
	}
	out.Situacao, out.Conectado = st.Situacao, st.Conectado
	return out, nil
}

// ConectarWhatsAppPlataforma cria a instância, se preciso, e devolve o QR code para parear o número.
func (s *Service) ConectarWhatsAppPlataforma(ctx context.Context, in PlataformaPassoInput) (WhatsAppPlataformaQR, error) {
	if err := s.exigeAdminPlataforma(ctx); err != nil {
		return WhatsAppPlataformaQR{}, err
	}
	if err := s.passoPlataforma(ctx, in); err != nil {
		return WhatsAppPlataformaQR{}, err
	}
	con, err := s.conexaoWhatsApp()
	if err != nil {
		return WhatsAppPlataformaQR{}, err
	}
	p, _ := s.souUsuario(ctx)
	if espera, ok := s.adminWhatsAppLim.Permitir(p.UserID.String()); !ok {
		return WhatsAppPlataformaQR{}, apperr.TooManyRequests("Muitos pedidos de QR code. Aguarde um pouco.", espera)
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	qr, err := con.Conectar(cx)
	s.esquecerEstadoWhatsApp()
	if err != nil {
		slog.ErrorContext(ctx, "whatsapp: falha ao pedir o QR code", "err", err)
		return WhatsAppPlataformaQR{}, apperr.Conflict("Não foi possível comunicar com a Evolution API. Confira se o serviço está em funcionamento e tente novamente.")
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error { return auditarDe(ctx, tx, p.UserID, "whatsapp_plataforma_conectar") })
	st, _ := con.Estado(cx)
	return WhatsAppPlataformaQR{Situacao: st.Situacao, Imagem: qr.Imagem, Codigo: qr.Codigo}, nil
}

// DesconectarWhatsAppPlataforma sai do WhatsApp; os códigos passam a ir por e-mail até alguém conectar de novo.
func (s *Service) DesconectarWhatsAppPlataforma(ctx context.Context, in PlataformaPassoInput) error {
	if err := s.exigeAdminPlataforma(ctx); err != nil {
		return err
	}
	if err := s.passoPlataforma(ctx, in); err != nil {
		return err
	}
	con, err := s.conexaoWhatsApp()
	if err != nil {
		return err
	}
	p, _ := s.souUsuario(ctx)
	cx, cancela := context.WithTimeout(ctx, 20*time.Second)
	defer cancela()
	err = con.Desconectar(cx)
	s.esquecerEstadoWhatsApp()
	if err != nil {
		slog.ErrorContext(ctx, "whatsapp: falha ao desconectar", "err", err)
		return apperr.Conflict("Não foi possível desconectar agora. Tente novamente.")
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error { return auditarDe(ctx, tx, p.UserID, "whatsapp_plataforma_desconectar") })
	return nil
}
