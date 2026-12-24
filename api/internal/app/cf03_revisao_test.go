package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Regressões dos achados da revisão CF-03.

func cf03Base(t *testing.T, a *client) (string, map[string]any) {
	t.Helper()
	id := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	r := a.do("GET", "/v1/lojas/"+id+"/empresa", nil)
	expect(t, r, 200)
	v := r.M()
	for k, x := range map[string]any{"tipo_pessoa": "PJ", "cnpj": cnpjLoja, "razao_social": "Empresa LTDA", "fantasia": "Empresa", "ie": "ISENTO", "cep": "44001000",
		"email": "empresa@nitrous.test", "telefone": "7532220000", "logradouro": "Rua A", "numero": "10", "bairro": "Centro", "cidade": "Feira de Santana", "uf": "BA",
		"codigo_municipio": "2910800", "crt": 1, "regime_especial": 0, "inscricoes_st": []any{}} {
		v[k] = x
	}
	return id, v
}

// Salvar de volta, sem mudar nada, o que a tela Fiscal › Configurações recebeu.
func cf03FiscalIdaVolta(t *testing.T, a *client) resp {
	t.Helper()
	fiscal := a.do("GET", "/v1/fiscal/config", nil)
	expect(t, fiscal, 200)
	fv := fiscal.M()
	for _, k := range []string{"loja_id", "loja_nome", "numeracao", "pendencias", "certificado", "csc_definido", "csc_definido_homologacao", "csc_definido_producao", "qr_versao_travada", "avisos_virada"} {
		delete(fv, k)
	}
	return a.do("PUT", "/v1/fiscal/config", fv)
}

func TestCF03RevPFTravaFiscal(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev PF")
	id, v := cf03Base(t, a)
	v["tipo_pessoa"] = "PF"
	v["cnpj"] = "52998224725"
	// Decisão: pessoa física é recusada em qualquer loja.
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
	if r := cf03FiscalIdaVolta(t, a); r.Status != 200 {
		t.Fatalf("Fiscal › Configurações deixou de salvar depois de recusar PF em Dados da empresa: %d %s", r.Status, r.Body)
	}
}

func TestCF03RevTamanhoTravaFiscal(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev Tamanho")
	id, v := cf03Base(t, a)
	v["bairro"] = strings.Repeat("B", 61)
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
	v["bairro"] = strings.Repeat("B", 60)
	v["telefone"] = strings.Repeat("7", 21)
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
	v["telefone"] = strings.Repeat("7", 20)
	v["numero"] = strings.Repeat("1", 21)
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
	v["numero"] = "10"
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	if r := cf03FiscalIdaVolta(t, a); r.Status != 200 {
		t.Fatalf("Fiscal › Configurações deixou de salvar com o tamanho aceito em Dados da empresa: %d %s", r.Status, r.Body)
	}
}

func TestCF03RevRegimeNFSeCongela(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev NFSe")
	id, v := cf03Base(t, a)
	// Antes do CF-03: sem configuração NFS-e salva, o regime da NFS-e acompanha o CRT.
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	v["crt"] = 3
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	r := a.do("GET", "/v1/fiscal/nfse/config", nil)
	expect(t, r, 200)
	if r.M()["regime"] != "normal" {
		t.Fatalf("CRT 3 gravado em Dados da empresa, mas a NFS-e ficou com regime %v", r.M()["regime"])
	}
}

// Pessoa física nunca é aceita (a NF-e da loja emite com CNPJ), nem em loja sem configuração fiscal,
// e o CPF não passa disfarçado de CNPJ: o tipo PJ com 11 dígitos também é recusado.
func TestCF03RevPFSempreRecusada(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev PF Sempre")
	id, v := cf03Base(t, a)
	v["tipo_pessoa"] = "PF"
	v["cnpj"] = "52998224725"
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
	v["tipo_pessoa"] = "PJ"
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
}

