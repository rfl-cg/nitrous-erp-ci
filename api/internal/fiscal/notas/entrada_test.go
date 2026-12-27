package notas

import (
	"strings"
	"testing"
	"unicode/utf8"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

func muitos(r string, n int) string { return strings.Repeat(r, n) }

// TestValidarEntradaDaNota (SEG-36): o texto digitado acima do teto do cadastro volta como erro do campo certo (API, MCP e tela),
// e o texto que cabe, inclusive no teto exato, não gera erro.
func TestValidarEntradaDaNota(t *testing.T) {
	longo := NotaInput{
		Itens: []NotaItemInput{{Descricao: muitos("é", texto.MaxDescricaoItem)}, {Descricao: muitos("é", texto.MaxDescricaoItem+1)}},
		Destinatario: &NotaDestinatario{Nome: muitos("n", 151), Logradouro: muitos("l", 121), Numero: muitos("9", 21), Complemento: muitos("c", 61),
			Bairro: muitos("b", 121), Cidade: muitos("ç", 121), Telefone: muitos("1", 31), Email: muitos("e", 255)},
		Retirada:   &NotaLocal{Logradouro: muitos("l", 121), Telefone: muitos("1", 31)},
		Entrega:    &NotaLocal{Numero: muitos("9", 21), Complemento: muitos("c", 61), Bairro: muitos("b", 121), Cidade: muitos("x", 121)},
		Transporte: &NotaTransporte{Nome: muitos("t", 151), Endereco: muitos("e", 121), Cidade: muitos("c", 121), Volume: NotaVolume{Marca: muitos("m", 61)}},
	}
	f := apperr.Fields{}
	validarEntrada(longo, f)
	quer := []string{"itens[1].descricao",
		"destinatario.nome", "destinatario.logradouro", "destinatario.numero", "destinatario.complemento", "destinatario.bairro", "destinatario.cidade",
		"destinatario.telefone", "destinatario.email",
		"retirada.logradouro", "retirada.telefone", "entrega.numero", "entrega.complemento", "entrega.bairro", "entrega.cidade",
		"transporte.nome", "transporte.endereco", "transporte.cidade", "transporte.volume.marca"}
	for _, campo := range quer {
		if f[campo] == "" {
			t.Errorf("faltou o erro de %s", campo)
		}
	}
	if len(f) != len(quer) {
		t.Errorf("%d erros, quer %d: %v", len(f), len(quer), f)
	}
	if f["itens[0].descricao"] != "" {
		t.Errorf("a descrição no teto exato não é erro: %v", f)
	}

	noTeto := NotaInput{Itens: []NotaItemInput{{Descricao: muitos("é", texto.MaxDescricaoItem)}},
		Destinatario: &NotaDestinatario{Nome: muitos("n", 150), Logradouro: muitos("l", 120), Numero: muitos("9", 20), Complemento: muitos("c", 60),
			Bairro: muitos("b", 120), Cidade: muitos("ç", 120), Telefone: muitos("1", 30), Email: muitos("e", 254)},
		Transporte: &NotaTransporte{Nome: muitos("t", 150), Endereco: muitos("e", 120), Cidade: muitos("c", 120), Volume: NotaVolume{Marca: muitos("m", 60)}}}
	f = apperr.Fields{}
	validarEntrada(noTeto, f)
	if len(f) != 0 {
		t.Errorf("o texto no teto exato devia caber: %v", f)
	}
	validarEntrada(NotaInput{}, f)
	if len(f) != 0 {
		t.Errorf("a nota sem destinatário, locais e transporte não tem o que conferir: %v", f)
	}
}

// A devolução registrada é editada sem conferir a descrição (ela é cortada), mas o destinatário que a pessoa mexeu é conferido.
func TestValidarTextosEntradaNaoConfereItens(t *testing.T) {
	in := NotaInput{Itens: []NotaItemInput{{Descricao: muitos("x", 2500)}}, Destinatario: &NotaDestinatario{Logradouro: muitos("l", 121)}}
	f := apperr.Fields{}
	validarTextosEntrada(in, f)
	if f["itens[0].descricao"] != "" || f["destinatario.logradouro"] == "" || len(f) != 1 {
		t.Errorf("só o destinatário é conferido: %v", f)
	}
}

// TestCortarDescricoes (SEG-36): a descrição guardada que passa do teto (XML de fornecedor, nota antiga importada) é cortada em
// caracteres, não em bytes, sem erro; o chamador fica com o slice dele intacto e o que cabia não muda.
func TestCortarDescricoes(t *testing.T) {
	original := []NotaItemInput{{Descricao: "curta"}, {Descricao: muitos("é", 2500)}, {Descricao: muitos("ó", texto.MaxDescricaoItem)}}
	in := NotaInput{Itens: original}
	cortadas := cortarDescricoes(&in)
	if len(cortadas) != 1 || cortadas[0] != 2 {
		t.Fatalf("cortadas = %v, quer [2]", cortadas)
	}
	if n := utf8.RuneCountInString(in.Itens[1].Descricao); n != texto.MaxDescricaoItem {
		t.Errorf("a descrição cortada tem %d caracteres, quer %d", n, texto.MaxDescricaoItem)
	}
	if in.Itens[0].Descricao != "curta" || utf8.RuneCountInString(in.Itens[2].Descricao) != texto.MaxDescricaoItem {
		t.Errorf("o que cabia não pode mudar: %q", in.Itens[0].Descricao)
	}
	if utf8.RuneCountInString(original[1].Descricao) != 2500 {
		t.Errorf("o slice do chamador não pode ser alterado")
	}
	if c := cortarDescricoes(&NotaInput{Itens: []NotaItemInput{{Descricao: "ok"}}}); len(c) != 0 {
		t.Errorf("nada a cortar, veio %v", c)
	}
}

// A devolução monta o item a partir da nota de origem: uma descrição de 2 500 caracteres vira 2 000, sem 422, e o corte é
// registrado no log de auditoria com as posições cortadas.
func TestDevolucaoDeItemComDescricaoLongaCorta(t *testing.T) {
	origem := itemFiscalOrigem{NotaItem: NotaItem{Descricao: muitos("é", 2500), Quantidade: "2", ValorUnit: "20", Subtotal: "40"}}
	item := itemDaDevolucao(linhaDevolucaoFiscal{qtd: num.DecOuZero("1")}, origem, fiscal.DFeReferenciado{}, 3, "venda", nil)
	in := NotaInput{Itens: []NotaItemInput{item}}
	f := apperr.Fields{}
	validarTextosEntrada(in, f)
	cortadas := cortarDescricoes(&in)
	if len(f) != 0 || len(cortadas) != 1 || utf8.RuneCountInString(in.Itens[0].Descricao) != texto.MaxDescricaoItem {
		t.Fatalf("a devolução devia cortar a descrição: erros %v, cortadas %v", f, cortadas)
	}
	dados := dadosAuditoriaCorte(map[string]any{"numero": 1}, cortadas)
	if got, ok := dados["descricoes_cortadas"].([]int); !ok || len(got) != 1 || got[0] != 1 || dados["descricao_max"] != texto.MaxDescricaoItem {
		t.Errorf("o log de auditoria não registrou o corte: %v", dados)
	}
	if semCorte := dadosAuditoriaCorte(map[string]any{"numero": 1}, nil); len(semCorte) != 1 {
		t.Errorf("sem corte o registro fica como era: %v", semCorte)
	}
}

// O endereço montado de XML de fornecedor (nro de até 60 caracteres) ou de pedido gravado antes do teto sai no teto da entrada, e o
// destinatário e o local montados com ele passam na conferência de quem digita: o rascunho continua editável (SEG-36).
func TestEnderecoNoTetoDeixaORascunhoEditavel(t *testing.T) {
	lgr, nro, cpl, bairro, cidade := enderecoNoTeto(muitos("l", 255), muitos("9", 60), muitos("c", 156), muitos("b", 60), muitos("ç", 200))
	dest := NotaDestinatario{Logradouro: lgr, Numero: nro, Complemento: cpl, Bairro: bairro, Cidade: cidade}
	local := NotaLocal{Logradouro: lgr, Numero: nro, Complemento: cpl, Bairro: bairro, Cidade: cidade}
	f := apperr.Fields{}
	validarTextosEntrada(NotaInput{Destinatario: &dest, Entrega: &local}, f)
	if len(f) != 0 {
		t.Fatalf("o endereço cortado devia caber: %v", f)
	}
	if utf8.RuneCountInString(nro) != texto.MaxNumeroEndereco || utf8.RuneCountInString(cpl) != texto.MaxComplemento || utf8.RuneCountInString(cidade) != texto.MaxEndereco {
		t.Errorf("número %d, complemento %d, cidade %d", utf8.RuneCountInString(nro), utf8.RuneCountInString(cpl), utf8.RuneCountInString(cidade))
	}
	curto := [5]string{"Rua A", "S/N", "Sala 2", "Centro", "Recife"}
	a, b, c, d, e := enderecoNoTeto(curto[0], curto[1], curto[2], curto[3], curto[4])
	if [5]string{a, b, c, d, e} != curto {
		t.Errorf("endereço que cabe não pode mudar")
	}
}
