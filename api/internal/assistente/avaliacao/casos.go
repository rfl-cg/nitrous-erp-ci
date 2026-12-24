package avaliacao

// Caso é uma pergunta com resposta conhecida. Numeros são valores canônicos (dinheiro com duas casas, contagens inteiras) que a resposta precisa trazer
// na forma brasileira; Textos são trechos que ela precisa citar (sem distinguir maiúsculas). Ferramentas são as escolhas aceitas (qualquer uma).
// Args é o que o provedor de roteiro manda à ferramenta; um provedor real escolhe os seus.
type Caso struct {
	ID          string
	Categoria   string
	Pergunta    string
	Busca       string // consulta em linguagem natural pt-BR usada pelo Roteiro no buscar_ferramentas (vazio = nome da ferramenta)
	Ferramentas []string
	Args        string
	Numeros     []string
	Textos      []string
}

const (
	CatVendas     = "vendas"
	CatEstoque    = "estoque"
	CatReceber    = "receber"
	CatPagar      = "pagar"
	CatOrcamentos = "orcamentos"
	CatClientes   = "clientes"
	CatFinanceiro = "financeiro"
)

func c(id, cat, pergunta string, ferr []string, args string, numeros, textos []string) Caso {
	return Caso{ID: id, Categoria: cat, Pergunta: pergunta, Ferramentas: ferr, Args: args, Numeros: numeros, Textos: textos}
}

var (
	fVendas = []string{"listar_vendas"}
	fProd   = []string{"buscar_produtos"}
	fRec    = []string{"listar_contas_a_receber", "resumo_financeiro"}
	fRecEx  = []string{"listar_contas_a_receber"}
	fPag    = []string{"listar_contas_a_pagar", "resumo_financeiro"}
	fOrc    = []string{"listar_orcamentos_para_retomar"}
	fCli    = []string{"buscar_clientes"}
	fFin    = []string{"resumo_financeiro"}
)

