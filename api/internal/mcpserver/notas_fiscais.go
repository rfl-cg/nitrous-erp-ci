package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
)

// MCP-64: o que faltava do domínio «Fiscal: NF-e e NFC-e» na paridade por operação (cartas, inutilizações, números pulados, envios,
// eventos, rascunhos e e-mail). Cada ferramenta chama o mesmo método do service da rota HTTP, que confere a
// permissão. As escritas entram na fila de aprovação (catalogoEscritas); o resto do domínio está em fiscal.go.

type CartasCorrecaoIn struct {
	ID     string `json:"id,omitempty" jsonschema:"id (uuid) da NF-e; vazio: todas as cartas da loja"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: loja atual (ignorado quando há id)"`
}

type NumeracaoNotaIn struct {
	Modelo int    `json:"modelo,omitempty" jsonschema:"55 para NF-e (padrão) ou 65 para NFC-e"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"padrão: loja atual"`
}

type NumerosPuladosIn struct {
	NumeracaoNotaIn
	Serie *int `json:"serie,omitempty" minimum:"0" maximum:"999" doc:"Série; vazio lista todas as séries da loja no ambiente atual"`
}

type GerarNotaFiscalDeVendaIn struct {
	Modelo   int    `json:"modelo,omitempty" jsonschema:"55 para NF-e (padrão) ou 65 para NFC-e"`
	PedidoID string `json:"pedido_id" jsonschema:"id (uuid) da venda (listar_vendas)"`
}

type GerarNFeDeTransferenciaIn struct {
	TransferenciaID string `json:"transferencia_id" jsonschema:"id (uuid) da transferência entre lojas (listar_transferencias)"`
}

type EnviarNotaFiscalEmailIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da nota fiscal emitida"`
	notas.EnvioEmailInput
}

// modeloDaEscrita: vazio é NF-e; outro valor segue como veio, para o service recusar em vez de gravar no modelo errado.
func modeloDaEscrita(m int) int {
	if m == 0 {
		return notas.NFe
	}
	return m
}

