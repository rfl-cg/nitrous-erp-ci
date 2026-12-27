package conversa

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// 30/11/2026 é uma segunda-feira, 10h.
var agoraTeste = time.Date(2026, 11, 30, 10, 0, 0, 0, br.Fuso)

func TestModuloFinanceiro(t *testing.T) {
	c := InterpretarModulo("lançar conta a pagar de 350,50 para Distribuidora Norte vence sexta referente a aluguel de dezembro", agoraTeste)
	if c == nil || c.Modulo != ModFinanceiro || c.Acao != "lancar" || c.Tipo != "pagar" || c.Valor != "350.50" || c.Pessoa != "Distribuidora Norte" || c.Inicio != "2026-12-04" || c.Descricao != "Aluguel de dezembro" {
		t.Fatalf("lançar: %+v", c)
	}
	c = InterpretarModulo("cria uma conta a receber de mil e duzentos reais da Maria dia 15", agoraTeste)
	if c == nil || c.Tipo != "receber" || c.Valor != "1200" || c.Pessoa != "Maria" || c.Inicio != "2026-12-15" {
		t.Fatalf("receber: %+v", c)
	}
	c = InterpretarModulo("nova conta a pagar de 80 para Luz Energia", agoraTeste)
	if c == nil || !c.SemQuando || c.Valor != "80" {
		t.Fatalf("sem data: %+v", c)
	}
	if InterpretarModulo("tira o último", agoraTeste) != nil || InterpretarModulo("cliente Maria", agoraTeste) != nil || InterpretarModulo("duas caixas de parafuso", agoraTeste) != nil {
		t.Fatal("comando de vendas não é de módulo")
	}
	c = InterpretarModulo("baixa a conta do aluguel", agoraTeste)
	if c == nil || c.Acao != "baixar" || c.Termo != "aluguel" || c.Tipo != "" {
		t.Fatalf("baixar: %+v", c)
	}
	c = InterpretarModulo("recebi da Maria", agoraTeste)
	if c == nil || c.Acao != "baixar" || c.Tipo != "receber" || c.Termo != "Maria" {
		t.Fatalf("recebi: %+v", c)
	}
	c = InterpretarModulo("baixar conta 123", agoraTeste)
	if c == nil || c.Numero != 123 {
		t.Fatalf("número: %+v", c)
	}
}

func TestModuloEstoque(t *testing.T) {
	c := InterpretarModulo("ajusta o estoque de arroz para 10", agoraTeste)
	if c == nil || c.Acao != "ajustar" || c.Termo != "arroz" || c.Quantidade != "10" {
		t.Fatalf("ajustar: %+v", c)
	}
	c = InterpretarModulo("dá entrada de duas caixas de arroz", agoraTeste)
	if c == nil || c.Acao != "entrada" || c.Quantidade != "2" || c.Unidade != "caixas" || c.Termo != "arroz" {
		t.Fatalf("entrada: %+v", c)
	}
	c = InterpretarModulo("saída de 2,5 kg de farinha", agoraTeste)
	if c == nil || c.Acao != "saida" || c.Quantidade != "2.5" || c.Termo != "farinha" {
		t.Fatalf("saída: %+v", c)
	}
	c = InterpretarModulo("tira 3 de arroz do estoque", agoraTeste)
	if c == nil || c.Acao != "saida" || c.Quantidade != "3" || c.Termo != "arroz" {
		t.Fatalf("tira: %+v", c)
	}
	c = InterpretarModulo("saldo de arroz", agoraTeste)
	if c == nil || c.Acao != "saldo" || c.Termo != "arroz" {
		t.Fatalf("saldo: %+v", c)
	}
	c = InterpretarModulo("transfere 10 de arroz da loja Centro para a loja Norte", agoraTeste)
	if c == nil || c.Acao != "transferir" || c.Quantidade != "10" || c.Termo != "arroz" || c.Origem != "Centro" || c.Destino != "Norte" {
		t.Fatalf("transferir: %+v", c)
	}
	c = InterpretarModulo("transferir 5 arroz para loja Norte", agoraTeste)
	if c == nil || c.Origem != "" || c.Destino != "Norte" || c.Termo != "arroz" {
		t.Fatalf("transferir sem origem: %+v", c)
	}
}

