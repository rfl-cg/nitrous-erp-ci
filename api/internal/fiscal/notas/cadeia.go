package notas

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
)

// Uma operação de NF-e pode ter mais de um documento: a tentativa normal sem resposta e a(s) nota(s) que a substituíram pelo
// servidor reserva (contingencia_substituta_id). Daqui saem as regras da cadeia inteira: nenhum envio enquanto outra nota dela
// vale (ou, no ambiente normal, pode valer) e um só financeiro, sempre numa nota que vale. A NFC-e (65) fica como antes.

// cadeiaCTE: as NF-e ligadas a $1 (ela, as que substituiu e as substitutas) e as tentativas substituídas da mesma venda,
// transferência ou devolução.
const cadeiaCTE = `WITH RECURSIVE cadeia(id) AS (
	SELECT id FROM notas_fiscais WHERE id = $1 AND modelo = 55
	UNION
	SELECT o.id FROM notas_fiscais n JOIN notas_fiscais o ON o.modelo = 55 AND o.contingencia_substituta_id IS NOT NULL
		AND (o.pedido_id = n.pedido_id OR o.transferencia_id = n.transferencia_id OR o.devolucao_venda_id = n.devolucao_venda_id OR o.devolucao_compra_id = n.devolucao_compra_id)
		WHERE n.id = $1 AND n.modelo = 55
	UNION
	SELECT CASE WHEN x.id = c.id THEN x.contingencia_substituta_id ELSE x.id END
		FROM cadeia c JOIN notas_fiscais x ON x.contingencia_substituta_id = c.id OR (x.id = c.id AND x.contingencia_substituta_id IS NOT NULL)
) `

// elo é outra nota da mesma operação.
type elo struct {
	ID         uuid.UUID
	Numero     int64
	Status     string
	Incerta    bool
	Desde      *time.Time
	Chave      string
	Substituta *uuid.UUID
}

func (e elo) enviando() bool { return e.Desde != nil && time.Since(*e.Desde) < tempoEnvio }

// cadeiaDe lista as outras notas (não excluídas) da operação de «id»; travar as segura até o fim da transação.
func cadeiaDe(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) ([]elo, error) {
	q := cadeiaCTE + `SELECT n.id, n.numero, n.status, n.emissao_incerta, n.transmitindo_desde, coalesce(n.chave, ''), n.contingencia_substituta_id
		FROM notas_fiscais n WHERE n.id IN (SELECT id FROM cadeia) AND n.id <> $1 AND n.deleted_at IS NULL ORDER BY n.id`
	if travar {
		q += ` FOR UPDATE OF n`
	}
	rows, err := tx.Query(ctx, q, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[elo])
}

// travarOrigem segura o documento de origem da NF-e (venda, transferência ou devolução) antes das notas: dois envios da mesma
// operação passam um de cada vez.
func travarOrigem(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var venda, transferencia, devVenda, devCompra *uuid.UUID
	ok, err := db.Opcional(tx.QueryRow(ctx, `SELECT pedido_id, transferencia_id, devolucao_venda_id, devolucao_compra_id FROM notas_fiscais WHERE id = $1 AND modelo = 55`, id),
		&venda, &transferencia, &devVenda, &devCompra)
	if err != nil || !ok {
		return err
	}
	for _, o := range []struct {
		sql string
		id  *uuid.UUID
	}{
		{`SELECT 1 FROM pedidos WHERE id = $1 FOR NO KEY UPDATE`, venda},
		{`SELECT 1 FROM transferencias WHERE id = $1 FOR NO KEY UPDATE`, transferencia},
		{`SELECT 1 FROM devolucoes WHERE id = $1 FOR NO KEY UPDATE`, devVenda},
		{`SELECT 1 FROM devolucoes_compra WHERE id = $1 FOR NO KEY UPDATE`, devCompra},
	} {
		if o.id == nil {
			continue
		}
		if _, err := tx.Exec(ctx, o.sql, *o.id); err != nil {
			return err
		}
	}
	return nil
}

// travarCadeia segura a origem e todas as notas da operação, sempre na mesma ordem: duas ações sobre notas diferentes dela passam
// uma de cada vez, inclusive na nota avulsa, que não tem documento de origem. A nota do servidor reserva vem antes da substituída,
// como no envio e no cancelamento dela (a própria nota e depois a original), para os dois caminhos não se travarem.
func travarCadeia(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	if err := travarOrigem(ctx, tx, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, cadeiaCTE+`SELECT n.id FROM notas_fiscais n WHERE n.id IN (SELECT id FROM cadeia) ORDER BY n.contingencia_substituta_id IS NOT NULL, n.id FOR UPDATE OF n`, id)
	return err
}

// conferirCadeia recusa o envio de «id» quando outra nota da mesma operação está autorizada ou sendo enviada; no envio ao ambiente
// normal, também quando outra ainda não tem conclusão (o servidor reserva é justamente o caminho com a normal sem conclusão).
// Chame depois de travarOrigem e de conferir o acesso à nota.
func conferirCadeia(ctx context.Context, tx pgx.Tx, id uuid.UUID, normal bool) error {
	outras, err := cadeiaDe(ctx, tx, id, true)
	if err != nil {
		return err
	}
	for _, e := range outras {
		switch {
		case e.Status == "autorizada":
			return apperr.Conflict(fmt.Sprintf("A NF-e nº %d desta mesma operação já está autorizada: esta não pode ser transmitida. Se a nº %d não for válida, cancele-a antes.", e.Numero, e.Numero))
		case e.enviando():
			return apperr.Conflict(fmt.Sprintf("A NF-e nº %d desta mesma operação está sendo enviada à SEFAZ. Aguarde o resultado.", e.Numero))
		case normal && e.Incerta:
			return apperr.Conflict(fmt.Sprintf("A NF-e nº %d desta mesma operação ainda não tem conclusão na SEFAZ: consulte a nº %d antes de transmitir esta.", e.Numero, e.Numero))
		}
	}
	return nil
}

