package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/edicao"
)

type ListarTiposAuxIn struct {
	Busca string `json:"busca,omitempty" jsonschema:"parte do nome"`
}

type SalvarTipoAuxIn struct {
	edicao.Precondicao
	ID   string `json:"id,omitempty" jsonschema:"id (uuid) do tipo a editar; vazio: criar um novo"`
	Nome string `json:"nome" jsonschema:"nome do tipo (até 60 caracteres)"`
}

type ListarCamposExtrasIn struct {
	Entidade string `json:"entidade,omitempty" jsonschema:"cliente, fornecedor, transportadora, funcionario, produto, servico, compra, cotacao, orcamento, venda, lancamento, oportunidade ou prospeccao (CRM de campo); vazio: todas"`
}

type SalvarCampoExtraIn struct {
	edicao.Precondicao
	ID          string   `json:"id,omitempty" jsonschema:"id (uuid) do campo extra a editar; vazio: criar um novo"`
	Entidade    string   `json:"entidade" jsonschema:"onde o campo aparece: cliente, fornecedor, transportadora, funcionario, produto, servico, compra, cotacao, orcamento, venda, lancamento, oportunidade ou prospeccao (CRM de campo; exige rotas.editar)"`
	Nome        string   `json:"nome" jsonschema:"nome do campo (até 60 caracteres)"`
	Tipo        string   `json:"tipo" jsonschema:"texto, numero, data, lista, multipla, cpf, cnpj ou sim_nao"`
	Opcoes      []string `json:"opcoes,omitempty" maxItems:"500" jsonschema:"as opções, apenas para os tipos lista e multipla"`
	Obrigatorio bool     `json:"obrigatorio,omitempty" jsonschema:"o campo precisa ser preenchido"`
	Ordem       int      `json:"ordem,omitempty" jsonschema:"posição do campo na tela (menor primeiro)"`
	Impressao   string   `json:"impressao,omitempty" jsonschema:"quando é exibido na impressão de compras e cotações: preenchido, sempre ou nunca"`
	Filtravel   bool     `json:"filtravel,omitempty" jsonschema:"o campo pode ser usado como filtro nas listas de clientes, oportunidades e prospecções (CRM); na edição, envie sempre o valor atual para não desativar o filtro"`
}

// addCadastrosAux: opções auxiliares de Cadastros (MCP-02): tipos de contato, tipos de endereço e campos extras. O mesmo service
// das rotas /tipos-contato, /tipos-endereco e /campos-extras; as permissões e a conferência de versão são as dele.
func addCadastrosAux(b *builder, d Deps) {
	b.em(acesso.IACadastros)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	for _, t := range []struct {
		aux            cadastros.Aux
		plural, sing   string
		nome, descList string
	}{
		{cadastros.TiposContato, "tipos_contato", "tipo_contato", "tipo de contato", "Lista os tipos de contato da empresa (Comercial, Financeiro, Cobrança…) usados nos contatos de clientes, fornecedores e transportadoras."},
		{cadastros.TiposEndereco, "tipos_endereco", "tipo_endereco", "tipo de endereço", "Lista os tipos de endereço da empresa (Entrega, Cobrança, Comercial…) usados nos endereços dos cadastros."},
	} {
		t := t
		def(b, &mcp.Tool{Name: "listar_" + t.plural, Description: t.descList, Annotations: ro},
			func(ctx context.Context, in ListarTiposAuxIn) (ItensOut[cadastros.TipoAux], error) {
				l, err := d.Cadastros.ListarAux(ctx, t.aux, in.Busca)
				return ItensOut[cadastros.TipoAux]{Itens: l}, err
			})
		def(b, &mcp.Tool{Name: "salvar_" + t.sing, Description: "Cria (sem id) ou renomeia um " + t.nome + ". Na edição, envie versao (atualizado_em lido em listar_" + t.plural + ") para recusar a alteração sobre um registro que mudou. Requer escopo mcp:write.", Annotations: escrita},
			func(ctx context.Context, in SalvarTipoAuxIn) (cadastros.TipoAux, error) {
				id, err := uidDeRegistroOpcional(in.ID, "id")
				if err != nil {
					return cadastros.TipoAux{}, err
				}
				return d.Cadastros.SalvarAux(ctx, t.aux, id, cadastros.TipoAuxInput{Precondicao: in.Precondicao, Nome: in.Nome})
			})
		def(b, &mcp.Tool{Name: "excluir_" + t.sing, Description: "Exclui um " + t.nome + ". Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
			func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
				id, err := uid(in.ID, "id")
				if err != nil {
					return ExcluidoOut{}, err
				}
				if err := d.Cadastros.ExcluirAux(ctx, t.aux, id); err != nil {
					return ExcluidoOut{}, err
				}
				return ExcluidoOut{Excluido: true, ID: in.ID}, nil
			})
	}
	def(b, &mcp.Tool{Name: "listar_campos_extras", Description: "Lista os campos extras (campos personalizados) das telas: de clientes, fornecedores, transportadoras, funcionários, produtos, serviços, compras, cotações, orçamentos, vendas, lançamentos e do CRM de campo (oportunidade e prospeccao), com tipo, opções, obrigatoriedade, ordem e se vale como filtro. Os ids são usados em campos_extras e no filtro «campo» das oportunidades e prospecções. Em campo do tipo numero, envie número JSON (1.5) ou texto em pt-BR: «1.000» é mil e «1,5» é um e meio.", Annotations: ro},
		func(ctx context.Context, in ListarCamposExtrasIn) (ItensOut[cadastros.CampoExtra], error) {
			l, err := d.Cadastros.ListarCamposExtras(ctx, in.Entidade)
			return ItensOut[cadastros.CampoExtra]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "salvar_campo_extra", Description: "Cria (sem id) ou edita um campo extra: entidade, nome, tipo (texto, numero, data, lista, multipla, cpf, cnpj, sim_nao), opções (apenas para lista), obrigatório, ordem, impressão e se vale como filtro (filtravel). Na edição, envie versao (atualizado_em) para recusar alteração sobre um registro já modificado. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarCampoExtraIn) (cadastros.CampoExtra, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return cadastros.CampoExtra{}, err
			}
			return d.Cadastros.SalvarCampoExtra(ctx, id, cadastros.CampoExtraInput{Precondicao: in.Precondicao, Entidade: in.Entidade, Nome: in.Nome, Tipo: in.Tipo, Opcoes: in.Opcoes, Obrigatorio: in.Obrigatorio, Ordem: in.Ordem, Impressao: in.Impressao, Filtravel: in.Filtravel})
		})
	def(b, &mcp.Tool{Name: "excluir_campo_extra", Description: "Exclui um campo extra (os valores já gravados nos cadastros deixam de aparecer; não há como recuperar). Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluidoOut{}, err
			}
			if err := d.Cadastros.ExcluirCampoExtra(ctx, id); err != nil {
				return ExcluidoOut{}, err
			}
			return ExcluidoOut{Excluido: true, ID: in.ID}, nil
		})
}
