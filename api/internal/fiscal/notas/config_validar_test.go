package notas

// TEST-123: o que barra a emissão quando a configuração fiscal da loja está incompleta ou errada. Sem banco; os CSC são
// sintéticos (nunca o de uma empresa real).

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
)

const (
	cscSintetico     = "CSC-SINTETICO-0001" // 18 caracteres
	cscSinteticoNovo = "CSC-SINTETICO-0002"
)

// erroApp abre o erro do padrão apperr; qualquer outro reprova o teste.
func erroApp(t *testing.T, err error) *apperr.Error {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) {
		t.Fatalf("esperava erro apperr, veio %v", err)
	}
	return e
}

func camposDoErro(t *testing.T, err error) map[string]string {
	t.Helper()
	if err == nil {
		return nil
	}
	return erroApp(t, err).Fields
}

func configCompleta() FiscalConfig {
	var c FiscalConfig
	c.CNPJ, c.RazaoSocial, c.IE = "22333444000181", "Loja de Teste LTDA", "12345678"
	c.Logradouro, c.Numero, c.Bairro, c.Cidade, c.CEP = "Rua de Teste", "10", "Centro", "Salvador", "40000000"
	c.UF, c.CodigoMunicipio = "BA", "2927408"
	return c
}

func TestPendenciasConfig(t *testing.T) {
	const endereco = "Endereço completo da loja"
	for _, tc := range []struct {
		nome  string
		muda  func(c *FiscalConfig)
		falta []string
	}{
		{"completa", func(*FiscalConfig) {}, []string{}},
		{"ISENTO vale como inscrição", func(c *FiscalConfig) { c.IE = "ISENTO" }, []string{}},
		{"CEP com máscara conta só os números", func(c *FiscalConfig) { c.CEP = "40.000-000" }, []string{}},
		{"complemento não é obrigatório", func(c *FiscalConfig) { c.Complemento = "" }, []string{}},
		{"CNPJ inválido", func(c *FiscalConfig) { c.CNPJ = "22333444000180" }, []string{"CNPJ da loja"}},
		{"razão social só com espaços", func(c *FiscalConfig) { c.RazaoSocial = "   " }, []string{"Razão social"}},
		{"sem inscrição estadual", func(c *FiscalConfig) { c.IE = "" }, []string{"Inscrição estadual (ou ISENTO)"}},
		{"exclusivo IBS/CBS dispensa a inscrição", func(c *FiscalConfig) { c.IE, c.PerfilEmissor = "", PerfilExclusivoIBSCBS }, []string{}},
		{"perfil normal não dispensa", func(c *FiscalConfig) { c.IE, c.PerfilEmissor = "", "normal" }, []string{"Inscrição estadual (ou ISENTO)"}},
		{"sem logradouro", func(c *FiscalConfig) { c.Logradouro = "" }, []string{endereco}},
		{"sem número", func(c *FiscalConfig) { c.Numero = "" }, []string{endereco}},
		{"sem bairro", func(c *FiscalConfig) { c.Bairro = "" }, []string{endereco}},
		{"sem cidade", func(c *FiscalConfig) { c.Cidade = "" }, []string{endereco}},
		{"CEP com 7 números", func(c *FiscalConfig) { c.CEP = "4000000" }, []string{endereco}},
		{"sem UF", func(c *FiscalConfig) { c.UF = "" }, []string{"UF da loja"}},
		{"código IBGE com 6 números", func(c *FiscalConfig) { c.CodigoMunicipio = "292740" }, []string{"Código IBGE do município"}},
		{"sem código IBGE", func(c *FiscalConfig) { c.CodigoMunicipio = "" }, []string{"Código IBGE do município"}},
		{"tudo vazio, na ordem", func(c *FiscalConfig) { *c = FiscalConfig{} }, []string{
			"CNPJ da loja", "Razão social", "Inscrição estadual (ou ISENTO)", endereco, "UF da loja", "Código IBGE do município"}},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			c := configCompleta()
			tc.muda(&c)
			got := pendenciasConfig(c)
			if got == nil || !slices.Equal(got, tc.falta) {
				t.Fatalf("pendências = %q, esperado %q", got, tc.falta)
			}
		})
	}
}

