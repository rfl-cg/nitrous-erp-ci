package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
)

type RecebiveisCartaoIn struct {
	Adquirente  string `json:"adquirente,omitempty" jsonschema:"adquirente (stone); vazio: todas"`
	Situacao    string `json:"situacao,omitempty" jsonschema:"prevista, paga, cancelada ou chargeback"`
	Conta       string `json:"conta,omitempty" jsonschema:"casada (vinculada a uma conta a receber) ou sem_conta"`
	Conciliacao string `json:"conciliacao,omitempty" jsonschema:"pendente (conta a receber ainda não baixada pelo repasse) ou conciliada"`
	De          string `json:"de,omitempty" jsonschema:"data prevista ou de pagamento inicial (AAAA-MM-DD)"`
	Ate         string `json:"ate,omitempty" jsonschema:"data prevista ou de pagamento final (AAAA-MM-DD)"`
	Q           string `json:"q,omitempty" jsonschema:"NSU, autorização ou código do pedido"`
	LojaID      string `json:"loja_id,omitempty" jsonschema:"loja (uuid) ou todas; padrão: loja atual"`
	Page        int    `json:"page,omitempty" jsonschema:"página (padrão 1)"`
	PerPage     int    `json:"per_page,omitempty" jsonschema:"itens por página (padrão 50, máximo 200)"`
}

func (in RecebiveisCartaoIn) filtro(divergentes bool) financeiro.FiltroParcelasAdquirente {
	return financeiro.FiltroParcelasAdquirente{Adquirente: in.Adquirente, LojaID: in.LojaID, Situacao: in.Situacao, Conta: in.Conta, Conciliacao: in.Conciliacao, Divergentes: divergentes,
		De: in.De, Ate: in.Ate, Q: in.Q, Page: in.Page, PerPage: in.PerPage}
}

// AdquirenteLojaIn é a entrada das leituras da conciliação de cartões que olham uma adquirente numa loja (MCP-35).
type AdquirenteLojaIn struct {
	Adquirente string `json:"adquirente" jsonschema:"adquirente (stone, cielo, rede ou pagseguro)"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"loja (uuid); padrão: loja atual; resumo_cartoes e listar_arquivos_cartao aceitam também todas"`
}

type ListarRepassesCartaoIn struct {
	Adquirente string `json:"adquirente,omitempty" jsonschema:"adquirente (stone); vazio: todas"`
	Situacao   string `json:"situacao,omitempty" jsonschema:"pendente (ainda não vinculado ao extrato) ou conciliado; vazio: todos"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"loja (uuid) ou todas; padrão: loja atual"`
	Pagina     int    `json:"pagina,omitempty" jsonschema:"página (padrão 1; 50 por página)"`
}

type RepasseCartaoIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do repasse, conforme retornado em listar_repasses_cartao"`
}

type CandidatosContaCartaoIn struct {
	ParcelaID string `json:"parcela_id" jsonschema:"id (uuid) da parcela de cartão, como vem em recebiveis_cartao"`
	Q         string `json:"q,omitempty" jsonschema:"descrição ou número da conta a receber"`
}

type LinhasRepasseCartaoOut struct {
	Itens []financeiro.LinhaRepasseAdquirente `json:"itens" jsonschema:"linhas pendentes do extrato que podem ser o repasse"`
}

type ArquivosCartaoOut struct {
	Itens []financeiro.ArquivoAdquirente `json:"itens" jsonschema:"os 30 arquivos importados mais recentes"`
}

type CandidatosContaCartaoOut struct {
	Itens []financeiro.ContaCandidataAdquirente `json:"itens" jsonschema:"contas a receber de cartão em aberto que podem ser da parcela"`
}

