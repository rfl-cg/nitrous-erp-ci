package notas

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// Lê os streams desenhados para conferir a ordem das seções, texto e desenho vetorial no PDF final.
func conteudoPDF(t *testing.T, b []byte) string {
	t.Helper()
	paginas, err := pdfkittest.Paginas(b)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(paginas, "")
}

func exemploDanfePDF() Danfe {
	chave := "35261100000000000100550010000010481000010487"
	return Danfe{
		Modelo: NFe, Numero: 1048, Serie: 1, Chave: chave, ChaveFormatada: agrupaChave(chave),
		Emitente: DanfeParte{Nome: "Loja Exemplo", Municipio: "São Paulo", UF: "SP"},
		Natureza: "Venda de mercadoria", Aviso: "SIMULAÇÃO — SEM VALOR FISCAL", Simulado: true,
		Totais: NotaTotais{Total: "1100.10"}, InfoComplementar: "Dados complementares",
		Itens: []DanfeItem{{Descricao: "Teclado", ValorTotal: "1100.10"}},
	}
}

func TestDanfePDF(t *testing.T) {
	d := exemploDanfePDF()
	arq, err := arquivoDanfe(d)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(arq.Dados, []byte("%PDF-")) || !bytes.Contains(arq.Dados, []byte("/MediaBox [0 0 595.28 841.89]")) ||
		!bytes.Contains(arq.Dados, []byte("/Count 1")) || arq.Nome != d.Chave+"-danfe.pdf" {
		t.Fatalf("esperado DANFE A4 de uma folha com nome pela chave: %s", arq.Nome)
	}
	stream := conteudoPDF(t, arq.Dados)
	cod := novoPDF("Helvetica").cod
	for _, esperado := range []string{"Recebemos de Loja Exemplo", "Identificação e assinatura", "Cálculo do imposto", "Teclado", "Folha 1/1", d.ChaveFormatada, "Dados complementares", "SIMULAÇÃO"} {
		if !strings.Contains(stream, cod(esperado)) {
			t.Errorf("faltou texto %q", esperado)
		}
	}
	if strings.Index(stream, cod("Cálculo do imposto")) >= strings.Index(stream, "Teclado") {
		t.Error("totais devem vir antes da tabela de itens")
	}
	if barras := strings.Count(stream, " re f"); barras < 75 {
		t.Errorf("código de barras ausente ou incompleto: %d barras", barras)
	}
}

func TestDanfePDFPaginacao(t *testing.T) {
	d := exemploDanfePDF()
	d.Status, d.Aviso = "cancelada", "NOTA CANCELADA"
	d.Itens = nil
	for i := range 60 {
		d.Itens = append(d.Itens, DanfeItem{Ordem: i + 1, Codigo: fmt.Sprintf("PRD-%03d", i), Descricao: strings.Repeat("Descrição longa de produto ", 4)})
	}
	pdf, err := renderizarDanfePDF(d)
	if err != nil {
		t.Fatal(err)
	}
	stream := conteudoPDF(t, pdf)
	rotulos := regexp.MustCompile(`Folha (\d+)/(\d+)`).FindAllStringSubmatch(stream, -1)
	if len(rotulos) < 2 {
		t.Fatalf("esperava várias folhas: %v", rotulos)
	}
	for i, r := range rotulos {
		if r[1] != strconv.Itoa(i+1) || r[2] != strconv.Itoa(len(rotulos)) {
			t.Fatalf("numeração: %v", rotulos)
		}
	}
	if strings.Count(stream, "CHAVE DE ACESSO") != len(rotulos) || strings.Count(stream, "Recebemos de") != 1 ||
		!strings.Contains(stream, "PRD-059") || strings.Count(stream, "NOTA CANCELADA") != 2*len(rotulos) {
		t.Fatal("faltou cabeçalho, canhoto, item final ou marca d'água")
	}
}

