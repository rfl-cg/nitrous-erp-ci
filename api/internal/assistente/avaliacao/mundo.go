// Package avaliacao é a bateria de avaliação do Assistente (IA-V2-10): perguntas com respostas conhecidas sobre uma empresa sintética
// (@nitrous.test), um corredor que roda cada pergunta pelo MESMO laço da conversa (prompt, ferramentas de leitura, conferência dos números)
// e dá nota à escolha da ferramenta e à resposta. Na CI roda com um provedor de roteiro (determinístico, sem rede) e confere o corredor e os dados;
// sob comando (scripts/avaliar-assistente.sh) roda com o provedor configurado e imprime o custo. Nunca chama um provedor real na CI.
//
// As ferramentas do mundo sintético têm o nome e a finalidade das de leitura do MCP; o Assistente de verdade as recebe do banco da empresa.
package avaliacao

import (
	"context"
	"encoding/json"
	"github.com/shopspring/decimal"
	"strings"

	"nitrous/api/internal/ai"
)

// Hoje é a data do mundo sintético; as perguntas e as respostas não dependem do relógio.
const Hoje = "2026-12-20"

type cliente struct{ ID, Nome, Cidade, Email string }
type produto struct {
	Codigo, Nome, Preco string
	Saldo, Minimo       int
}
type conta struct{ ID, Pessoa, Vencimento, Valor, Situacao string }
type venda struct {
	Numero               int
	Cliente, Data, Total string
}
type orcamento struct {
	Numero          int
	Cliente, Total  string
	DiasSemResposta int
}

var clientes = []cliente{
	{"c1", "Mercado Boa Compra Ltda", "Salvador", "compras@boacompra.nitrous.test"},
	{"c2", "Padaria Pão Quente ME", "Feira de Santana", "contato@paoquente.nitrous.test"},
	{"c3", "Construtora Alicerce", "Salvador", "obras@alicerce.nitrous.test"},
	{"c4", "Farmácia Vida Plena", "Lauro de Freitas", "gerencia@vidaplena.nitrous.test"},
	{"c5", "Papelaria Folha Branca", "Salvador", "loja@folhabranca.nitrous.test"},
	{"c6", "Oficina Roda Livre", "Camaçari", "oficina@rodalivre.nitrous.test"},
}

var produtos = []produto{
	{"P001", "Parafuso Sextavado 8mm", "0.45", 1200, 200},
	{"P002", "Tinta Acrílica 18L Branca", "289.90", 14, 5},
	{"P003", "Cimento CP-II 50kg", "38.50", 0, 30},
	{"P004", "Martelo Unha 27mm", "52.00", 7, 10},
	{"P005", "Furadeira de Impacto 650W", "349.00", 5, 2},
	{"P006", "Luva de Raspa", "14.90", 230, 50},
	{"P007", "Fita Veda Rosca 18mm", "6.50", 3, 20},
	{"P008", "Lâmpada LED 9W", "9.90", 480, 100},
}

var receber = []conta{
	{"r1", "Mercado Boa Compra Ltda", "2026-11-10", "1250.00", "vencida"},
	{"r2", "Padaria Pão Quente ME", "2026-11-25", "480.00", "vencida"},
	{"r3", "Construtora Alicerce", "2026-12-01", "8900.50", "vencida"},
	{"r4", "Farmácia Vida Plena", "2026-12-05", "735.25", "vencida"},
	{"r5", "Mercado Boa Compra Ltda", "2026-12-20", "300.00", "vence_hoje"},
	{"r6", "Papelaria Folha Branca", "2026-12-28", "215.90", "a_vencer"},
	{"r7", "Construtora Alicerce", "2027-01-10", "4200.00", "a_vencer"},
	{"r8", "Oficina Roda Livre", "2026-12-15", "1100.00", "recebida"},
}

var pagar = []conta{
	{"p1", "Distribuidora Norte", "2026-12-22", "6320.00", "a_vencer"},
	{"p2", "Companhia de Energia", "2026-12-10", "842.17", "vencida"},
	{"p3", "Imobiliária Central", "2026-12-30", "4500.00", "a_vencer"},
}

var vendas = []venda{
	{1001, "Mercado Boa Compra Ltda", "2026-12-02", "2350.00"},
	{1002, "Padaria Pão Quente ME", "2026-12-05", "640.80"},
	{1003, "Construtora Alicerce", "2026-12-09", "9870.00"},
	{1004, "Farmácia Vida Plena", "2026-12-12", "1425.90"},
	{1005, "Papelaria Folha Branca", "2026-12-16", "389.70"},
	{1006, "Oficina Roda Livre", "2026-12-18", "1100.00"},
}

