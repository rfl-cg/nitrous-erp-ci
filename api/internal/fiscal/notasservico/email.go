package notasservico

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fiscal/danfse"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
)

// maxEnviosPorHora limita os envios por documento (contra repetição acidental e uso do SMTP da empresa como disparador).
// Conta todas as linhas do histórico, inclusive as que falharam. A conferência é feita antes do envio, sem trava: envios
// simultâneos do mesmo documento podem passar um pouco do limite (no máximo o número de requisições concorrentes).
const maxEnviosPorHora = 5

func alvoEnvio(id uuid.UUID) notas.AlvoEnvio {
	return notas.AlvoEnvio{ID: id, Servico: true, Entidade: "nota_servico"}
}

// Envios lista o histórico de envios por e-mail da NFS-e (o mesmo nota_envios da NF-e).
func (s *Service) Envios(ctx context.Context, id uuid.UUID) ([]notas.EnvioNota, error) {
	if err := perms.Require(ctx, "fiscal.nfse.ver"); err != nil {
		return nil, err
	}
	var out []notas.EnvioNota
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.lerNota(ctx, tx, id, false); err != nil {
			return err
		}
		var err error
		out, err = notas.EnviosDoDocumento(ctx, tx, alvoEnvio(id))
		return err
	})
	return out, err
}

// EnviarEmail manda a NFS-e aprovada ao tomador: link da consulta pública e, por padrão, o PDF do DANFSe e o XML. A montagem do
// envio, o SMTP e o histórico são os da NF-e (notas.EnviarERegistrar). Cada envio é registrado, inclusive o segundo ao mesmo
// endereço (reenvio).
func (s *Service) EnviarEmail(ctx context.Context, id uuid.UUID, in notas.EnvioEmailInput) (notas.EnvioNota, error) {
	// Mandar a nota a um cliente é ato de quem emite ou edita notas, não de quem só consulta (a listagem segue com «ver»).
	if err := perms.Require(ctx, "fiscal.nfse.emitir|fiscal.nfse.editar"); err != nil {
		return notas.EnvioNota{}, err
	}
	para, envio, err := s.fiscal.EnvioPronto(ctx, in.Para)
	if err != nil {
		return notas.EnvioNota{}, err
	}
	var n NotaServico
	var msg pmail.Msg
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if n, err = s.lerNota(ctx, tx, id, false); err != nil {
			return err
		}
		if n.Status != Aprovada {
			return apperr.Conflict("Só uma NFS-e aprovada pode ser enviada por e-mail.")
		}
		var recentes int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM nota_envios WHERE nota_servico_id = $1 AND created_at > now() - interval '1 hour'`, id).Scan(&recentes); err != nil {
			return err
		}
		if recentes >= maxEnviosPorHora {
			return apperr.TooManyRequests(fmt.Sprintf("Esta NFS-e já foi enviada por e-mail %d vezes na última hora. Tente de novo mais tarde.", maxEnviosPorHora), time.Hour)
		}
		cfg, err := s.lerConfig(ctx, tx, n.LojaID, false)
		if err != nil {
			return err
		}
		numero := n.NumeroNFSe
		if numero == "" {
			numero = strconv.FormatInt(n.Numero, 10)
		}
		assunto := strings.TrimSpace(in.Assunto)
		if assunto == "" {
			assunto = fmt.Sprintf("NFS-e Nº %s · %s", numero, cfg.Empresa.RazaoSocial)
		}
		corpo := strings.TrimSpace(in.Mensagem)
		if corpo == "" {
			nome := "cliente"
			if n.Tomador != nil && n.Tomador.Nome != "" {
				nome = n.Tomador.Nome
			}
			corpo = fmt.Sprintf("Olá, %s.\nSegue a NFS-e Nº %s, emitida em %s, no valor de R$ %s.", nome, numero, br.DataBRDe(n.Emissao.In(brt)), br.Virgula(n.Totais.Liquido))
		}
		if n.Chave != "" {
			corpo += "\n\nConsulte a NFS-e pelo link: " + danfse.URLConsulta(n.Chave)
		}
		msg = cadastros.EmailComLogo(ctx, tx, s.arquivos, n.LojaID, pmail.Msg{Para: para, Assunto: assunto, Corpo: corpo})
		return nil
	})
	if err != nil {
		return notas.EnvioNota{}, err
	}
	anexos := []string{}
	if in.AnexarXML == nil || *in.AnexarXML {
		dados, nome, err := s.XML(ctx, id)
		if err != nil {
			return notas.EnvioNota{}, err
		}
		msg.Anexos = append(msg.Anexos, pmail.Anexo{Nome: nome, Tipo: "application/xml", Dados: dados})
		anexos = append(anexos, nome)
	}
	if in.AnexarPDF == nil || *in.AnexarPDF {
		dados, nome, err := s.danfsePDF(ctx, id)
		if err != nil {
			return notas.EnvioNota{}, err
		}
		msg.Anexos = append(msg.Anexos, pmail.Anexo{Nome: nome, Tipo: notas.MIMEPDF, Dados: dados})
		anexos = append(anexos, nome)
	}
	return s.fiscal.EnviarERegistrar(ctx, alvoEnvio(id), para, envio, msg, anexos)
}
