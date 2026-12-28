package api

import "testing"

// Tabela de contrato dos validadores despachados por Info (CON-02e): mesmas mensagens e mesmos campos aceitos ou recusados de cada banco.
func TestValidarCredenciaisPorBanco(t *testing.T) {
	const (
		msgBBConv  = "informe o convênio de cobrança do Banco do Brasil (7 dígitos)"
		msgBBCart  = "informe a carteira de cobrança do Banco do Brasil (até 3 dígitos, por exemplo 17)"
		msgBBVar   = "informe a variação da carteira do Banco do Brasil (até 3 dígitos, por exemplo 35)"
		msgBBKey   = "informe a chave de aplicação do desenvolvedor do Banco do Brasil (gw-dev-app-key)"
		msgSicCli  = "informe o número do cliente de cobrança do Sicoob (até 9 dígitos, do contrato de cobrança)"
		msgSicCoop = "informe a cooperativa do Sicoob (4 dígitos) no campo Agência da conta bancária"
		msgSicCC   = "informe a conta corrente do Sicoob, com o dígito, na conta bancária"
		msgSicMod  = "informe a modalidade da cobrança do Sicoob (1 ou 2 dígitos, por exemplo 1 para simples com registro)"
		msgBraCNPJ = "informe o CNPJ do beneficiário (14 dígitos, o titular do contrato de cobrança do Bradesco)"
		msgBraAg   = "informe a agência do Bradesco (até 4 dígitos, sem o dígito) na conta bancária"
		msgBraCC   = "informe a conta do Bradesco (até 7 dígitos; o dígito vem depois do hífen) na conta bancária"
		msgBraCart = "informe a carteira de cobrança do Bradesco (produto, por exemplo 9)"
		msgSrBen   = "informe o código do beneficiário do Sicredi (5 dígitos, dado pela cooperativa na contratação da cobrança)"
		msgSrCoop  = "informe a cooperativa do Sicredi (4 dígitos) no campo Agência da conta bancária"
		msgSrCC    = "informe a conta corrente do Sicredi, com o dígito, na conta bancária"
		msgSrPosto = "informe o posto do Sicredi (1 ou 2 dígitos, por exemplo 03) no campo carteira"
		msgItCart  = "informe a carteira de cobrança do Itaú (até 3 dígitos, por exemplo 109)"
	)
	casos := []struct {
		nome, banco string
		c           Credenciais
		erro        string // vazio = aceita; "*" = qualquer erro
	}{
		{"bb ok", BancoBB, Credenciais{Convenio: "1234567", Carteira: "17", Variacao: "35", AppKey: "x"}, ""},
		{"bb convenio", BancoBB, Credenciais{Convenio: "123", Carteira: "17", Variacao: "35", AppKey: "x"}, msgBBConv},
		{"bb carteira", BancoBB, Credenciais{Convenio: "1234567", Carteira: "", Variacao: "35", AppKey: "x"}, msgBBCart},
		{"bb variacao", BancoBB, Credenciais{Convenio: "1234567", Carteira: "17", Variacao: "3500", AppKey: "x"}, msgBBVar},
		{"bb chave", BancoBB, Credenciais{Convenio: "1234567", Carteira: "17", Variacao: "35"}, msgBBKey},

		{"sicoob ok", BancoSicoob, Credenciais{Convenio: "123456", Carteira: "1", Agencia: "3001", Conta: "123456-7"}, ""},
		{"sicoob cliente", BancoSicoob, Credenciais{Convenio: "", Carteira: "1", Agencia: "3001", Conta: "1234"}, msgSicCli},
		{"sicoob cooperativa", BancoSicoob, Credenciais{Convenio: "123456", Carteira: "1", Agencia: "30", Conta: "1234"}, msgSicCoop},
		{"sicoob conta", BancoSicoob, Credenciais{Convenio: "123456", Carteira: "1", Agencia: "3001", Conta: ""}, msgSicCC},
		{"sicoob modalidade", BancoSicoob, Credenciais{Convenio: "123456", Carteira: "00", Agencia: "3001", Conta: "1234"}, msgSicMod},

		{"bradesco ok", BancoBradesco, Credenciais{Convenio: "11222333000181", Carteira: "9", Agencia: "1234-5", Conta: "1234567-8"}, ""},
		{"bradesco cnpj", BancoBradesco, Credenciais{Convenio: "123", Carteira: "9", Agencia: "1234", Conta: "1234567"}, msgBraCNPJ},
		{"bradesco agencia", BancoBradesco, Credenciais{Convenio: "11222333000181", Carteira: "9", Agencia: "12345", Conta: "1234567"}, msgBraAg},
		{"bradesco conta", BancoBradesco, Credenciais{Convenio: "11222333000181", Carteira: "9", Agencia: "1234", Conta: "12345678"}, msgBraCC},
		{"bradesco carteira", BancoBradesco, Credenciais{Convenio: "11222333000181", Carteira: "0", Agencia: "1234", Conta: "1234567"}, msgBraCart},

		{"sicredi ok", BancoSicredi, Credenciais{Convenio: "12345", Carteira: "03", Agencia: "0165", Conta: "12345-6"}, ""},
		{"sicredi posto 1 digito", BancoSicredi, Credenciais{Convenio: "12345", Carteira: "3", Agencia: "0165", Conta: "123456"}, ""},
		{"sicredi beneficiario", BancoSicredi, Credenciais{Convenio: "1234", Carteira: "03", Agencia: "0165", Conta: "123456"}, msgSrBen},
		{"sicredi beneficiario zerado", BancoSicredi, Credenciais{Convenio: "00000", Carteira: "03", Agencia: "0165", Conta: "123456"}, msgSrBen},
		{"sicredi cooperativa", BancoSicredi, Credenciais{Convenio: "12345", Carteira: "03", Agencia: "165", Conta: "123456"}, msgSrCoop},
		{"sicredi conta", BancoSicredi, Credenciais{Convenio: "12345", Carteira: "03", Agencia: "0165", Conta: "12a456"}, msgSrCC},
		{"sicredi posto 00", BancoSicredi, Credenciais{Convenio: "12345", Carteira: "00", Agencia: "0165", Conta: "123456"}, msgSrPosto},
		{"sicredi posto vazio", BancoSicredi, Credenciais{Convenio: "12345", Carteira: "", Agencia: "0165", Conta: "123456"}, msgSrPosto},
		{"sicredi posto 3 digitos", BancoSicredi, Credenciais{Convenio: "12345", Carteira: "003", Agencia: "0165", Conta: "123456"}, msgSrPosto},

		{"itau ok", BancoItau, Credenciais{Agencia: "1234", Conta: "12345-6", Carteira: "109"}, ""},
		{"itau agencia", BancoItau, Credenciais{Agencia: "", Conta: "12345-6", Carteira: "109"}, "*"},
		{"itau carteira", BancoItau, Credenciais{Agencia: "1234", Conta: "12345-6", Carteira: ""}, msgItCart},

		{"inter nada a conferir", BancoInter, Credenciais{}, ""},
		{"c6 nada a conferir", BancoC6, Credenciais{}, ""},
		{"banco desconhecido", "999", Credenciais{}, ""},
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			err := ValidarCredenciais(tc.banco, tc.c)
			switch {
			case tc.erro == "" && err != nil:
				t.Fatalf("esperava aceitar, recusou: %v", err)
			case tc.erro == "*" && err == nil:
				t.Fatal("esperava recusar")
			case tc.erro != "" && tc.erro != "*" && (err == nil || err.Error() != tc.erro):
				t.Fatalf("mensagem = %v, esperava %q", err, tc.erro)
			}
		})
	}
}

