package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// MCP-61: os boletos que o MCP-59 deixou de fora por falta de permissão no escopo mcp:write. Agora financeiro.boletos.criar, editar, exportar e importar entram no
// escopo (perms/escopos_boletos_aprovacao.go) e cada ferramenta chama o mesmo método do financeiro.Service das rotas (permissão, loja, conferência de situação e
// trilha são as dele). Cancelar, protestar, conferir a emissão, gerar a remessa e aplicar ou descartar o retorno movem dinheiro ou registram algo no banco: risco alto
// e só pela fila de aprovação (exigeAprovacao no catálogo), mesmo com a classe em «liberar»; a ferramenta recusa fora do canal da aprovação (soPelaAprovacao) e só é
// registrada quando a fila existe, como excluir_extrato_bancario. O arquivo da remessa e o PDF do banco continuam só pela tela (o MCP não entrega arquivo).

type ConferirEmissaoBoletoBancoIn struct {
	ID         string `json:"id" jsonschema:"id (uuid) do boleto que ficou pendente de confirmação (listar_boletos)"`
	Registrado bool   `json:"registrado" jsonschema:"true = o boleto existe no banco (informe o codigo); false = o banco não o registrou: libera a conta a receber para gerar outro boleto"`
	Codigo     string `json:"codigo,omitempty" maxLength:"100" jsonschema:"código do boleto no banco (no C6, o id do boleto no portal); o Nitrous o consulta no banco antes de vincular. Obrigatório quando registrado = true"`
}

type GerarRemessaBoletoIn struct {
	FormaPagamentoID string      `json:"forma_pagamento_id" jsonschema:"id (uuid) da forma de pagamento que define o banco, o layout e o convênio; todos os boletos da remessa são desta forma"`
	BoletoIDs        []uuid.UUID `json:"boleto_ids" minItems:"1" maxItems:"500" jsonschema:"ids (uuid) dos boletos a incluir na remessa (listar_boletos com situacao = pendente_remessa), de 1 a 500"`
}

type AplicarRetornoBoletoItemIn struct {
	ID       string `json:"id" jsonschema:"id (uuid) da linha do retorno (ver_retorno_boleto)"`
	Baixar   bool   `json:"baixar" jsonschema:"true = dar baixa neste pagamento; as linhas de pagamento fora da lista continuam pendentes"`
	Data     string `json:"data,omitempty" jsonschema:"data do pagamento AAAA-MM-DD; vazio: a do arquivo"`
	Juros    string `json:"juros,omitempty" jsonschema:"juros em reais; vazio: o do arquivo"`
	Desconto string `json:"desconto,omitempty" jsonschema:"desconto em reais; vazio: o do arquivo"`
	Tarifa   string `json:"tarifa,omitempty" jsonschema:"tarifa do banco em reais; vazio: a do arquivo"`
}

type AplicarRetornoBoletoIn struct {
	ID    string                       `json:"id" jsonschema:"id (uuid) do retorno (listar_retornos_boleto)"`
	Itens []AplicarRetornoBoletoItemIn `json:"itens" maxItems:"2000" jsonschema:"os pagamentos a baixar, com os valores conferidos (ver_retorno_boleto). Confirmações, rejeições e baixas do banco são aplicadas sempre"`
}

