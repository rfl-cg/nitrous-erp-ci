package vendas

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TEST-111: o hash que a assinatura do cliente prova. Muda o que o cliente aceitou, muda o hash; o que é controle interno não muda.
// Estes testes fixam o que o código faz hoje, sem opinar.

func itemHashTeste(codigo, qtd, unit, subtotal string) PedidoItem {
	return PedidoItem{ItemID: uuid.New(), Tipo: "produto", Codigo: codigo, Nome: "Produto " + codigo, Quantidade: qtd, Unidade: "UN", ValorUnit: unit, Subtotal: subtotal}
}

func pedidoHashTeste() Pedido {
	return Pedido{
		ClienteNome: "Cliente Teste", ClienteDocumento: "12345678909",
		Itens: []PedidoItem{itemHashTeste("A1", "2", "50.00", "100.00"), itemHashTeste("B2", "1", "30.00", "30.00")},
		Frete: "10.00", DescontoValor: "5.00", TotalProdutos: "130.00", TotalServicos: "0.00", Total: "135.00", Condicao: "parcelado",
		Parcelas: []ParcelaPedido{
			{Numero: 1, Vencimento: "2026-12-10", Valor: "67.50", FormaNome: "Boleto"},
			{Numero: 2, Vencimento: "2027-01-10", Valor: "67.50", FormaNome: "Boleto"},
		},
		Validade: "15 dias", PrazoEntrega: "5 dias úteis", AosCuidados: "Maria", Introducao: "Proposta", TransportadoraNome: "Rápido",
		Observacoes: "Entregar pela manhã", EnderecoEntrega: &EnderecoEntrega{CEP: "01001000", Logradouro: "Rua A", Numero: "10", Cidade: "São Paulo", UF: "SP"},
	}
}

func TestHashPedidoMesmoPedidoDaOMesmoHash(t *testing.T) {
	a, b := pedidoHashTeste(), pedidoHashTeste() // itens com ItemID diferente: o id não entra
	ha, hb := hashPedido(a), hashPedido(b)
	if ha != hb {
		t.Fatalf("o mesmo conteúdo deu hashes diferentes: %s e %s", ha, hb)
	}
	if len(ha) != 64 || strings.Trim(ha, "0123456789abcdef") != "" {
		t.Fatalf("hash = %q, queria 64 caracteres hexadecimais minúsculos", ha)
	}
}

func TestHashPedidoMudaComOQueOClienteAceita(t *testing.T) {
	casos := map[string]func(p *Pedido){
		"nome do cliente":       func(p *Pedido) { p.ClienteNome = "Outro" },
		"documento":             func(p *Pedido) { p.ClienteDocumento = "00000000000" },
		"quantidade":            func(p *Pedido) { p.Itens[0].Quantidade = "3" },
		"valor unitário":        func(p *Pedido) { p.Itens[0].ValorUnit = "50.01" },
		"subtotal da linha":     func(p *Pedido) { p.Itens[1].Subtotal = "29.99" },
		"desconto da linha":     func(p *Pedido) { p.Itens[0].Desconto = "10" },
		"código do item":        func(p *Pedido) { p.Itens[1].Codigo = "C3" },
		"nome do item":          func(p *Pedido) { p.Itens[0].Nome = "Outro nome" },
		"unidade":               func(p *Pedido) { p.Itens[0].Unidade = "CX" },
		"detalhes da linha":     func(p *Pedido) { p.Itens[0].Detalhes = "cor azul" },
		"variação":              func(p *Pedido) { p.Itens[0].Variacao = "G" },
		"item a mais":           func(p *Pedido) { p.Itens = append(p.Itens, itemHashTeste("D4", "1", "1.00", "1.00")) },
		"item a menos":          func(p *Pedido) { p.Itens = p.Itens[:1] },
		"frete":                 func(p *Pedido) { p.Frete = "11.00" },
		"desconto geral":        func(p *Pedido) { p.DescontoValor = "6.00" },
		"total de produtos":     func(p *Pedido) { p.TotalProdutos = "131.00" },
		"total de serviços":     func(p *Pedido) { p.TotalServicos = "1.00" },
		"total":                 func(p *Pedido) { p.Total = "136.00" },
		"condição":              func(p *Pedido) { p.Condicao = "avista" },
		"valor da parcela":      func(p *Pedido) { p.Parcelas[0].Valor = "67.51" },
		"vencimento":            func(p *Pedido) { p.Parcelas[1].Vencimento = "2027-01-11" },
		"forma da parcela":      func(p *Pedido) { p.Parcelas[0].FormaNome = "Pix" },
		"observação da parcela": func(p *Pedido) { p.Parcelas[0].Observacao = "entrada" },
		"número da parcela":     func(p *Pedido) { p.Parcelas[1].Numero = 3 },
		"parcela a menos":       func(p *Pedido) { p.Parcelas = p.Parcelas[:1] },
		"validade":              func(p *Pedido) { p.Validade = "30 dias" },
		"prazo de entrega":      func(p *Pedido) { p.PrazoEntrega = "10 dias" },
		"aos cuidados":          func(p *Pedido) { p.AosCuidados = "João" },
		"introdução":            func(p *Pedido) { p.Introducao = "Outra" },
		"transportadora":        func(p *Pedido) { p.TransportadoraNome = "Lento" },
		"observações":           func(p *Pedido) { p.Observacoes = "Entregar à tarde" },
		"endereço de entrega":   func(p *Pedido) { p.EnderecoEntrega.Numero = "11" },
		"sem endereço":          func(p *Pedido) { p.EnderecoEntrega = nil },
	}
	base := hashPedido(pedidoHashTeste())
	for nome, muda := range casos {
		p := pedidoHashTeste()
		muda(&p)
		if hashPedido(p) == base {
			t.Errorf("%s: o hash devia mudar", nome)
		}
	}
}

