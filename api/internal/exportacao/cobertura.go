package exportacao

import (
	"regexp"
	"sort"
	"strings"
)

// Cobertura: toda coluna das tabelas que a exportação lê está num arquivo do ZIP ou na lista revisada de exclusões abaixo, com o motivo. Um
// teste (contra o esquema real do banco) falha quando alguém cria uma coluna nova e não decide se ela sai: ninguém perde dado na saída sem
// perceber, e nenhum segredo entra sem ser visto.

var (
	reTabela = regexp.MustCompile(`(?:^|\bJOIN\s+)(\w+)\s+(\w+)\b`)
	reCampo  = regexp.MustCompile(`\b([a-z]{1,3})\.([a-z_0-9]+)\b`)
)

// ColunasExportadas devolve, por tabela, as colunas que os CSV montados do banco leem (para a coluna ou para ligar ao nome de outra tabela).
// Também traz as tabelas que saem por outros caminhos (anexos, e os cadastros e itens da exportação das telas, que a lista dos
// arquivos «dados-completos» cobre por inteiro).
func ColunasExportadas() map[string][]string {
	conjunto := map[string]map[string]bool{}
	for _, e := range entidadesDaEmpresa() {
		alias := map[string]string{}
		for _, m := range reTabela.FindAllStringSubmatch(e.from, -1) {
			alias[m[2]] = m[1]
		}
		texto := e.from
		for _, c := range e.colunas {
			texto += " " + c.expr
		}
		for _, m := range reCampo.FindAllStringSubmatch(texto, -1) {
			if t, ok := alias[m[1]]; ok {
				if conjunto[t] == nil {
					conjunto[t] = map[string]bool{}
				}
				conjunto[t][m[2]] = true
			}
		}
	}
	// os anexos saem pelo índice anexos/anexos.csv e pelos arquivos em anexos/
	conjunto["anexos"] = map[string]bool{"id": true, "entidade": true, "entidade_id": true, "nome": true, "mime": true, "tamanho": true, "storage_key": true, "created_at": true}
	out := map[string][]string{}
	for t, cs := range conjunto {
		for c := range cs {
			out[t] = append(out[t], c)
		}
		sort.Strings(out[t])
	}
	return out
}

// TabelasDaCobertura são as tabelas cujas colunas o teste confere contra o esquema: as que o arquivo «dados-completos» e os CSV do banco leem.
var TabelasDaCobertura = []string{"pessoas", "itens", "pessoa_enderecos", "pessoa_contatos", "pedidos", "pedido_itens", "pedido_parcelas", "lancamentos", "lancamento_baixas", "item_lojas", "estoque_movimentos", "anexos"}

