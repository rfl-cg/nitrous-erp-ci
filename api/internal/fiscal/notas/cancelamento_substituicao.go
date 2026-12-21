package notas

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
)

const tipoCancelamentoSubstituicao = "cancelamento_substituicao"

// NT 2018.004, §2.7, regras 5P31-20 a 5P31-40 (rejeições 914 a 919).
// A emissão inclui todos os itens no total (indTot=1); a comparação preserva a ordem fiscal.
const substitutaElegivelSQL = `
	n.id <> o.id AND n.chave <> o.chave AND length(n.chave) = 44
	AND left(n.chave, 2) = left(o.chave, 2)
	AND substring(n.chave from 7 for 14) = substring(o.chave from 7 for 14)
	AND n.modelo = 65 AND n.forma_emissao = 9 AND n.status = 'autorizada'
	AND n.deleted_at IS NULL AND n.tenant_id = o.tenant_id
	AND n.loja_id = o.loja_id AND n.ambiente = o.ambiente
	AND (n.transmitindo_desde IS NULL OR n.transmitindo_desde <= now() - interval '3 minutes')
	AND (n.id = o.contingencia_substituta_id OR n.pedido_id = o.pedido_id)
	AND NOT EXISTS (SELECT 1 FROM notas_fiscais outra
		WHERE outra.contingencia_substituta_id = n.id AND outra.id <> o.id)
	AND NOT EXISTS (SELECT 1 FROM nota_eventos e
		WHERE e.substituta_id = n.id AND e.tipo = 'cancelamento_substituicao' AND e.status = 'registrado')
	AND n.emissao > o.emissao AND n.emissao <= o.emissao + interval '2 hours'
	AND n.total = o.total AND n.total_icms = o.total_icms
	AND (coalesce(o.destinatario->>'documento', '') = '' OR (
		n.destinatario->>'documento' = o.destinatario->>'documento'
		AND coalesce(n.destinatario->>'ie', '') = coalesce(o.destinatario->>'ie', '')))
	AND ARRAY(SELECT jsonb_build_array(i.codigo, i.ean, i.descricao, i.ncm, i.cfop, i.unidade,
			round(i.quantidade, 4), round(i.valor_unit, 6), i.subtotal)
		FROM nota_itens i WHERE i.nota_id = n.id ORDER BY i.ordem)
		= ARRAY(SELECT jsonb_build_array(i.codigo, i.ean, i.descricao, i.ncm, i.cfop, i.unidade,
			round(i.quantidade, 4), round(i.valor_unit, 6), i.subtotal)
		FROM nota_itens i WHERE i.nota_id = o.id ORDER BY i.ordem)`

type CancelamentoSubstituicaoInput struct {
	SubstitutaID  uuid.UUID `json:"substituta_id" doc:"NFC-e autorizada que cobriu a mesma operação em contingência offline"`
	Justificativa string    `json:"justificativa" minLength:"15" maxLength:"255"`
}

func (s *Service) CancelarPorSubstituicao(ctx context.Context, id uuid.UUID, in CancelamentoSubstituicaoInput) (NotaFiscal, error) {
	return s.cancelar(ctx, NFCe, id, in.Justificativa, tipoCancelamentoSubstituicao, in.SubstitutaID)
}

func (s *Service) prazoSubstituicao(n NotaFiscal) *time.Time {
	if n.Modelo != NFCe || n.Status != "autorizada" || n.FormaEmissao != 1 || n.AutorizadaEm == nil || len(n.Chave) != 44 {
		return nil
	}
	limite := n.AutorizadaEm.Add(s.prazoEventoCancelamento(NFCe, eventoCancelamentoSubstituicao, n.Chave))
	return &limite
}

func (s *Service) validarSubstituicao(ctx context.Context, tx pgx.Tx, original NotaFiscal, id uuid.UUID, trava bool) (string, error) {
	f := apperr.Fields{}
	if err := confere(ctx, tx, f, "substituta_id", "notas_fiscais", original.ID, id); err != nil {
		return "", err
	}
	if err := f.Err(); err != nil {
		return "", err
	}
	limite := s.prazoSubstituicao(original)
	if limite == nil {
		return "", apperr.InvalidMsg("Só uma NFC-e autorizada emitida em modo normal pode ser cancelada por substituição.")
	}
	if time.Now().After(*limite) {
		return "", apperr.InvalidMsg("O prazo para cancelar por substituição terminou em " + br.DataHoraBREm(*limite) + ".")
	}
	if original.ID == id {
		return "", apperr.InvalidMsg("A NFC-e substituta precisa ser diferente da original.")
	}
	if trava {
		// FOR SHARE mantém a nota estável. A trava consultiva serializa o uso da
		// substituta em eventos concorrentes antes do envio externo.
		var reservada bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(110112, hashtext($1::text))`, id.String()).Scan(&reservada); err != nil {
			return "", err
		}
		if !reservada {
			return "", apperr.Conflict("A NFC-e substituta está em uso. Aguarde e tente novamente.")
		}
	}
	var chave string
	q := `SELECT n.chave FROM notas_fiscais n JOIN notas_fiscais o ON o.id = $2
		WHERE n.id = $1 AND ` + substitutaElegivelSQL
	if trava {
		q += " FOR SHARE OF n NOWAIT"
	}
	err := tx.QueryRow(ctx, q, id, original.ID).Scan(&chave)
	if db.Violou(err, db.PGLockIndisponivel) {
		return "", apperr.Conflict("A NFC-e substituta está em uso. Aguarde e tente novamente.")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.InvalidMsg("Selecione uma NFC-e de contingência autorizada da mesma operação, com os mesmos dados fiscais e ainda disponível para substituição.")
	}
	if err != nil {
		return "", err
	}
	if sefaz.ValidarChave(chave) != nil {
		return "", apperr.InvalidMsg("A chave da NFC-e substituta é inválida.")
	}
	return chave, nil
}
