package sped

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

var tolCent = decimal.RequireFromString("0.02")

// ValidarContrib confere os dados contra o que o PVA da EFD Contribuições exige, no mesmo formato da validação da EFD ICMS/IPI.
// Bloqueiam: cadastro da matriz e do contador incompleto, participante, item ou CFOP/CST ausentes, receita com CST fora do escopo
// (alíquotas diferenciadas, substituição, 49/99), receita não tributada sem a natureza da receita (M410), crédito com CST de rateio ou
// presumido, receita mista (não tributada com crédito CST 50 sem rateio 0111, ainda não implementado) e competência a partir de 01/2027
// (PIS e Cofins deixam de ser apurados; NT EFD-Contribuições 11 e 13/2026). Avisam: alíquota diferente da básica, valor do imposto que
// não fecha com base × alíquota, ICMS ainda dentro da base da venda (STF, RE 574.706, Tema 69), crédito sem conta contábil e F100 de
// energia ou frete (o certo é C500/D100 quando há documento fiscal eletrônico).
func ValidarContrib(in EntradaContrib) []PendenciaSPED {
	var out []PendenciaSPED
	add := func(g, cod, ref, f string, a ...any) {
		out = append(out, PendenciaSPED{g, cod, fmt.Sprintf(f, a...), ref})
	}
	m := in.Matriz
	if !reCNPJ.MatchString(m.CNPJ) {
		add(Bloqueante, "matriz_cnpj", m.Nome, "O CNPJ da matriz é inválido ou está vazio (Fiscal › Impostos e certificado › Configurações).")
	}
	if m.UF == "" || !br.DigitosExatos(m.CodMun, 7) {
		add(Bloqueante, "matriz_municipio", m.Nome, "A matriz precisa de UF e do código IBGE do município (Fiscal › Impostos e certificado › Configurações).")
	}
	if len(in.Estabs) == 0 {
		add(Bloqueante, "sem_estabelecimento", "", "Nenhuma loja com CNPJ para o registro 0140.")
	}
	for _, e := range in.Estabs {
		if !reCNPJ.MatchString(e.CNPJ) || e.UF == "" || !br.DigitosExatos(e.CodMun, 7) {
			add(Bloqueante, "estab_cadastro", e.Nome, "A loja precisa de CNPJ, UF e código IBGE do município (registro 0140).")
		}
	}
	if in.Contador.Nome == "" || !br.DigitosExatos(strings.TrimSpace(in.Contador.CPF), 11) {
		add(Bloqueante, "contador_cpf", in.Contador.Nome, "O registro 0100 precisa do nome e do CPF do contador (completados no aceite do convite).")
	}
	if in.Contador.CRC == "" {
		add(Bloqueante, "contador_crc", in.Contador.Nome, "O registro 0100 da EFD Contribuições exige o CRC do contador.")
	}
	c := in.Params.Contas
	if c.Receita == "" {
		add(Aviso, "cod_cta", "", "Sem a conta contábil da receita (COD_CTA): a EFD Contribuições exige o código da conta de quem tem ECD. Informe as contas do plano do contador (o de-para automático é a CT-06).")
	}
	partes := map[string]Participante{}
	for _, p := range in.Participantes {
		partes[p.Cod] = p
		if !(br.DigitosExatos(p.CNPJ, 14) || reCNPJ.MatchString(p.CNPJ)) && !br.DigitosExatos(p.CPF, 11) {
			add(Bloqueante, "part_documento", p.Nome, "Participante sem CNPJ ou CPF válido (registro 0150).")
		}
	}
	prods := map[string]Produto{}
	for _, p := range in.Produtos {
		prods[p.Cod] = p
		if p.Unid == "" {
			add(Bloqueante, "item_unidade", p.Cod+" "+p.Descr, "Item sem unidade (registro 0190/0200).")
		}
	}
	var recTrib, recNaoTrib, credCST50 decimal.Decimal
	pendNat := map[string]bool{}
	icmsNaBase := 0
	checarItem := func(ref, oper string, cstP, cstC string, bcP, aliqP, vlP, bcC, aliqC, vlC, rec decimal.Decimal, cfop string, icms, desc decimal.Decimal) {
		if cstP == "" || cstC == "" {
			add(Bloqueante, "doc_cst_pis", ref, "Item sem CST de PIS/Cofins.")
			return
		}
		if oper == "1" {
			switch {
			case cstP == "01" && cstC == "01":
				recTrib = recTrib.Add(rec)
				// o ICMS fica fora da base de PIS/Cofins (STF, RE 574.706/PR, Tema 69; a Lei 14.592/2023 confirma): base = valor − desconto − ICMS
				if icms.IsPositive() && bcP.GreaterThan(rec.Sub(desc).Sub(icms).Add(tolCent)) {
					icmsNaBase++
				}
				if !aliqP.Equal(AliqPIS) || !aliqC.Equal(AliqCofins) {
					add(Aviso, "aliquota_basica", ref, "Alíquota de PIS %s%% / Cofins %s%% diferente da básica do Lucro Real (1,65%% e 7,6%%).", aliqP.String(), aliqC.String())
				}
				if bcP.Mul(aliqP).Div(cem).Sub(vlP).Abs().GreaterThan(tolCent) || bcC.Mul(aliqC).Div(cem).Sub(vlC).Abs().GreaterThan(tolCent) {
					add(Aviso, "valor_pis", ref, "O valor de PIS/Cofins do item não fecha com base × alíquota.")
				}
			case ehNaoTributada(cstP) && ehNaoTributada(cstC):
				recNaoTrib = recNaoTrib.Add(rec)
				if in.Params.NatRec[cstP] == "" && !pendNat[cstP] {
					pendNat[cstP] = true
					add(Bloqueante, "nat_rec", ref, "Receita com CST %s (monofásica, alíquota zero, isenta ou suspensa): informe a natureza da receita (NAT_REC) desse CST, da Tabela 4.3.10 a 4.3.17 do Portal do SPED, para o registro M410.", cstP)
				}
			default:
				add(Bloqueante, "receita_cst", ref, "Receita com CST %s/%s fora do escopo desta versão (alíquota diferenciada, por unidade de medida, substituição ou «outras»): apure no PVA ou corrija o CST da venda.", cstP, cstC)
			}
			return
		}
		// entradas e devoluções
		if ehCredito(cstP) || ehCredito(cstC) {
			if codCredDeCST(cstP) == "" || codCredDeCST(cstC) == "" {
				add(Bloqueante, "credito_cst", ref, "Crédito com CST %s/%s: créditos comuns (53 a 56, 63 a 66) exigem o método de rateio ou apropriação direta com custos, e os presumidos (60 a 62) outros códigos; fora do escopo desta versão.", cstP, cstC)
				return
			}
			if cstP == "50" {
				credCST50 = credCST50.Add(vlP)
			}
			if natBCCredDeCFOP(cfop) == "" {
				add(Aviso, "credito_cfop", ref, "CFOP %s não consta na tabela de operações geradoras de crédito: o crédito entra como «13 – outras operações com direito a crédito».", cfop)
			}
			if bcP.Mul(aliqP).Div(cem).Sub(vlP).Abs().GreaterThan(tolCent) {
				add(Aviso, "valor_pis", ref, "O crédito de PIS do item não fecha com base × alíquota.")
			}
		}
	}
	ini2027 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, d := range in.Docs {
		ref := fmt.Sprintf("%s/%s", d.Num, d.Ser)
		if !br.DigitosExatos(d.Chave, 44) {
			add(Bloqueante, "doc_chave", ref, "Nota com chave de acesso inválida.")
		}
		if d.Sit != "00" {
			continue
		}
		if d.Mod == "55" {
			if p, ok := partes[d.CodPart]; d.CodPart == "" || !ok {
				add(Bloqueante, "doc_participante", ref, "NF-e sem participante no registro 0150.")
			} else if !(br.DigitosExatos(p.CNPJ, 14) || reCNPJ.MatchString(p.CNPJ) || br.DigitosExatos(p.CPF, 11)) {
				add(Bloqueante, "part_documento", p.Nome, "Participante sem CNPJ ou CPF válido (registro 0150).")
			}
		}
		if len(d.Itens) == 0 {
			add(Bloqueante, "doc_sem_itens", ref, "Nota sem itens: o C170/C175 precisa dos itens.")
		}
		for _, it := range d.Itens {
			iref := fmt.Sprintf("%s item %d %s", ref, it.Num, it.CodItem)
			if !br.DigitosExatos(it.CFOP, 4) {
				add(Bloqueante, "doc_cfop", iref, "Item sem CFOP.")
			}
			if _, ok := prods[it.CodItem]; !ok && d.Mod == "55" {
				add(Bloqueante, "doc_item_0200", iref, "Item da nota não está no registro 0200.")
			}
			checarItem(iref, d.Oper, it.CSTPIS, it.CSTCofins, it.BCPIS, it.AliqPIS, it.VlPIS, it.BCCofins, it.AliqCof, it.VlCofins, it.VlItem, it.CFOP, it.VlICMS, it.VlDesc)
		}
	}
	for _, s := range in.Servicos {
		if s.Sit != "00" {
			continue
		}
		ref := "NFS-e " + s.Num
		if p, ok := partes[s.CodPart]; s.CodPart == "" || !ok {
			add(Aviso, "serv_participante", ref, "NFS-e sem tomador no registro 0150.")
		} else if !(br.DigitosExatos(p.CNPJ, 14) || reCNPJ.MatchString(p.CNPJ) || br.DigitosExatos(p.CPF, 11)) {
			add(Bloqueante, "part_documento", p.Nome, "Tomador sem CNPJ ou CPF válido (registro 0150).")
		}
		it := s.Item
		checarItem(ref, "1", it.CSTPIS, it.CSTCofins, it.BCPIS, it.AliqPIS, it.VlPIS, it.BCCofins, it.AliqCof, it.VlCofins, it.VlItem, "", decimal.Zero, it.VlDesc)
	}
	avisoNat := map[string]bool{}
	for _, f := range in.F100 {
		ref := "F100 " + f.Desc
		if f.Oper == "0" {
			switch {
			case f.Nat == "04" && !avisoNat["04"]:
				avisoNat["04"] = true
				add(Aviso, "f100_energia", ref, "Energia elétrica (NAT_BC_CRED 04) com documento fiscal (NF-e de energia modelo 55, NF3e modelo 66 ou nota modelo 06) vai no C500, com a chave do documento; o F100 serve só para o que não tem documento fiscal eletrônico. Confira antes de transmitir.")
			case f.Nat == "07" && !avisoNat["07"]:
				avisoNat["07"] = true
				add(Aviso, "f100_frete", ref, "Frete na operação de venda (NAT_BC_CRED 07) com CT-e (modelo 57) vai no D100/D101/D105, com a chave do conhecimento; o F100 serve só para armazenagem e frete sem documento fiscal eletrônico. Confira antes de transmitir.")
			}
			if f.Nat == "" {
				add(Bloqueante, "f100_nat", ref, "Operação de crédito sem a natureza da base de cálculo (NAT_BC_CRED, Tabela 4.3.7).")
			}
			checarItem(ref, "0", f.CSTPIS, f.CSTCofins, f.BCPIS, f.AliqPIS, f.VlPIS, f.BCCofins, f.AliqCof, f.VlCofins, decimal.Zero, "", decimal.Zero, decimal.Zero)
		}
	}
	if icmsNaBase > 0 {
		add(Aviso, "icms_na_base", "", "%s de venda com a base de PIS/Cofins ainda somada ao ICMS: o ICMS destacado fica fora da base (STF, RE 574.706, Tema 69). Confira o cadastro tributário (Fiscal) antes de transmitir, pois a contribuição fica maior que a devida.", texto.Plural(icmsNaBase, "item", "itens"))
	}
	if recNaoTrib.IsPositive() && credCST50.IsPositive() {
		add(Bloqueante, "receita_mista", "", "O mês tem receita não tributada (R$ %s: monofásica, alíquota zero, isenta ou suspensa) e crédito com CST 50, que só vale para custos vinculados à receita tributada. Com os dois, o crédito de custos comuns precisa de rateio proporcional (registro 0111, CST 53 a 56), que esta versão ainda não gera: apure este mês no PVA da EFD-Contribuições.", Val(recNaoTrib))
	}
	if !in.Ini.Before(ini2027) && len(in.Docs)+len(in.Servicos)+len(in.F100) > 0 {
		add(Bloqueante, "competencia_2027", "", "A partir de 01/2027 PIS e Cofins deixam de ser apurados (CBS, LC 214/2025; NT EFD-Contribuições 11/2026 e 13/2026): o arquivo só controla saldos de crédito (1100/1500) e os casos que a NT 13 mantém. Esta versão não gera apuração de receita nem crédito dessa competência. Confirme as regras e a versão do PVA no Portal do SPED.")
	}
	if len(in.Docs)+len(in.Servicos)+len(in.F100) == 0 {
		add(Aviso, "sem_movimento", "", "Nenhum documento no mês: o arquivo é gerado sem movimento.")
	}
	return out
}