// conferirAntecessoras consulta, fora de transação, as notas da operação ainda sem conclusão antes de um envio. No envio normal a
// consulta é a completa (a ausência fica registrada); para o servidor reserva só conclui a autorizada ou denegada. Uma falha não
// para aqui: quem decide é conferirCadeia, sob trava.
func (s *Service) conferirAntecessoras(ctx context.Context, id uuid.UUID, reserva bool) {
	var pendentes []uuid.UUID
	normal := false
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := s.lerNota(ctx, tx, id, NFe) // sem acesso à nota, o caminho principal recusa
		if err != nil {
			return err
		}
		normal = !reserva && n.FormaEmissao == 1
		outras, err := cadeiaDe(ctx, tx, id, false)
		for _, e := range outras {
			if e.Incerta && e.Chave != "" && !e.enviando() && (e.Status == "rascunho" || e.Status == "rejeitada") {
				pendentes = append(pendentes, e.ID)
			}
		}
		return err
	})
	if err != nil {
		return
	}
	for _, p := range pendentes {
		if _, err := s.consultar(ctx, NFe, p, !normal); err != nil {
			slog.WarnContext(ctx, "servidor reserva: consulta da tentativa anterior falhou", "nota", p, "erro", err)
		}
	}
}

// ---------- Financeiro da cadeia ----------

// autorizadaDaCadeia devolve outra nota autorizada da operação (zero se não houver).
func autorizadaDaCadeia(outras []elo) (elo, bool) {
	for _, e := range outras {
		if e.Status == "autorizada" {
			return e, true
		}
	}
	return elo{}, false
}

// moverFinanceiro passa as contas da NF-e avulsa de uma nota para outra da mesma operação, sem recriar nem estornar (a conta
// recebida continua recebida). Devolve se havia o que mover.
func moverFinanceiro(ctx context.Context, tx pgx.Tx, de uuid.UUID, para elo) (bool, error) {
	n, err := financeiro.TransferirOrigem(ctx, tx, "nota", de, para.ID)
	if err != nil || n == 0 {
		return false, err
	}
	return true, audit.Log(ctx, tx, "nota_fiscal", para.ID, "financeiro_recebido_da_cadeia", map[string]any{"de": de, "numero": para.Numero, "lancamentos": n})
}

// liberarFinanceiro cuida das contas de uma nota que deixa de valer (cancelada ou excluída): havendo outra autorizada na operação,
// passam para ela; senão são estornadas, como sempre.
func liberarFinanceiro(ctx context.Context, tx pgx.Tx, modelo int, numero int64, id uuid.UUID) error {
	if modelo == NFe {
		outras, err := cadeiaDe(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if a, ok := autorizadaDaCadeia(outras); ok {
			_, err := moverFinanceiro(ctx, tx, id, a)
			return err
		}
	}
	return EstornarFinanceiro(ctx, tx, modelo, numero, id)
}

// realinharFinanceiro roda quando «id» é autorizada: contas paradas numa nota da operação que não vale passam para ela.
func realinharFinanceiro(ctx context.Context, tx pgx.Tx, id uuid.UUID, numero int64) error {
	outras, err := cadeiaDe(ctx, tx, id, false)
	if err != nil {
		return err
	}
	for _, e := range outras {
		if e.Status == "autorizada" {
			continue
		}
		if _, err := moverFinanceiro(ctx, tx, e.ID, elo{ID: id, Numero: numero}); err != nil {
			return err
		}
	}
	return nil
}

// motivoCadeiaFinanceiro: por que esta NF-e não pode gerar as contas, porque a operação as tem (ou deve ter) em outra nota.
func motivoCadeiaFinanceiro(ctx context.Context, tx pgx.Tx, n NotaFiscal) (string, error) {
	if n.Modelo != NFe {
		return "", nil
	}
	outras, err := cadeiaDe(ctx, tx, n.ID, false)
	if err != nil || len(outras) == 0 {
		return "", err
	}
	for _, e := range outras {
		if _, qtd, err := financeiro.ResumoOrigem(ctx, tx, "nota", e.ID); err != nil {
			return "", err
		} else if qtd > 0 {
			return fmt.Sprintf("O financeiro desta operação está na NF-e nº %d.", e.Numero), nil
		}
	}
	if n.Status == "autorizada" {
		return "", nil
	}
	if a, ok := autorizadaDaCadeia(outras); ok {
		return fmt.Sprintf("A NF-e nº %d desta operação está autorizada: gere o financeiro nela.", a.Numero), nil
	}
	for _, e := range outras {
		if n.SubstitutaID != nil && e.ID == *n.SubstitutaID && e.Status != "cancelada" && e.Status != "inutilizada" && e.Status != "denegada" {
			return fmt.Sprintf("Esta tentativa normal foi substituída: o financeiro é o da NF-e nº %d.", e.Numero), nil
		}
	}
	return "", nil
}