var orcamentos = []orcamento{
	{2001, "Construtora Alicerce", "12480.00", 6},
	{2002, "Farmácia Vida Plena", "1890.00", 4},
	{2003, "Papelaria Folha Branca", "560.40", 9},
}

type saidaFerramenta = map[string]any

func tool(nome, descricao, schema string, run func(a map[string]any) any) ai.ToolDef {
	return ai.ToolDef{
		Tool:     ai.Tool{Name: nome, Description: descricao, Schema: json.RawMessage(schema)},
		ReadOnly: true,
		Run: func(_ context.Context, args json.RawMessage) (any, error) {
			a := map[string]any{}
			if len(args) > 0 {
				if err := json.Unmarshal(args, &a); err != nil {
					return nil, err
				}
			}
			return run(a), nil
		},
	}
}

func texto(a map[string]any, k string) string {
	s, _ := a[k].(string)
	return strings.ToLower(strings.TrimSpace(s))
}

func correspondeBusca(alvo, busca string) bool {
	return busca == "" || strings.Contains(strings.ToLower(alvo), busca)
}

// soma de valores decimais com duas casas, em centavos (sem float).
func centavos(v string) int64 {
	return decimal.RequireFromString(v).Shift(2).IntPart()
}

func moeda(c int64) string {
	return decimal.New(c, -2).StringFixed(2)
}

// contasDe é o filtro por pessoa, que vale para as linhas e para os cartões (como no produto: só a situação fica de fora deles).
func contasDe(l []conta, pessoa string) (out []conta) {
	for _, c := range l {
		if correspondeBusca(c.Pessoa, pessoa) {
			out = append(out, c)
		}
	}
	return
}

func linhasContas(l []conta, situacao, pessoa string) (itens []saidaFerramenta) {
	for _, c := range contasDe(l, pessoa) {
		if situacao == "" || situacao == "todas" || c.Situacao == situacao {
			itens = append(itens, saidaFerramenta{"id": c.ID, "pessoa": c.Pessoa, "vencimento": c.Vencimento, "valor": c.Valor, "situacao": c.Situacao})
		}
	}
	return
}

func resumoContas(l []conta) saidaFerramenta {
	var venc, hoje, avenc, rec int64
	var nv, nh, na, nr int
	for _, c := range l {
		v := centavos(c.Valor)
		switch c.Situacao {
		case "vencida":
			venc, nv = venc+v, nv+1
		case "vence_hoje":
			hoje, nh = hoje+v, nh+1
		case "a_vencer":
			avenc, na = avenc+v, na+1
		case "recebida":
			rec, nr = rec+v, nr+1
		}
	}
	return saidaFerramenta{"vencidas_total": moeda(venc), "vencidas_quantidade": nv, "vencem_hoje_total": moeda(hoje), "vencem_hoje_quantidade": nh,
		"a_vencer_total": moeda(avenc), "a_vencer_quantidade": na, "quitado_total": moeda(rec), "quitado_quantidade": nr, "em_aberto_total": moeda(venc + hoje + avenc)}
}