func TestHashPedidoAOrdemDosItensMudaOHash(t *testing.T) {
	a := pedidoHashTeste()
	b := pedidoHashTeste()
	b.Itens[0], b.Itens[1] = b.Itens[1], b.Itens[0]
	if hashPedido(a) == hashPedido(b) {
		t.Fatal("trocar a ordem das linhas devia mudar o hash (o documento que o cliente viu tem outra ordem)")
	}
}

func TestHashPedidoAOrdemDasParcelasMudaOHash(t *testing.T) {
	a := pedidoHashTeste()
	b := pedidoHashTeste()
	b.Parcelas[0], b.Parcelas[1] = b.Parcelas[1], b.Parcelas[0]
	if hashPedido(a) == hashPedido(b) {
		t.Fatal("trocar a ordem das parcelas devia mudar o hash")
	}
}

func TestHashPedidoNaoMudaComControleInterno(t *testing.T) {
	// Fixa o que fica fora do hash: assinar não pode «alterar» o que foi assinado, e o que é só controle da empresa não invalida o aceite.
	casos := map[string]func(p *Pedido){
		"data da venda":            func(p *Pedido) { p.DataVenda = "2026-12-31" },
		"observação interna":       func(p *Pedido) { p.ObservacoesInternas = "cliente difícil" },
		"id do pedido":             func(p *Pedido) { p.ID = uuid.New() },
		"id dos itens":             func(p *Pedido) { p.Itens[0].ItemID = uuid.New() },
		"nome fantasia":            func(p *Pedido) { p.ClienteFantasia = "Fantasia" },
		"e-mail do cliente":        func(p *Pedido) { p.ClienteEmail = "x@nitrous.test" },
		"telefone do cliente":      func(p *Pedido) { p.ClienteTelefone = "11999999999" },
		"NCM do item":              func(p *Pedido) { p.Itens[0].NCM = "12345678" },
		"custo do item":            func(p *Pedido) { p.Itens[0].CustoUnit = "20.00" },
		"id da forma da parcela":   func(p *Pedido) { id := uuid.New(); p.Parcelas[0].FormaID = &id },
		"observação interna vazia": func(p *Pedido) { p.ObservacoesInternas = "" },
	}
	base := hashPedido(pedidoHashTeste())
	for nome, muda := range casos {
		p := pedidoHashTeste()
		muda(&p)
		if got := hashPedido(p); got != base {
			t.Errorf("%s: o hash não devia mudar", nome)
		}
	}
}

func TestHashPedidoIgnoraALinhaDeAssinaturaNasObservacoes(t *testing.T) {
	a := pedidoHashTeste()
	b := pedidoHashTeste()
	b.Observacoes = a.Observacoes + "\n[Assinado pelo cliente Maria Souza em 10/12/2026 14:30]"
	if hashPedido(a) != hashPedido(b) {
		t.Fatal("a linha «[Assinado pelo cliente …]» fica fora do hash")
	}
	c := pedidoHashTeste()
	c.Observacoes = "[Assinado pelo cliente Maria Souza em 10/12/2026 14:30]\n" + a.Observacoes + "  \n"
	if hashPedido(a) != hashPedido(c) {
		t.Fatal("a linha no começo e espaços no fim também ficam fora")
	}
	d := pedidoHashTeste()
	d.Observacoes = a.Observacoes + " [Assinado pelo cliente Maria]" // na mesma linha do texto: não é a linha de assinatura
	if hashPedido(a) == hashPedido(d) {
		t.Fatal("texto digitado que só lembra a assinatura, na mesma linha, entra no hash")
	}
}

func TestHashPedidoListaVaziaOuNilDaOMesmoHash(t *testing.T) {
	a := Pedido{ClienteNome: "X", Total: "10.00"}
	b := Pedido{ClienteNome: "X", Total: "10.00", Itens: []PedidoItem{}, Parcelas: []ParcelaPedido{}}
	if hashPedido(a) != hashPedido(b) {
		t.Fatal("itens e parcelas nil ou vazios devem dar o mesmo hash")
	}
}

