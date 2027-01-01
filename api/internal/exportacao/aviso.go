package exportacao

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	pmail "nitrous/api/internal/platform/mail"
)

// avisarPronta põe o aviso no sino e manda o e-mail a quem pediu. O e-mail leva só o endereço da tela (não o arquivo nem um link com
// chave): quem baixa precisa estar logado como administrador.
func (s *Service) avisarPronta(ctx context.Context, id uuid.UUID) {
	var nome string
	var tamanho int64
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT nome_arquivo, bytes FROM exportacoes_empresa WHERE id = $1`, id).Scan(&nome, &tamanho)
	}); err != nil {
		slog.ErrorContext(ctx, "exportação da empresa: ler para avisar", "id", id, "erro", err)
		return
	}
	s.publicar(ctx, id, eventos.ExportacaoEmpresaPronta, "Exportação dos dados da empresa", nome)
	st := s.enviarEmail(ctx, id)
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE exportacoes_empresa SET email_status = $2, updated_at = now() WHERE id = $1`, id, st)
		return err
	}); err != nil {
		slog.ErrorContext(ctx, "exportação da empresa: gravar o envio do e-mail", "id", id, "erro", err)
	}
}

// enviarEmail devolve enviado, falhou ou sem_servidor (a empresa não tem por onde enviar e-mail: o sino basta).
func (s *Service) enviarEmail(ctx context.Context, id uuid.UUID) string {
	if !pmail.AtivoPara(ctx, s.mail) {
		return "sem_servidor"
	}
	var email, nome string
	var expira time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT u.email, (SELECT nome FROM tenants WHERE id = app_tenant()), coalesce(e.expira_em, now()) FROM exportacoes_empresa e JOIN users u ON u.id = e.solicitante_id WHERE e.id = $1`, id).Scan(&email, &nome, &expira)
	})
	if err != nil || email == "" {
		return "falhou"
	}
	envio, err := pmail.Preparar(ctx, s.mail)
	if err != nil || envio == nil || !envio.Ativo() {
		return "sem_servidor"
	}
	corpo := "Olá,\n\nA exportação dos dados de " + nome + " ficou pronta. O arquivo ZIP fica disponível por 7 dias (até " + br.DataHoraBRDe(expira.In(brt)) + ").\n\n" +
		"Para baixar, entre no sistema como administrador e abra Configurações › Segurança › Exportar os dados da empresa:\n" + s.appURL + "/configuracoes/seguranca\n\n" +
		"Por segurança, o arquivo não é enviado por e-mail e o download exige o seu login. Se você não solicitou esta exportação, altere a sua senha imediatamente."
	if err := envio.Enviar(ctx, pmail.Msg{Para: email, Assunto: "Exportação dos dados da empresa pronta · " + nome, Corpo: corpo}); err != nil {
		slog.WarnContext(ctx, "exportação da empresa: e-mail não saiu", "id", id, "erro", err)
		return "falhou"
	}
	return "enviado"
}