func addNotasFiscais(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}

	def(b, &mcp.Tool{Name: "listar_cartas_correcao_nfe", Description: "Lista as cartas de correção (CC-e) de uma NF-e (com id) ou de todas as notas da loja, com o texto, a sequência, o protocolo e o retorno da SEFAZ. O envio de uma carta é feito apenas pela tela. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in CartasCorrecaoIn) (ItensComAvisoOut[notas.EventoNota], error) {
			id, err := uidOpcional(in.ID, "id")
			if err != nil {
				return ItensComAvisoOut[notas.EventoNota]{}, err
			}
			loja, err := uidOpcional(in.LojaID, "loja_id")
			if err != nil {
				return ItensComAvisoOut[notas.EventoNota]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]notas.EventoNota, error) { return d.Fiscal.Cartas(ctx, id, loja) })
			return ItensComAvisoOut[notas.EventoNota]{Itens: l, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "listar_inutilizacoes_nota_fiscal", Description: "Lista as numerações inutilizadas da loja para NF-e (55) ou NFC-e (65): série, faixa, situação, protocolo e justificativa. A inutilização é feita apenas pela tela. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in NumeracaoNotaIn) (ItensOut[notas.InutilizacaoNumeracao], error) {
			loja, err := uidOpcional(in.LojaID, "loja_id")
			if err != nil {
				return ItensOut[notas.InutilizacaoNumeracao]{}, err
			}
			l, err := d.Fiscal.Inutilizacoes(ctx, modeloDaEscrita(in.Modelo), loja)
			return ItensOut[notas.InutilizacaoNumeracao]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_numeros_pulados_nota_fiscal", Description: "Relatório de números pulados da NF-e (55) ou NFC-e (65): por série, as faixas sem nota nem inutilização. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in NumerosPuladosIn) (notas.NumerosPulados, error) {
			loja, err := uidOpcional(in.LojaID, "loja_id")
			if err != nil {
				return notas.NumerosPulados{}, err
			}
			serie := -1 // como no HTTP: todas
			if in.Serie != nil {
				serie = *in.Serie
			}
			return d.Fiscal.NumerosPulados(ctx, modeloDaEscrita(in.Modelo), loja, serie)
		})
	def(b, &mcp.Tool{Name: "listar_envios_nota_fiscal", Description: "Lista os envios por e-mail de uma NF-e ou NFC-e: destinatário, data, responsável, anexos e resultado. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in IDIn) (ItensOut[notas.EnvioNota], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensOut[notas.EnvioNota]{}, err
			}
			l, err := d.Fiscal.Envios(ctx, 0, id) // 0 = NF-e ou NFC-e
			return ItensOut[notas.EnvioNota]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_eventos_nota_fiscal", Description: "Mostra o histórico de uma NF-e ou NFC-e: criação, alterações, envio à SEFAZ, rejeição, autorização, cancelamento e envios, com o responsável e a data. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in IDIn) (ItensComAvisoOut[audit.Evento], error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]audit.Evento, error) { return d.Fiscal.Eventos(ctx, 0, id) })
			return ItensComAvisoOut[audit.Evento]{Itens: l, AvisoTeto: aviso}, err
		})

	def(b, &mcp.Tool{Name: "criar_nota_fiscal", Description: "Cria o rascunho de uma NF-e (55) ou NFC-e (65): calcula os impostos, reserva o próximo número da série e não transmite nada. Confira os avisos devolvidos antes de usar emitir_nfe; calcular_nota_fiscal simula sem gravar. Alterar e excluir o rascunho são pela tela. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in CriarNotaFiscalIn) (notas.NotaFiscal, error) {
			modelo := modeloDaEscrita(in.Modelo)
			rota := "mcp:criar-nfe"
			if modelo == notas.NFCe {
				rota = "mcp:criar-nfce"
			}
			ctx, err := idempotencia.ComChave(ctx, rota, in.IdempotencyKey, in.Nota)
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.Criar(ctx, modelo, in.Nota)
		})
	def(b, &mcp.Tool{Name: "gerar_nota_fiscal_de_venda", Description: "Cria o rascunho da NF-e (55) ou NFC-e (65) de uma venda (não transmite nada); recusa a venda que já tem nota do mesmo modelo. Para enviar à SEFAZ use emitir_nfe. Para várias vendas use gerar_notas_em_lote. Requer escopo mcp:write e as permissões de criar notas e de ver vendas.", Annotations: escrita},
		func(ctx context.Context, in GerarNotaFiscalDeVendaIn) (notas.NotaFiscal, error) {
			id, err := uid(in.PedidoID, "pedido_id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.GerarDeVenda(ctx, modeloDaEscrita(in.Modelo), id)
		})
	def(b, &mcp.Tool{Name: "gerar_nfe_de_transferencia", Description: "Cria o rascunho da NF-e de uma transferência entre lojas (não transmite nada). Para enviar à SEFAZ use emitir_nfe. Requer escopo mcp:write e as permissões de criar notas e de ver transferências.", Annotations: escrita},
		func(ctx context.Context, in GerarNFeDeTransferenciaIn) (notas.NotaFiscal, error) {
			id, err := uid(in.TransferenciaID, "transferencia_id")
			if err != nil {
				return notas.NotaFiscal{}, err
			}
			return d.Fiscal.GerarDeTransferencia(ctx, id)
		})
	def(b, &mcp.Tool{Name: "enviar_nota_fiscal_email", Description: "Envia por e-mail uma NF-e ou NFC-e já emitida: link do DANFE e, por padrão, o PDF e o XML. Mensagem real a um cliente: confirme o destinatário com o usuário antes. Cada envio fica registrado na nota. Requer escopo mcp:write. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar».", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), OpenWorldHint: num.Ptr(true)}},
		func(ctx context.Context, in EnviarNotaFiscalEmailIn) (notas.EnvioNota, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.EnvioNota{}, err
			}
			n, err := d.Fiscal.ObterPorID(ctx, id)
			if err != nil {
				return notas.EnvioNota{}, err
			}
			return d.Fiscal.EnviarEmail(ctx, n.Modelo, id, in.EnvioEmailInput)
		})
}
