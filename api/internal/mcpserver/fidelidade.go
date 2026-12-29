package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fidelidade"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type saldoFidelidadeIn struct {
	ClienteID uuid.UUID `json:"cliente_id" jsonschema:"id do cliente"`
}

type resgatarPontosFidelidadeIn struct {
	ClienteID string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	LojaID    string `json:"loja_id" jsonschema:"id (uuid) da loja cujas regras de resgate valem"`
	Pontos    int    `json:"pontos" minimum:"1" maximum:"100000000" jsonschema:"pontos a trocar: múltiplo do bloco de resgate da loja"`
}

func registrarFidelidade(b *builder, s *fidelidade.Service) {
	b.em(acesso.IAMarketing)
	def(b, &mcp.Tool{Name: "saldo_fidelidade", Description: "Saldo de pontos de fidelidade de um cliente (soma do livro de pontos), pontos a vencer na janela de aviso, a data do próximo vencimento e se o cliente aceita avisos por e-mail. Somente leitura. Exige marketing.fidelidade.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in saldoFidelidadeIn) (fidelidade.FidelidadeSaldo, error) {
			return s.Saldo(ctx, in.ClienteID)
		})
	if b.aprov == nil { // sem a fila de aprovação (P-01b) o resgate não roda: só a pessoa, pela tela
		return
	}
	def(b, &mcp.Tool{Name: "resgatar_pontos_fidelidade", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Troca pontos de fidelidade de um cliente por um vale-compra (blocos e valor da loja; consulte o saldo em saldo_fidelidade). O vale é um crédito do cliente: o agente apenas solicita; os pontos são debitados e o vale é emitido quando um usuário aprova o pedido na fila de aprovações, mesmo com a classe liberada. Exige marketing.fidelidade.resgatar."},
		func(ctx context.Context, in resgatarPontosFidelidadeIn) (fidelidade.FidelidadeResgate, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return fidelidade.FidelidadeResgate{}, err
			}
			cliente, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return fidelidade.FidelidadeResgate{}, err
			}
			loja, err := uid(in.LojaID, "loja_id")
			if err != nil {
				return fidelidade.FidelidadeResgate{}, err
			}
			return s.Resgatar(ctx, cliente, fidelidade.FidelidadeResgateEntrada{LojaID: loja, Pontos: in.Pontos})
		})
}
