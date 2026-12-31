package sped

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// As funções abaixo são cópias literais dos escritores do bloco 0 como eram em Gerar e GerarContrib antes do DUP-186.
// O teste compara a saída (linhas, bytes e totais do bloco 9) deles com a de escreverContador/Participantes/Unidades/Produtos.

func bloco0AntigoEFD(in Entrada) *Arquivo {
	a := Novo()
	c := in.Contador
	a.Reg("0100", c.Nome, c.CPF, c.CRC, c.CNPJ, c.CEP, c.End, c.Num, c.Compl, c.Bairro, c.Fone, "", c.Email, c.CodMun)
	parts := slices.Clone(in.Participantes)
	slices.SortFunc(parts, func(x, y Participante) int { return strings.Compare(x.Cod, y.Cod) })
	for _, p := range parts {
		a.Reg("0150", p.Cod, p.Nome, "1058", p.CNPJ, p.CPF, p.IE, p.CodMun, p.Suframa, p.End, p.Num, p.Compl, p.Bairro)
	}
	unids := map[string]bool{}
	for _, p := range in.Produtos {
		unids[p.Unid] = true
	}
	for _, d := range in.Docs {
		for _, it := range d.Itens {
			unids[it.Unid] = true
		}
	}
	if in.Inventario != nil {
		for _, it := range in.Inventario.Itens {
			unids[it.Unid] = true
		}
	}
	var lista []string
	for u := range unids {
		if u != "" {
			lista = append(lista, u)
		}
	}
	slices.Sort(lista)
	for _, u := range lista {
		a.Reg("0190", u, u)
	}
	prods := slices.Clone(in.Produtos)
	slices.SortFunc(prods, func(x, y Produto) int { return strings.Compare(x.Cod, y.Cod) })
	for _, p := range prods {
		tipo := p.Tipo
		if tipo == "" {
			tipo = "00"
		}
		a.Reg("0200", p.Cod, p.Descr, p.Barras, "", p.Unid, tipo, p.NCM, "", "", "", "", p.CEST)
	}
	return a
}

func bloco0AntigoContrib(in EntradaContrib) *Arquivo {
	a := NovoContrib()
	c := in.Contador
	a.Reg("0100", c.Nome, c.CPF, c.CRC, c.CNPJ, c.CEP, c.End, c.Num, c.Compl, c.Bairro, c.Fone, "", c.Email, c.CodMun)
	parts := slices.Clone(in.Participantes)
	slices.SortFunc(parts, func(x, y Participante) int { return strings.Compare(x.Cod, y.Cod) })
	for _, p := range parts {
		a.Reg("0150", p.Cod, p.Nome, "1058", p.CNPJ, p.CPF, p.IE, p.CodMun, p.Suframa, p.End, p.Num, p.Compl, p.Bairro)
	}
	unids := map[string]bool{}
	for _, p := range in.Produtos {
		unids[p.Unid] = true
	}
	for _, d := range in.Docs {
		for _, it := range d.Itens {
			unids[it.Unid] = true
		}
	}
	var lista []string
	for u := range unids {
		if u != "" {
			lista = append(lista, u)
		}
	}
	slices.Sort(lista)
	for _, u := range lista {
		a.Reg("0190", u, u)
	}
	prods := slices.Clone(in.Produtos)
	slices.SortFunc(prods, func(x, y Produto) int { return strings.Compare(x.Cod, y.Cod) })
	for _, p := range prods {
		tipoItem := p.Tipo
		if tipoItem == "" {
			tipoItem = "00"
		}
		a.Reg("0200", p.Cod, p.Descr, p.Barras, "", p.Unid, tipoItem, p.NCM, "", "", "", "")
	}
	return a
}

// bloco0Novo monta o arquivo só com os quatro registros pelas funções compartilhadas, juntando as unidades como Gerar e GerarContrib.
func bloco0Novo(a *Arquivo, c Contador, partes []Participante, prods []Produto, unids []string, comCEST bool) *Arquivo {
	escreverContador(a, c)
	escreverParticipantes(a, partes)
	escreverUnidades(a, unids...)
	escreverProdutos(a, prods, comCEST)
	return a
}

type casoBloco0 struct {
	nome      string
	contador  Contador
	partes    []Participante
	produtos  []Produto
	unidsDocs []string // unidades dos itens dos documentos
	unidsInv  []string // unidades do inventário (só a EFD ICMS/IPI)
}

