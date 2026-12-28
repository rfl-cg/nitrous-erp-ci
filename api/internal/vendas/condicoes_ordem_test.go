package vendas

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/db"
)

// ROB-78: CondicoesPedido percorria um `map` (ordem sorteada a cada chamada). Com os quatro filtros ao mesmo tempo, o texto do SQL e os
// argumentos agora são sempre os da ordem cliente, vendedor, centro de custo e canal.
func TestCondicoesPedidoOrdemFixa(t *testing.T) {
	const (
		cli = "11111111-1111-1111-1111-111111111111"
		ven = "22222222-2222-2222-2222-222222222222"
		cc  = "33333333-3333-3333-3333-333333333333"
		can = "44444444-4444-4444-4444-444444444444"
	)
	fl := FiltroPedidos{ClienteID: cli, VendedorID: ven, CentroCustoID: cc, CanalID: can, Tipo: "venda"}
	want := "true AND p.cliente_id = $1 AND p.vendedor_id = $2 AND p.centro_custo_id = $3 AND p.canal_id = $4 AND p.tipo = $5" +
		fmt.Sprint([]any{uuid.MustParse(cli), uuid.MustParse(ven), uuid.MustParse(cc), uuid.MustParse(can), "venda"})
	for i := 0; i < 100; i++ {
		c := db.NovasCondicoes("true")
		CondicoesPedido(fl, c.Add)
		if got := strings.Join(c.Onde, " AND ") + fmt.Sprint(c.Args); got != want {
			t.Fatalf("chamada %d: %q, queria %q", i, got, want)
		}
	}
}
