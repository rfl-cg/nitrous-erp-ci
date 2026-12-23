// Package sqlcotacao guarda condições de SQL sobre cotações que mais de um módulo precisa repetir igual. Pacote folha: o estoque já
// depende da Agenda, então a condição que os dois usam não pode morar em nenhum deles.
package sqlcotacao

// CompraGerada é a cotação (alias c) que já virou compra com algum fornecedor. O «f» é local ao EXISTS; o texto é o mesmo que o
// relatório de Cotações sempre gerou (relatorios/testdata/param_dourado.txt).
const CompraGerada = `EXISTS (SELECT 1 FROM cotacao_fornecedores f WHERE f.cotacao_id = c.id AND f.compra_id IS NOT NULL)`
