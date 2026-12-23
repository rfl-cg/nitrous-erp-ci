package notas

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/financeiro"
)

// TEST-124: as regras puras da integração da nota avulsa com o Financeiro.

func TestOrigemDaNota(t *testing.T) {
	nota, loja, pessoa, forma := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	n := NotaFiscal{
		ID: nota, LojaID: loja, Modelo: NFe, Numero: 42, TipoOperacao: 1,
		Emissao:      time.Date(2026, 3, 10, 2, 0, 0, 0, time.UTC), // ainda é dia 9 em Brasília
		Destinatario: &NotaDestinatario{PessoaID: &pessoa},
		Pagamentos: []NotaPagamento{
			{Meio: "01", Valor: "100,00", Troco: "0,01"},
			{Meio: "17", Valor: "50.00", Vencimento: "2026-04-15", FormaID: &forma},
			{Meio: "03", Valor: "10.00", Vencimento: "15/04/2026"}, // data fora do formato: vale a emissão
			{Meio: "90", Valor: "0.00"},                            // sem pagamento
			{Meio: "01", Valor: "5.00", Troco: "5.00"},             // troco igual ao pago
			{Meio: "01", Valor: "5.00", Troco: "5.01"},             // negativo
			{Meio: "99", Valor: ""},
		},
	}
	o := origemDaNota(n)
	dia := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	if o.Tipo != financeiro.Receber || o.Origem != "nota" || o.ID != nota || o.LojaID != loja || o.NFe != "42" || !o.Data.Equal(dia) {
		t.Errorf("origem = %+v", o)
	}
	if o.PessoaID == nil || *o.PessoaID != pessoa {
		t.Errorf("pessoa = %v", o.PessoaID)
	}
	if !strings.Contains(o.Rotulo, "NF-e") || !strings.Contains(o.Rotulo, "42") {
		t.Errorf("rótulo = %q", o.Rotulo)
	}
	quer := []struct {
		venc              time.Time
		valor, modalidade string
		forma             *uuid.UUID
	}{
		{dia, "99.99", "dinheiro", nil},
		{time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), "50.00", "", &forma}, // com forma não há modalidade
		{dia, "10.00", "cartao_credito", nil},
	}
	if len(o.Parcelas) != len(quer) {
		t.Fatalf("parcelas = %+v", o.Parcelas)
	}
	for i, q := range quer {
		p := o.Parcelas[i]
		if !p.Vencimento.Equal(q.venc) || p.Valor.StringFixed(2) != q.valor || p.Modalidade != q.modalidade || p.FormaID != q.forma {
			t.Errorf("parcela %d = %+v, esperava %+v", i, p, q)
		}
	}
}

func TestOrigemDaNotaEntradaSemPessoaNemPagamento(t *testing.T) {
	o := origemDaNota(NotaFiscal{Modelo: NFCe, Numero: 7, TipoOperacao: 0, Emissao: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)})
	if o.Tipo != financeiro.Pagar || o.PessoaID != nil || len(o.Parcelas) != 0 || !strings.Contains(o.Rotulo, "NFC-e") {
		t.Errorf("origem = %+v", o)
	}
}

func TestMotivoSemFinanceiro(t *testing.T) {
	id := uuid.New()
	for _, c := range []struct {
		nome   string
		n      NotaFiscal
		trecho string // vazio = a nota gera financeiro
	}{
		{"nota em branco", NotaFiscal{}, ""},
		{"rascunho", NotaFiscal{Origem: "manual", Status: "rascunho"}, ""},
		{"autorizada", NotaFiscal{Origem: "importada", Status: "autorizada"}, ""},
		{"devolução de venda", NotaFiscal{DevolucaoVendaID: &id}, "devolução"},
		{"devolução de compra", NotaFiscal{DevolucaoCompraID: &id}, "devolução"},
		{"veio de venda", NotaFiscal{PedidoID: &id}, "venda"},
		{"transferência pela origem", NotaFiscal{Origem: "transferencia"}, "transferência"},
		{"transferência pelo vínculo", NotaFiscal{TransferenciaID: &id}, "transferência"},
		{"cancelada", NotaFiscal{Status: "cancelada"}, "cancelada"},
		{"inutilizada", NotaFiscal{Status: "inutilizada"}, "inutilizada"},
		{"denegada", NotaFiscal{Status: "denegada"}, "denegada"},
		{"rejeitada", NotaFiscal{Status: "rejeitada"}, "rejeitada"},
		// a ordem das causas: a devolução vence a venda, que vence a situação
		{"devolução antes da venda", NotaFiscal{DevolucaoVendaID: &id, PedidoID: &id}, "devolução"},
		{"venda antes da situação", NotaFiscal{PedidoID: &id, Status: "cancelada"}, "venda"},
	} {
		got := motivoSemFinanceiro(c.n)
		if c.trecho == "" && got != "" || !strings.Contains(got, c.trecho) {
			t.Errorf("%s: %q, esperava %q", c.nome, got, c.trecho)
		}
	}
}

func TestValidarTotalFinanceiro(t *testing.T) {
	pg := func(paresValorTroco ...string) (out []NotaPagamento) {
		for i := 0; i+1 < len(paresValorTroco); i += 2 {
			out = append(out, NotaPagamento{Valor: paresValorTroco[i], Troco: paresValorTroco[i+1]})
		}
		return out
	}
	const soma, troco = "soma dos pagamentos", "O troco do pagamento "
	for _, c := range []struct {
		nome, total string
		pagamentos  []NotaPagamento
		erro        string // vazio = passa
	}{
		{"tudo vazio", "", nil, ""},
		{"nota de valor zero", "0.00", pg("0.00", ""), ""},
		{"sem pagamento e nota com valor", "0.01", nil, soma},
		{"exato com vírgula", "100.00", pg("100,00", ""), ""},
		{"um centavo a menos", "100.00", pg("99.99", ""), soma},
		{"um centavo a mais", "100.00", pg("100.01", ""), soma},
		{"0,10 + 0,20 fecha 0,30", "0.30", pg("0.10", "", "0.20", ""), ""},
		{"troco descontado", "90.00", pg("100.00", "10.00"), ""},
		{"troco igual ao pago", "10.00", pg("5.00", "5.00", "10.00", ""), ""},
		{"troco maior no segundo", "10.00", pg("10.00", "", "5.00", "5.01"), troco + "2"},
		{"troco sem valor", "0.00", pg("", "0.01"), troco + "1"},
		{"texto ilegível vale zero", "10.00", pg("abc", ""), soma},
		{"fração de centavo não arredonda", "10.00", pg("9.995", ""), soma},
	} {
		err := validarTotalFinanceiro(NotaFiscal{Pagamentos: c.pagamentos, Totais: NotaTotais{Total: c.total}})
		if c.erro == "" {
			if err != nil {
				t.Errorf("%s: %v", c.nome, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: passou", c.nome)
		} else if msg := erroApp(t, err).Msg; !strings.Contains(msg, c.erro) {
			t.Errorf("%s: %q, esperava %q", c.nome, msg, c.erro)
		}
	}
}