func TestNormalizarLocalFiscalDaConfig(t *testing.T) {
	const (
		errCNAE = "O CNAE tem 7 números."
		errCEP  = "O CEP tem 8 números."
		errUF   = "Estado inválido."
		errIBGE = "O código IBGE do município tem 7 números."
	)
	type local struct{ im, cnae, cep, uf, ibge string }
	for _, tc := range []struct {
		nome          string
		entra, espera local
		erros         map[string]string
	}{
		{"vazio não é erro", local{}, local{}, nil},
		{"só espaços continua vazio", local{"", "  ", " ", "", "  "}, local{}, nil},
		// Informado sem nenhum número é erro do campo, e não um vazio gravado em silêncio (ROB-128).
		{"texto sem número", local{"", "comércio", "não sei", "", "salvador"}, local{},
			map[string]string{"cnae": errCNAE, "cep": errCEP, "codigo_municipio": errIBGE}},
		{"só a máscara", local{"", "-/", ".", "", "-"}, local{},
			map[string]string{"cnae": errCNAE, "cep": errCEP, "codigo_municipio": errIBGE}},
		{"máscaras, espaços e UF minúscula", local{"  123-4 ", "4751-2/01", "40.000-000", " ba ", "2927-408"},
			local{"123-4", "4751201", "40000000", "BA", "2927408"}, nil},
		{"um a menos em cada", local{"", "475120", "4000000", "BA", "292740"}, local{"", "475120", "4000000", "BA", "292740"},
			map[string]string{"cnae": errCNAE, "cep": errCEP, "codigo_municipio": errIBGE}},
		{"um a mais em cada", local{"", "47512010", "400000000", "BA", "29274080"}, local{"", "47512010", "400000000", "BA", "29274080"},
			map[string]string{"cnae": errCNAE, "cep": errCEP, "codigo_municipio": errIBGE}},
		{"UF inexistente", local{uf: "xx"}, local{uf: "XX"}, map[string]string{"uf": errUF}},
		{"UF com 3 letras", local{uf: "BAH"}, local{uf: "BAH"}, map[string]string{"uf": errUF}},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			f := apperr.Fields{}
			var got local
			got.im, got.cnae, got.cep, got.uf, got.ibge = normalizarLocalFiscal(f, tc.entra.im, tc.entra.cnae, tc.entra.cep, tc.entra.uf, tc.entra.ibge)
			if got != tc.espera || !maps.Equal(map[string]string(f), tc.erros) {
				t.Fatalf("got %+v erros %v, esperado %+v erros %v", got, f, tc.espera, tc.erros)
			}
		})
	}
}

func TestValidarSimplesRTCDaConfig(t *testing.T) {
	n := func(v int) *int { return &v }
	for _, tc := range []struct {
		regime    *int
		atividade string
		campos    []string
	}{
		{nil, "", nil},
		{n(0), "01", nil},
		{n(4), "90", nil},
		{n(-1), "", []string{"ibscbs_regime"}},
		{n(5), "05", []string{"atividade_sn", "ibscbs_regime"}},
		{nil, "1", []string{"atividade_sn"}},
	} {
		f := apperr.Fields{}
		validarSimplesRTC(f, tc.regime, tc.atividade)
		if got := slices.Sorted(maps.Keys(f)); !slices.Equal(got, tc.campos) {
			t.Errorf("regime %v atividade %q: campos %v, esperado %v", tc.regime, tc.atividade, got, tc.campos)
		}
	}
}

func TestResolverSimplesRTCDaConfig(t *testing.T) {
	n := func(v int) *int { return &v }
	antes := func(regime int, atividade string) FiscalConfig {
		var c FiscalConfig
		c.IBSCBSRegime, c.AtividadeSN = n(regime), atividade
		return c
	}
	for _, tc := range []struct {
		nome          string
		antes         FiscalConfig
		crt           int
		modo          string
		regime        *int
		atividade     string
		limpar        bool
		querRegime    int
		querAtividade string
		recusa        bool
	}{
		{"nada enviado mantém o gravado", antes(1, "02"), 1, "informativo", nil, "", false, 1, "02", false},
		{"novo regime e nova atividade", antes(0, "01"), 3, "informativo", n(4), "90", false, 4, "90", false},
		{"limpar apaga a atividade", antes(0, "01"), 1, "", nil, "", true, 0, "", false},
		{"atividade nova ganha do limpar", antes(0, "01"), 1, "", nil, "03", true, 0, "03", false},
		{"regime 1 não vale no CRT 3", antes(0, ""), 3, "", n(1), "", false, 0, "", true},
		{"regime 2 não vale no CRT 1", antes(0, ""), 1, "", n(2), "", false, 0, "", true},
		{"regime 2 com emitir", antes(0, ""), 3, "emitir", n(2), "", false, 0, "", true},
		{"regime 1 com emitir", antes(0, ""), 1, "emitir", n(1), "", false, 0, "", true},
		{"regime gravado que o CRT novo não aceita", antes(1, ""), 3, "", nil, "", false, 0, "", true},
		{"regime 4 com emitir no CRT 3", antes(0, ""), 3, "emitir", n(4), "", false, 4, "", false},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			regime, atividade, err := resolverSimplesRTC(tc.antes, tc.crt, tc.modo, tc.regime, tc.atividade, tc.limpar)
			if tc.recusa {
				if camposDoErro(t, err)["ibscbs_regime"] == "" || regime != 0 || atividade != "" {
					t.Fatalf("esperava recusa em ibscbs_regime: %d %q %v", regime, atividade, err)
				}
				return
			}
			if err != nil || regime != tc.querRegime || atividade != tc.querAtividade {
				t.Fatalf("got %d %q %v, esperado %d %q", regime, atividade, err, tc.querRegime, tc.querAtividade)
			}
		})
	}
}

