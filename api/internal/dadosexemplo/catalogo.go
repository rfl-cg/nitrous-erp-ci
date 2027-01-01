package dadosexemplo

import (
	"fmt"
	"strings"
)

// O catálogo é fixo e determinístico: a mesma carga sempre cria os mesmos registros, cada um com uma chave estável («produto-07»).
// É o que faz carregar duas vezes não duplicar (o que já tem marca é pulado) e deixa os testes conferirem os números.
// Nada aqui é dado de pessoa de verdade: nomes inventados com «(exemplo)», e-mails em @nitrous.test, telefones de faixa fictícia e
// nenhum CPF ou CNPJ.

const (
	QtdClientes     = 10
	QtdFornecedores = 2
	QtdProdutos     = 20
	QtdVendas       = 14
	QtdLancamentos  = 6
	// JanelaDias: as vendas e os lançamentos se espalham pelos últimos 30 dias (os lançamentos a vencer vão um pouco além de hoje).
	JanelaDias = 30
)

// Entidades marcadas na tabela dados_exemplo.
const (
	EntCliente    = "cliente"
	EntFornecedor = "fornecedor"
	EntProduto    = "produto"
	EntVenda      = "venda"
	EntLancamento = "lancamento"
)

type pessoaExemplo struct {
	Chave, Nome, Razao, Tipo, Email, Telefone string
}

type produtoExemplo struct {
	Chave, Nome, Custo, Preco string
}

type linhaVenda struct {
	Produto int // índice em produtos
	Qtd     string
}

type vendaExemplo struct {
	Chave   string
	HaDias  int // data da venda = hoje − HaDias
	Cliente int // índice em clientes
	Linhas  []linhaVenda
}

type lancamentoExemplo struct {
	Chave, Tipo, Descricao, Valor string
	Dias                          int // vencimento = hoje + Dias (negativo: já venceu)
	Pessoa                        int // índice em fornecedores (pagar) ou clientes (receber); -1 = sem pessoa
}

var fornecedores = []pessoaExemplo{
	{"fornecedor-01", "Distribuidora Aurora (exemplo)", "Distribuidora Aurora Ltda (exemplo)", "PJ", "contato@aurora.nitrous.test", "1155500201"},
	{"fornecedor-02", "Atacado Boa Safra (exemplo)", "Atacado Boa Safra Ltda (exemplo)", "PJ", "vendas@boasafra.nitrous.test", "1155500202"},
}

var clientes = []pessoaExemplo{
	{"cliente-01", "Padaria Pão Quente (exemplo)", "Padaria Pão Quente Ltda (exemplo)", "PJ", "compras@paoquente.nitrous.test", "1195550101"},
	{"cliente-02", "Mariana Costa (exemplo)", "", "PF", "mariana.costa@nitrous.test", "1195550102"},
	{"cliente-03", "Restaurante Sabor da Casa (exemplo)", "Sabor da Casa Alimentos Ltda (exemplo)", "PJ", "pedidos@sabordacasa.nitrous.test", "1195550103"},
	{"cliente-04", "Carlos Menezes (exemplo)", "", "PF", "carlos.menezes@nitrous.test", "1195550104"},
	{"cliente-05", "Escola Recanto Feliz (exemplo)", "Escola Recanto Feliz Ltda (exemplo)", "PJ", "secretaria@recantofeliz.nitrous.test", "1195550105"},
	{"cliente-06", "Fernanda Lima (exemplo)", "", "PF", "fernanda.lima@nitrous.test", "1195550106"},
	{"cliente-07", "Mercadinho do Bairro (exemplo)", "Mercadinho do Bairro Ltda (exemplo)", "PJ", "gerencia@mercadinhodobairro.nitrous.test", "1195550107"},
	{"cliente-08", "Paulo Andrade (exemplo)", "", "PF", "paulo.andrade@nitrous.test", "1195550108"},
	{"cliente-09", "Clínica Vida Plena (exemplo)", "Clínica Vida Plena Ltda (exemplo)", "PJ", "administrativo@vidaplena.nitrous.test", "1195550109"},
	{"cliente-10", "Juliana Rocha (exemplo)", "", "PF", "juliana.rocha@nitrous.test", "1195550110"},
}

