package notas

// TEST-123: os avisos que deixam a NF-e e a NFC-e sem poder emitir (avisosNota). Sem banco.

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

func notaParaAvisos(modelo int) NotaFiscal {
	n := NotaFiscal{
		Modelo: modelo, TipoOperacao: 1,
		Itens:  []NotaItem{{Ordem: 1, NCM: "61091000"}},
		Totais: NotaTotais{Total: "100.00"},
		Destinatario: &NotaDestinatario{Documento: "22333444000181", UF: "SP", CodigoMunicipio: "3550308",
			Logradouro: "Rua de Teste", Numero: "10", Bairro: "Centro"},
	}
	if modelo == NFCe {
		n.Destinatario = nil
		n.Pagamentos = []NotaPagamento{{Meio: "01", Valor: "100.00"}}
	}
	return n
}

func TestAvisosNota(t *testing.T) {
	const (
		municipio = "Informe o código IBGE do município do destinatário (7 números): escolha a cidade na lista do cadastro do cliente ou da nota."
		endereco  = "Complete o endereço do destinatário (logradouro, número, bairro e estado)."
		semPagto  = "A NFC-e exige ao menos uma forma de pagamento."
		devolucao = "Informe o CPF ou CNPJ e os dados do destinatário antes de emitir a devolução."
	)
	pg := func(pares ...string) func(n *NotaFiscal) {
		return func(n *NotaFiscal) {
			n.Pagamentos = nil
			for i := 0; i < len(pares); i += 2 {
				n.Pagamentos = append(n.Pagamentos, NotaPagamento{Valor: pares[i], Troco: pares[i+1]})
			}
		}
	}
	soma := func(v string) string {
		return "A soma dos pagamentos (" + v + ") é diferente do total da nota (100,00)."
	}
	id := uuid.New()
	for _, tc := range []struct {
		nome       string
		modelo     int
		muda       func(n *NotaFiscal)
		pendencias []string
		quer       []string
	}{
		{nome: "NF-e completa", modelo: NFe},
		{nome: "NFC-e completa sem destinatário", modelo: NFCe},
		{nome: "configuração incompleta", modelo: NFe, pendencias: []string{"CNPJ da loja", "UF da loja"},
			quer: []string{"Dados fiscais da loja incompletos: CNPJ da loja, UF da loja."}},
		{nome: "devolução de venda sem destinatário", modelo: NFe, muda: func(n *NotaFiscal) { n.DevolucaoVendaID, n.Destinatario = &id, nil },
			quer: []string{devolucao}},
		{nome: "devolução de venda com destinatário", modelo: NFe, muda: func(n *NotaFiscal) { n.DevolucaoVendaID = &id }},
		{nome: "município com 6 números", modelo: NFe, muda: func(n *NotaFiscal) { n.Destinatario.CodigoMunicipio = "355030" }, quer: []string{municipio}},
		{nome: "estrangeiro dispensa o município", modelo: NFe, muda: func(n *NotaFiscal) { n.Destinatario.UF, n.Destinatario.CodigoMunicipio = "EX", "" }},
		{nome: "NF-e sem logradouro", modelo: NFe, muda: func(n *NotaFiscal) { n.Destinatario.Logradouro = "" }, quer: []string{endereco}},
		{nome: "NF-e sem número", modelo: NFe, muda: func(n *NotaFiscal) { n.Destinatario.Numero = "" }, quer: []string{endereco}},
		{nome: "NF-e sem bairro", modelo: NFe, muda: func(n *NotaFiscal) { n.Destinatario.Bairro = "" }, quer: []string{endereco}},
		{nome: "NF-e sem estado", modelo: NFe, muda: func(n *NotaFiscal) { n.Destinatario.UF = "" }, quer: []string{endereco}},
		{nome: "NFC-e não cobra o endereço do destinatário com município", modelo: NFCe,
			muda: func(n *NotaFiscal) {
				n.Destinatario = &NotaDestinatario{Documento: "52998224725", UF: "SP", CodigoMunicipio: "3550308"}
			}},
		{nome: "NCM e avisos tributários por item", modelo: NFe, muda: func(n *NotaFiscal) {
			n.Itens = []NotaItem{{Ordem: 1, NCM: "6109100"}, {Ordem: 2, NCM: "61091000", Impostos: ImpostosItem{Avisos: []string{"Falta a regra."}}},
				{Ordem: 3, NCM: ""}}
		}, quer: []string{"Item 1: informe o NCM (8 números).", "Item 2: Falta a regra.", "Item 3: informe o NCM (8 números)."}},
		{nome: "NFC-e sem pagamento", modelo: NFCe, muda: pg(), quer: []string{semPagto}},
		{nome: "um centavo a menos", modelo: NFCe, muda: pg("99.99", ""), quer: []string{soma("99,99")}},
		{nome: "um centavo a mais", modelo: NFCe, muda: pg("100.01", ""), quer: []string{soma("100,01")}},
		{nome: "troco faz a soma bater", modelo: NFCe, muda: pg("150.00", "50.00")},
		{nome: "troco a mais deixa faltando", modelo: NFCe, muda: pg("150.00", "50.01"), quer: []string{soma("99,99")}},
		{nome: "três formas somam exato", modelo: NFCe, muda: pg("33.33", "", "33.33", "", "33.34", "")},
		{nome: "três formas com sobra de um centavo", modelo: NFCe, muda: pg("33.34", "", "33.33", "", "33.34", ""), quer: []string{soma("100,01")}},
		{nome: "escala diferente não muda o valor", modelo: NFCe, muda: pg("100", "0")},
		{nome: "NF-e não confere pagamentos", modelo: NFe, muda: pg("1.00", "")},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			n := notaParaAvisos(tc.modelo)
			if tc.muda != nil {
				tc.muda(&n)
			}
			var cfg FiscalConfig
			cfg.UF, cfg.Pendencias = "SP", tc.pendencias
			got := avisosNota(n, cfg)
			if got == nil || !slices.Equal(got, append([]string{}, tc.quer...)) {
				t.Fatalf("avisos = %q, esperado %q", got, tc.quer)
			}
		})
	}
}

