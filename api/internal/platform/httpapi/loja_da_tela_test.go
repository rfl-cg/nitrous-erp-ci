package httpapi

import "testing"

// TROCA-LOJA-63: o que a gravação pela loja da sessão alcança. Área nova (fora da lista) já nasce protegida.
func TestGravaPelaLoja(t *testing.T) {
	for _, p := range []string{
		"/orcamentos", "/vendas/{id}", "/financeiro/contas-a-pagar", "/ajustes-estoque", "/fiscal/nfe/{id}/emitir", "/ia/conversar",
		"/ia/acoes/{id}/confirmar", "/config/numeracoes", "/config/numeracoes/modo", "/clientes/{id}/fidelidade/resgatar", "/chaves-api",
		"/area-que-ainda-nao-existe", "/pessoas/{id}/extrato/email", "/marketing/campanhas-roi", "/campo/clientes",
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
}