// Custo e preço de venda em reais, texto decimal (o preço vai na tabela de preço padrão).
var produtos = []produtoExemplo{
	{"produto-01", "Arroz tipo 1 5 kg (exemplo)", "22.00", "29.90"},
	{"produto-02", "Feijão carioca 1 kg (exemplo)", "6.50", "9.90"},
	{"produto-03", "Açúcar refinado 1 kg (exemplo)", "3.20", "5.49"},
	{"produto-04", "Café torrado 500 g (exemplo)", "12.00", "18.90"},
	{"produto-05", "Óleo de soja 900 ml (exemplo)", "5.80", "8.99"},
	{"produto-06", "Macarrão espaguete 500 g (exemplo)", "2.90", "4.99"},
	{"produto-07", "Leite integral 1 L (exemplo)", "3.90", "5.99"},
	{"produto-08", "Água mineral 500 ml (exemplo)", "0.90", "2.50"},
	{"produto-09", "Refrigerante cola 2 L (exemplo)", "5.50", "9.49"},
	{"produto-10", "Biscoito recheado 140 g (exemplo)", "1.80", "3.49"},
	{"produto-11", "Sabão em pó 1 kg (exemplo)", "9.00", "14.90"},
	{"produto-12", "Detergente 500 ml (exemplo)", "1.60", "2.99"},
	{"produto-13", "Papel higiênico 12 rolos (exemplo)", "14.00", "22.90"},
	{"produto-14", "Shampoo 350 ml (exemplo)", "8.50", "15.90"},
	{"produto-15", "Sabonete 90 g (exemplo)", "1.20", "2.49"},
	{"produto-16", "Caderno 10 matérias (exemplo)", "11.00", "19.90"},
	{"produto-17", "Caneta esferográfica azul (exemplo)", "0.80", "2.00"},
	{"produto-18", "Lâmpada LED 9 W (exemplo)", "6.00", "12.90"},
	{"produto-19", "Pilha AA cartela com 4 (exemplo)", "7.00", "13.90"},
	{"produto-20", "Fita adesiva 45 mm (exemplo)", "2.50", "5.90"},
}

// EstoqueInicial por produto: bem acima do que as vendas de exemplo consomem, para nenhuma ficar sem saldo.
const estoqueInicial = "120"

// diasDasVendas espalha as 14 vendas pelos últimos 30 dias, da mais antiga à de hoje.
var diasDasVendas = [QtdVendas]int{29, 27, 25, 22, 20, 18, 15, 13, 11, 8, 6, 4, 2, 0}

func vendasCatalogo() []vendaExemplo {
	out := make([]vendaExemplo, QtdVendas)
	for j := range out {
		linhas := make([]linhaVenda, 0, 3)
		for k := 0; k < 1+j%3; k++ { // 1, 2 ou 3 linhas, produtos diferentes dentro da venda
			linhas = append(linhas, linhaVenda{Produto: (j*3 + k*7) % QtdProdutos, Qtd: fmt.Sprint(1 + (j+k)%4)})
		}
		out[j] = vendaExemplo{Chave: fmt.Sprintf("venda-%02d", j+1), HaDias: diasDasVendas[j], Cliente: j % QtdClientes, Linhas: linhas}
	}
	return out
}

// lancamentosCatalogo: contas avulsas, todas em aberto (a baixa fica para a pessoa testar), umas vencidas e outras a vencer.
func lancamentosCatalogo() []lancamentoExemplo {
	return []lancamentoExemplo{
		{"lancamento-01", "pagar", "Aluguel da loja (exemplo)", "2800.00", -25, -1},
		{"lancamento-02", "pagar", "Energia elétrica (exemplo)", "430.50", -12, -1},
		{"lancamento-03", "pagar", "Compra de mercadorias, Distribuidora Aurora (exemplo)", "1650.00", -6, 0},
		{"lancamento-04", "pagar", "Internet e telefone (exemplo)", "189.90", 5, -1},
		{"lancamento-05", "receber", "Venda a prazo, Padaria Pão Quente (exemplo)", "720.00", -3, 0},
		{"lancamento-06", "receber", "Venda a prazo, Restaurante Sabor da Casa (exemplo)", "985.40", 9, 2},
	}
}

// ContagemExemplo é o número de registros por tipo (a carga, a remoção e o status usam o mesmo formato).
type ContagemExemplo struct {
	Clientes     int `json:"clientes"`
	Fornecedores int `json:"fornecedores"`
	Produtos     int `json:"produtos"`
	Vendas       int `json:"vendas"`
	Lancamentos  int `json:"lancamentos"`
}

// Total soma todos os tipos.
func (c ContagemExemplo) Total() int {
	return c.Clientes + c.Fornecedores + c.Produtos + c.Vendas + c.Lancamentos
}

// CatalogoTotal é o que uma carga completa cria.
func CatalogoTotal() ContagemExemplo {
	return ContagemExemplo{Clientes: QtdClientes, Fornecedores: QtdFornecedores, Produtos: QtdProdutos, Vendas: QtdVendas, Lancamentos: QtdLancamentos}
}

func (c *ContagemExemplo) soma(entidade string) {
	switch entidade {
	case EntCliente:
		c.Clientes++
	case EntFornecedor:
		c.Fornecedores++
	case EntProduto:
		c.Produtos++
	case EntVenda:
		c.Vendas++
	case EntLancamento:
		c.Lancamentos++
	}
}

// emailExemplo diz se o e-mail é de exemplo (domínio de teste, nunca entrega de verdade).
func emailExemplo(email string) bool {
	return strings.HasSuffix(email, "@nitrous.test") || strings.Contains(email, ".nitrous.test")
}
