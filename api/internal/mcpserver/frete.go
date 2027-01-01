package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/frete"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// addFrete registra a cotação de frete (ME-01). Mesmo service do HTTP (frete.Service.Cotar). Só consulta: não grava nada nem compra
// etiqueta; conectar o Melhor Envio fica só na tela (OAuth precisa do navegador).
func addFrete(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	def(b, &mcp.Tool{Name: "cotar_frete", Description: "Cota o frete pelos provedores conectados na Central (Melhor Envio, Correios e Jadlog) e a entrega própria da loja (regras de frete cadastradas): CEP da loja de origem (o cadastrado na empresa), CEP de destino e o peso e as medidas dos produtos (ids e quantidades; o cadastro do produto traz peso e medidas) ou de uma caixa informada manualmente. Devolve os serviços (PAC, SEDEX, Jadlog…) dos provedores juntos, cada um com o provedor que cotou (provedor, provedor_nome), valor e prazo em dias úteis, do mais barato ao mais caro; os que não atendem o trecho são marcados e a falha de um provedor gera um aviso. Para a entrega própria por cidade ou bairro informe cidade_ibge (e bairro) do destino; para «frete grátis acima de X», valor_pedido. Não salva nada nem compra etiqueta. Exige vendas.vendas.ver ou vendas.orcamentos.ver e ao menos um provedor (Melhor Envio, Correios ou Jadlog) conectado na Central de integrações ou uma regra de frete próprio ativa.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in frete.FreteCotarIn) (frete.FreteCotacao, error) {
			return d.Frete.Cotar(ctx, in)
		})
	addFreteRegras(b, d)
}

// RegraFreteIDIn identifica uma regra de frete próprio.
type RegraFreteIDIn struct {
	ID string `json:"id" jsonschema:"id da regra de frete próprio (de listar_regras_frete)"`
}

// addFreteRegras: o cadastro do frete próprio da loja (FRT-02), nos mesmos métodos do service que a tela usa. A cotação em si fica
// em cotar_frete, que já traz a entrega própria junto das transportadoras.
func addFreteRegras(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	def(b, &mcp.Tool{Name: "listar_regras_frete", Description: "Lista as regras de frete próprio da loja (entrega local), ativas e inativas: tipo (cep = faixa de CEP, cidade = município pelo código IBGE, bairro), faixa, peso máximo em kg, valor, frete grátis acima de um valor, prazo em dias úteis, loja e ordem. Vale a regra mais específica (bairro, depois a menor faixa de CEP, depois a cidade); no empate, a de menor ordem. O resultado da regra aparece como «Entrega própria» em cotar_frete. Exige vendas.vendas.ver, vendas.orcamentos.ver ou vendas.auxiliares.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (struct {
			Regras []frete.RegraFrete `json:"regras"`
		}, error) {
			r, err := d.Frete.ListarRegras(ctx)
			return struct {
				Regras []frete.RegraFrete `json:"regras"`
			}{r}, err
		})
	def(b, &mcp.Tool{Name: "salvar_regra_frete", Description: "Cria uma regra de frete próprio (sem id) ou altera uma (com id; na alteração envie todos os campos, e o atualizado_em lido em versao para não sobrescrever a edição de outro usuário). Informe nome, tipo (cep: cep_de e cep_ate; cidade: cidade_ibge; bairro: cidade_ibge e bairro), valor e, opcionalmente, peso_ate (kg), gratis_acima, prazo_dias, ordem, loja_id e ativo. Peso acima do maior peso_ate de todas as regras do destino não tem opção de frete. Requer escopo mcp:write e vendas.auxiliares.criar ou editar.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in struct {
			ID string `json:"id,omitempty" jsonschema:"id da regra a alterar; vazio cria uma nova"`
			frete.RegraFreteInput
		}) (frete.RegraFrete, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return frete.RegraFrete{}, err
			}
			return d.Frete.SalvarRegra(ctx, id, in.RegraFreteInput)
		})
	def(b, &mcp.Tool{Name: "excluir_regra_frete", Description: "Exclui uma regra de frete próprio. Requer escopo mcp:write e vendas.auxiliares.excluir.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}},
		func(ctx context.Context, in RegraFreteIDIn) (struct {
			OK bool `json:"ok"`
		}, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return struct {
					OK bool `json:"ok"`
				}{}, err
			}
			err = d.Frete.ExcluirRegra(ctx, id)
			return struct {
				OK bool `json:"ok"`
			}{err == nil}, err
		})
}