// GAR-01: a garantia não é do DANFE. Com ou sem ela as folhas e o «Folha n/N» são os mesmos; se não couber na última folha, sai
// numa página própria, sem o cabeçalho do DANFE.
func TestDanfePDFGarantiaNaoMudaAsFolhas(t *testing.T) {
	render := func(d Danfe) (paginas []string, folhas []string) {
		t.Helper()
		pdf, err := renderizarDanfePDF(d)
		if err != nil {
			t.Fatal(err)
		}
		paginas, err = pdfkittest.Paginas(pdf)
		if err != nil {
			t.Fatal(err)
		}
		return paginas, regexp.MustCompile(`Folha \d+/\d+`).FindAllString(strings.Join(paginas, ""), -1)
	}
	cod := novoPDF("Helvetica").cod
	aPropria := 0
	for itens := 1; itens <= 60; itens++ {
		d := exemploDanfePDF()
		d.Itens = nil
		for i := range itens {
			d.Itens = append(d.Itens, DanfeItem{Ordem: i + 1, Codigo: fmt.Sprintf("PRD-%03d", i), Descricao: "Teclado"})
		}
		sem, folhasSem := render(d)
		d.Garantia = []DanfeGarantia{{Descricao: "Teclado", Ate: "2027-12-24"}, {Descricao: "Monitor", Ate: "2027-06-30"}}
		com, folhasCom := render(d)
		if !slices.Equal(folhasSem, folhasCom) {
			t.Fatalf("%d itens: a garantia mudou a numeração: %v → %v", itens, folhasSem, folhasCom)
		}
		ultima := com[len(com)-1]
		if !strings.Contains(ultima, cod("Garantia da loja")) || !strings.Contains(ultima, cod("válida até 30/06/2027")) {
			t.Fatalf("%d itens: a garantia sai inteira na última página", itens)
		}
		switch len(com) - len(sem) {
		case 0:
		case 1:
			aPropria++
			if strings.Contains(ultima, "CHAVE DE ACESSO") || strings.Contains(ultima, "Folha ") {
				t.Fatalf("%d itens: a página da garantia não leva o cabeçalho do DANFE", itens)
			}
		default:
			t.Fatalf("%d itens: %d páginas viraram %d", itens, len(sem), len(com))
		}
	}
	if aPropria == 0 {
		t.Fatal("nenhum caso levou a garantia para a página própria")
	}
}

func TestDanfePDFCupom(t *testing.T) {
	d := exemploDanfePDF()
	d.Modelo = NFCe
	d.QRCode = "https://nfce.nitrous.test/qr?p=" + strings.Repeat("x", 270)
	altura := func(n int) float64 {
		t.Helper()
		d.Itens = slices.Repeat(d.Itens[:1], n)
		b, err := renderizarDanfePDF(d)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(`/MediaBox \[0 0 226\.77 ([\d.]+)\]`).FindSubmatch(b)
		if m == nil || !bytes.Contains(b, []byte("/Count 1")) {
			t.Fatal("esperado cupom de 80 mm em página única")
		}
		stream := conteudoPDF(t, b)
		if !strings.Contains(stream, "DANFE NFC-e") || strings.Count(stream, "Teclado") != n ||
			!strings.Contains(stream, d.ChaveFormatada) || strings.Count(stream, " re f") < 1000 {
			t.Fatal("faltou DANFE, itens, chave ou QR vetorial")
		}
		h, _ := strconv.ParseFloat(string(m[1]), 64)
		return h
	}
	if altura(40) <= altura(5) {
		t.Fatal("o comprimento do cupom deve crescer com os itens")
	}
}

func TestDanfePDFCode128C(t *testing.T) {
	chave := exemploDanfePDF().Chave
	want := []int{105, 35, 26, 11, 0, 0, 0, 0, 0, 1, 0, 55, 0, 10, 0, 0, 10, 48, 10, 0, 1, 4, 87, 23, 106}
	if got := simbolosChave(chave); !slices.Equal(want, got) {
		t.Fatalf("símbolos Code 128-C: %v (esperado %v)", got, want)
	}
}

// RICMS-BA, art. 107-G, I: em contingência offline o DANFE NFC-e sai em duas vias completas, nunca resumido.
func TestDanfePDFContingenciaDuasVias(t *testing.T) {
	d := exemploDanfePDF()
	d.Modelo = NFCe
	d.Aviso = "EMITIDA EM CONTINGÊNCIA - Pendente de autorização"
	d.QRCode = "https://nfce.nitrous.test/qr?p=abc"
	render := func(vias int) (string, []byte) {
		d.Vias = vias
		b, err := renderizarDanfePDF(d)
		if err != nil {
			t.Fatal(err)
		}
		return conteudoPDF(t, b), b
	}
	um, bUm := render(1)
	if !bytes.Contains(bUm, []byte("/Count 1")) || strings.Contains(um, "VIA") {
		t.Fatal("uma via: página única e sem rótulo")
	}
	dois, bDois := render(2)
	if !bytes.Contains(bDois, []byte("/Count 2")) {
		t.Fatal("contingência na Bahia: duas páginas")
	}
	if strings.Count(dois, "Teclado") != 2 || strings.Count(dois, d.ChaveFormatada) != 2 ||
		!strings.Contains(dois, "VIA - CONSUMIDOR") || !strings.Contains(dois, "VIA - ESTABELECIMENTO") {
		t.Fatal("as duas vias devem ser completas (itens e chave) e rotuladas")
	}
	if regrasDaUF("BA").ContingenciaViasDanfe != 2 || regrasDaUF("SP").ContingenciaViasDanfe != 0 {
		t.Fatal("só a Bahia exige as duas vias")
	}
}

