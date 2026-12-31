package httpapi

import "testing"

// TROCA-LOJA-63: o que a gravação pela loja da sessão alcança. Área nova (fora da lista) já nasce protegida.
func TestGravaPelaLoja(t *testing.T) {
	for _, p := range []string{
		"/orcamentos", "/vendas/{id}", "/financeiro/contas-a-pagar", "/ajustes-estoque", "/fiscal/nfe/{id}/emitir", "/ia/conversar",
		"/ia/acoes/{id}/confirmar", "/config/numeracoes", "/config/numeracoes/modo", "/clientes/{id}/fidelidade/resgatar", "/chaves-api",
		"/area-que-ainda-nao-existe", "/pessoas/{id}/extrato/email", "/marketing/campanhas-roi", "/campo/clientes",
		"/reajustes-preco/previa", "/clientes/exportar/aprovacao", "/produtos/exportar/aprovacao",
	} {
		if !gravaPelaLoja(p) {
			t.Errorf("%s grava pela loja e ficou de fora da conferência", p)
		}
	}
	for _, p := range []string{
		"/clientes", "/clientes/{id}", "/fornecedores/{id}", "/produtos/{id}", "/servicos", "/tabelas-preco", "/configuracoes/gerais",
		"/config/seguranca", "/lojas/{id}", "/auth/refresh", "/eu/preferencias/{chave}", "/notificacoes/lidas", "/ia/config",
		"/ia/mensagens/{id}/voto", "/centros-custo/{id}", "/financeiro/formas-pagamento/{id}", "/financeiro/condicoes-pagamento/simulacao",
		"/vendas/simulacao-item", "/fiscal/nfse/calcular", "/financeiro/extratos/previa",
	} {
		if gravaPelaLoja(p) {
			t.Errorf("%s é da empresa ou da conta e não pode ser barrada por causa da loja", p)
		}
	}
	// POST que só lê passa; pedir aprovação e testar conexão gravam e continuam conferidos.
	for p := range SoLeitura {
		if gravaPelaLoja(p) {
			t.Errorf("%s só lê e não pode ser barrada por causa da loja", p)
		}
	}
	for _, p := range []string{
		"/relatorios-personalizados/exportar/aprovacao", "/compras-produtos/exportar/aprovacao", "/fiscal/nfse/xmls/aprovacao",
		"/financeiro/contas-bancarias/{id}/api/testar", "/migracao-gestaoclick/api/conexao/testar", "/campo/conferir",
		"/fiscal/nfe/{id}/consultar", "/fiscal/nfe/{id}/vinculos-pagamento/{vinculo_id}/conferir",
		// consomem aprovação ou leem pela loja da sessão
		"/relatorios-personalizados/exportar", "/fiscal/nfse/xmls", "/compras/xml", "/financeiro/rascunho-ia", "/ia/pedido-vivo/ler-arquivo",
	} {
		if !gravaPelaLoja(p) {
			t.Errorf("%s grava (ou depende da loja da sessão) e ficou de fora da conferência", p)
		}
	}
}