// Conferências que devem passar (sem defeito).
func TestCF03RevAlfanumericoELojaRestrita(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev Alfa")
	id, v := cf03Base(t, a)
	v["cnpj"] = "12.abc.345/01de-35"
	r := a.do("PUT", "/v1/lojas/"+id+"/empresa", v)
	expect(t, r, 200)
	if r.M()["cnpj"] != "12ABC34501DE35" {
		t.Fatalf("CNPJ alfanumérico: %v", r.M()["cnpj"])
	}
	if f := a.do("GET", "/v1/fiscal/config", nil).M(); f["cnpj"] != "12ABC34501DE35" || len(f["pendencias"].([]any)) != 0 {
		t.Fatalf("Fiscal: %v %v", f["cnpj"], f["pendencias"])
	}
	expect(t, cf03FiscalIdaVolta(t, a), 200)
	l2 := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Rev"})
	expect(t, l2, 201)
	outra := l2.M()["id"].(string)
	g := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Empresa só", "permissoes": []string{"config.empresa"}})
	expect(t, g, 201)
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Restrita", "email": "cf03.rev.restrita@nitrous.test", "lojas": []string{id}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	u := login(t, h, "cf03.rev.restrita@nitrous.test", "senha-forte-123")
	expect(t, u.do("GET", "/v1/lojas/"+id+"/empresa", nil), 200)
	expect(t, u.do("GET", "/v1/lojas/"+outra+"/empresa", nil), 403)
	expect(t, u.do("PUT", "/v1/lojas/"+outra+"/empresa", v), 403)
	expect(t, a.do("GET", "/v1/lojas/00000000-0000-0000-0000-000000000001/empresa", nil), 404)
}

func TestCF03RevNormalizaEIBGE(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev Norm")
	id, v := cf03Base(t, a)
	v["uf"], v["cnae"] = "ba", "47.51-2-01"
	r := a.do("PUT", "/v1/lojas/"+id+"/empresa", v)
	expect(t, r, 200)
	if r.M()["uf"] != "BA" || r.M()["cnae"] != "4751201" {
		t.Fatalf("normalização: %v %v", r.M()["uf"], r.M()["cnae"])
	}
	v["codigo_municipio"] = "3550308" // São Paulo, com UF BA
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
}

func TestCF03RevNaoCriaNFSeAoSalvar(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev SemNFSe")
	id, v := cf03Base(t, a)
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM nfse_lojas WHERE loja_id=$1`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("nfse_lojas criada ao salvar a empresa: %d %v", n, err)
	}
	v["regime_especial"] = 3
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM nfse_lojas WHERE loja_id=$1`, id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("nfse_lojas devia nascer com regime especial: %d %v", n, err)
	}
}