func TestModuloCompras(t *testing.T) {
	c := InterpretarModulo("cotação de 20 arroz com Distribuidora Norte e Mercado Sul", agoraTeste)
	if c == nil || c.Acao != "cotacao" || c.Quantidade != "20" || c.Termo != "arroz" || len(c.Fornecedores) != 2 || c.Fornecedores[1] != "Mercado Sul" {
		t.Fatalf("cotação: %+v", c)
	}
	c = InterpretarModulo("pedido de compra de 20 arroz do fornecedor Distribuidora Norte a 12,50", agoraTeste)
	if c == nil || c.Acao != "pedido" || c.Quantidade != "20" || c.Termo != "arroz" || c.Pessoa != "Distribuidora Norte" || c.Preco != "12.50" {
		t.Fatalf("pedido: %+v", c)
	}
}

func TestModuloAgenda(t *testing.T) {
	c := InterpretarModulo("marca reunião com João sexta 10h por 2 horas", agoraTeste)
	if c == nil || c.Acao != "compromisso" || c.Titulo != "Reunião com João" || c.Inicio != "2026-12-04T10:00:00-03:00" || c.Fim != "2026-12-04T12:00:00-03:00" {
		t.Fatalf("compromisso: %+v", c)
	}
	c = InterpretarModulo("me lembra de ligar para o Pedro amanhã às 3 da tarde", agoraTeste)
	if c == nil || c.Acao != "lembrete" || c.Titulo != "Ligar para o Pedro" || c.Inicio != "2026-12-01T15:00:00-03:00" {
		t.Fatalf("lembrete: %+v", c)
	}
	c = InterpretarModulo("nova tarefa enviar proposta dia 5", agoraTeste)
	if c == nil || c.Acao != "tarefa" || c.Titulo != "Enviar proposta" || c.Inicio != "2026-12-05" || !c.DiaTodo {
		t.Fatalf("tarefa: %+v", c)
	}
	if InterpretarModulo("agenda de hoje", agoraTeste) != nil {
		t.Fatal("agenda de hoje é consulta")
	}
	c = InterpretarModulo("compromisso dentista 15/12 às 9h30", agoraTeste)
	if c == nil || c.Titulo != "Dentista" || c.Inicio != "2026-12-15T09:30:00-03:00" {
		t.Fatalf("barra: %+v", c)
	}
}

func TestValorLegivelDoCartao(t *testing.T) {
	for _, c := range [][3]string{
		{"tipo", "saida", "Saída"}, {"campos.tipo", "pagar", "A pagar"}, {"campos.vencimento", "2026-12-10", "10/12/2026"},
		{"inicio", "2026-12-04T10:00:00-03:00", "04/12/2026 10:00"}, {"campos.valor", "350.50", "R$ 350,50"}, {"quantidade", "20", "20"},
	} {
		if g := valorLegivel(c[0], c[1]); g != c[2] {
			t.Errorf("%s %s: %q (queria %q)", c[0], c[1], g, c[2])
		}
	}
}

// MONEY-01: a duração falada («por 1,5 horas», «por 45 minutos») não passa por float64.
func TestModuloAgendaDuracaoFracionada(t *testing.T) {
	c := InterpretarModulo("marca reunião com João sexta 10h por 1,5 horas", agoraTeste)
	if c == nil || c.Fim != "2026-12-04T11:30:00-03:00" {
		t.Fatalf("1,5 horas: %+v", c)
	}
	c = InterpretarModulo("marca reunião com João sexta 10h por 45 minutos", agoraTeste)
	if c == nil || c.Fim != "2026-12-04T10:45:00-03:00" {
		t.Fatalf("45 minutos: %+v", c)
	}
}