func TestAuditarSimplesRTCDaConfig(t *testing.T) {
	zero := 0
	var antes FiscalConfig
	antes.IBSCBSRegime, antes.AtividadeSN = &zero, "01"
	igual := map[string]any{}
	auditarSimplesRTC(igual, antes, 0, "01")
	mudou := map[string]any{}
	auditarSimplesRTC(mudou, antes, 4, "")
	if len(igual) != 0 || !maps.Equal(mudou, map[string]any{"ibscbs_regime": 4, "atividade_sn": ""}) {
		t.Fatalf("igual %v, mudou %v", igual, mudou)
	}
}

func TestErroCertificado(t *testing.T) {
	// 12h UTC de 10/03/2026 é o mesmo dia em Brasília.
	validade := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	ec := func(motivo error) error {
		return &sefaz.ErroCertificado{Motivo: motivo, Detalhe: "detalhe interno", Validade: validade}
	}
	for _, tc := range []struct {
		nome          string
		err           error
		campo, trecho string
	}{
		{"erro qualquer", errors.New("io"), "arquivo", "Confira o arquivo e a senha"},
		{"senha", ec(sefaz.ErrCertSenha), "senha", "A senha não confere"},
		{"senha embrulhada", fmt.Errorf("abrir: %w", ec(sefaz.ErrCertSenha)), "senha", "A senha não confere"},
		{"formato", ec(sefaz.ErrCertFormato), "arquivo", "Não foi possível ler este arquivo"},
		{"validade", ec(sefaz.ErrCertValidade), "arquivo", "fora da validade (válido até 10/03/2026)"},
		{"chave fraca", ec(sefaz.ErrCertChave), "arquivo", "RSA de pelo menos 2048 bits"},
		{"par errado", ec(sefaz.ErrCertPar), "arquivo", "A chave privada não corresponde"},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			campos := camposDoErro(t, erroCertificado(context.Background(), tc.err))
			if len(campos) != 1 || !strings.Contains(campos[tc.campo], tc.trecho) {
				t.Fatalf("campos = %v, esperado %s com %q", campos, tc.campo, tc.trecho)
			}
			if strings.Contains(campos[tc.campo], "detalhe interno") {
				t.Fatalf("o detalhe do decodificador vazou para a tela: %v", campos)
			}
		})
	}
}

