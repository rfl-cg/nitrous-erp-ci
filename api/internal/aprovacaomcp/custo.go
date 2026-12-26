package aprovacaomcp

// custo-58: o pedido de um agente pode trazer custo nos argumentos, no «antes e depois», na justificativa e no resultado. Quem tem o
// campo «custo» oculto só lê o que está declarado aqui. Só na saída: a execução usa os argumentos originais.

import (
	"context"
	"encoding/json"
	"slices"

	"nitrous/api/internal/platform/acesso"
)

const (
	// FraseParteOculta substitui, na fila e na ficha, o pedido que o perfil não mostra.
	FraseParteOculta = "Parte do pedido não é mostrada para o seu perfil."
	fraseResultado   = "Executado. O resultado tem valores que o seu perfil não mostra."
)

// semCustoNoPedido são as ferramentas cujos argumentos não levam preço de custo: o pedido aparece inteiro. Fora desta lista e da de
// compras, ele fica oculto. O teste TestCustoOcultoFerramentasDoPedidoInteiro recusa nome com campo de custo na entrada.
var semCustoNoPedido = []string{
	"agendar_retorno", "alterar_situacao_pedido", "anotar_pedido", "atualizar_cliente", "atualizar_fornecedor", "atualizar_orcamento",
	"atualizar_transportadora", "atualizar_venda", "cancelar_entrega", "cancelar_vale_compra", "copiar_pedido", "criar_cliente",
	"criar_compromisso", "criar_entrega", "criar_fornecedor", "criar_lead", "criar_lembrete", "criar_oportunidade", "criar_orcamento",
	"criar_tarefa", "criar_transportadora", "criar_venda", "enviar_mensagem_canal", "enviar_pedidos", "excluir_pedidos", "gerar_venda",
	"mover_oportunidade", "prorrogar_vale", "registrar_devolucao", "registrar_visita", "responder_conversa",
}

// comprasFiltraveis são as ferramentas de compra em que o dinheiro está só em chaves conhecidas: o resto do pedido aparece.
var comprasFiltraveis = []string{
	"atualizar_compra", "enviar_pedido_compra", "estornar_recebimento_compra", "excluir_compras", "gerar_compras_da_cotacao",
	"gerar_compras_reposicao", "lancar_compra", "registrar_devolucao_compra", "registrar_previsao_compra", "registrar_recebimento_compra",
	"trocar_situacao_compra",
}

// FerramentasSemCustoNoPedido é a lista declarada, para o teste que a confere com o MCP.
func FerramentasSemCustoNoPedido() []string { return slices.Clone(semCustoNoPedido) }

// valoresDaCompra são as chaves com dinheiro nas ferramentas de compra (custo_unit já sai por ser custo).
var valoresDaCompra = []string{"valor", "valor_unit", "frete", "impostos", "desconto", "total", "subtotal", "total_itens", "rateio", "abatido", "a_receber", "ja_devolvido"}

// semValores tira do JSON o que revela o custo; o que não der para ler não sai.
func semValores(b []byte) []byte {
	out, err := acesso.FiltrarJSON(map[string]string{acesso.ClasseCusto: acesso.CampoOcultar}, b, valoresDaCompra...)
	if err != nil {
		return nil
	}
	return out
}

// ocultarDoPedido ajusta o pedido lido por quem não vê o custo e diz se os argumentos dele precisam do mesmo filtro no «antes».
func ocultarDoPedido(ctx context.Context, x *linha) (filtraAntes bool) {
	if !acesso.CustoOculto(ctx) {
		return false
	}
	x.ErroExecucao, x.Desfecho = acesso.TextoSemQuantias(x.ErroExecucao), acesso.TextoSemQuantias(x.Desfecho)
	if len(x.Resultado) > 0 && string(x.Resultado) != "null" { // inteiro: o que uma ferramenta devolve não se filtra por chave
		x.Resultado, _ = json.Marshal(map[string]string{"aviso": fraseResultado})
	}
	// A justificativa é texto livre do agente e o total é o do documento barrado: saem em qualquer ferramenta.
	x.ParteOculta, x.Justificativa = x.ParteOculta || x.Justificativa != "", ""
	if x.Liberacao != nil {
		x.Liberacao.Total = ""
	}
	if slices.Contains(semCustoNoPedido, x.Ferramenta) {
		return false
	}
	x.ParteOculta = true
	if slices.Contains(comprasFiltraveis, x.Ferramenta) {
		x.ValorOculto = true
		x.argumentos = semValores(x.argumentos)
		x.Resumo, filtraAntes = resumo(x.argumentos), true
	} else {
		x.argumentos, x.Resumo = nil, FraseParteOculta
	}
	x.detalhesGravados, _ = json.Marshal(Detalhes(x.argumentos, nil, nil))
	return filtraAntes
}
