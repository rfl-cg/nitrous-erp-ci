package agenda

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/retomada"
	"nitrous/api/internal/platform/texto"
)

// ORC-02: a camada «Retomar» mostra, para o vendedor, o orçamento aberto parado há N dias ou perto da validade (a regra e a
// configuração são do pacote retomada, as mesmas do aviso do sino). Cada orçamento é um item do dia de hoje, somente de leitura, que
// abre o orçamento. Nada é enviado ao cliente. Só aparece quando a empresa liga a rotina (padrão desligado).
type provedorRetomadas struct{}

func (provedorRetomadas) Camada() InfoCamada {
	return InfoCamada{CamadaRetomadas, "Retomar orçamentos", "vendas.orcamentos.ver"}
}

func (provedorRetomadas) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	hoje := br.Hoje()
	if f.De > hoje || f.Ate < hoje {
		return nil, nil // a retomada é do dia de hoje: só aparece quando o intervalo o inclui
	}
	c := &consulta{}
	h := c.Param(hoje) + "::date"
	c.Raw(retomada.Onde)
	c.lojas("p.loja_id", f)
	// «Minhas»: os da pessoa; na «Equipe» com pessoas escolhidas, os delas (sem escolha, todos).
	if quem := retomada.Donos(f.UserID, f.Equipe, f.Pessoas); len(quem) > 0 {
		c.Raw(retomada.DoVendedor(c.Param(quem)))
	}
	rows, err := tx.Query(ctx, `SELECT p.id, coalesce(p.numero_orcamento, 0), p.total, p.loja_id, `+nomeCliente("c")+`, rg.motivo,
			`+h+` - (p.updated_at AT TIME ZONE 'America/Sao_Paulo')::date, p.validade_ate
		FROM pedidos p LEFT JOIN pessoas c ON c.id = p.cliente_id `+retomada.Juncoes(h)+`
		WHERE `+c.where()+` ORDER BY rg.motivo, p.updated_at LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dia := br.DataISOOu(hoje, time.Time{})
	ini, d := diaTodo(dia)
	var out []AgendaItem
	for rows.Next() {
		var id, loja uuid.UUID
		var numero int64
		var total decimal.Decimal
		var cliente, motivo string
		var dias int
		var validade *time.Time
		if err := rows.Scan(&id, &numero, &total, &loja, &cliente, &motivo, &dias, &validade); err != nil {
			return nil, err
		}
		it := AgendaItem{ID: "pedido:" + id.String() + ":retomar", Tipo: "orcamento_retomar", Inicio: ini, DiaTodo: true, Dia: d, Quantidade: 1,
			Total: num.S2(total), Link: "/orcamentos/" + id.String(), LojaID: &loja, OrigemTipo: "pedido", OrigemID: &id}
		it.Titulo = fmt.Sprintf("Retomar orçamento nº %d", numero)
		if cliente != "" {
			it.Titulo += " com " + cliente
		}
		if motivo == retomada.Vencendo && validade != nil {
			it.Subtitulo = "Vale até " + br.DataBRDe(*validade) + " · " + br.Reais(total)
		} else {
			it.Subtitulo = subtituloSemResposta(dias, br.Reais(total))
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// subtituloSemResposta: «Sem resposta há 1 dia · R$ 10,00», «Sem resposta há 7 dias · R$ 10,00».
func subtituloSemResposta(dias int, total string) string {
	return "Sem resposta há " + texto.Plural(dias, "dia", "dias") + " · " + total
}
