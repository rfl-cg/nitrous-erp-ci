package notificacoes

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/retomada"
	pt "nitrous/api/internal/platform/texto"
)

// montarOrcamentoParado (ORC-02): avisa só o vendedor do orçamento que passou de N dias sem resposta ou que está perto da validade.
// O aviso só diz o que fazer; nada é enviado ao cliente. Se, entre o evento e a entrega, o orçamento virou venda, foi perdido ou
// excluído, o aviso não é criado.
func montarOrcamentoParado(ctx context.Context, tx pgx.Tx, e eventos.EventoSistema, c map[string]any, p pronto) (pronto, bool, error) {
	dono := uuidDe(c, "vendedor_user_id")
	if dono == nil {
		return p, false, nil // sem vendedor nem criador: não há a quem avisar (e avisar todos seria ruído)
	}
	var nome string
	var aberto bool
	err := tx.QueryRow(ctx, `SELECT p.etapa = 'orcamento' AND p.deleted_at IS NULL AND p.motivo_perda_id IS NULL,
			coalesce(nullif(c.nome, ''), nullif(c.razao_social, ''), '')
		FROM pedidos p LEFT JOIN pessoas c ON c.id = p.cliente_id WHERE p.id = $1`, e.AgregadoID).Scan(&aberto, &nome)
	if err == pgx.ErrNoRows || (err == nil && !aberto) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	p.aviso, p.so = OrcamentoParado, []uuid.UUID{*dono}
	p.link = "/orcamentos/" + e.AgregadoID.String()
	titulo := fmt.Sprintf("Retomar orçamento nº %d", inteiro(c, "numero"))
	if nome != "" {
		titulo += " com " + nome
	}
	p.titulo = titulo
	valor := ""
	if v := txt(c, "total"); v != "" {
		valor = " (R$ " + br.Moeda(v) + ")"
	}
	dias := inteiro(c, "dias")
	if txt(c, "motivo") == retomada.Vencendo {
		p.texto = "A validade termina " + emDias(dias) + valor + ". Abra o orçamento e fale com o cliente; nada foi enviado a ele."
	} else {
		p.texto = fmt.Sprintf("Sem resposta há %s%s. Abra o orçamento e fale com o cliente; nada foi enviado a ele.", pt.Plural(dias, "dia", "dias"), valor)
	}
	return p, true, nil
}
