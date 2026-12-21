// Package rede é o adaptador da Rede (Itaú), CON-01c, para a conciliação de cartões: lê o Extrato Eletrônico (EEVC de vendas no
// crédito, EEVD de vendas no débito e EEFI financeiro) que o lojista recebe da Rede e sobe na tela, o mesmo caminho «por arquivo»
// da Stone e da Cielo.
//
// Fontes (conferidas em 03/12/2026): as especificações técnicas do Extrato Eletrônico da Rede, nas cópias públicas abaixo (o portal
// da Rede, userede.com.br, pede login e não publica os manuais):
//   - Vendas Crédito, EEVC versão V2.01: https://teksystem.com.br/tekwiki/images/c/ce/UseRede_-_Vendas_a_Cr%C3%A9dito.pdf
//   - Vendas Débito, EEVD versão V1.04: https://teksystem.com.br/tekwiki/images/6/6d/UseRede_-_Vendas_a_D%C3%A9bito.pdf
//   - Extrato Financeiro, EEFI versão 3.01: https://teksystem.com.br/tekwiki/images/3/3e/UseRede_-_Extrato_Financeiro.pdf
//
// Os manuais são antigos (2006 a 2010) e a Rede não publica versão mais nova: o Nitrous lê exatamente estas versões e recusa as outras
// com uma mensagem clara, até o Rafael mandar um arquivo real (ver PENDENCIAS.md e docs/modulos/integracoes.md §6.6).
//
// A Rede entrega os arquivos por VAN homologada (Interchange/GXS, Neogrid, Tivit, Accesstage, Nexxera, Software Express); não há API
// aberta ao lojista, então o Nitrous não tem conector de rede: o arquivo vem da VAN ou do portal e é enviado na tela.
//
// Como a Rede paga por resumo de vendas (RV) e não por venda, o EEVC (e o EEVD) traz as vendas com a previsão e o EEFI traz o que
// foi creditado, por RV e parcela: o leitor devolve as vendas com o Grupo (ponto de venda e RV) e, do EEFI, as Liquidacoes (parcela
// X do RV Y foi paga em tal dia) e os Pagamentos (o depósito do dia na conta).
package rede

import (
	"errors"
	"strings"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/texto"
)

// ID é o da adquirente no registro e no catálogo da Central.
const ID = "rede"

// Adaptador implementa adquirentes.Adquirente para a Rede.
type Adaptador struct{}

var (
	_ adquirentes.Adquirente = Adaptador{}
	_ adquirentes.ComCodigo  = Adaptador{}
)

func (Adaptador) ID() string           { return ID }
func (Adaptador) Nome() string         { return "Rede" }
func (Adaptador) RotuloCodigo() string { return "número do estabelecimento (PV)" }

var errNaoRede = errors.New("o arquivo não é um Extrato Eletrônico da Rede (esperado: arquivo de texto do EEVC, EEVD ou EEFI, que começa pelo cabeçalho «Rede»)")

// Ler interpreta o extrato (texto, opcionalmente em gzip). O tipo (EEVC, EEVD ou EEFI) vem do cabeçalho.
func (Adaptador) Ler(nome string, conteudo []byte) (*adquirentes.Arquivo, error) {
	b, err := adquirentes.Descompactar(conteudo)
	if err != nil {
		return nil, err
	}
	linhas := adquirentes.Dividir(adquirentes.ParaLatin1(texto.SemBOM(string(b))))
	if len(linhas) == 0 {
		return nil, errNaoRede
	}
	h := linhas[0]
	switch {
	case strings.HasPrefix(h, "002") && strings.EqualFold(campo(h, 12, 19), "Rede"):
		return lerEEVC(linhas)
	case strings.HasPrefix(h, "030") && strings.EqualFold(campo(h, 12, 19), "Rede"):
		return lerEEFI(linhas)
	case strings.HasPrefix(h, "00,"):
		if c := colunas(h); len(c) >= 6 && strings.EqualFold(c[5], "Rede") {
			return lerEEVD(linhas)
		}
	}
	return nil, errNaoRede
}

// versaoLegivel mostra a versão do cabeçalho na mensagem só quando parece uma versão (sem devolver conteúdo arbitrário do arquivo).
func versaoLegivel(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > 24 || strings.Trim(strings.ToUpper(v), "V0123456789.-/ EFICD") != "" {
		return "desconhecida"
	}
	return v
}

func colunas(l string) []string {
	c := strings.Split(l, ",")
	for i := range c {
		c[i] = strings.TrimSpace(c[i])
	}
	return c
}
