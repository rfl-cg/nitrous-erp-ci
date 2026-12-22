// Package sqlcotacao guarda condições de SQL sobre cotações que mais de um módulo precisa repetir igual. Pacote folha: o estoque já
// depende da Agenda, então a condição que os dois usam não pode morar em nenhum deles.
package sqlcotacao

// CompraGerada é a cotação (alias c) que já virou compra com algum fornecedor. O alias de dentro é próprio para não colidir com o
// «f» das outras subconsultas.
const CompraGerada = `EXISTS (SELECT 1 FROM cotacao_fornecedores g WHERE g.cotacao_id = c.id AND g.compra_id IS NOT NULL)`
