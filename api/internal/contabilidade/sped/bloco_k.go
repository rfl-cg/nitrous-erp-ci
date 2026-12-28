package sped

// Bloco K só com o estoque escriturado (K200), e os avisos do que os blocos D e G não levam.
//
// Fontes: Guia Prático da EFD ICMS/IPI 3.2.3 (atualização de 06/05/2026, https://www.gov.br/sped/pt-br/assuntos/escrituracoes-digitais/efd-icms-ipi/guia%20pratico),
// registros K001, K010, K100 e K200 (K200 na página 271) e G001; Ajuste SINIEF 02/09, cláusula terceira, § 7º
// (https://www.confaz.fazenda.gov.br/legislacao/ajustes/2009/AJ_002_09): o Livro de Controle da Produção e do Estoque é
// obrigatório para industriais, equiparados e atacadistas (CNAE 462 a 469, só K200 e K280); a UF pode dispensar o atacadista
// com faturamento anual abaixo de R$ 10 milhões (§ 14). O varejo, em regra, não entrega.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/texto"
)

// EstoqueEscriturado liga o bloco K. Os itens são o saldo de cada produto da loja no último dia do período.
type EstoqueEscriturado struct {
	Itens     []ItemEstoque
	SemCodigo int // produtos com saldo e sem código: não têm como ir ao 0200/K200
}

// ItemEstoque é um K200. Unid é a unidade de controle do estoque (a do 0200).
type ItemEstoque struct {
	Cod, Unid string
	Qtd       decimal.Decimal
}

// escreverBlocoK escreve o K001 e, com o estoque ligado, K010 (leiaute restrito aos saldos, obrigatório desde 2023), K100 do
// mês e um K200 por item com saldo positivo, de estoque próprio em poder da loja (IND_EST 0). Saldo zero não precisa ir e o
// K200 não aceita negativo (Validar avisa).
func escreverBlocoK(a *Arquivo, in Entrada) {
	if in.Estoque == nil {
		a.Reg("K001", "1")
		return
	}
	a.Reg("K001", "0")
	if in.Ini.Year() >= 2023 {
		a.Reg("K010", "2")
	}
	a.Reg("K100", Data(in.Ini), Data(in.Fim))
	itens := slices.Clone(in.Estoque.Itens)
	slices.SortFunc(itens, func(x, y ItemEstoque) int { return strings.Compare(x.Cod, y.Cod) })
	for _, it := range itens {
		if it.Qtd.IsPositive() {
			a.Reg("K200", Data(in.Fim), it.Cod, Qtd(it.Qtd), "0", "")
		}
	}
}

// Sufixos de CFOP de remessa e retorno em que a mercadoria fica em poder de um e é de outro (industrialização, venda fora,
// depósito, comodato, demonstração, conserto, consignação): o K200 daqui só leva o estoque próprio em poder da loja.
var cfopRemessa = map[string]bool{"901": true, "902": true, "903": true, "904": true, "905": true, "906": true, "907": true, "908": true,
	"909": true, "912": true, "913": true, "915": true, "916": true, "917": true, "918": true, "919": true, "924": true, "925": true}

func validarEstoque(in Entrada) []PendenciaSPED {
	if in.Estoque == nil {
		return nil
	}
	var out []PendenciaSPED
	aviso := func(cod, ref, f string, a ...any) {
		out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: cod, Referencia: ref, Texto: fmt.Sprintf(f, a...)})
	}
	if n := in.Estoque.SemCodigo; n > 0 {
		aviso("k200_sem_codigo", "", "%s com saldo e sem código %s no K200: preencha o código no cadastro.", texto.Plural(n, "produto", "produtos"), texto.Forma(n, "não foi incluído", "não foram incluídos"))
	}
	unid := map[string]string{}
	for _, it := range in.Estoque.Itens {
		unid[it.Cod] = it.Unid
		if it.Qtd.IsNegative() {
			aviso("k200_negativo", it.Cod, "Saldo negativo (%s) no fim do período: o K200 não aceita e o item não foi incluído (o PVA lê como zero). Ajuste o estoque.", Qtd(it.Qtd))
		}
	}
	divergentes := map[string]bool{}
	terceiros := false
	for _, d := range in.Docs {
		if d.semMovimento() {
			continue
		}
		for _, it := range d.Itens {
			terceiros = terceiros || (len(it.CFOP) == 4 && cfopRemessa[it.CFOP[1:]])
			if u := unid[it.CodItem]; u != "" && it.Unid != u && (d.Oper == "0" || in.ItensDeSaida) {
				divergentes[it.CodItem] = true
			}
		}
	}
	for _, p := range in.Estoque.Itens {
		if divergentes[p.Cod] {
			aviso("k200_unidade", p.Cod, "O item tem nota em unidade diferente da do estoque (%s): o PVA pede o registro 0220 com o fator de conversão, que o sistema não gera.", p.Unid)
		}
	}
	if terceiros {
		aviso("k200_terceiros", "", "Há remessa ou retorno no mês (depósito, conserto, consignação e afins): o K200 gerado contém apenas o estoque próprio em poder da loja. Informe no PVA o que está em terceiros ou é de terceiros (IND_EST 1 e 2).")
	}
	return out
}

