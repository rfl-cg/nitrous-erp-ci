package notasservico

import (
	"testing"

	"github.com/shopspring/decimal"
)

// TEST-128: `calcular` (ISS, retenções e líquido da NFS-e). Valores esperados feitos à mão a partir do comentário da função;
// nenhuma regra fiscal é decidida aqui, só fixada a de hoje.

func dec(s string) decimal.Decimal {
	if s == "" {
		return decimal.Zero
	}
	return decimal.RequireFromString(s)
}

// porAliquota é o imposto em que só a alíquota foi digitada; informado, o que teve o valor digitado.
func porAliquota(a string) valorImposto { return valorImposto{aliquota: dec(a)} }
func informado(a, v string) valorImposto {
	return valorImposto{aliquota: dec(a), valor: dec(v), valorInformado: true}
}

type casoCalculo struct {
	nome                                string
	servicos, deducoes, descontos, aliq string
	issRetido, descontar                bool
	ir, csll, cofins, pis, inss         valorImposto
	base, iss                           string
	vIR, vCSLL, vCOFINS, vPIS, vINSS    string
	retido, liquido                     string
}

func (c casoCalculo) entrada() entradaCalculo {
	e := entradaCalculo{servicos: dec(c.servicos), deducoes: dec(c.deducoes), descontos: dec(c.descontos), aliquotaISS: dec(c.aliq),
		issRetido: c.issRetido, descontar: c.descontar}
	e.impostos.ir, e.impostos.csll, e.impostos.cofins, e.impostos.pis, e.impostos.inss = c.ir, c.csll, c.cofins, c.pis, c.inss
	return e
}

// cheio: serviços 1000, deduções 100, descontos 50 → base 850; líquido de partida 950; ISS 5 % = 42,50; IR 1,5 % = 14,25;
// CSLL 1 % = 9,50; COFINS 3 % = 28,50; PIS 0,65 % = 6,175 → 6,18; INSS 11 % = 104,50.
func cheio(nome string, issRetido, descontar bool, retido, liquido string) casoCalculo {
	return casoCalculo{nome: nome, servicos: "1000", deducoes: "100", descontos: "50", aliq: "5", issRetido: issRetido, descontar: descontar,
		ir: porAliquota("1.5"), csll: porAliquota("1"), cofins: porAliquota("3"), pis: porAliquota("0.65"), inss: porAliquota("11"),
		base: "850.00", iss: "42.50", vIR: "14.25", vCSLL: "9.50", vCOFINS: "28.50", vPIS: "6.18", vINSS: "104.50",
		retido: retido, liquido: liquido}
}