func TestCredenciaisCSC(t *testing.T) {
	s := func(v string) *string { return &v }
	// Gravado: Homologação em uso, token 1 em Homologação e 2 em Produção.
	antes := FiscalConfigNFCe{Ambiente: 2, IDTokenHomologacao: s("1"), IDTokenProducao: s("2")}
	valor := func(c credencialCSC) string {
		token := "<nil>"
		if c.token != nil {
			token = *c.token
		}
		return fmt.Sprintf("token=%s csc=%s limpar=%t campo=%s", token, c.csc, c.limpar, c.campoCSC)
	}
	for _, tc := range []struct {
		nome        string
		muda        func(in *FiscalConfigInput)
		producao    string
		homologacao string
		erros       map[string]string
	}{
		{"nada enviado mantém o atual", func(*FiscalConfigInput) {},
			"token=<nil> csc= limpar=false campo=csc_producao", "token=<nil> csc= limpar=false campo=csc_homologacao", nil},
		{"campos por ambiente, aparados", func(in *FiscalConfigInput) {
			in.CSCProducao, in.CSCHomologacao = "  "+cscSintetico+"  ", cscSinteticoNovo
			in.NFCe.IDTokenProducao, in.NFCe.IDTokenHomologacao = s(" 000007 "), s("8")
		}, "token=000007 csc=" + cscSintetico + " limpar=false campo=csc_producao",
			"token=8 csc=" + cscSinteticoNovo + " limpar=false campo=csc_homologacao", nil},
		{"limpar por ambiente", func(in *FiscalConfigInput) { in.LimparCSCProducao = true },
			"token=<nil> csc= limpar=true campo=csc_producao", "token=<nil> csc= limpar=false campo=csc_homologacao", nil},
		{"campo legado csc vale só para o ambiente enviado", func(in *FiscalConfigInput) { in.CSC = " " + cscSintetico },
			"token=<nil> csc= limpar=false campo=csc_producao", "token=<nil> csc=" + cscSintetico + " limpar=false campo=csc", nil},
		{"legado segue o ambiente enviado, não o gravado", func(in *FiscalConfigInput) { in.NFCe.Ambiente, in.LimparCSC = 1, true },
			"token=<nil> csc= limpar=true campo=csc", "token=<nil> csc= limpar=false campo=csc_homologacao", nil},
		{"campo por ambiente ganha do csc legado", func(in *FiscalConfigInput) { in.CSCHomologacao, in.CSC = cscSintetico, cscSinteticoNovo },
			"token=<nil> csc= limpar=false campo=csc_producao", "token=<nil> csc=" + cscSintetico + " limpar=false campo=csc_homologacao", nil},
		{"id_token legado preenche o ambiente enviado", func(in *FiscalConfigInput) { in.NFCe.IDToken = s("9") },
			"token=<nil> csc= limpar=false campo=csc_producao", "token=9 csc= limpar=false campo=csc_homologacao", nil},
		{"id_token editado ganha do específico devolvido igual", func(in *FiscalConfigInput) {
			in.NFCe.IDToken, in.NFCe.IDTokenHomologacao = s("9"), s("1")
		}, "token=<nil> csc= limpar=false campo=csc_producao", "token=9 csc= limpar=false campo=csc_homologacao", nil},
		{"específico editado ganha do legado", func(in *FiscalConfigInput) {
			in.NFCe.IDToken, in.NFCe.IDTokenHomologacao = s("9"), s("3")
		}, "token=<nil> csc= limpar=false campo=csc_producao", "token=3 csc= limpar=false campo=csc_homologacao", nil},
		{"CSC com 15 caracteres e token com letra", func(in *FiscalConfigInput) {
			in.CSCProducao, in.NFCe.IDTokenProducao = "123456789012345", s("A1")
		}, "token=A1 csc=123456789012345 limpar=false campo=csc_producao", "token=<nil> csc= limpar=false campo=csc_homologacao",
			map[string]string{"csc_producao": "O CSC tem pelo menos 16 caracteres.", "nfce.id_token_producao": "O ID do token deve conter apenas números."}},
		{"CSC com 16 caracteres passa", func(in *FiscalConfigInput) { in.CSCProducao = "1234567890123456" },
			"token=<nil> csc=1234567890123456 limpar=false campo=csc_producao", "token=<nil> csc= limpar=false campo=csc_homologacao", nil},
		{"erro do legado aponta o campo legado", func(in *FiscalConfigInput) { in.NFCe.IDToken, in.CSC = s("x"), "curto" },
			"token=<nil> csc= limpar=false campo=csc_producao", "token=x csc=curto limpar=false campo=csc",
			map[string]string{"csc": "O CSC tem pelo menos 16 caracteres.", "nfce.id_token": "O ID do token deve conter apenas números."}},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			var in FiscalConfigInput
			in.NFCe.Ambiente = 2
			tc.muda(&in)
			f := apperr.Fields{}
			got := in.credenciaisCSC(antes, f)
			if len(got) != 2 || valor(got[1]) != tc.producao || valor(got[2]) != tc.homologacao || !maps.Equal(map[string]string(f), tc.erros) {
				t.Fatalf("produção %q\nhomologação %q\nerros %v", valor(got[1]), valor(got[2]), f)
			}
		})
	}
}