// ValidarConta (usado ao editar a conta bancária) despacha pelo mesmo Info.
func TestValidarContaPorBanco(t *testing.T) {
	if err := ValidarConta(BancoSicredi, "0165", "123456", "00"); err == nil {
		t.Fatal("Sicredi: posto 00 deveria ser recusado")
	}
	if err := ValidarConta(BancoSicredi, "0165", "123456", "03"); err != nil {
		t.Fatal(err)
	}
	if err := ValidarConta(BancoSicoob, "3001", "1234", "1"); err != nil {
		t.Fatal(err)
	}
	if err := ValidarConta(BancoBradesco, "1234", "1234567", "9"); err != nil {
		t.Fatal(err)
	}
	if err := ValidarConta(BancoItau, "1234", "12345-6", "109"); err != nil {
		t.Fatal(err)
	}
	if err := ValidarConta(BancoItau, "1234", "12345-6", ""); err == nil {
		t.Fatal("Itaú: carteira vazia deveria ser recusada")
	}
	if err := ValidarConta(BancoBB, "", "", ""); err != nil { // BB não exige conta
		t.Fatal(err)
	}
}

// Um banco novo se registra só com o seu Info: ValidarCredenciais e ValidarConta o encontram sem mexer em mais nada.
func TestBancoFalsoRegistraValidador(t *testing.T) {
	const cod = "999-teste"
	defer delete(infos, cod)
	RegistrarInfo(Info{Codigo: cod, Nome: "Banco Falso", ExigeConta: true, GravaConvenio: true,
		Validar:        func(c Credenciais) error { return erroTeste("convenio " + c.Convenio) },
		ValidarDaConta: func(_, _, _ string) error { return erroTeste("conta") }})
	if err := ValidarCredenciais(cod, Credenciais{Convenio: "7"}); err == nil || err.Error() != "convenio 7" {
		t.Fatalf("Validar do banco falso não foi chamado: %v", err)
	}
	if err := ValidarConta(cod, "", "", ""); err == nil || err.Error() != "conta" {
		t.Fatalf("ValidarDaConta do banco falso não foi chamado: %v", err)
	}
}