func TestPrazoContingenciaBahia(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	emitida := time.Date(2026, 11, 27, 18, 30, 0, 0, brt) // sexta
	if got := prazoContingencia(emitida, "BA"); got.In(brt).Format("2006-01-02 15:04:05") != "2026-11-30 23:59:59" {
		t.Fatalf("BA: %v", got.In(brt))
	}
	if got := prazoContingencia(emitida, "SP"); !got.Equal(emitida.Add(24 * time.Hour)) {
		t.Fatalf("SP: %v", got)
	}
}

// O alerta acende nas 2 h finais do prazo (o mesmo dos 22 h de 24 h de antes) e depois dele; não acende antes nem para nota autorizada.
func TestContingenciaEmAlertaPertoDoPrazo(t *testing.T) {
	prazo := time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC)
	for _, tc := range []struct {
		nome   string
		status string
		agora  time.Time
		alerta bool
	}{
		{"3 h antes", "rascunho", prazo.Add(-3 * time.Hour), false},
		{"2 h e 1 s antes", "rascunho", prazo.Add(-2*time.Hour - time.Second), false},
		{"exatamente 2 h antes", "rascunho", prazo.Add(-2 * time.Hour), true},
		{"1 min antes", "rejeitada", prazo.Add(-time.Minute), true},
		{"vencido", "rascunho", prazo.Add(time.Hour), true},
		{"autorizada nunca", "autorizada", prazo.Add(time.Hour), false},
	} {
		if got := contingenciaEmAlerta(tc.status, prazo, tc.agora); got != tc.alerta {
			t.Errorf("%s: %v", tc.nome, got)
		}
	}
}

