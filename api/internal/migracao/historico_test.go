package migracao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/apperr"
)

// TEST-121: o histórico do GestãoClick vira linhas do histórico daqui (por tipo); o erro do cliente vira frase; os parâmetros do
// arquivo são conferidos antes de ler a planilha. Tudo sem banco.

type resumoHist struct {
	Externo, Numero, Data, Pessoa, Situacao, Chave, Descricao, Valor string
	Refs                                                             [][2]string
}

func resumir(h historicoGC, refs [][2]string) resumoHist {
	return resumoHist{h.externo, h.numero, h.data, h.pessoa, h.situacao, h.chave, h.descricao, h.valor.String(), refs}
}

const chave44Teste = "35260312345678000190550010000000011000000019"

func TestHistoricoDe(t *testing.T) {
	casos := []struct {
		nome, tipo, raw string
		quer            resumoHist
	}{
		{"venda completa", "venda",
			`{"id":"10","codigo":"1001","cliente_id":"7","nome_cliente":"Ana Teste","nome_vendedor":"Bia","data":"2026-03-05 10:20:00","nome_situacao":"Confirmado","valor_total":"150.50"}`,
			resumoHist{"10", "1001", "2026-03-05", "Ana Teste", "Confirmado", "", "Vendedor: Bia", "150.5", [][2]string{{"clientes", "7"}}}},
		{"orçamento usa o mesmo formato, sem vendedor", "orcamento",
			`{"id":"11","codigo":"2","cliente_id":"8","nome_cliente":"Cia Teste","data":"05/03/2026","nome_situacao":"Em aberto","valor_total":"1.234,56"}`,
			resumoHist{"11", "2", "2026-03-05", "Cia Teste", "Em aberto", "", "", "1234.56", [][2]string{{"clientes", "8"}}}},
		{"venda com data zerada, valor numérico e sem cliente", "venda",
			`{"id":12,"codigo":3,"data":"0000-00-00","valor_total":99.9}`,
			resumoHist{"12", "3", "", "", "", "", "", "99.9", [][2]string{{"clientes", ""}}}},
		{"venda com valor ilegível vale zero", "venda",
			`{"id":"13","valor_total":"abc"}`,
			resumoHist{"13", "", "", "", "", "", "", "0", [][2]string{{"clientes", ""}}}},
		{"compra com NF-e", "compra",
			`{"id":"20","codigo":"55","fornecedor_id":"9","nome_fornecedor":"Forn Teste","data_emissao":"2026-02-01","nome_situacao":"Recebida","numero_nfe":"123","valor_total":"10"}`,
			resumoHist{"20", "55", "2026-02-01", "Forn Teste", "Recebida", "", "NF-e 123", "10", [][2]string{{"fornecedores", "9"}}}},
		{"compra sem NF-e", "compra",
			`{"id":"21","codigo":"56","fornecedor_id":"9","data_emissao":"2026-02-01"}`,
			resumoHist{"21", "56", "2026-02-01", "", "", "", "", "0", [][2]string{{"fornecedores", "9"}}}},
		{"NF-e com série e chave de 44 dígitos", "nfe",
			`{"id":"30","numero_nf":"55","serie":"1","chave":"` + chave44Teste + `","data_emissao":"2026-03-01","natureza_operacao":"Venda","destinatario_id":"7","destinatario_nome":"Ana Teste","valor_total_nf":"200","situacao_nf":"Autorizada"}`,
			resumoHist{"30", "55 série 1", "2026-03-01", "Ana Teste", "Autorizada", chave44Teste, "Venda", "200", [][2]string{{"clientes", "7"}}}},
		{"NFC-e com chave curta e sem série", "nfce",
			`{"id":"31","numero_nf":"8","chave":"123"}`,
			resumoHist{"31", "8", "", "", "", "", "", "0", [][2]string{{"clientes", ""}}}},
		{"NFC-e com chave pontuada vira os 44 dígitos", "nfce",
			`{"id":"32","numero_nf":"9","chave":"3526 0312 3456 7800 0190 5500 1000 0000 0110 0000 0019"}`,
			resumoHist{"32", "9", "", "", "", chave44Teste, "", "0", [][2]string{{"clientes", ""}}}},
		{"NFS-e com número e RPS", "nfse",
			`{"id":"40","numero":"9","rps":"5","codigo":"77","data_emissao":"2026-04-01","destinatario_id_cliente":"7","destinatario_nome_cliente":"Ana Teste","valor_total":"80","situacao":"Emitida"}`,
			resumoHist{"40", "9 RPS 5", "2026-04-01", "Ana Teste", "Emitida", "", "", "80", [][2]string{{"clientes", "7"}}}},
		{"NFS-e sem RPS usa o código", "nfse",
			`{"id":"41","numero":"9","codigo":"77"}`,
			resumoHist{"41", "9 RPS 77", "", "", "", "", "", "0", [][2]string{{"clientes", ""}}}},
		{"NFS-e só com RPS", "nfse",
			`{"id":"42","rps":"5"}`,
			resumoHist{"42", "RPS 5", "", "", "", "", "", "0", [][2]string{{"clientes", ""}}}},
		{"NFS-e sem número, RPS nem código", "nfse",
			`{"id":"43"}`,
			resumoHist{"43", "", "", "", "", "", "", "0", [][2]string{{"clientes", ""}}}},
		{"nota de entrada com XML", "nfe_entrada",
			`{"id":"50","tipo":"nfe","numero_nfse":"321","chave":"` + chave44Teste + `","data_emissao":"2026-01-10","fornecedor":"Forn Teste","valor_total":"45.5","nome_situacao":"Recebida","xml_disponivel":"1"}`,
			resumoHist{"50", "321", "2026-01-10", "Forn Teste", "Recebida", chave44Teste, "NFE (XML disponível no GestãoClick)", "45.5", nil}},
		{"nota de entrada sem XML", "nfe_entrada",
			`{"id":"51","tipo":"nfe","xml_disponivel":"0"}`,
			resumoHist{"51", "", "", "", "", "", "NFE", "0", nil}},
		{"nota de entrada sem tipo, com XML", "nfe_entrada",
			`{"id":"52","xml_disponivel":"sim"}`,
			resumoHist{"52", "", "", "", "", "", "(XML disponível no GestãoClick)", "0", nil}},
		{"recebimento: liquidação, plano de contas e cliente", "recebimento",
			`{"id":"60","codigo":"R1","descricao":"Parcela 1/3","valor":"10","valor_total":"30","cliente_id":"7","nome_cliente":"Ana Teste","data_liquidacao":"2026-05-02","data_vencimento":"2026-05-01","nome_plano_conta":"Vendas"}`,
			resumoHist{"60", "R1", "2026-05-02", "Ana Teste", "Quitado", "", "Parcela 1/3 · Vendas", "30", [][2]string{{"clientes", "7"}, {"fornecedores", ""}, {"transportadoras", ""}}}},
		{"pagamento: vencimento quando não há liquidação, valor quando não há total, fornecedor como pessoa", "pagamento",
			`{"id":"61","valor":"12.5","valor_total":"0","fornecedor_id":"9","nome_fornecedor":"Forn Teste","nome_funcionario":"Zé","data_vencimento":"2026-05-01"}`,
			resumoHist{"61", "", "2026-05-01", "Forn Teste", "Quitado", "", "", "12.5", [][2]string{{"clientes", ""}, {"fornecedores", "9"}, {"transportadoras", ""}}}},
		{"pagamento: sem cliente nem fornecedor, vale a transportadora e depois o funcionário", "pagamento",
			`{"id":"62","transportadora_id":"3","nome_transportadora":"Transp Teste","nome_funcionario":"Zé"}`,
			resumoHist{"62", "", "", "Transp Teste", "Quitado", "", "", "0", [][2]string{{"clientes", ""}, {"fornecedores", ""}, {"transportadoras", "3"}}}},
		{"pagamento: só funcionário, plano sem descrição", "pagamento",
			`{"id":"63","nome_funcionario":"Zé","nome_plano_conta":"Salários"}`,
			resumoHist{"63", "", "", "Zé", "Quitado", "", "· Salários", "0", [][2]string{{"clientes", ""}, {"fornecedores", ""}, {"transportadoras", ""}}}},
	}
	for _, c := range casos {
		h, refs, err := historicoDe(c.tipo, json.RawMessage(c.raw))
		if err != nil {
			t.Errorf("%s: erro inesperado %v", c.nome, err)
			continue
		}
		if got := resumir(h, refs); !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s:\n got  %+v\n quer %+v", c.nome, got, c.quer)
		}
	}
}