func TestHashPedidoEnderecoVazioNaoEIgualASemEndereco(t *testing.T) {
	// Pinado: «sem endereço» (nil) e um endereço com todos os campos vazios têm hashes diferentes (null contra {}).
	a := Pedido{ClienteNome: "X"}
	b := Pedido{ClienteNome: "X", EnderecoEntrega: &EnderecoEntrega{}}
	if hashPedido(a) == hashPedido(b) {
		t.Fatal("nil e endereço vazio dão o mesmo hash")
	}
}

func TestHashPedidoLinhaOpcionalRecusadaFicaDeFora(t *testing.T) {
	// ORC-03: o hash cobre o que o cliente aceitou. Opcional não aceita (ou recusada) não entra; aceita entra.
	sem := pedidoHashTeste()
	com := pedidoHashTeste()
	opcional := itemHashTeste("OPC", "1", "20.00", "20.00")
	opcional.Opcional = true
	com.Itens = append(com.Itens, opcional)
	if hashPedido(sem) != hashPedido(com) {
		t.Fatal("opcional ainda não aceita deve ficar fora do hash")
	}
	nao := false
	opcional.OpcionalAceito = &nao
	com.Itens[2] = opcional
	if hashPedido(sem) != hashPedido(com) {
		t.Fatal("opcional recusada deve ficar fora do hash")
	}
	sim := true
	opcional.OpcionalAceito = &sim
	com.Itens[2] = opcional
	if hashPedido(sem) == hashPedido(com) {
		t.Fatal("opcional aceita deve entrar no hash")
	}
}

func TestHashPedidoLinhaOpcionalAceitaNaoEIgualALinhaFixa(t *testing.T) {
	// A mesma linha como fixa ou como opcional aceita tem hashes diferentes (o campo Opcional entra no JSON só quando verdadeiro).
	fixa := pedidoHashTeste()
	aceita := pedidoHashTeste()
	sim := true
	aceita.Itens[1].Opcional, aceita.Itens[1].OpcionalAceito = true, &sim
	if hashPedido(fixa) == hashPedido(aceita) {
		t.Fatal("linha fixa e opcional aceita deviam diferir no hash")
	}
}

func TestHashPedidoItensLinhaFixaNaoGravaOCampoOpcional(t *testing.T) {
	// O hash antigo não pode mudar: a linha fixa continua sem a chave «Opcional» no JSON que entra no SHA-256.
	b, err := json.Marshal(itensHash([]PedidoItem{itemHashTeste("A1", "1", "10.00", "10.00")}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Opcional") {
		t.Fatalf("a linha fixa gravou o campo Opcional: %s", b)
	}
	if !strings.Contains(string(b), `"Codigo":"A1"`) || !strings.Contains(string(b), `"Subtotal":"10.00"`) {
		t.Fatalf("json inesperado: %s", b)
	}
}

func TestHashPedidoItensMantemAOrdemEPulaAsLinhasForaDoTotal(t *testing.T) {
	nao := false
	fora := itemHashTeste("FORA", "1", "9.00", "9.00")
	fora.Opcional, fora.OpcionalAceito = true, &nao
	got := itensHash([]PedidoItem{itemHashTeste("A", "1", "1.00", "1.00"), fora, itemHashTeste("B", "1", "2.00", "2.00")})
	if len(got) != 2 || got[0].Codigo != "A" || got[1].Codigo != "B" {
		t.Fatalf("itensHash = %+v", got)
	}
	if vazio := itensHash(nil); vazio == nil || len(vazio) != 0 {
		t.Fatalf("sem itens deve voltar lista vazia (não nil), veio %#v", vazio)
	}
}

func TestDefeitoConhecidoHashPedidoNaoCobreDescontoDeAntecipacaoDaParcela(t *testing.T) {
	// Pinado: `parcelaHash` guarda número, vencimento, valor, forma (nome) e observação. O desconto por antecipação (OE-11) e o código do
	// vale-compra da parcela ficam de fora; mudar o desconto depois da assinatura não derruba o aceite. Registrado em PENDENCIAS.md.
	a := pedidoHashTeste()
	b := pedidoHashTeste()
	pct, ate := "5", "2026-12-05"
	b.Parcelas[0].DescontoPct, b.Parcelas[0].DescontoAte = &pct, &ate
	b.Parcelas[0].ValeCodigo = "VALE-123"
	if hashPedido(a) != hashPedido(b) {
		t.Fatal("o hash passou a cobrir o desconto de antecipação ou o vale da parcela: atualize este teste e a PENDENCIAS.md")
	}
}

func TestDefeitoConhecidoHashPedidoNaoCobreAValidadeEmData(t *testing.T) {
	// Pinado: entra o texto `Validade` («15 dias»), não a data `ValidadeAte` (OE-04), que é a que de fato vence o orçamento.
	a := pedidoHashTeste()
	b := pedidoHashTeste()
	b.ValidadeAte = "2027-06-30"
	if hashPedido(a) != hashPedido(b) {
		t.Fatal("o hash passou a cobrir ValidadeAte: atualize este teste e a PENDENCIAS.md")
	}
}