// UX-20: sem configuração de casas decimais, o DANFE PDF mantém byte a byte o comportamento anterior (valor do item
// como veio da NF-e via decimalPDF, sem arredondar para 2/3). Quando configuradas em Configurações › Gerais, formata
// valor unitário (via br.ReaisUnitario) e quantidade nos três leiautes (A4, A4 RTC e cupom NFC-e), preservando totais em 2 casas.
func TestDanfePDFCasasDecimais(t *testing.T) {
	renderBytes := func(t *testing.T, modelo int, comRTC bool, it DanfeItem, prec num.Precisao) []byte {
		t.Helper()
		d := exemploDanfePDF()
		d.Modelo = modelo
		d.Precisao = prec
		it.Ordem = 1
		d.Itens = []DanfeItem{it}
		if comRTC {
			aplicarRTC(&d, xmlDanfeRTC)
		}
		b, err := renderizarDanfePDF(d)
		if err != nil {
			t.Fatalf("renderizarDanfePDF: %v", err)
		}
		return b
	}
	render := func(t *testing.T, modelo int, comRTC bool, it DanfeItem, prec num.Precisao) string {
		t.Helper()
		return conteudoPDF(t, renderBytes(t, modelo, comRTC, it, prec))
	}

	if got := valorUnitPDF("10.1234", num.Precisao{}); got != decimalPDF("10.1234") {
		t.Fatalf("sem configuração, valorUnitPDF deveria igualar decimalPDF: %q != %q", got, decimalPDF("10.1234"))
	}
	if got := valorUnitPDF("1234.5600", num.Precisao{}); got != decimalPDF("1234.5600") {
		t.Fatalf("sem configuração, valorUnitPDF deveria preservar o texto original: %q != %q", got, decimalPDF("1234.5600"))
	}
	if got := qtdPDF("1.2345", num.Precisao{}); got != decimalPDF("1.2345") {
		t.Fatalf("sem configuração, qtdPDF deveria igualar decimalPDF: %q != %q", got, decimalPDF("1.2345"))
	}

	c0, c2, c3, c4 := int32(0), int32(2), int32(3), int32(4)
	item4 := DanfeItem{Codigo: "P1", Descricao: "Parafuso", Unidade: "UN", Quantidade: "1.2345", ValorUnit: "10.1234", ValorTotal: "12.50"}
	item4Legado := item4
	item4Legado.Quantidade = decimalPDF(item4.Quantidade)
	item4Legado.ValorUnit = decimalPDF(item4.ValorUnit)

	for _, modo := range []struct {
		nome   string
		modelo int
		rtc    bool
	}{
		{"NFe A4", NFe, false},
		{"NFe A4 RTC", NFe, true},
		{"NFCe cupom", NFCe, false},
	} {
		t.Run(modo.nome, func(t *testing.T) {
			// Sem configuração: saída byte a byte igual ao comportamento anterior (decimalPDF), sem arredondar para 2/3.
			semCfgBytes := renderBytes(t, modo.modelo, modo.rtc, item4, num.Precisao{})
			legadoBytes := renderBytes(t, modo.modelo, modo.rtc, item4Legado, num.Precisao{})
			if !bytes.Equal(semCfgBytes, legadoBytes) {
				t.Errorf("sem configuração de casas, o PDF deveria ser idêntico byte a byte à saída anterior")
			}
			semCfg := conteudoPDF(t, semCfgBytes)
			if !strings.Contains(semCfg, "1,2345") || !strings.Contains(semCfg, "10,1234") || !strings.Contains(semCfg, "12,50") {
				t.Errorf("sem configuração deveria preservar 1,2345 / 10,1234 / 12,50")
			}
			if strings.Contains(semCfg, "1,235") {
				t.Errorf("sem configuração não deveria arredondar quantidade para 1,235")
			}

			// Com configuração explícita de 3/2 casas: arredonda conforme escolhido.
			tresDois := render(t, modo.modelo, modo.rtc, item4, num.Precisao{Quantidades: &c3, Valores: &c2})
			if !strings.Contains(tresDois, "1,235") || !strings.Contains(tresDois, "10,12") || !strings.Contains(tresDois, "12,50") {
				t.Errorf("com 3/2 casas configuradas deveria trazer 1,235 / 10,12 / 12,50")
			}
			if strings.Contains(tresDois, "1,2345") || strings.Contains(tresDois, "10,1234") {
				t.Errorf("com 3/2 casas configuradas não deveria mostrar 4 casas")
			}

			// Com configuração explícita de 4/4 casas.
			quatro := render(t, modo.modelo, modo.rtc, item4, num.Precisao{Quantidades: &c4, Valores: &c4})
			if !strings.Contains(quatro, "1,2345") || !strings.Contains(quatro, "10,1234") || !strings.Contains(quatro, "12,50") {
				t.Errorf("com 4 casas deveria trazer 1,2345 / 10,1234 / 12,50")
			}

			zeros := render(t, modo.modelo, modo.rtc, DanfeItem{Codigo: "P2", Descricao: "Arruela", Unidade: "UN", Quantidade: "2.5000", ValorUnit: "12.5000", ValorTotal: "31.25"}, num.Precisao{Quantidades: &c4, Valores: &c4})
			if !strings.Contains(zeros, "2,5") || !strings.Contains(zeros, "12,50") || !strings.Contains(zeros, "31,25") {
				t.Errorf("zeros à direita deveriam sair como 2,5 e 12,50")
			}
			if strings.Contains(zeros, "2,5000") || strings.Contains(zeros, "12,5000") {
				t.Errorf("não deve imprimir zeros extras à direita (2,5000 / 12,5000)")
			}

			// Configuração parcial: só quantidade configurada (0 casas) mantém unitário como veio da nota.
			inteiro := render(t, modo.modelo, modo.rtc, DanfeItem{Codigo: "P3", Descricao: "Porca", Unidade: "UN", Quantidade: "2.6", ValorUnit: "10.1234", ValorTotal: "26.32"}, num.Precisao{Quantidades: &c0})
			if strings.Contains(inteiro, "2,6") || !strings.Contains(inteiro, "10,1234") {
				t.Errorf("com só 0 casas na quantidade, 2.6 deveria arredondar para inteiro mantendo unitário 10,1234")
			}

			// Configuração parcial: só valor unitário configurado (2 casas) mantém quantidade como veio da nota.
			soValor := render(t, modo.modelo, modo.rtc, item4, num.Precisao{Valores: &c2})
			if !strings.Contains(soValor, "1,2345") || !strings.Contains(soValor, "10,12") || strings.Contains(soValor, "10,1234") {
				t.Errorf("com só 2 casas nos valores, deveria manter 1,2345 na quantidade e arredondar unitário para 10,12")
			}
		})
	}
}
