package aprovacaomcp

// custo-58: o pedido de um agente sobre uma compra traz preços nos argumentos, no «antes e depois» e no resultado. Quem tem o campo
// «custo» oculto revisa sem eles. Só na saída: a execução usa os argumentos originais.

import (
	"context"
	"strings"

	"nitrous/api/internal/platform/acesso"
)

// valoresDaCompra são as chaves com dinheiro nas ferramentas de compra (custo_unit já sai por ser custo).
var valoresDaCompra = []string{"valor", "valor_unit", "frete", "impostos", "desconto", "total", "subtotal", "total_itens", "rateio", "abatido", "a_receber", "ja_devolvido"}

func ocultaCustoDe(ctx context.Context, ferramenta string) bool {
	return strings.Contains(ferramenta, "compra") && acesso.Restrito(ctx, acesso.ClasseCusto)
}

// semValores tira do JSON o que revela o custo; o que não der para ler não sai.
func semValores(b []byte) []byte {
	out, err := acesso.FiltrarJSON(map[string]string{acesso.ClasseCusto: acesso.CampoOcultar}, b, valoresDaCompra...)
	if err != nil {
		return nil
	}
	return out
}