func addBoletosFila(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	if b.aprov == nil { // sem a fila de aprovação (P-01b) nenhuma delas roda: só a pessoa, pela tela
		return
	}
	s := d.Financeiro
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	const fila = " Executado somente após a aprovação de uma pessoa, mesmo com a classe liberada."

	def(b, &mcp.Tool{Name: "cancelar_boleto", Annotations: destrutiva, Description: "Cancela um boleto bancário: o que ainda não foi enviado ao banco sai da fila, e o já enviado se torna um pedido de baixa na próxima remessa. O boleto pago ou já cancelado é recusado. Devolve o boleto." + fila + " Exige financeiro.boletos.editar."},
		func(ctx context.Context, in BoletoIDIn) (financeiro.BoletoResumo, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return financeiro.BoletoResumo{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.BoletoResumo{}, err
			}
			return s.CancelarBoleto(ctx, id)
		})
	def(b, &mcp.Tool{Name: "protestar_boleto", Annotations: destrutiva, Description: "Pede o protesto de um boleto vencido e não pago: ele é incluído como pedido de protesto na próxima remessa ao banco (o protesto negativa o cliente e custa cartório). Devolve o boleto." + fila + " Exige financeiro.boletos.editar."},
		func(ctx context.Context, in BoletoIDIn) (financeiro.BoletoResumo, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return financeiro.BoletoResumo{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.BoletoResumo{}, err
			}
			return s.ProtestarBoleto(ctx, id)
		})
	def(b, &mcp.Tool{Name: "conferir_emissao_boleto_banco_api", Annotations: escrita, Description: "Resolve um boleto emitido pela API do banco que ficou sem resposta (bancos que não permitem consultar o título, como o C6): registrado = false libera a conta a receber para gerar outro boleto; registrado = true vincula o código informado depois de consultá-lo no banco. Devolve o boleto." + fila + " Exige financeiro.boletos.editar."},
		func(ctx context.Context, in ConferirEmissaoBoletoBancoIn) (financeiro.BoletoResumo, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return financeiro.BoletoResumo{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.BoletoResumo{}, err
			}
			return s.ConferirEmissaoBoletoAPI(ctx, id, financeiro.BancoAPIConferirInput{Registrado: in.Registrado, Codigo: in.Codigo})
		})
	def(b, &mcp.Tool{Name: "gerar_remessa_boleto", Annotations: escrita, Description: "Gera a remessa (arquivo CNAB) com os boletos escolhidos, todos da mesma forma de pagamento: eles passam a enviados ao banco, na ordem de entrada, baixa ou protesto de cada um. Devolve a remessa e os itens incluídos; o arquivo só pode ser baixado pela tela, e o usuário o envia ao banco." + fila + " Exige financeiro.boletos.exportar."},
		func(ctx context.Context, in GerarRemessaBoletoIn) (financeiro.BoletoRemessaDetalhe, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return financeiro.BoletoRemessaDetalhe{}, err
			}
			forma, err := uid(in.FormaPagamentoID, "forma_pagamento_id")
			if err != nil {
				return financeiro.BoletoRemessaDetalhe{}, err
			}
			return s.GerarRemessa(ctx, financeiro.BoletoRemessaInput{FormaPagamentoID: forma, BoletoIDs: in.BoletoIDs})
		})
	def(b, &mcp.Tool{Name: "aplicar_retorno_boleto", Annotations: escrita, Description: "Confirma a conferência de um retorno do banco: dá baixa nos pagamentos marcados (baixar = true, com a data, os juros, o desconto e a tarifa conferidos) e atualiza os boletos; confirmações, rejeições e baixas do banco são aplicadas sempre. Vale uma vez por retorno. Devolve a conferência já aplicada (leia antes com ver_retorno_boleto)." + fila + " Exige financeiro.boletos.importar e financeiro.baixar."},
		func(ctx context.Context, in AplicarRetornoBoletoIn) (financeiro.BoletoRetorno, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return financeiro.BoletoRetorno{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.BoletoRetorno{}, err
			}
			itens := make([]financeiro.BoletoRetornoAplicarItem, 0, len(in.Itens))
			for _, it := range in.Itens {
				linha, err := uid(it.ID, "itens.id")
				if err != nil {
					return financeiro.BoletoRetorno{}, err
				}
				itens = append(itens, financeiro.BoletoRetornoAplicarItem{ID: linha, Baixar: it.Baixar, Data: it.Data, Juros: it.Juros, Desconto: it.Desconto, Tarifa: it.Tarifa})
			}
			return s.AplicarRetorno(ctx, id, financeiro.BoletoRetornoAplicarInput{Itens: itens})
		})
	def(b, &mcp.Tool{Name: "descartar_retorno_boleto", Annotations: destrutiva, Description: "Descarta uma conferência de retorno que ainda não registrou nenhuma baixa (o arquivo pode ser importado novamente pela tela); a que já foi aplicada permanece no histórico e é recusada. Não devolve dados." + fila + " Exige financeiro.boletos.importar."},
		func(ctx context.Context, in RetornoBoletoIn) (ExcluidoOut, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return ExcluidoOut{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := s.DescartarRetorno(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: id.String()}, nil
		})
}
