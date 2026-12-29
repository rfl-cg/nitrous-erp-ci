package contabilidade

import (
	"strings"
	"testing"
)

// UX-71: com 1 o nome, o verbo e o particípio vão para o singular; o resto da mensagem é o mesmo nos dois casos.
func TestTextoAvisoContribSingularEPlural(t *testing.T) {
	casos := []struct{ cod, um, varios string }{
		{"entrada_propria", "1 nota de entrada de emissão própria (não é devolução de venda) não foi incluída: não gera", "2 notas de entrada de emissão própria (não são devolução de venda) não foram incluídas: não geram"},
		{"devolucao_compra", "1 devolução de compra emitida:", "2 devoluções de compra emitidas:"},
		{"devolucao_nao_tributada", "1 item de devolução de venda sem tributação ficou", "2 itens de devolução de venda sem tributação ficaram"},
		{"item_sem_receita", "1 item de nota de saída sem receita (transferência, remessa, bonificação, devolução de compra) não foi incluído", "2 itens de nota de saída sem receita (transferência, remessa, bonificação, devolução de compra) não foram incluídos"},
		{"nota_sem_receita", "1 nota de saída sem receita não foi incluída", "2 notas de saída sem receita não foram incluídas"},
		{"compra_sem_xml", "1 nota de compra sem o XML (lançada manualmente) não gera", "2 notas de compra sem o XML (lançadas manualmente) não geram"},
		{"compra_sem_credito", "1 nota de compra sem direito a crédito (fornecedor sem destaque de PIS/Cofins, monofásico, ST, alíquota zero, CFOP de uso e consumo ou ativo) não foi incluída", "2 notas de compra sem direito a crédito (fornecedor sem destaque de PIS/Cofins, monofásico, ST, alíquota zero, CFOP de uso e consumo ou ativo) não foram incluídas"},
		{"fornecedor_sem_destaque", "1 item de compra com CST 49/99 ou sem PIS/Cofins no XML de fornecedor que não é do Simples Nacional não gerou", "2 itens de compra com CST 49/99 ou sem PIS/Cofins no XML de fornecedor que não é do Simples Nacional não geraram"},
		{"credito_simples", "1 item de compra de fornecedor do Simples Nacional gerou", "2 itens de compra de fornecedor do Simples Nacional geraram"},
		{"compra_monofasica", "1 item de compra sem crédito", "2 itens de compra sem crédito"},
		{"f100_nao_pj", "1 lançamento do bloco F sem fornecedor", "2 lançamentos do bloco F sem fornecedor"},
		{"servico_retencao", "1 NFS-e com PIS/Cofins retido", "2 NFS-e com PIS/Cofins retido"},
	}
	for _, c := range casos {
		um, _ := textoAvisoContrib(c.cod, 1)
		dois, _ := textoAvisoContrib(c.cod, 2)
		restoUm, okUm := strings.CutPrefix(um, c.um)
		restoDois, okDois := strings.CutPrefix(dois, c.varios)
		if !okUm || !okDois || restoUm != restoDois {
			t.Errorf("%s:\n 1 = %q\n 2 = %q", c.cod, um, dois)
		}
	}
	if _, ok := textoAvisoContrib("codigo_sem_mensagem", 1); ok {
		t.Error("código sem mensagem não vira aviso")
	}
}