// ExclusoesRevisadas são as colunas que ficam de fora, com o motivo (tabela → coluna → motivo). «tenant_id» vale para todas as tabelas.
var ExclusoesRevisadas = map[string]map[string]string{
	"*":                  {"tenant_id": "é a própria empresa: todo o ZIP já é só dela"},
	"pessoas":            {"foto_key": "chave interna do armazenamento (a foto é exportada em anexos/, quando existe)", "busca": "índice de busca, derivado do nome e do documento", "deleted_at": "somente são exportados cadastros não excluídos", "created_by": "identificador interno de quem criou", "promo_email_por": "identificador interno de quem registrou o consentimento", "promo_email_revisao": "controle interno da revisão do consentimento", "cobranca_saida_atualizado_em": "controle interno da régua de cobrança", "condicao_pagamento_id": "exportado pelo nome da condição", "vendedor_id": "exportado pelo nome do vendedor"},
	"itens":              {"busca": "índice de busca, derivado do nome e do código", "foto_key": "chave interna do armazenamento (as fotos são exportadas em anexos/)", "deleted_at": "somente são exportados itens não excluídos", "created_by": "identificador interno de quem criou", "catalogo_atualizado_em": "controle interno de sincronização do catálogo", "grupo_id": "exportado pelo nome do grupo", "unidade_id": "exportado pela sigla da unidade", "unidade_compra_id": "exportado pela sigla da unidade", "pai_id": "exportado pelo código do item principal"},
	"pessoa_enderecos":   {"id": "identificador interno sem uso fora da tabela", "pessoa_id": "exportado pelo código e pelo nome do cadastro", "tipo_endereco_id": "exportado pelo nome do tipo"},
	"pessoa_contatos":    {"id": "identificador interno sem uso fora da tabela", "pessoa_id": "exportado pelo código e pelo nome do cadastro", "tipo_contato_id": "exportado pelo nome do tipo"},
	"pedidos":            {"token": "chave do link público do orçamento: segredo, nunca é exportada", "busca": "índice de busca, derivado do número e do cliente", "deleted_at": "somente são exportados pedidos não excluídos", "created_by": "identificador interno de quem criou", "campanha_roi_id": "ligação interna com campanhas de marketing", "loja_id": "exportado pelo nome da loja", "cliente_id": "exportado pelo código e pelo nome do cliente", "vendedor_id": "exportado pelo nome do vendedor", "situacao_orcamento_id": "exportado pelo nome da situação", "situacao_venda_id": "exportado pelo nome da situação", "canal_id": "exportado pelo nome do canal", "centro_custo_id": "exportado pelo nome do centro de custo", "transportadora_id": "exportado pelo nome da transportadora", "motivo_perda_id": "exportado pelo nome do motivo", "condicao_pagamento_id": "exportado pelo nome da condição"},
	"pedido_itens":       {"pedido_id": "exportado como «ID do pedido»", "item_id": "exportado pelo código e pelo nome do item", "tabela_id": "exportado pelo nome da tabela de preço", "estoque_baixado": "controle interno de quais lotes e lojas a venda baixou (o estoque é exportado em estoque/movimentos.csv)", "embalagem_id": "exportado pela sigla da embalagem"},
	"pedido_parcelas":    {"pedido_id": "exportado como «ID do pedido»", "plano_conta_id": "exportado pelo nome da conta", "forma_id": "exportado pelo nome da forma de pagamento", "vale_id": "ligação interna com o vale usado no pagamento"},
	"lancamentos":        {"deleted_at": "somente são exportados lançamentos não excluídos", "created_by": "identificador interno de quem criou", "loja_id": "exportado pelo nome da loja", "pessoa_id": "exportado pelo nome do cadastro", "funcionario_id": "exportado pelo nome do funcionário", "plano_conta_id": "exportado pelo nome da conta", "centro_custo_id": "exportado pelo nome do centro de custo", "forma_pagamento_id": "exportado pelo nome da forma", "conta_bancaria_id": "exportado pelo nome da conta bancária", "situacao_id": "exportado pelo nome da situação"},
	"lancamento_baixas":  {"created_by": "identificador interno de quem criou", "lancamento_id": "exportado como «ID do lançamento»", "forma_id": "exportado pelo nome da forma", "conta_id": "exportado pelo nome da conta bancária", "juros_plano_id": "classificação contábil dos juros (derivável do plano do lançamento)", "juros_centro_id": "classificação contábil dos juros (derivável do centro do lançamento)", "desconto_plano_id": "classificação contábil do desconto (derivável do plano do lançamento)", "desconto_centro_id": "classificação contábil do desconto (derivável do centro do lançamento)", "tarifa_plano_id": "classificação contábil da tarifa (derivável do plano do lançamento)", "tarifa_centro_id": "classificação contábil da tarifa (derivável do centro do lançamento)"},
	"item_lojas":         {"item_id": "exportado pelo código e pelo nome do item", "loja_id": "exportado pelo nome da loja", "minimo_recuperado_em": "controle interno da recuperação do estoque mínimo"},
	"estoque_movimentos": {"loja_id": "exportado pelo nome da loja", "item_id": "exportado pelo código e pelo nome do item", "ator_id": "identificador interno de quem fez (o nome é exportado em «Responsável»)"},
	"anexos":             {"created_by": "identificador interno de quem enviou", "ordem": "posição de exibição na tela"},
}

// MotivoDeExclusao devolve por que a coluna não sai (vazio = não está na lista).
func MotivoDeExclusao(tabela, coluna string) string {
	if m, ok := ExclusoesRevisadas["*"][coluna]; ok {
		return m
	}
	return strings.TrimSpace(ExclusoesRevisadas[tabela][coluna])
}