// Ferramentas devolve as ferramentas de leitura do mundo sintético.
func Ferramentas() []ai.ToolDef {
	return []ai.ToolDef{
		tool("buscar_clientes", "Busca clientes por nome, documento, telefone, e-mail ou cidade.",
			`{"type":"object","properties":{"busca":{"type":"string","description":"nome, e-mail ou cidade"}}}`,
			func(a map[string]any) any {
				b := texto(a, "busca")
				itens := []saidaFerramenta{}
				for _, c := range clientes {
					if correspondeBusca(c.Nome+" "+c.Cidade+" "+c.Email, b) {
						itens = append(itens, saidaFerramenta{"id": c.ID, "nome": c.Nome, "cidade": c.Cidade, "email": c.Email})
					}
				}
				return saidaFerramenta{"itens": itens, "total": len(itens)}
			}),
		tool("buscar_produtos", "Busca produtos por nome ou código, com preço e estoque (saldo e mínimo).",
			`{"type":"object","properties":{"busca":{"type":"string","description":"nome ou código"},"abaixo_do_minimo":{"type":"boolean","description":"só os com saldo abaixo do mínimo"},"sem_estoque":{"type":"boolean","description":"só os zerados"}}}`,
			func(a map[string]any) any {
				b := texto(a, "busca")
				abaixo, _ := a["abaixo_do_minimo"].(bool)
				zerado, _ := a["sem_estoque"].(bool)
				itens := []saidaFerramenta{}
				for _, p := range produtos {
					if !correspondeBusca(p.Nome+" "+p.Codigo, b) || (abaixo && p.Saldo >= p.Minimo) || (zerado && p.Saldo != 0) {
						continue
					}
					itens = append(itens, saidaFerramenta{"codigo": p.Codigo, "nome": p.Nome, "preco": p.Preco, "saldo": p.Saldo, "minimo": p.Minimo})
				}
				return saidaFerramenta{"itens": itens, "total": len(itens)}
			}),
		tool("listar_contas_a_receber", "Lista as contas a receber (vencimento, cliente, situação e valor) com os cartões de resumo: vencidas, vencem hoje, a vencer e recebidas.",
			`{"type":"object","properties":{"situacao":{"type":"string","enum":["todas","vencida","vence_hoje","a_vencer","recebida"]},"cliente":{"type":"string"}}}`,
			func(a map[string]any) any {
				return saidaFerramenta{"data_base": Hoje, "itens": linhasContas(receber, texto(a, "situacao"), texto(a, "cliente")), "resumo": resumoContas(contasDe(receber, texto(a, "cliente")))}
			}),
		tool("listar_contas_a_pagar", "Lista as contas a pagar (vencimento, fornecedor, situação e valor) com os cartões de resumo.",
			`{"type":"object","properties":{"situacao":{"type":"string","enum":["todas","vencida","vence_hoje","a_vencer","recebida"]},"fornecedor":{"type":"string"}}}`,
			func(a map[string]any) any {
				return saidaFerramenta{"data_base": Hoje, "itens": linhasContas(pagar, texto(a, "situacao"), texto(a, "fornecedor")), "resumo": resumoContas(contasDe(pagar, texto(a, "fornecedor")))}
			}),
		tool("resumo_financeiro", "Resumo do mês: o que há a receber e a pagar (total, em aberto, vencido), o resultado previsto e o saldo de cada conta bancária.",
			`{"type":"object","properties":{}}`,
			func(map[string]any) any {
				var r, p int64
				for _, c := range receber {
					r += centavos(c.Valor)
				}
				for _, c := range pagar {
					p += centavos(c.Valor)
				}
				return saidaFerramenta{"periodo": "dezembro de 2026", "a_receber": saidaFerramenta{"total": moeda(r), "resumo": resumoContas(receber)}, "a_pagar": saidaFerramenta{"total": moeda(p), "resumo": resumoContas(pagar)},
					"resultado_previsto": moeda(r - p), "contas_bancarias": []saidaFerramenta{{"nome": "Banco Principal", "saldo": "23450.80"}, {"nome": "Caixa da Loja", "saldo": "1200.00"}}}
			}),
		tool("listar_vendas", "Lista as vendas do mês (número, cliente, data e total) com o resumo: quantidade, total vendido, ticket médio e maior venda.",
			`{"type":"object","properties":{"cliente":{"type":"string"}}}`,
			func(a map[string]any) any {
				c := texto(a, "cliente")
				itens := []saidaFerramenta{}
				var total, maior int64
				maiorNum := 0
				for _, v := range vendas {
					if !correspondeBusca(v.Cliente, c) {
						continue
					}
					itens = append(itens, saidaFerramenta{"numero": v.Numero, "cliente": v.Cliente, "data": v.Data, "total": v.Total})
					t := centavos(v.Total)
					total += t
					if t > maior {
						maior, maiorNum = t, v.Numero
					}
				}
				ticket := int64(0)
				if len(itens) > 0 {
					ticket = (total + int64(len(itens))/2) / int64(len(itens))
				}
				return saidaFerramenta{"periodo": "dezembro de 2026", "itens": itens, "resumo": saidaFerramenta{"quantidade": len(itens), "total_vendido": moeda(total), "ticket_medio": moeda(ticket), "maior_venda": moeda(maior), "maior_venda_numero": maiorNum}}
			}),
		tool("listar_orcamentos_para_retomar", "Orçamentos abertos sem resposta há dias ou perto da validade. Somente leitura.",
			`{"type":"object","properties":{}}`,
			func(map[string]any) any {
				itens := []saidaFerramenta{}
				var total int64
				for _, o := range orcamentos {
					itens = append(itens, saidaFerramenta{"numero": o.Numero, "cliente": o.Cliente, "total": o.Total, "dias_sem_resposta": o.DiasSemResposta})
					total += centavos(o.Total)
				}
				return saidaFerramenta{"itens": itens, "resumo": saidaFerramenta{"quantidade": len(itens), "total": moeda(total)}}
			}),
	}
}
