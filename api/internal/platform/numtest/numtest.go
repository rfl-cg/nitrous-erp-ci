// Package numtest guarda a lista de entradas digitadas que as tabelas «antigo × novo» dos leitores de número usam (regra 11,
// DUP-121b/c): cada leitor que passou a `num.Dec`/`num.Texto` confere, com a cópia do leitor antigo ao lado, que todo número
// aceito antes continua com o mesmo valor. Só os testes importam este pacote.
package numtest

// Entradas são os textos que as pessoas digitam num campo de número: com e sem milhar, com os dois separadores, vazio, com
// espaço, negativo, inválido, notação científica e o milhar em vírgula do inglês. Cada leitor acrescenta o seu máximo e o
// valor logo acima dele.
var Entradas = []string{"1234,56", "1.234,56", "1234.56", "-5", "", " 7 ", "1,234.56", "abc", "1.234.56", "0", "5,5", "5.5", "100", "100,01",
	"1,234", "1.234", "+2", ".5", "1.", "1e3", "-0,5", "1,2,3",
	// milhar mal posto: nenhum leitor aceita (antes de DUP-121 só o ponto depois da vírgula era recusado)
	"1.2,3", "12.5,5", "000.,5", "1.23,456", "1.234.5,6", "12.345.67,8", Longa}

// Longa passa de 30 caracteres: os leitores antigos aceitavam, num.Texto recusa (limite documentado no PENDENCIAS).
const Longa = "0,00000000000000000000000000001"

// MilharMalPosto são as entradas que nenhum leitor aceita.
var MilharMalPosto = []string{"1.2,3", "12.5,5", "000.,5", "1.23,456", "1.234.5,6", "12.345.67,8", "1.234.56", "1,234.56"}