func TestHistoricoDeErros(t *testing.T) {
	// registro que não é um objeto: «Registro em formato inesperado.» para cada tipo conhecido
	for _, tipo := range []string{"venda", "orcamento", "compra", "nfe", "nfce", "nfse", "nfe_entrada", "recebimento", "pagamento"} {
		_, _, err := historicoDe(tipo, json.RawMessage(`[1,2]`))
		ae, ok := apperr.As(err)
		if !ok || ae.Msg != "Registro em formato inesperado." {
			t.Errorf("%s com lista: err = %v, quer «Registro em formato inesperado.»", tipo, err)
		}
		if _, _, err := historicoDe(tipo, json.RawMessage(`não é json`)); err == nil {
			t.Errorf("%s com JSON quebrado: esperava erro", tipo)
		}
	}
	for _, tipo := range []string{"", "VENDA", "contrato", "atendimento"} {
		_, refs, err := historicoDe(tipo, json.RawMessage(`{}`))
		if err == nil || err.Error() != "tipo de histórico desconhecido" || refs != nil {
			t.Errorf("tipo %q: err = %v refs = %v, quer «tipo de histórico desconhecido»", tipo, err, refs)
		}
	}
	// objeto vazio e null não são erro: o resumo sai vazio
	for _, raw := range []string{`{}`, `null`} {
		h, _, err := historicoDe("venda", json.RawMessage(raw))
		if err != nil || h.externo != "" || !h.valor.IsZero() {
			t.Errorf("venda %s: h = %+v err = %v", raw, h, err)
		}
	}
}

