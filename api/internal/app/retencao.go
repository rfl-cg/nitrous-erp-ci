package app

import (
	"time"

	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/retencao"
)

// Retencao monta o registro único das rotinas de retenção (DB-01): as dos pacotes donos das tabelas (auditoria,
// idempotência, eventos e os consumidores que limpam os próprios dados, marketing, canais) e as de SQL puro de
// retencao.RegrasSQL. cmd/nitrous liga o agendador com Iniciar; o teste de protegidas e o de isolamento usam o mesmo registro.
func (a *App) Retencao(cfg config.Config, d *db.DB) (*retencao.Registro, error) {
	reg := retencao.NovoRegistro().ComTrava(d)
	rotinas := []retencao.Rotina{
		audit.RotinaRetencao(d, time.Duration(cfg.AuditExpurgoH)*time.Hour),
		acessolog.RotinaRetencao(d, time.Duration(cfg.AcessoLogExpurgoH)*time.Hour), // PERM-27: desligada até NITROUS_ACESSO_LOG_EXPURGO_HORAS
		idempotencia.RotinaRetencao(d),
		a.Marketing.RotinaRetencao(),
		a.Canais.RotinaRetencao(),
		a.IAM.RotinaRetencao(),        // clientes OAuth sem uso (SEG-14)
		a.Plataforma.RotinaRetencao(), // códigos de verificação e operação do WhatsApp (WA-03)
		a.Rotas.RotinaRetencao(),      // pontos de check-in e fotos de visita (LGPD, 12 meses)
		a.EntradaXML.RotinaRetencao(), // e-mails de XML parados (CON-10)
		a.Correio.RotinaRetencao(),    // e-mail da empresa (CD-35)
		a.Vendas.RotinaRetencao(),     // foto da fachada da assinatura do pedido (LX-11, 12 meses)
		a.Mensageria.RotinaRetencao(), // arquivos recebidos nas conversas (L5, 180 dias)
	}
	rotinas = append(rotinas, a.Eventos.RotinasRetencao()...)
	rotinas = append(rotinas, retencao.RotinasSQL(d)...)
	for _, r := range rotinas {
		if err := reg.Registrar(r); err != nil {
			return nil, err
		}
	}
	return reg, nil
}