func casosBloco0() []casoBloco0 {
	return []casoBloco0{
		{nome: "vazio"},
		{nome: "so contador com acentos e campos vazios", contador: Contador{Nome: "José da Conceição | Contábil", CPF: "11144477735", CRC: "BA-000123"}},
		{
			nome:     "contador completo",
			contador: Contador{Nome: "Contador", CPF: "1", CRC: "2", CNPJ: "3", CEP: "4", End: "Rua Çá", Num: "5", Compl: "6", Bairro: "Ação", Fone: "7", Email: "c@nitrous.test", CodMun: "2927408"},
			partes: []Participante{
				{Cod: "B2", Nome: "Zé & Cia", CNPJ: "11222333000181", IE: "9", CodMun: "2927408", Suframa: "S", End: "Av. São João", Num: "10", Compl: "ap 2", Bairro: "Centro"},
				{Cod: "A1", Nome: "Ação Ltda"},
				{Cod: "A10", Nome: "Dez", CPF: "11144477735"},
			},
			produtos: []Produto{
				{Cod: "P9", Descr: "Pão de açúcar", Barras: "789", Unid: "KG", NCM: "19059090", CEST: "1700100", Tipo: "04"},
				{Cod: "P1", Descr: "Sem tipo nem CEST", Unid: "UN", NCM: "10063021"},
				{Cod: "P10", Descr: "Sem unidade", Tipo: "00"},
			},
			unidsDocs: []string{"UN", "CX", "", "UN", "ÇA"},
			unidsInv:  []string{"PCT", "UN", ""},
		},
		{nome: "unidade so do inventario", produtos: []Produto{{Cod: "A", Unid: "UN"}}, unidsInv: []string{"LT"}},
		{nome: "unidade so dos documentos", unidsDocs: []string{"MT", "MT"}},
		{nome: "fora de ordem", partes: []Participante{{Cod: "9"}, {Cod: "10"}, {Cod: "1"}, {Cod: "1"}}, produtos: []Produto{{Cod: "9"}, {Cod: "10"}, {Cod: "1"}, {Cod: "1", Descr: "dup"}}},
	}
}

func comparaArquivos(t *testing.T, antigo, novo *Arquivo) {
	t.Helper()
	la, ln := antigo.Fechar(), novo.Fechar()
	if len(la) != len(ln) {
		t.Fatalf("linhas: antigo %d, novo %d", len(la), len(ln))
	}
	if ba, bn := Bytes(la), Bytes(ln); !bytes.Equal(ba, bn) {
		t.Fatalf("bytes diferentes:\nantigo:\n%s\nnovo:\n%s", ba, bn)
	}
}

func itensDe(unids []string) []ItemDoc {
	var o []ItemDoc
	for _, u := range unids {
		o = append(o, ItemDoc{Unid: u})
	}
	return o
}

func TestBloco0EFDIgualAoEscritorAntigo(t *testing.T) {
	for _, c := range casosBloco0() {
		t.Run(c.nome, func(t *testing.T) {
			in := Entrada{Contador: c.contador, Participantes: c.partes, Produtos: c.produtos,
				Docs: []Documento{{Itens: itensDe(c.unidsDocs)}}}
			var unids []string
			for _, p := range c.produtos {
				unids = append(unids, p.Unid)
			}
			unids = append(unids, c.unidsDocs...)
			if c.unidsInv != nil {
				inv := &Inventario{}
				for _, u := range c.unidsInv {
					inv.Itens = append(inv.Itens, ItemInventario{Unid: u})
				}
				in.Inventario = inv
				unids = append(unids, c.unidsInv...)
			}
			antigo := bloco0AntigoEFD(in)
			comparaArquivos(t, antigo, bloco0Novo(Novo(), c.contador, c.partes, c.produtos, unids, true))

			// o que Gerar escreve de fato: os mesmos registros, na mesma ordem
			esperado := antigo.blocos['0']
			var obtido [][]string
			for _, l := range Gerar(in).Linhas {
				if slices.Contains([]string{"0100", "0150", "0190", "0200"}, l[0]) {
					obtido = append(obtido, l)
				}
			}
			if !slices.EqualFunc(esperado, obtido, slices.Equal[[]string]) {
				t.Fatalf("Gerar difere do escritor antigo:\nantigo: %q\nGerar:  %q", esperado, obtido)
			}
		})
	}
}

func TestBloco0ContribIgualAoEscritorAntigo(t *testing.T) {
	for _, c := range casosBloco0() {
		t.Run(c.nome, func(t *testing.T) {
			var itens []ContribItem
			for _, u := range c.unidsDocs {
				itens = append(itens, ContribItem{Unid: u})
			}
			// a Contribuições não escreve a unidade do inventário
			in := EntradaContrib{Contador: c.contador, Participantes: c.partes, Produtos: c.produtos,
				Docs: []ContribDoc{{Itens: itens}}}
			var unids []string
			for _, p := range c.produtos {
				unids = append(unids, p.Unid)
			}
			unids = append(unids, c.unidsDocs...)
			antigo := bloco0AntigoContrib(in)
			comparaArquivos(t, antigo, bloco0Novo(NovoContrib(), c.contador, c.partes, c.produtos, unids, false))

			esperado := antigo.blocos['0']
			var obtido [][]string
			for _, l := range GerarContrib(in).Linhas {
				if slices.Contains([]string{"0100", "0150", "0190", "0200"}, l[0]) {
					obtido = append(obtido, l)
				}
			}
			if !slices.EqualFunc(esperado, obtido, slices.Equal[[]string]) {
				t.Fatalf("GerarContrib difere do escritor antigo:\nantigo: %q\nGerar:  %q", esperado, obtido)
			}
		})
	}
}

// O 0200 da EFD ICMS/IPI tem 12 colunas depois do REG; o da Contribuições, 11.
func TestBloco0ProdutosColunasComESemCEST(t *testing.T) {
	prods := []Produto{{Cod: "A", CEST: "1700100"}}
	com, sem := Novo(), NovoContrib()
	escreverProdutos(com, prods, true)
	escreverProdutos(sem, prods, false)
	if n := len(com.blocos['0'][0]); n != 13 || com.blocos['0'][0][12] != "1700100" {
		t.Fatalf("0200 com CEST: %q", com.blocos['0'][0])
	}
	if n := len(sem.blocos['0'][0]); n != 12 {
		t.Fatalf("0200 sem CEST: %q", sem.blocos['0'][0])
	}
}
