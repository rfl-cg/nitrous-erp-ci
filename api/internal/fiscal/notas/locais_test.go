package notas

import (
	"strings"
	"testing"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
)

func TestNormalizarLocal(t *testing.T) {
	base := NotaLocal{Documento: "11.444.777/0001-61", IE: "111.222.333.444", CEP: "13010-000", Logradouro: "Av X", Numero: "1", Bairro: "Centro", Cidade: "Campinas", UF: "sp"}
	f := apperr.Fields{}
	l := normalizarLocal(f, "retirada", &base, NFe)
	if len(f) != 0 || l.Documento != "11444777000161" || l.IE != "111222333444" || l.CEP != "13010000" || l.UF != "SP" || len(l.CodigoMunicipio) != 7 {
		t.Fatalf("normalização: %+v %v", l, f)
	}
	if normalizarLocal(apperr.Fields{}, "retirada", nil, NFe) != nil {
		t.Fatal("nil continua nil")
	}
	f = apperr.Fields{}
	normalizarLocal(f, "entrega", &base, NFCe)
	if f["entrega"] == "" {
		t.Fatal("NFC-e não aceita local")
	}
	f = apperr.Fields{}
	ruim := base
	ruim.Documento, ruim.IE, ruim.Logradouro = "123", "ab", ""
	normalizarLocal(f, "entrega", &ruim, NFe)
	for _, k := range []string{"entrega.documento", "entrega.ie", "entrega.logradouro"} {
		if f[k] == "" {
			t.Errorf("faltou erro em %s: %v", k, f)
		}
	}
}

func TestDiagnosticarLocal(t *testing.T) {
	ativa := sefaz.CadastroICMS{IE: "111222333444", Situacao: "1"}
	inativa := sefaz.CadastroICMS{IE: "999888777666", Situacao: "0"}
	cnpj := NotaLocal{Documento: "11444777000161", UF: "SP"}
	casos := []struct {
		nome   string
		l      NotaLocal
		ret    sefaz.ConsultaCadastroRetorno
		quando string
		trecho string
	}{
		{"cnpj_sem_ie_com_ie_ativa", cnpj, sefaz.ConsultaCadastroRetorno{CStat: 111, Inscricoes: []sefaz.CadastroICMS{ativa}}, "atencao", "informe a IE do local"},
		{"ie_inativa", NotaLocal{Documento: "11444777000161", IE: "999888777666", UF: "SP"}, sefaz.ConsultaCadastroRetorno{CStat: 111, Inscricoes: []sefaz.CadastroICMS{inativa, ativa}}, "atencao", "inativa"},
		{"ie_fora_do_cnpj", NotaLocal{Documento: "11444777000161", IE: "555", UF: "SP"}, sefaz.ConsultaCadastroRetorno{CStat: 111, Inscricoes: []sefaz.CadastroICMS{ativa}}, "atencao", "não consta"},
		{"tudo_certo", NotaLocal{Documento: "11444777000161", IE: "111222333444", UF: "SP"}, sefaz.ConsultaCadastroRetorno{CStat: 111, Inscricoes: []sefaz.CadastroICMS{ativa}}, "ok", "conferem"},
		{"sem_cadastro_com_ie", NotaLocal{Documento: "11444777000161", IE: "111222333444", UF: "SP"}, sefaz.ConsultaCadastroRetorno{CStat: 259}, "atencao", "remova a IE"},
		{"cnpj_sem_cadastro_sem_ie", cnpj, sefaz.ConsultaCadastroRetorno{CStat: 259}, "ok", "conferem"},
		{"consulta_fora_do_ar", cnpj, sefaz.ConsultaCadastroRetorno{CStat: 109}, "indisponivel", "indisponível"},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			d := diagnosticarLocal(LocalEntrega, cs.l, cs.ret, false)
			if d.Situacao != cs.quando || !strings.Contains(strings.Join(d.Mensagens, " "), cs.trecho) {
				t.Fatalf("diagnóstico = %+v", d)
			}
		})
	}
}
