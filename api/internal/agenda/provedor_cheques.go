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
)

// provedorCheques (CHQ-01) é a camada «Cheques a depositar»: cada dia do intervalo mostra os cheques recebidos que ainda estão na
// carteira e têm bom para naquele dia. Uma consulta só na tabela cheques (nada é copiado para a agenda); agrupa por dia.
type provedorCheques struct{}

func (provedorCheques) Camada() InfoCamada {
	return InfoCamada{CamadaCheques, "Cheques a depositar", "financeiro.cheques.ver"}
}

func (provedorCheques) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.Raw("c.status = 'em_carteira'")
	c.intervalo("c.bom_para", f)
	c.lojas("c.loja_id", f)
	rows, err := tx.Query(ctx, `SELECT c.bom_para, c.id, c.numero, c.loja_id, c.valor, `+nomeCliente("p")+`
		FROM cheques c JOIN pessoas p ON p.id = c.cliente_id
		WHERE `+c.where()+` ORDER BY c.bom_para, c.numero LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type cheque struct {
		id      uuid.UUID
		numero  string
		loja    uuid.UUID
		valor   decimal.Decimal
		cliente string
	}
	porDia := map[string][]cheque{}
	dias := []time.Time{}
	for rows.Next() {
		var dia time.Time
		var x cheque
		if err := rows.Scan(&dia, &x.id, &x.numero, &x.loja, &x.valor, &x.cliente); err != nil {
			return nil, err
		}
		k := dia.Format(time.DateOnly)
		if _, ja := porDia[k]; !ja {
			dias = append(dias, dia)
		}
		porDia[k] = append(porDia[k], x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []AgendaItem
	for _, dia := range dias {
		xs := porDia[dia.Format(time.DateOnly)]
		ini, d := diaTodo(dia)
		soma := decimal.Zero
		for _, x := range xs {
			soma = soma.Add(x.valor)
		}
		it := AgendaItem{Tipo: "cheque_bom_para", Inicio: ini, DiaTodo: true, Dia: d, Quantidade: len(xs), Total: num.S2(soma)}
		if len(xs) == 1 {
			x := xs[0]
			it.ID = "cheque:" + x.id.String()
			it.Titulo = "Depositar cheque nº " + x.numero
			it.Subtitulo = x.cliente + " · " + br.Reais(x.valor)
			it.Link = "/financeiro/cheques?cheque=" + x.id.String()
			it.LojaID = &x.loja
		} else {
			it.ID = "cheques_bom_para:" + d
			it.Titulo = fmt.Sprintf("%d cheques a depositar", len(xs))
			it.Subtitulo = "Total " + br.Reais(soma)
			it.Link = "/financeiro/cheques?de=" + d + "&ate=" + d
		}
		out = append(out, it)
	}
	return out, nil
}