func TestCalcularNotaDeServico(t *testing.T) {
	casos := []casoCalculo{
		{nome: "ISS sem retenção", servicos: "1000", aliq: "5", descontar: true,
			base: "1000.00", iss: "50.00", vIR: "0.00", vCSLL: "0.00", vCOFINS: "0.00", vPIS: "0.00", vINSS: "0.00",
			retido: "0.00", liquido: "1000.00"},
		{nome: "dedução maior que o serviço preserva a retenção federal", servicos: "100", deducoes: "101", aliq: "5", issRetido: true, descontar: true, inss: porAliquota("11"),
			base: "0.00", iss: "0.00", vIR: "0.00", vCSLL: "0.00", vCOFINS: "0.00", vPIS: "0.00", vINSS: "11.00",
			retido: "11.00", liquido: "89.00"},
		// ISS e IR de 0,125 cada e COFINS de 0,08333325 são arredondados antes da soma.
		{nome: "ISS retido e federais com frações de centavo", servicos: "2.50", aliq: "5", issRetido: true, descontar: true, ir: porAliquota("5"), cofins: porAliquota("3.33333"),
			base: "2.50", iss: "0.13", vIR: "0.13", vCSLL: "0.00", vCOFINS: "0.08", vPIS: "0.00", vINSS: "0.00",
			retido: "0.34", liquido: "2.16"},
		// IR + CSLL + INSS = 128,25; + PIS 6,18 + COFINS 28,50 + ISS 42,50 = 205,43; 950 − 205,43 = 744,57.
		cheio("descontar os impostos com ISS retido", true, true, "205.43", "744.57"),
		// Sem descontar: só IR, CSLL e INSS saem (950 − 128,25); PIS e COFINS continuam calculados.
		cheio("sem descontar os impostos", true, false, "128.25", "821.75"),
		cheio("sem descontar e ISS não retido dá o mesmo", false, false, "128.25", "821.75"),
		// ISS não retido não sai do líquido nem com o desconto ligado: 128,25 + 6,18 + 28,50 = 162,93.
		cheio("descontar os impostos com ISS não retido", false, true, "162.93", "787.07"),
		{nome: "imposto digitado vale mais que o calculado, mesmo zero", servicos: "1000", aliq: "0", descontar: true,
			ir: informado("1.5", "10"), csll: informado("", "7.35"), pis: informado("0.65", "0"),
			base: "1000.00", iss: "0.00", vIR: "10.00", vCSLL: "7.35", vCOFINS: "0.00", vPIS: "0.00", vINSS: "0.00",
			retido: "17.35", liquido: "982.65"},
		{nome: "valor digitado com meio centavo sobe", servicos: "100", ir: informado("", "10.005"),
			base: "100.00", iss: "0.00", vIR: "10.01", vCSLL: "0.00", vCOFINS: "0.00", vPIS: "0.00", vINSS: "0.00",
			retido: "10.01", liquido: "89.99"},
		// 33,50 × 1 % = 0,335 → 0,34 em cada imposto; o total soma os arredondados (1,02), não arredonda a soma (1,01).
		{nome: "meio centavo arredonda cada imposto para cima", servicos: "33.50", aliq: "1",
			ir: porAliquota("1"), csll: porAliquota("1"), inss: porAliquota("1"),
			base: "33.50", iss: "0.34", vIR: "0.34", vCSLL: "0.34", vCOFINS: "0.00", vPIS: "0.00", vINSS: "0.34",
			retido: "1.02", liquido: "32.48"},
		{nome: "abaixo de meio centavo desce", servicos: "33.40", aliq: "1", ir: porAliquota("1"),
			base: "33.40", iss: "0.33", vIR: "0.33", vCSLL: "0.00", vCOFINS: "0.00", vPIS: "0.00", vINSS: "0.00",
			retido: "0.33", liquido: "33.07"},
		// Base do ISS negativa (100 − 80 − 30) vira zero; o federal continua sobre serviços − descontos = 70 (1,5 % = 1,05).
		{nome: "base do ISS negativa vira zero", servicos: "100", deducoes: "80", descontos: "30", aliq: "5", issRetido: true, descontar: true,
			ir:   porAliquota("1.5"),
			base: "0.00", iss: "0.00", vIR: "1.05", vCSLL: "0.00", vCOFINS: "0.00", vPIS: "0.00", vINSS: "0.00",
			retido: "1.05", liquido: "68.95"},
		{nome: "desconto maior que o serviço zera base e líquido", servicos: "50", descontos: "80", aliq: "5", descontar: true,
			ir:   porAliquota("1.5"),
			base: "0.00", iss: "0.00", vIR: "0.00", vCSLL: "0.00", vCOFINS: "0.00", vPIS: "0.00", vINSS: "0.00",
			retido: "0.00", liquido: "0.00"},
		{nome: "nota zerada", base: "0.00", iss: "0.00", vIR: "0.00", vCSLL: "0.00", vCOFINS: "0.00", vPIS: "0.00", vINSS: "0.00",
			retido: "0.00", liquido: "0.00"},
	}
	for _, c := range casos {
		got, _ := calcular(c.entrada())
		quer := TotaisServico{
			Servicos: dec(c.servicos).StringFixed(2), Deducoes: dec(c.deducoes).StringFixed(2), Descontos: dec(c.descontos).StringFixed(2),
			Base: c.base, ISS: c.iss, IR: c.vIR, CSLL: c.vCSLL, COFINS: c.vCOFINS, PIS: c.vPIS, INSS: c.vINSS,
			Retido: c.retido, Liquido: c.liquido,
		}
		if got != quer {
			t.Errorf("%s:\n veio     %+v\n esperava %+v", c.nome, got, quer)
		}
	}
}

// O que volta para o formulário: alíquota como digitada (sem zeros à direita) e valor com duas casas; zero fica em branco.
func TestCalcularDevolveOsImpostosDoFormulario(t *testing.T) {
	_, got := calcular(casoCalculo{servicos: "1000", ir: porAliquota("1.50"), csll: informado("", "7.3"), pis: informado("0.65", "0")}.entrada())
	quer := ImpostosServico{
		IR:   ImpostoServico{Aliquota: "1.5", Valor: "15.00"},
		CSLL: ImpostoServico{Valor: "7.30"},
		PIS:  ImpostoServico{Aliquota: "0.65"},
	}
	if got != quer {
		t.Errorf("impostos:\n veio     %+v\n esperava %+v", got, quer)
	}
}

// Defeito conhecido (TEST-128; ver PENDENCIAS.md): o imposto digitado maior que o serviço é aceito. O leiaute nacional define
// vLiq = vServ − descontos − valores retidos (fiscal/nfse/schemas, tiposComplexos_v1.01.xsd), sem sinal: não se retém mais do
// que se paga. Hoje o líquido é cortado em 0,00, o «retido» fica maior que o serviço e nada avisa antes de emitir. Certo seria
// recusar o valor. Se a correção entrar só no `montar` (que lê o banco), troque este teste pelo de ponta a ponta.
func TestDefeitoConhecidoNFSeAceitaRetencaoMaiorQueOServico(t *testing.T) {
	got, _ := calcular(casoCalculo{servicos: "100", ir: informado("", "200")}.entrada())
	if got.Retido != "200.00" || got.Liquido != "0.00" {
		t.Errorf("retido %s e líquido %s, o defeito dava 200.00 e 0.00", got.Retido, got.Liquido)
	}
	n, c := notaServicoCompleta()
	n.Totais = got
	conferirAvisos(t, n, c) // nenhum aviso trava o botão Emitir
}