// CFOP de entrada de bem do ativo imobilizado. O CFOP da entrada vem do do fornecedor, então só aparece quando quem vendeu
// baixava um bem do próprio ativo (5551/6551) ou na importação: a compra comum de máquina ou equipamento chega como 1102/2102.
var cfopAtivo = map[string]bool{"1551": true, "2551": true, "3551": true}

// validarBlocosForaDoArquivo avisa o que deveria estar nos blocos D e G e não está: o sistema não guarda CT-e nem o cadastro do
// ativo imobilizado. O arquivo não muda.
func validarBlocosForaDoArquivo(in Entrada) []PendenciaSPED {
	var out []PendenciaSPED
	var ativo, fretes bool
	var icmsAtivo, vlFrete, aApropriar, stDoAtivo decimal.Decimal
	var comFrete, marcadas int
	var deOutraUF bool
	for _, d := range in.Docs {
		if d.semMovimento() {
			continue
		}
		for _, it := range d.Itens {
			if it.Ativo { // marcado na compra: já saiu sem crédito
				marcadas, aApropriar = marcadas+1, aApropriar.Add(it.ICMSSemCredito)
				stDoAtivo = stDoAtivo.Add(it.VlST).Add(it.VlFCPST).Add(it.STSemCredito)
				deOutraUF = deOutraUF || strings.HasPrefix(it.CFOP, "2")
				continue
			}
			if cfopAtivo[it.CFOP] {
				ativo = true
				if d.Oper == "0" {
					icmsAtivo = icmsAtivo.Add(it.Vl)
				}
			}
		}
		// modFrete 1 numa nota de terceiro: o frete é contratado pelo destinatário (FOB), e o CT-e é da loja.
		if d.Oper == "0" && d.Emit != "0" && d.IndFrt == "1" {
			fretes, comFrete, vlFrete = true, comFrete+1, vlFrete.Add(d.VlFrt)
		}
	}
	if ativo {
		out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "ciap",
			Texto: fmt.Sprintf("Há entrada com CFOP de bem do ativo imobilizado (1551, 2551 ou 3551). O CIAP (bloco G) não é gerado (G001 sai vazio) e o ICMS dessas linhas (R$ %s) foi incluído integralmente como crédito no E110: o crédito do ativo é em 48 parcelas pelo CIAP. Estorne o crédito e escriture o bloco G no PVA. Marque a linha como ativo imobilizado na compra: sem a marca, a compra comum de máquina ou equipamento não é identificada, confira.", Val(icmsAtivo))})
	}
	if marcadas > 0 {
		var difal, st string
		if stDoAtivo.IsPositive() {
			st = " A ICMS-ST e o FCP-ST dessas linhas (R$ " + Val(stDoAtivo) + ") também entram no CIAP, conforme a legislação da UF."
		}
		if deOutraUF {
			difal = " Há compra de outra UF: o DIFAL do ativo não é calculado (ajuste no E111, pelo PVA)."
		}
		const escriture = " O bloco G não é gerado: escriture no PVA e lance a parcela como ajuste, conforme a UF."
		var complemento string
		switch {
		case in.Estab.CRT == 1: // o Simples Nacional não se credita (LC 123/2006, art. 23)
			complemento = ": loja do Simples Nacional não se credita de ICMS (LC 123/2006, art. 23), nada a apropriar." + difal
		case aApropriar.IsPositive():
			complemento = " sem crédito direto de ICMS: aproprie R$ " + Val(aApropriar) + " destacados nas notas em 1/48 por mês no CIAP (LC 87/96, art. 20, § 5º)." + escriture + st + difal
		case st != "":
			complemento = " sem crédito direto de ICMS: as notas não destacam ICMS próprio." + escriture + st + difal
		default:
			complemento = " sem crédito direto de ICMS: as notas não destacam ICMS. Se houve ICMS-ST retido antes (nota com CST 60 ou CSOSN 500), confira com o contador se há crédito." + difal
		}
		out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "ativo_ciap", Texto: texto.Plural(marcadas, "linha", "linhas") + " do ativo imobilizado" + complemento})
	}
	if fretes {
		destacado := ""
		if vlFrete.IsPositive() {
			destacado = " (R$ " + Val(vlFrete) + " destacados na nota)"
		}
		out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "frete_sem_cte",
			Texto: fmt.Sprintf("%s com frete por conta da loja%s: o sistema não armazena CT-e, então o bloco D sai vazio. Escriture o CT-e (D100 e D190) e o crédito de ICMS do frete no PVA.", texto.Plural(comFrete, "nota de entrada", "notas de entrada"), destacado)})
	}
	return out
}