func TestValidarCSCAoSalvar(t *testing.T) {
	s := func(v string) *string { return &v }
	v := func(n int) *int { return &n }
	const (
		faltaCSC   = "A versão 2 do QR Code usa o CSC. Informe o CSC antes de alterar a versão."
		faltaToken = "A versão 2 do QR Code usa o ID do token e o CSC. Informe um ID do token válido."
		apagarProd = "O QR Code de Produção usa o CSC na versão 2. Mude a Produção para a versão 3 antes de excluir."
		apagarHom  = "O QR Code de Homologação usa o CSC na versão 2. Mude a Homologação para a versão 3 antes de excluir."
	)
	type caso struct {
		antes FiscalConfig
		nfce  FiscalConfigNFCe
		trava int
		cred  map[int]credencialCSC
	}
	// Base: Produção gravada com CSC e token 1; o pedido continua em Produção, versão 2 (padrão).
	base := func() caso {
		var antes FiscalConfig
		antes.CSCDefinidoProducao = true
		antes.NFCe = FiscalConfigNFCe{Ambiente: 1, IDTokenProducao: s("1")}
		return caso{antes: antes, nfce: FiscalConfigNFCe{Ambiente: 1}, cred: map[int]credencialCSC{
			1: {campoCSC: "csc_producao"}, 2: {campoCSC: "csc_homologacao"},
		}}
	}
	cred := func(c *caso, amb int, muda func(*credencialCSC)) {
		x := c.cred[amb]
		muda(&x)
		c.cred[amb] = x
	}
	semCSC := func(c *caso) { c.antes.CSCDefinidoProducao = false }
	comToken := func(token string) func(*caso) {
		return func(c *caso) { cred(c, 1, func(x *credencialCSC) { x.token = s(token) }) }
	}
	for _, tc := range []struct {
		nome     string
		muda     func(c *caso)
		campo    string
		mensagem string
	}{
		{"CSC e token já gravados", func(*caso) {}, "", ""},
		{"CSC novo e token novo", func(c *caso) {
			semCSC(c)
			cred(c, 1, func(x *credencialCSC) { x.csc, x.token = cscSintetico, s("999999") })
		}, "", ""},
		{"legado sem CSC segue incompleto no mesmo ambiente e versão", semCSC, "", ""},
		{"trocar para o ambiente sem CSC", func(c *caso) { c.nfce.Ambiente = 2 }, "csc_homologacao", faltaCSC},
		{"voltar da versão 3 para a 2 sem CSC", func(c *caso) { semCSC(c); c.antes.NFCe.QRVersaoProducao = v(3) }, "csc_producao", faltaCSC},
		{"token 1", comToken("1"), "", ""},
		{"token 999999", comToken("999999"), "", ""},
		{"token 0", comToken("0"), "csc_producao", faltaToken},
		{"token 1000000", comToken("1000000"), "csc_producao", faltaToken},
		{"token apagado", comToken(""), "csc_producao", faltaToken},
		{"nenhum token gravado nem enviado", func(c *caso) { c.antes.NFCe.IDTokenProducao = nil }, "csc_producao", faltaToken},
		{"loja na versão 3 dispensa CSC e token", func(c *caso) {
			semCSC(c)
			c.antes.NFCe.IDTokenProducao, c.nfce.QRVersaoProducao = nil, v(3)
		}, "", ""},
		{"trava na 3 dispensa", func(c *caso) { c.nfce.Ambiente, c.trava = 2, 3 }, "", ""},
		{"trava na 2 vence a escolha da loja", func(c *caso) {
			c.nfce.Ambiente, c.nfce.QRVersaoHomologacao, c.trava = 2, v(3), 2
		}, "csc_homologacao", faltaCSC},
		{"apagar o CSC em uso", func(c *caso) { cred(c, 1, func(x *credencialCSC) { x.limpar = true }) }, "csc_producao", apagarProd},
		{"apagar o CSC do outro ambiente na versão 2", func(c *caso) { cred(c, 2, func(x *credencialCSC) { x.limpar = true }) }, "csc_homologacao", apagarHom},
		{"apagar com a versão 3 naquele ambiente", func(c *caso) {
			c.nfce.QRVersaoProducao = v(3)
			cred(c, 1, func(x *credencialCSC) { x.limpar = true })
		}, "", ""},
		{"trava 3 não libera apagar de loja na versão 2", func(c *caso) {
			c.trava = 3
			cred(c, 1, func(x *credencialCSC) { x.limpar = true })
		}, "csc_producao", apagarProd},
		{"trava 2 não libera apagar de loja na versão 3", func(c *caso) {
			c.trava, c.nfce.QRVersaoProducao = 2, v(3)
			cred(c, 1, func(x *credencialCSC) { x.limpar = true })
		}, "csc_producao", apagarProd},
		{"limpar junto com CSC novo é troca", func(c *caso) {
			cred(c, 1, func(x *credencialCSC) { x.limpar, x.csc = true, cscSinteticoNovo })
		}, "", ""},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			c := base()
			tc.muda(&c)
			campos := camposDoErro(t, validarCSCAoSalvar(c.antes, c.nfce, c.trava, c.cred))
			var quer map[string]string
			if tc.campo != "" {
				quer = map[string]string{tc.campo: tc.mensagem}
			}
			if !maps.Equal(campos, quer) {
				t.Fatalf("campos = %v, esperado %v", campos, quer)
			}
		})
	}
}