func TestChave44(t *testing.T) {
	casos := map[string]string{
		chave44Teste:         chave44Teste,
		"NFe" + chave44Teste: chave44Teste,
		chave44Teste + "9":   "",
		chave44Teste[:43]:    "",
		"":                   "",
		"abc":                "",
	}
	for in, quer := range casos {
		if got := chave44(in); got != quer {
			t.Errorf("chave44(%q) = %q, quer %q", in, got, quer)
		}
	}
}

func TestMensagemGC(t *testing.T) {
	casos := []struct {
		nome   string
		err    error
		trecho string
	}{
		{"credenciais", gc.ErrCredenciais, "recusou os tokens"},
		{"plano", gc.ErrPlano, "plano do GestãoClick não permite"},
		{"permissão", gc.ErrPermissao, "não tem permissão para ler este recurso"},
		{"limite", gc.ErrLimite, "limitou as requisições"},
		{"indisponível", gc.ErrIndisponivel, "não respondeu"},
		{"embrulhado", fmt.Errorf("recurso lojas: %w", gc.ErrLimite), "limitou as requisições"},
		{"cancelado", context.Canceled, "A conexão com o GestãoClick foi interrompida."},
		{"prazo", context.DeadlineExceeded, "A conexão com o GestãoClick foi interrompida."},
		{"cancelado embrulhado", fmt.Errorf("lojas: %w", context.Canceled), "A conexão com o GestãoClick foi interrompida."},
		{"erro de aplicação mostra a própria mensagem", apperr.Conflict("Não foi possível abrir os tokens armazenados. Cole-os de novo."), "Não foi possível abrir os tokens armazenados."},
		{"sem tipo", errors.New("dial tcp 10.0.0.1: segredo-do-token"), "Não foi possível comunicar com o GestãoClick."},
		// o «não encontrado» não tem frase própria: cai no texto genérico
		{"não encontrado", gc.ErrNaoEncontrado, "Não foi possível comunicar com o GestãoClick."},
	}
	for _, c := range casos {
		got := mensagemGC(c.err)
		if !strings.Contains(got, c.trecho) {
			t.Errorf("%s: mensagemGC = %q, quer conter %q", c.nome, got, c.trecho)
		}
		if strings.Contains(got, "segredo-do-token") || strings.Contains(got, "10.0.0.1") {
			t.Errorf("%s: a mensagem vazou o erro técnico: %q", c.nome, got)
		}
	}
	if got := mensagemGC(errors.New("x")); got != "Não foi possível comunicar com o GestãoClick." {
		t.Errorf("erro sem tipo: %q", got)
	}
}

func TestValidarParametros(t *testing.T) {
	casos := []struct {
		nome  string
		tipo  Tipo
		p     ParametrosMigracao
		campo string // campo com erro; vazio = válido
	}{
		{"pessoas: cliente", Pessoas, ParametrosMigracao{Papel: "cliente"}, ""},
		{"pessoas: fornecedor", Pessoas, ParametrosMigracao{Papel: "fornecedor"}, ""},
		{"pessoas: transportadora", Pessoas, ParametrosMigracao{Papel: "transportadora"}, ""},
		{"pessoas: sem papel", Pessoas, ParametrosMigracao{}, "papel"},
		{"pessoas: papel desconhecido", Pessoas, ParametrosMigracao{Papel: "vendedor"}, "papel"},
		{"pessoas: caixa errada", Pessoas, ParametrosMigracao{Papel: "Cliente"}, "papel"},
		{"pessoas: o tipo de item não vale", Pessoas, ParametrosMigracao{TipoItem: "produto"}, "papel"},
		{"itens: produto", Itens, ParametrosMigracao{TipoItem: "produto"}, ""},
		{"itens: serviço", Itens, ParametrosMigracao{TipoItem: "servico"}, ""},
		{"itens: sem tipo", Itens, ParametrosMigracao{}, "tipo_item"},
		{"itens: tipo desconhecido", Itens, ParametrosMigracao{TipoItem: "kit"}, "tipo_item"},
		{"contas: receber", Contas, ParametrosMigracao{TipoConta: "receber"}, ""},
		{"contas: pagar", Contas, ParametrosMigracao{TipoConta: "pagar"}, ""},
		{"contas: sem tipo", Contas, ParametrosMigracao{}, "tipo_conta"},
		{"contas: tipo desconhecido", Contas, ParametrosMigracao{TipoConta: "Receber"}, "tipo_conta"},
		{"saldos não pedem parâmetro", Saldos, ParametrosMigracao{}, ""},
	}
	for _, c := range casos {
		err := validarParametros(c.tipo, c.p)
		if c.campo == "" {
			if err != nil {
				t.Errorf("%s: erro inesperado %v", c.nome, err)
			}
			continue
		}
		ae, ok := apperr.As(err)
		if !ok || len(ae.Fields) != 1 || ae.Fields[c.campo] == "" {
			t.Errorf("%s: err = %v, quer erro só no campo %q", c.nome, err, c.campo)
		}
	}
}