func TestCF03RevMudancaFiscalExigePermissao(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev Perm")
	id, v := cf03Base(t, a)
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	g := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só empresa", "permissoes": []string{"config.empresa"}})
	expect(t, g, 201)
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Só empresa", "email": "cf03.rev.perm@nitrous.test", "lojas": []string{id}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	u := login(t, h, "cf03.rev.perm@nitrous.test", "senha-forte-123")
	// Celular e site são só cadastrais: passam só com config.empresa.
	v["celular"], v["site"] = "75999990000", "https://empresa.nitrous.test"
	expect(t, u.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	v["crt"] = 3
	expect(t, u.do("PUT", "/v1/lojas/"+id+"/empresa", v), 403)
}

// Endereço, contato e fantasia entram no emitente da NF-e (a UF muda o ICMS): exigem também a permissão fiscal.
func TestCF03RevCamposDoEmitenteExigemFiscal(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev Emitente")
	id, v := cf03Base(t, a)
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	g := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só empresa 3", "permissoes": []string{"config.empresa"}})
	expect(t, g, 201)
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Só empresa", "email": "cf03.rev.emitente@nitrous.test", "lojas": []string{id}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	u := login(t, h, "cf03.rev.emitente@nitrous.test", "senha-forte-123")
	mudancas := map[string]map[string]any{
		"fantasia":    {"fantasia": "Outro nome"},
		"cep":         {"cep": "44002000"},
		"logradouro":  {"logradouro": "Rua B"},
		"numero":      {"numero": "99"},
		"complemento": {"complemento": "Sala 2"},
		"bairro":      {"bairro": "Outro bairro"},
		"cidade":      {"cidade": "Salvador"},
		"uf":          {"uf": "SP", "codigo_municipio": "3550308"},
		"telefone":    {"telefone": "7533330000"},
		"email":       {"email": "outro@nitrous.test"},
	}
	for nome, campos := range mudancas {
		w := map[string]any{}
		for k, x := range v {
			w[k] = x
		}
		for k, x := range campos {
			w[k] = x
		}
		if r := u.do("PUT", "/v1/lojas/"+id+"/empresa", w); r.Status != 403 {
			t.Fatalf("%s: esperava 403, veio %d %s", nome, r.Status, r.Body)
		}
	}
	atual := a.do("GET", "/v1/lojas/"+id+"/empresa", nil).M()
	if atual["fantasia"] != v["fantasia"] || atual["uf"] != "BA" || atual["email"] != v["email"] {
		t.Fatalf("emitente mudou mesmo com 403: %v", atual)
	}
	// Com a permissão fiscal (admin) as mesmas mudanças passam.
	v["fantasia"], v["cep"] = "Outro nome", "44002000"
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
}

// A inscrição ST é normalizada como a IE principal: pontuação sai e a UF vai para maiúsculas.
func TestCF03RevInscricaoSTNormalizada(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev ST")
	id, v := cf03Base(t, a)
	v["inscricoes_st"] = []any{map[string]any{"uf": "ba", "inscricao": "12.345.678"}}
	r := a.do("PUT", "/v1/lojas/"+id+"/empresa", v)
	expect(t, r, 200)
	st, _ := r.M()["inscricoes_st"].([]any)
	if len(st) != 1 || st[0].(map[string]any)["uf"] != "BA" || st[0].(map[string]any)["inscricao"] != "12345678" {
		t.Fatalf("inscrição ST não normalizada: %v", r.M()["inscricoes_st"])
	}
}

func TestCF03RevRegimeEspecialIMeRazaoExigemFiscal(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev Perm2")
	id, v := cf03Base(t, a)
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	g := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só empresa 2", "permissoes": []string{"config.empresa"}})
	expect(t, g, 201)
	gid := g.M()["id"]
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Só empresa", "email": "cf03.rev.perm2@nitrous.test", "lojas": []string{id}, "acesso": map[string]any{"permitir": true, "grupo_id": gid, "senha": "senha-forte-123"}}), 201)
	u := login(t, h, "cf03.rev.perm2@nitrous.test", "senha-forte-123")
	for campo, novo := range map[string]any{"regime_especial": 6, "im": "998877", "razao_social": "Outra Razão LTDA"} {
		w := map[string]any{}
		for k, x := range v {
			w[k] = x
		}
		w[campo] = novo
		expect(t, u.do("PUT", "/v1/lojas/"+id+"/empresa", w), 403)
		if got := a.do("GET", "/v1/lojas/"+id+"/empresa", nil).M()[campo]; fmt.Sprint(got) != fmt.Sprint(v[campo]) {
			t.Fatalf("%s mudou mesmo com 403: %v", campo, got)
		}
	}
	if n := a.do("GET", "/v1/fiscal/nfse/config", nil); n.Status == 200 && n.M()["regime_especial"] != float64(0) {
		t.Fatalf("regime especial da NFS-e mudou: %v", n.M()["regime_especial"])
	}
	// Razão social não pode ser apagada; com a permissão fiscal, troca normalmente.
	v["razao_social"] = ""
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
	v["razao_social"] = "Nova Razão LTDA"
	v["im"] = "5544"
	v["regime_especial"] = 6
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
}

// O Fiscal aceita salvar telefone vazio e IBGE de outra UF; isso não pode travar Dados da empresa
// quando só outro campo muda.
func TestCF03RevFiscalFrouxoNaoTravaEmpresa(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev Frouxo")
	id, v := cf03Base(t, a)
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 200)
	fiscal := a.do("GET", "/v1/fiscal/config", nil)
	expect(t, fiscal, 200)
	fv := fiscal.M()
	for _, k := range []string{"loja_id", "loja_nome", "numeracao", "pendencias", "certificado", "csc_definido", "csc_definido_homologacao", "csc_definido_producao", "qr_versao_travada", "avisos_virada"} {
		delete(fv, k)
	}
	fv["telefone"] = ""
	fv["codigo_municipio"] = "3550308" // São Paulo, com UF BA
	expect(t, a.do("PUT", "/v1/fiscal/config", fv), 200)
	atual := a.do("GET", "/v1/lojas/"+id+"/empresa", nil)
	expect(t, atual, 200)
	w := atual.M()
	w["celular"] = "75999990000"
	if r := a.do("PUT", "/v1/lojas/"+id+"/empresa", w); r.Status != 200 {
		t.Fatalf("mudar só o celular travou: %d %s", r.Status, r.Body)
	}
	// Mudar o campo problemático continua sendo conferido com rigor.
	w["codigo_municipio"] = "3550309"
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", w), 422)
}

// Letras não podem desaparecer e transformar documento inválido em CNPJ numérico válido.
func TestCF03RevDocumentoNaoDescartaLetras(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rev Documento")
	id, v := cf03Base(t, a)
	v["cnpj"] = cnpjLoja + "A"
	expect(t, a.do("PUT", "/v1/lojas/"+id+"/empresa", v), 422)
}
