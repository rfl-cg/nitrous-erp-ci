package agenda

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/calendario"
	"nitrous/api/internal/platform/br"
)

// FIS-03: a camada «Obrigações» mostra o calendário de obrigações fiscais de cada loja (DAS, PIS/Cofins, IRPJ…) pelo regime
// tributário dela (fiscal_lojas.crt). Somente leitura; as regras, as fontes oficiais e o ajuste para dia útil (antecipa ou prorroga,
// por obrigação) ficam em fiscal/calendario, o mesmo cálculo do cartão do Painel e da ferramenta MCP. Nada é pago nem enviado.
type provedorObrigacoes struct{}

func (provedorObrigacoes) Camada() InfoCamada {
	return InfoCamada{CamadaObrigacoes, "Obrigações", calendario.Permissao}
}

func (provedorObrigacoes) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	lojas, err := calendario.LojasDoAcesso(ctx, tx, f.Lojas, f.FiltrarLojas)
	if err != nil {
		return nil, err
	}
	var out []AgendaItem
	for _, o := range calendario.ParaLojas(lojas, f.De, f.Ate) {
		dia, err := meiaNoite(o.Data)
		if err != nil {
			continue
		}
		ini, d := diaTodo(dia)
		loja := o.LojaID
		// dd/mm/aaaa pelo br.DataBR; a competência fica com mm/aaaa e a data da lei com dd/mm (sem o ano).
		sub := o.Loja + " · competência " + br.DataBR(o.Competencia + "-01")[3:]
		if o.Ajustada {
			sub += fmt.Sprintf(" · a data da lei (%s) não é dia útil", br.DataBR(o.Nominal)[:5])
		}
		out = append(out, AgendaItem{ID: fmt.Sprintf("obrigacao:%s:%s:%s", o.Regra, o.LojaID, o.Competencia), Tipo: "obrigacao_fiscal", Inicio: ini, DiaTodo: true, Dia: d,
			LojaID: &loja, Titulo: o.Titulo + " vence", Subtitulo: sub, Link: "/fiscal/nfe"})
	}
	return out, nil
}