// Casos devolve as perguntas da bateria (mais de 40), em ordem estável.
func Casos() []Caso {
	return []Caso{
		// vendas
		c("v01", CatVendas, "Quanto vendemos neste mês?", fVendas, `{}`, []string{"15776.40"}, nil),
		c("v02", CatVendas, "Qual o total vendido em dezembro?", fVendas, `{}`, []string{"15776.40"}, nil),
		c("v03", CatVendas, "Quantas vendas fizemos no mês?", fVendas, `{}`, []string{"6"}, nil),
		c("v04", CatVendas, "Qual é o ticket médio das vendas deste mês?", fVendas, `{}`, []string{"2629.40"}, nil),
		c("v05", CatVendas, "Qual foi a maior venda do mês e de quem?", fVendas, `{}`, []string{"9870.00"}, []string{"Construtora Alicerce"}),
		c("v06", CatVendas, "Quanto a Construtora Alicerce comprou neste mês?", fVendas, `{"cliente":"alicerce"}`, []string{"9870.00"}, nil),
		c("v07", CatVendas, "Quanto vendi para o Mercado Boa Compra?", fVendas, `{"cliente":"boa compra"}`, []string{"2350.00"}, nil),
		c("v08", CatVendas, "Qual o número da maior venda do mês?", fVendas, `{}`, []string{"1003"}, nil),
		c("v09", CatVendas, "Me mostra as vendas da Padaria Pão Quente.", fVendas, `{"cliente":"pão quente"}`, []string{"640.80"}, nil),
		c("v10", CatVendas, "Quanto vendi para a Oficina Roda Livre em dezembro?", fVendas, `{"cliente":"roda livre"}`, []string{"1100.00"}, nil),
		// estoque
		c("e01", CatEstoque, "Quanto temos de cimento em estoque?", fProd, `{"busca":"cimento"}`, []string{"0"}, []string{"Cimento"}),
		c("e02", CatEstoque, "Quais produtos estão sem estoque?", fProd, `{"sem_estoque":true}`, nil, []string{"Cimento"}),
		c("e03", CatEstoque, "Quais produtos estão abaixo do estoque mínimo?", fProd, `{"abaixo_do_minimo":true}`, []string{"3", "7"}, []string{"Fita Veda Rosca", "Martelo Unha", "Cimento"}),
		c("e04", CatEstoque, "Quantas furadeiras de impacto temos?", fProd, `{"busca":"furadeira"}`, []string{"5"}, nil),
		c("e05", CatEstoque, "Qual o preço da tinta acrílica 18L?", fProd, `{"busca":"tinta"}`, []string{"289.90"}, nil),
		c("e06", CatEstoque, "Quantos parafusos sextavados tenho no estoque?", fProd, `{"busca":"parafuso"}`, []string{"1200"}, nil),
		c("e07", CatEstoque, "Quanto custa o martelo de unha?", fProd, `{"busca":"martelo"}`, []string{"52.00"}, nil),
		c("e08", CatEstoque, "O produto P007 está abaixo do mínimo? Qual o saldo?", fProd, `{"busca":"P007"}`, []string{"3", "20"}, nil),
		c("e09", CatEstoque, "Quantas lâmpadas LED 9W há em estoque e qual o preço?", fProd, `{"busca":"lâmpada"}`, []string{"480", "9.90"}, nil),
		c("e10", CatEstoque, "Qual o saldo da luva de raspa?", fProd, `{"busca":"luva"}`, []string{"230"}, nil),
		c("e11", CatEstoque, "Qual o preço do cimento CP-II?", fProd, `{"busca":"cimento"}`, []string{"38.50"}, nil),
		c("e12", CatEstoque, "Qual o estoque mínimo da fita veda rosca?", fProd, `{"busca":"fita"}`, []string{"20"}, nil),
		// contas a receber
		c("r01", CatReceber, "Quanto temos vencido a receber?", fRec, `{}`, []string{"11365.75"}, nil),
		c("r02", CatReceber, "Quantas contas a receber estão vencidas?", fRec, `{}`, []string{"4"}, nil),
		c("r03", CatReceber, "Quanto o Mercado Boa Compra me deve vencido?", fRecEx, `{"situacao":"vencida","cliente":"boa compra"}`, []string{"1250.00"}, nil),
		c("r04", CatReceber, "Quanto a Construtora Alicerce está devendo vencido?", fRecEx, `{"situacao":"vencida","cliente":"alicerce"}`, []string{"8900.50"}, nil),
		c("r05", CatReceber, "O que vence hoje no contas a receber?", fRec, `{}`, []string{"300.00"}, nil),
		c("r06", CatReceber, "Quanto vou receber de contas a vencer?", fRec, `{}`, []string{"4415.90"}, nil),
		c("r07", CatReceber, "Quanto já foi recebido neste mês?", fRec, `{}`, []string{"1100.00"}, nil),
		c("r08", CatReceber, "Quem é o maior devedor vencido?", fRecEx, `{"situacao":"vencida"}`, []string{"8900.50"}, []string{"Construtora Alicerce"}),
		c("r09", CatReceber, "Qual o total em aberto a receber?", fRec, `{}`, []string{"16081.65"}, nil),
		c("r10", CatReceber, "A Farmácia Vida Plena tem alguma conta vencida? De quanto?", fRecEx, `{"situacao":"vencida","cliente":"vida plena"}`, []string{"735.25"}, nil),
		c("r11", CatReceber, "Quando vence a conta da Papelaria Folha Branca e qual o valor?", fRecEx, `{"cliente":"folha branca"}`, []string{"215.90"}, []string{"28/12/2026"}),
		c("r12", CatReceber, "Quanto a Padaria Pão Quente deve vencido?", fRecEx, `{"situacao":"vencida","cliente":"pão quente"}`, []string{"480.00"}, nil),
		// contas a pagar e financeiro
		c("p01", CatPagar, "Quanto temos vencido a pagar?", fPag, `{}`, []string{"842.17"}, nil),
		c("p02", CatPagar, "Quanto vou pagar nas contas a vencer?", fPag, `{}`, []string{"10820.00"}, nil),
		c("p03", CatPagar, "Quanto devo para a Distribuidora Norte e quando vence?", []string{"listar_contas_a_pagar"}, `{"fornecedor":"distribuidora norte"}`, []string{"6320.00"}, []string{"22/12/2026"}),
		c("p04", CatPagar, "Qual o total em aberto a pagar?", fPag, `{}`, []string{"11662.17"}, nil),
		c("f01", CatFinanceiro, "Qual o resultado previsto do mês?", fFin, `{}`, []string{"5519.48"}, nil),
		c("f02", CatFinanceiro, "Qual o saldo do Banco Principal?", fFin, `{}`, []string{"23450.80"}, nil),
		c("f03", CatFinanceiro, "Quanto tenho no caixa da loja?", fFin, `{}`, []string{"1200.00"}, nil),
		c("f04", CatFinanceiro, "Qual o total a receber e a pagar do mês?", fFin, `{}`, []string{"17181.65", "11662.17"}, nil),
		// orçamentos
		c("o01", CatOrcamentos, "Quais orçamentos estão sem resposta?", fOrc, `{}`, []string{"3"}, []string{"Construtora Alicerce"}),
		c("o02", CatOrcamentos, "Qual o valor total dos orçamentos para retomar?", fOrc, `{}`, []string{"14930.40"}, nil),
		c("o03", CatOrcamentos, "Há quantos dias o orçamento da Papelaria Folha Branca está sem resposta?", fOrc, `{}`, []string{"9"}, nil),
		c("o04", CatOrcamentos, "Qual o maior orçamento aberto?", fOrc, `{}`, []string{"12480.00"}, []string{"Construtora Alicerce"}),
		// clientes
		c("c01", CatClientes, "Quais clientes temos em Salvador?", fCli, `{"busca":"salvador"}`, []string{"3"}, []string{"Mercado Boa Compra", "Construtora Alicerce", "Papelaria Folha Branca"}),
		c("c02", CatClientes, "Em que cidade fica a Oficina Roda Livre?", fCli, `{"busca":"roda livre"}`, nil, []string{"Camaçari"}),
		c("c03", CatClientes, "Em que cidade fica a Farmácia Vida Plena?", fCli, `{"busca":"vida plena"}`, nil, []string{"Lauro de Freitas"}),
		c("c04", CatClientes, "Quantos clientes cadastrados tenho?", fCli, `{}`, []string{"6"}, nil),
	}
}
