// Package custosql guarda o que o relatório «Custo que subiu» (LX-14d) e o aviso do sino «Custo que subiu» (NOT-03, pela rotina
// diária de platform/eventos) precisam dizer igual: o que é o custo do cadastro e a partir de quantos % uma compra «subiu» o custo.
// Pacote folha: sem imports (o movimento de estoque e os eventos dependem dele, nunca o contrário).
package custosql

// Cadastro é o custo do cadastro do produto (alias i de itens): o custo da empresa.
const Cadastro = `i.custo + i.despesas_acessorias + i.outras_despesas`

// AltaPadraoPct é a alta mínima, em %, da compra sobre o custo registrado para o custo «ter subido» (padrão do relatório).
const AltaPadraoPct = 5