// SoCobrancaInicial substitui a fórmula antiga (Convenio || Cliente || SemPix): nenhum banco pode ter mudado de lado.
func TestSoCobrancaInicialIgualFormulaAntiga(t *testing.T) {
	antiga := map[string]bool{BancoBB: true, BancoSicoob: true, BancoBradesco: true, BancoSicredi: true} // BB (convênio), Sicoob (cliente), SemPix (Bradesco, Sicredi)
	for _, cod := range Codigos() {
		i, ok := InfoDe(cod)
		if !ok {
			t.Fatalf("banco %s sem Info", cod)
		}
		if i.SoCobrancaInicial != antiga[cod] {
			t.Errorf("banco %s: SoCobrancaInicial = %v, esperado %v", cod, i.SoCobrancaInicial, antiga[cod])
		}
		if i.SemPix && !i.SoCobrancaInicial {
			t.Errorf("banco %s: SemPix exige SoCobrancaInicial", cod)
		}
	}
}

type erroTeste string

func (e erroTeste) Error() string { return string(e) }

func TestCodigoNumerico(t *testing.T) {
	for _, c := range []struct {
		s    string
		max  int
		quer bool
	}{
		{"", 2, false}, {"0", 2, false}, {"00", 2, false}, {"000", 3, false}, {"1", 2, true}, {"01", 2, true}, {"10", 2, true},
		{"123", 2, false}, {"123", 3, true}, {"12-3", 9, false}, {"١٢", 9, false}, {"12a", 9, false}, {" 1", 2, false},
		{"1\n", 2, false}, {"123456789", 9, true}, {"1234567890", 9, false},
	} {
		if got := codigoNumerico(c.s, c.max); got != c.quer {
			t.Errorf("codigoNumerico(%q, %d) = %v, queria %v", c.s, c.max, got, c.quer)
		}
	}
}