// O município do destinatário só é cobrado quando o XML leva o enderDest (destinatarioTemEndereco): a NFC-e só com o CPF ou
// CNPJ do consumidor (cliente sem cidade no cadastro) emite sem ele; a NF-e e a NFC-e com logradouro continuam cobrando (ROB-128).
func TestAvisosNotaMunicipioSoComEnderecoNoXML(t *testing.T) {
	const municipio = "Informe o código IBGE do município do destinatário (7 números): escolha a cidade na lista do cadastro do cliente ou da nota."
	const endereco = "Complete o endereço do destinatário (logradouro, número, bairro e estado)."
	for _, tc := range []struct {
		nome   string
		modelo int
		dest   NotaDestinatario
		quer   []string
	}{
		{"NFC-e só com CPF", NFCe, NotaDestinatario{Documento: "52998224725"}, nil},
		{"NFC-e só com CNPJ e estado", NFCe, NotaDestinatario{Documento: "22333444000181", UF: "SP"}, nil},
		{"NFC-e com logradouro e sem município", NFCe, NotaDestinatario{Documento: "52998224725", Logradouro: "Rua de Teste", UF: "SP"}, []string{municipio}},
		{"NFC-e sem documento: o grupo dest sai da nota", NFCe, NotaDestinatario{Logradouro: "Rua de Teste", UF: "SP"}, nil},
		{"NF-e só com CNPJ", NFe, NotaDestinatario{Documento: "22333444000181"}, []string{municipio, endereco}},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			n := notaParaAvisos(tc.modelo)
			n.Destinatario = &tc.dest
			var cfg FiscalConfig
			cfg.UF = "SP"
			if got := avisosNota(n, cfg); !slices.Equal(got, tc.quer) {
				t.Fatalf("avisos = %q, esperado %q", got, tc.quer)
			}
		})
	}
}

// A NFC-e com entrega em domicílio que sairia sem o enderDest (a emissão é barrada em fiscal.ValidarNota) avisa já no rascunho, em
// qualquer UF e sem repetir o aviso da Bahia (ROB-128).
func TestAvisosNotaNFCeEntregaEmDomicilioSemEndereco(t *testing.T) {
	const entrega = "A NFC-e com entrega em domicílio exige o CPF ou CNPJ e o endereço do destinatário."
	const entregaBA = "Na Bahia, informe o CPF ou CNPJ e o endereço do destinatário na NFC-e com entrega em domicílio (RICMS-BA, art. 107-D, § 2º, I)."
	comEndereco := &NotaDestinatario{Documento: "52998224725", Logradouro: "Rua de Teste", Numero: "10", CEP: "01001000", UF: "SP", CodigoMunicipio: "3550308"}
	soCPF := &NotaDestinatario{Documento: "52998224725"}
	for _, tc := range []struct {
		nome     string
		uf       string
		presenca int
		dest     *NotaDestinatario
		quer     []string
	}{
		{"sem destinatário", "SP", 4, nil, []string{entrega}},
		{"só com CPF", "SP", 4, soCPF, []string{entrega}},
		{"logradouro sem documento", "SP", 4, &NotaDestinatario{Logradouro: "Rua de Teste", CodigoMunicipio: "3550308"}, []string{entrega}},
		{"CPF e endereço", "SP", 4, comEndereco, []string{}},
		{"presencial só com CPF", "SP", 1, soCPF, []string{}},
		{"Bahia avisa uma vez só", "BA", 4, soCPF, []string{entregaBA}},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			n := notaParaAvisos(NFCe)
			n.Presenca, n.Destinatario = tc.presenca, tc.dest
			var cfg FiscalConfig
			cfg.UF = tc.uf
			if got := avisosNota(n, cfg); !slices.Equal(got, tc.quer) {
				t.Fatalf("avisos = %q, esperado %q", got, tc.quer)
			}
		})
	}
}

func TestAvisosNotaJuntaAsRegrasDaUFAntes(t *testing.T) {
	n := notaParaAvisos(NFCe)
	n.Totais.Total = "500.00"
	var cfg FiscalConfig
	cfg.UF = "BA"
	got := avisosNota(n, cfg)
	quer := []string{
		"Na Bahia, informe o CPF ou CNPJ do destinatário na NFC-e de R$ 500,00 ou mais (RICMS-BA, art. 107-D, § 2º, II).",
		"A soma dos pagamentos (100,00) é diferente do total da nota (500,00).",
	}
	if !slices.Equal(got, quer) {
		t.Fatalf("avisos = %q, esperado %q", got, quer)
	}
}
