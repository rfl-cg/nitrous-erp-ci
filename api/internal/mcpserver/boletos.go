package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

type ListarBoletosIn struct {
	Busca      string `json:"busca,omitempty" jsonschema:"descrição, nome do cliente, nosso número ou código interno do lançamento"`
	PessoaID   string `json:"pessoa_id,omitempty" jsonschema:"id (uuid) do cliente"`
	Situacao   string `json:"situacao,omitempty" jsonschema:"nao_enviado, enviado, pago, cancelado, protestado, rejeitado ou pendente_remessa (o que ainda será enviado ao banco)"`
	De         string `json:"de,omitempty" jsonschema:"vencimento inicial AAAA-MM-DD"`
	Ate        string `json:"ate,omitempty" jsonschema:"vencimento final AAAA-MM-DD"`
	Lancamento string `json:"lancamento_id,omitempty" jsonschema:"id (uuid) do lançamento a receber (para localizar o boleto dele)"`
	Pagina     int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

func addBoletos(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_boletos", Description: "Lista os boletos bancários da loja (nosso número, cliente, vencimento, valor e situação: não enviado, enviado ao banco, pago, cancelado, protestado ou rejeitado), com a soma por situação. 25 por página, por vencimento. Os boletos são gerados no Nitrous e registrados no banco por arquivo de remessa CNAB.", Annotations: ro},
		func(ctx context.Context, in ListarBoletosIn) (financeiro.PaginaBoletos, error) {
			return d.Financeiro.ListarBoletos(ctx, financeiro.FiltroBoletos{Q: in.Busca, PessoaID: in.PessoaID, Situacao: in.Situacao, De: in.De, Ate: in.Ate, LancamentoID: in.Lancamento, Page: in.Pagina, PerPage: 0})
		})
	def(b, &mcp.Tool{Name: "consultar_boleto", Description: "Mostra um boleto: linha digitável, código de barras, situação, cedente, pagador e instruções.", Annotations: ro},
		func(ctx context.Context, in IDIn) (financeiro.BoletoDetalhe, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.BoletoDetalhe{}, err
			}
			return d.Financeiro.ObterBoleto(ctx, id)
		})

	// BOL-01: manda o boleto ao cliente por e-mail (mesmo service do HTTP); pela chave de API vira pedido de aprovação.
	def(b, &mcp.Tool{Name: "enviar_boleto_email", Description: "Envia ao cliente, por e-mail, o boleto de uma conta a receber: PDF anexo, linha digitável e Pix copia e cola no corpo (modelo de e-mail «boleto» da empresa, SMTP da empresa). Se o boleto já foi enviado, devolve erro de conflito: reenvie apenas com reenviar=true após confirmar com o usuário. Exige as permissões de editar boletos e ver contas a receber; sempre é enviado ao e-mail cadastrado do cliente; pela chave de API (mcp:write) gera um pedido de aprovação humana.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in EnviarBoletoEmailIn) (financeiro.EnvioBoleto, error) {
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return financeiro.EnvioBoleto{}, err
			}
			return d.Financeiro.EnviarBoleto(ctx, id, financeiro.EnvioBoletoInput{Reenviar: in.Reenviar})
		})

	// F-20 e F-21: canal da API do banco (Inter, Itaú, C6, Banco do Brasil, Sicoob, Bradesco e Sicredi). Mesmo service do HTTP, o mesmo para os três; pela chave de API (mcp:write)
	// viram pedidos de aprovação. O banco que vale é o da conexão da conta (e da forma de pagamento): o nome só ajuda o agente a achar a ferramenta.
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	for _, bk := range []struct{ slug, nome, codigo string }{{"inter", "Banco Inter", "077"}, {"itau", "Itaú", "341"}, {"c6", "C6 Bank", "336"}, {"bb", "Banco do Brasil", "001"}, {"sicoob", "Sicoob", "756"}, {"bradesco", "Bradesco", "237"}, {"sicredi", "Sicredi", "748"}} {
		def(b, &mcp.Tool{Name: "emitir_boleto_" + bk.slug, Description: "Emite o boleto com Pix de uma conta a receber pela API do " + bk.nome + " (a forma de pagamento precisa estar configurada com o banco " + bk.codigo + " e a conta conectada pela API). Devolve o boleto com nosso número, linha digitável e Pix copia e cola. Exige financeiro.boletos.criar; registra a cobrança no banco, então só é executada após a aprovação de uma pessoa, mesmo com a classe liberada.", Annotations: escrita},
			func(ctx context.Context, in EmitirBoletoInterIn) (financeiro.BoletoResumo, error) {
				if b.aprov != nil { // MCP-61: com a fila de aprovação, emitir só roda pela aprovação (exigeAprovacao); sem a fila a ferramenta grava na hora, como antes
					if err := soPelaAprovacao(ctx); err != nil {
						return financeiro.BoletoResumo{}, err
					}
				}
				id, err := uid(in.LancamentoID, "lancamento_id")
				if err != nil {
					return financeiro.BoletoResumo{}, err
				}
				r, err := d.Financeiro.GerarBoletos(ctx, financeiro.BoletoGerarInput{LancamentoIDs: []uuid.UUID{id}})
				if err != nil {
					return financeiro.BoletoResumo{}, err
				}
				if len(r.Erros) > 0 {
					return financeiro.BoletoResumo{}, apperr.Conflict(r.Erros[0].Mensagem)
				}
				if len(r.Gerados) == 0 {
					return financeiro.BoletoResumo{}, apperr.Conflict("O boleto não foi gerado. Confira o lançamento e tente novamente.")
				}
				return r.Gerados[0], nil
			})
		def(b, &mcp.Tool{Name: "consultar_cobranca_" + bk.slug, Description: "Consulta no " + bk.nome + " a situação de um boleto emitido pela API e atualiza o Nitrous: se o banco confirma o pagamento, baixa o recebimento (ou deixa na conferência de retornos quando o valor não confere). Grava; pela chave de API (mcp:write) gera um pedido de aprovação humana.", Annotations: escrita},
			func(ctx context.Context, in IDIn) (financeiro.BoletoResumo, error) {
				id, err := uid(in.ID, "id")
				if err != nil {
					return financeiro.BoletoResumo{}, err
				}
				return d.Financeiro.ConsultarBoletoAPI(ctx, id)
			})
		def(b, &mcp.Tool{Name: "importar_extrato_" + bk.slug, Description: "Busca o extrato da conta no " + bk.nome + " pela API e importa os novos registros para a conciliação bancária (o mesmo caminho do arquivo OFX; linhas repetidas são ignoradas). No Itaú, no C6 e no Banco do Brasil o extrato são os Pix recebidos (no Sicoob, o extrato da conta). Sem dias, busca desde a última importação (ou 30 dias na primeira vez). Exige a permissão de baixar; pela chave de API (mcp:write) gera um pedido de aprovação humana.", Annotations: escrita},
			func(ctx context.Context, in ImportarExtratoInterIn) (financeiro.ExtratoImportado, error) {
				id, err := uid(in.ContaID, "conta_id")
				if err != nil {
					return financeiro.ExtratoImportado{}, err
				}
				return d.Financeiro.SincronizarExtratoAPI(ctx, id, financeiro.BancoAPIExtratoInput{Dias: in.Dias})
			})
	}
}

type EmitirBoletoInterIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber (o saldo em aberto passa a ser o valor do boleto)"`
}

type ImportarExtratoInterIn struct {
	ContaID string `json:"conta_id" jsonschema:"id (uuid) da conta bancária conectada ao Inter pela API"`
	Dias    int    `json:"dias,omitempty" minimum:"1" maximum:"90" jsonschema:"quantidade de dias anteriores a consultar (até 90); vazio: desde a última importação"`
}

type EnviarBoletoEmailIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber que já tem boleto"`

	Reenviar bool `json:"reenviar,omitempty" jsonschema:"true apenas após confirmar o reenvio de um boleto já enviado"`
}