// addCartoes registra as ferramentas de leitura da conciliação de cartões (CON-01, MCP-35). Mesmo service do HTTP. Importar arquivo,
// configurar, sincronizar e conciliar ficam só na tela: mexem em baixas e no dinheiro (operacaoAceita, em mcpparidade).
func addCartoes(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	leitura := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "recebiveis_cartao", Description: "Lista os recebíveis de cartão importados da adquirente (Stone): venda (NSU, bandeira, autorização), parcela, valor bruto, taxa (MDR e antecipação), líquido, data prevista e de pagamento, a conta a receber vinculada e se já foi baixada pela conciliação. Somente leitura; exige financeiro.receber.ver.", Annotations: leitura},
		func(ctx context.Context, in RecebiveisCartaoIn) (financeiro.PaginaParcelasAdquirente, error) {
			return d.Financeiro.ListarParcelasCartao(ctx, in.filtro(false))
		})
	def(b, &mcp.Tool{Name: "divergencias_taxa", Description: "Lista as parcelas de cartão em que a adquirente cobrou taxa diferente da esperada (a da forma de pagamento da conta a receber ou a configurada), com a taxa cobrada, a esperada e o excedente. Somente leitura; exige financeiro.receber.ver.", Annotations: leitura},
		func(ctx context.Context, in RecebiveisCartaoIn) (financeiro.PaginaParcelasAdquirente, error) {
			return d.Financeiro.DivergenciasTaxaCartao(ctx, in.filtro(true))
		})
	def(b, &mcp.Tool{Name: "resumo_cartoes", Description: "Resume a conciliação de uma adquirente de cartão (Stone): valor a receber, parcelas pagas sem baixa na conta a receber, taxas divergentes e repasses pendentes, na loja ou em todas. Somente leitura; exige financeiro.receber.ver.", Annotations: leitura},
		func(ctx context.Context, in AdquirenteLojaIn) (financeiro.ResumoAdquirente, error) {
			return d.Financeiro.ResumoCartoes(ctx, in.Adquirente, in.LojaID)
		})
	def(b, &mcp.Tool{Name: "config_cartao", Description: "Devolve a configuração de uma adquirente de cartão na loja: conta bancária de depósito, conta do plano da taxa, tolerâncias de dias, valor e taxa, MDR esperado do crédito e do débito, código de afiliação e se há conexão ativa. Nunca devolve credencial. Somente leitura; exige financeiro.receber.ver.", Annotations: leitura},
		func(ctx context.Context, in AdquirenteLojaIn) (financeiro.ConfigAdquirente, error) {
			loja, err := uidPonteiro(in.LojaID, "loja_id")
			if err != nil {
				return financeiro.ConfigAdquirente{}, err
			}
			return d.Financeiro.ObterConfigCartao(ctx, in.Adquirente, loja)
		})
	def(b, &mcp.Tool{Name: "listar_repasses_cartao", Description: "Lista os repasses (depósitos) da adquirente de cartão, com valor, data e a pendência para vincular cada um à linha do extrato do banco, paginado (50 por página). Somente leitura; exige financeiro.receber.ver.", Annotations: leitura},
		func(ctx context.Context, in ListarRepassesCartaoIn) (financeiro.PaginaRepassesAdquirente, error) {
			return d.Financeiro.ListarRepassesCartao(ctx, financeiro.FiltroRepassesAdquirente{Adquirente: in.Adquirente, LojaID: in.LojaID, Situacao: in.Situacao, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "linhas_repasse_cartao", Description: "Lista as linhas pendentes do extrato do banco que podem ser um repasse da adquirente de cartão (com data, valor e descrição). Somente leitura; exige financeiro.receber.ver.", Annotations: leitura},
		func(ctx context.Context, in RepasseCartaoIn) (LinhasRepasseCartaoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return LinhasRepasseCartaoOut{}, err
			}
			itens, err := d.Financeiro.LinhasDoRepasseCartao(ctx, id)
			return LinhasRepasseCartaoOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "listar_arquivos_cartao", Description: "Lista os 30 arquivos de conciliação da adquirente de cartão importados mais recentemente, com origem, data de referência e a quantidade de transações, parcelas e pagamentos importados. Somente leitura; exige financeiro.receber.ver.", Annotations: leitura},
		func(ctx context.Context, in AdquirenteLojaIn) (ArquivosCartaoOut, error) {
			itens, err := d.Financeiro.ListarArquivosCartao(ctx, in.Adquirente, in.LojaID)
			return ArquivosCartaoOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "candidatos_conta_cartao", Description: "Lista as contas a receber de cartão em aberto que podem ser de uma parcela da adquirente ainda sem conta vinculada, com número, descrição, parcela, vencimento, saldo e forma. Somente leitura; exige financeiro.receber.ver.", Annotations: leitura},
		func(ctx context.Context, in CandidatosContaCartaoIn) (CandidatosContaCartaoOut, error) {
			id, err := uid(in.ParcelaID, "parcela_id")
			if err != nil {
				return CandidatosContaCartaoOut{}, err
			}
			itens, err := d.Financeiro.CandidatosContaCartao(ctx, id, in.Q)
			return CandidatosContaCartaoOut{Itens: itens}, err
		})
}
