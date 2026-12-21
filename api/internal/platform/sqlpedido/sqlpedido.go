// Package sqlpedido guarda condições de SQL sobre pedidos que mais de um módulo precisa repetir igual. Pacote folha.
package sqlpedido

// AprovadaSemFinanceiro é a venda aprovada que ainda não lançou o financeiro: pd = pedidos, sp = situacoes_pedido da venda
// (pd.situacao_venda_id). Conta no «comprometido» do limite de crédito do cliente e no aviso de pedido parado (NOT-02).
const AprovadaSemFinanceiro = `pd.etapa = 'venda' AND pd.deleted_at IS NULL AND sp.lanca_estoque AND NOT sp.lanca_financeiro`
