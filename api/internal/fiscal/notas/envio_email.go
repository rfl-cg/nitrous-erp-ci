package notas

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

// Envio de documento fiscal por e-mail e o histórico em nota_envios: o mesmo motor serve a NF-e/NFC-e (notas_fiscais) e à NFS-e
// (notas_servico, pacote notasservico). Quem monta a mensagem e os anexos é o chamador; aqui ficam a conferência do endereço e do
// SMTP, o envio fora de transação e o registro (enviado ou falhou) com a auditoria.

// AlvoEnvio diz a que documento o envio pertence.
type AlvoEnvio struct {
	ID       uuid.UUID
	Servico  bool   // true: NFS-e (nota_servico_id); false: NF-e/NFC-e (nota_id)
	Entidade string // entidade da auditoria
}

func (a AlvoEnvio) coluna() string {
	if a.Servico {
		return "nota_servico_id"
	}
	return "nota_id"
}

// EnvioPronto confere que o SMTP da empresa está ligado e que o endereço é válido, e devolve o envio configurado.
func (s *Service) EnvioPronto(ctx context.Context, para string) (string, pmail.Sender, error) {
	envio := s.configEmissao().Mail
	if !pmail.AtivoPara(ctx, envio) {
		return "", nil, apperr.InvalidMsg("O envio de e-mail não está configurado neste servidor.")
	}
	para, ok := texto.EnderecoEmail(para)
	if !ok {
		return "", nil, apperr.Invalid(map[string]string{"para": "Informe um e-mail válido."})
	}
	return para, envio, nil
}

// EnviarERegistrar envia a mensagem (sem transação aberta: o SMTP pode demorar) e grava o resultado no histórico do documento.
// Falha de envio fica registrada como «falhou» e volta como erro.
func (s *Service) EnviarERegistrar(ctx context.Context, alvo AlvoEnvio, para string, envio pmail.Sender, msg pmail.Msg, anexos []string) (EnvioNota, error) {
	erroEnvio := envio.Enviar(ctx, msg)
	status, erro := "enviado", ""
	if erroEnvio != nil {
		status, erro = "falhou", limpa(erroEnvio.Error(), 300)
	}
	var out EnvioNota
	bg := context.WithoutCancel(ctx)
	err := s.db.Tx(bg, func(tx pgx.Tx) error {
		eid := novoID()
		if _, err := tx.Exec(bg, `INSERT INTO nota_envios (id, tenant_id, `+alvo.coluna()+`, canal, destino, assunto, anexos, status, erro, ator_nome) VALUES ($1, app_tenant(), $2, 'email', $3, $4, $5, $6, $7, $8)`,
			eid, alvo.ID, para, msg.Assunto, anexos, status, erro, authctx.Atual(bg).Nome); err != nil {
			return err
		}
		if err := audit.Log(bg, tx, alvo.Entidade, alvo.ID, "enviada_por_email", map[string]any{"para": para, "status": status}); err != nil {
			return err
		}
		out = EnvioNota{ID: eid, Canal: "email", Destino: para, Assunto: msg.Assunto, Anexos: anexos, Status: status, Erro: erro, AtorNome: authctx.Atual(bg).Nome, CriadoEm: time.Now()}
		return nil
	})
	if err != nil {
		return EnvioNota{}, err
	}
	if out.Status == "falhou" {
		return out, apperr.InvalidMsg("O e-mail não foi enviado: " + out.Erro + ".")
	}
	return out, nil
}

// EnviosDoDocumento lista o histórico de envios (mais recentes primeiro) dentro da transação do chamador.
func EnviosDoDocumento(ctx context.Context, tx pgx.Tx, alvo AlvoEnvio) ([]EnvioNota, error) {
	out := []EnvioNota{}
	rows, err := tx.Query(ctx, `SELECT id, canal, destino, assunto, anexos, status, erro, ator_nome, created_at FROM nota_envios WHERE `+alvo.coluna()+` = $1 ORDER BY created_at DESC LIMIT 100`, alvo.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e EnvioNota
		if err := rows.Scan(&e.ID, &e.Canal, &e.Destino, &e.Assunto, &e.Anexos, &e.Status, &e.Erro, &e.AtorNome, &e.CriadoEm); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
