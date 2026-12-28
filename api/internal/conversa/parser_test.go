package conversa

import (
	"reflect"
	"testing"
)

func TestInterpretarQuantidades(t *testing.T) {
	casos := []struct {
		frase string
		want  Comando
	}{
		{"duas caixas de parafuso", Comando{Acao: AcaoAdicionar, Quantidade: "2", Unidade: "cx", Termo: "parafuso"}},
		{"meia dúzia de ovo", Comando{Acao: AcaoAdicionar, Quantidade: "6", Termo: "ovo"}},
		{"uma dúzia de rosas", Comando{Acao: AcaoAdicionar, Quantidade: "12", Termo: "rosas"}},
		{"três do 10", Comando{Acao: AcaoAdicionar, Quantidade: "3", Termo: "10"}},
		{"adiciona 5 cabo usb", Comando{Acao: AcaoAdicionar, Quantidade: "5", Termo: "cabo usb"}},
		{"vinte e cinco parafusos", Comando{Acao: AcaoAdicionar, Quantidade: "25", Termo: "parafusos"}},
		{"mais 2 fardos de agua", Comando{Acao: AcaoAdicionar, Quantidade: "2", Unidade: "fd", Termo: "agua"}},
		{"2,5 kg de queijo", Comando{Acao: AcaoAdicionar, Quantidade: "2.5", Unidade: "kg", Termo: "queijo"}},
		{"coloca cento e vinte unidades de pilha", Comando{Acao: AcaoAdicionar, Quantidade: "120", Unidade: "un", Termo: "pilha"}},
		{"duas dúzias de ovo", Comando{Acao: AcaoAdicionar, Quantidade: "24", Termo: "ovo"}},
		{"adiciona parafuso", Comando{Acao: AcaoAdicionar, Quantidade: "1", Termo: "parafuso"}},
	}
	for _, c := range casos {
		if got := Interpretar(c.frase, false); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: veio %+v, esperava %+v", c.frase, got, c.want)
		}
	}
}

func TestInterpretarComandos(t *testing.T) {
	casos := []struct {
		frase    string
		pendente bool
		want     Comando
	}{
		{"tira o último", false, Comando{Acao: AcaoRemoverUltimo}},
		{"Volta!", false, Comando{Acao: AcaoDesfazer}},
		{"confirmo", false, Comando{Acao: AcaoConfirmar}},
		{"Cancela", false, Comando{Acao: AcaoCancelar}},
		{"tira o parafuso", false, Comando{Acao: AcaoRemover, Termo: "parafuso"}},
		{"cliente Maria Souza", false, Comando{Acao: AcaoCliente, Termo: "maria souza"}},
		{"pedido para o cliente Zé", false, Comando{Acao: AcaoCliente, Termo: "ze"}},
		{"à vista", false, Comando{Acao: AcaoCondicao, AVista: true}},
		{"30/60/90", false, Comando{Acao: AcaoCondicao, Parcelas: []int{30, 60, 90}, Termo: "30/60/90"}},
		{"em 3x", false, Comando{Acao: AcaoCondicao, Parcelas: []int{-3}, Termo: "3x"}},
		{"dá 10% de desconto", false, Comando{Acao: AcaoDesconto, Percentual: "10"}},
		{"repete o último pedido do João", false, Comando{Acao: AcaoRepetir, Termo: "joao"}},
		{"repete o último pedido", false, Comando{Acao: AcaoRepetir}},
		{"o que ele costuma levar", false, Comando{Acao: AcaoCostuma}},
		{"o que o João costuma levar", false, Comando{Acao: AcaoCostuma, Termo: "joao"}},
		{"ele está devendo?", false, Comando{Acao: AcaoDevendo}},
		{"quanto tem de parafuso", false, Comando{Acao: AcaoEstoque, Termo: "parafuso"}},
		{"o segundo", true, Comando{Acao: AcaoEscolher, Opcao: 2}},
		{"2", true, Comando{Acao: AcaoEscolher, Opcao: 2}},
		{"mostra parafusos", false, Comando{Acao: AcaoMostrar, Termo: "parafusos"}},
		{"qual a previsão do tempo", false, Comando{}},
		{"", false, Comando{}},
	}
	for _, c := range casos {
		if got := Interpretar(c.frase, c.pendente); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: veio %+v, esperava %+v", c.frase, got, c.want)
		}
	}
}

// «2» sem escolha pendente não pode virar escolha (e nem adicionar nada sem produto).
func TestInterpretarNumeroSemPendente(t *testing.T) {
	if got := Interpretar("2", false); got.Acao != AcaoNada {
		t.Fatalf("veio %+v", got)
	}
}

func TestInterpretarNumerosBrasileiros(t *testing.T) {
	casos := []struct {
		frase string
		want  Comando
	}{
		{"1.500 parafusos", Comando{Acao: AcaoAdicionar, Quantidade: "1500", Termo: "parafusos"}},
		{"10.000 parafusos", Comando{Acao: AcaoAdicionar, Quantidade: "10000", Termo: "parafusos"}},
		{"1.500,5 kg de arroz", Comando{Acao: AcaoAdicionar, Quantidade: "1500.5", Unidade: "kg", Termo: "arroz"}},
		{"1.5 kg de queijo", Comando{Acao: AcaoAdicionar, Quantidade: "1.5", Unidade: "kg", Termo: "queijo"}},
		{"2,5 kg de queijo", Comando{Acao: AcaoAdicionar, Quantidade: "2.5", Unidade: "kg", Termo: "queijo"}},
		{"0.500 kg de queijo", Comando{Acao: AcaoAdicionar, Quantidade: "0.500", Unidade: "kg", Termo: "queijo"}},
		{"um quilo e meio de queijo", Comando{Acao: AcaoAdicionar, Quantidade: "1.5", Unidade: "kg", Termo: "queijo"}},
		{"duas caixas e meia de parafuso", Comando{Acao: AcaoAdicionar, Quantidade: "2.5", Unidade: "cx", Termo: "parafuso"}},
		{"um e meio de arroz", Comando{Acao: AcaoAdicionar, Quantidade: "1.5", Termo: "arroz"}},
		{"meio quilo de queijo", Comando{Acao: AcaoAdicionar, Quantidade: "0.5", Unidade: "kg", Termo: "queijo"}},
		{"dúzia e meia de ovo", Comando{Acao: AcaoAdicionar, Quantidade: "18", Termo: "ovo"}},
		{"uma dúzia e meia de ovo", Comando{Acao: AcaoAdicionar, Quantidade: "18", Termo: "ovo"}},
		{"duas dúzias e meia de ovo", Comando{Acao: AcaoAdicionar, Quantidade: "30", Termo: "ovo"}},
		{"mil e quinhentos parafusos", Comando{Acao: AcaoAdicionar, Quantidade: "1500", Termo: "parafusos"}},
		{"dois mil e quinhentos parafusos", Comando{Acao: AcaoAdicionar, Quantidade: "2500", Termo: "parafusos"}},
		{"o cliente quer 3 parafusos", Comando{Acao: AcaoAdicionar, Quantidade: "3", Termo: "parafusos"}},
		{"cliente Maria Souza", Comando{Acao: AcaoCliente, Termo: "maria souza"}},
	}
	for _, c := range casos {
		if got := Interpretar(c.frase, false); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: veio %+v, esperava %+v", c.frase, got, c.want)
		}
	}
}
