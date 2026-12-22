package openapidiff

import (
	"strings"
	"testing"
)

func specFake(props, req, extraPath string) []byte {
	return []byte(`{"paths":{"/clientes":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Cliente"}}}}}},
"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/NovoCliente"}}}},"responses":{"201":{"description":"ok"}}}}` + extraPath + `},
"components":{"schemas":{"Cliente":{"type":"object","properties":` + props + `},
"NovoCliente":{"type":"object","properties":{"nome":{"type":"string"},"apelido":{"type":"string"}},"required":` + req + `}}}}`)
}

const base = `{"id":{"type":"string"},"idade":{"type":"integer"},"nome":{"type":"string"}}`

func quebras(t *testing.T, a, n []byte) string {
	t.Helper()
	q, err := Comparar(a, n)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(q, "\n")
}

func TestSemMudancaEAdicoesPassam(t *testing.T) {
	a := specFake(base, `["nome"]`, "")
	if q := quebras(t, a, a); q != "" {
		t.Fatalf("igual não deveria quebrar: %s", q)
	}
	n := specFake(`{"id":{"type":"string"},"idade":{"type":"integer"},"nome":{"type":"string"},"email":{"type":"string"}}`,
		`["nome"]`, `,"/produtos":{"get":{"responses":{"200":{"description":"ok"}}}}`)
	if q := quebras(t, a, n); q != "" {
		t.Fatalf("adição não deveria quebrar: %s", q)
	}
}

func TestOperacaoRemovida(t *testing.T) {
	a := specFake(base, `["nome"]`, `,"/produtos":{"get":{"responses":{"200":{"description":"ok"}}}}`)
	n := specFake(base, `["nome"]`, "")
	if q := quebras(t, a, n); !strings.Contains(q, "operação removida: GET /produtos") {
		t.Fatalf("esperava operação removida, veio %q", q)
	}
}

func TestCampoDeRespostaRemovidoETipoAlterado(t *testing.T) {
	a := specFake(base, `["nome"]`, "")
	n := specFake(`{"id":{"type":"string"},"idade":{"type":"string"}}`, `["nome"]`, "")
	q := quebras(t, a, n)
	for _, quer := range []string{"campo removido nome", "tipo da resposta mudou de integer para string"} {
		if !strings.Contains(q, quer) {
			t.Errorf("faltou %q em %q", quer, q)
		}
	}
}

func TestCampoObrigatorioNovoNaRequisicao(t *testing.T) {
	a := specFake(base, `["nome"]`, "")
	n := specFake(base, `["nome","apelido"]`, "")
	if q := quebras(t, a, n); !strings.Contains(q, "apelido passou a ser obrigatório") {
		t.Fatalf("esperava campo obrigatório, veio %q", q)
	}
}

func TestParametroObrigatorioNovo(t *testing.T) {
	a := []byte(`{"paths":{"/x":{"get":{"responses":{"200":{"description":"ok"}}}}}}`)
	n := []byte(`{"paths":{"/x":{"get":{"parameters":[{"in":"query","name":"q","required":true,"schema":{"type":"string"}}],"responses":{"200":{"description":"ok"}}}}}}`)
	if q := quebras(t, a, n); !strings.Contains(q, "parâmetro obrigatório novo query:q") {
		t.Fatalf("veio %q", q)
	}
}

// reqSpec monta uma spec com um POST cujo corpo é o schema dado e um GET cuja resposta é o schema dado.
func reqSpec(rota, schemaReq, schemaResp string) []byte {
	return []byte(`{"paths":{"` + rota + `":{"post":{"requestBody":{"content":{"application/json":{"schema":` + schemaReq + `}}},
"responses":{"200":{"content":{"application/json":{"schema":` + schemaResp + `}}}}}}}}`)
}

func esperar(t *testing.T, a, n []byte, quer string) {
	t.Helper()
	q := quebras(t, a, n)
	if quer == "" && q != "" {
		t.Fatalf("não deveria quebrar: %s", q)
	}
	if quer != "" && !strings.Contains(q, quer) {
		t.Fatalf("esperava %q, veio %q", quer, q)
	}
}

func TestEnumDaRequisicaoRemovidoEDaRespostaAdicionado(t *testing.T) {
	v1 := `{"type":"string","enum":["a","b"]}`
	v2 := `{"type":"string","enum":["a"]}`
	v3 := `{"type":"string","enum":["a","b","c"]}`
	esperar(t, reqSpec("/x", v1, "{}"), reqSpec("/x", v2, "{}"), "valor \"b\" removido do enum da requisição")
	esperar(t, reqSpec("/x", v1, "{}"), reqSpec("/x", v3, "{}"), "") // requisição ampliada
	esperar(t, reqSpec("/x", "{}", v1), reqSpec("/x", "{}", v3), "valor \"c\" adicionado ao enum da resposta")
	esperar(t, reqSpec("/x", "{}", v1), reqSpec("/x", "{}", v2), "")
}

func TestCampoRemovidoDaRequisicaoComAdditionalPropertiesFalse(t *testing.T) {
	a := reqSpec("/x", `{"type":"object","additionalProperties":false,"properties":{"a":{"type":"string"},"b":{"type":"string"}}}`, "{}")
	n := reqSpec("/x", `{"type":"object","additionalProperties":false,"properties":{"a":{"type":"string"}}}`, "{}")
	esperar(t, a, n, "campo b removido da requisição")
	n2 := reqSpec("/x", `{"type":"object","properties":{"a":{"type":"string"}}}`, "{}")
	esperar(t, a, n2, "")
}

func TestCorpoETipoDeConteudoRemovidosNaRequisicao(t *testing.T) {
	a := reqSpec("/x", "{}", "{}")
	semCorpo := []byte(`{"paths":{"/x":{"post":{"responses":{"200":{"description":"ok"}}}}}}`)
	esperar(t, a, semCorpo, "corpo da requisição removido")
	outro := []byte(`{"paths":{"/x":{"post":{"requestBody":{"content":{"text/plain":{"schema":{}}}},"responses":{"200":{"description":"ok"}}}}}}`)
	esperar(t, a, outro, "tipo de conteúdo application/json removido")
}

func TestObrigatorioViraOpcionalNaResposta(t *testing.T) {
	a := reqSpec("/x", "{}", `{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`)
	n := reqSpec("/x", "{}", `{"type":"object","properties":{"a":{"type":"string"}}}`)
	esperar(t, a, n, "deixou de ser obrigatório na resposta")
}

func TestAmpliarTipoNaRequisicaoPassaEEstreitarQuebra(t *testing.T) {
	esperar(t, reqSpec("/x", `{"type":"integer"}`, "{}"), reqSpec("/x", `{"type":"number"}`, "{}"), "")
	esperar(t, reqSpec("/x", `{"type":"string"}`, "{}"), reqSpec("/x", `{"type":["string","null"]}`, "{}"), "")
	esperar(t, reqSpec("/x", `{"type":"number"}`, "{}"), reqSpec("/x", `{"type":"integer"}`, "{}"), "estreitou")
	// resposta: o inverso
	esperar(t, reqSpec("/x", "{}", `{"type":"number"}`), reqSpec("/x", "{}", `{"type":"integer"}`), "")
	esperar(t, reqSpec("/x", "{}", `{"type":"integer"}`), reqSpec("/x", "{}", `{"type":"number"}`), "tipo da resposta mudou")
	esperar(t, reqSpec("/x", "{}", `{"type":"string"}`), reqSpec("/x", "{}", `{"type":["string","null"]}`), "tipo da resposta mudou")
}

func TestOneOfReordenadoNaoQuebraMasMembroNovoNaRespostaSim(t *testing.T) {
	m1, m2, m3 := `{"$ref":"#/components/schemas/A"}`, `{"$ref":"#/components/schemas/B"}`, `{"$ref":"#/components/schemas/C"}`
	comp := `,"components":{"schemas":{"A":{"type":"object","properties":{"a":{"type":"string"}}},"B":{"type":"object","properties":{"b":{"type":"string"}}},"C":{"type":"object"}}}}`
	mk := func(req, resp string) []byte {
		s := string(reqSpec("/x", `{"oneOf":[`+req+`]}`, `{"oneOf":[`+resp+`]}`))
		return []byte(s[:len(s)-1] + comp)
	}
	esperar(t, mk(m1+","+m2, m1+","+m2), mk(m2+","+m1, m2+","+m1), "")
	esperar(t, mk(m1, m1+","+m2), mk(m1, m1+","+m2+","+m3), "membro #/components/schemas/C novo na resposta")
	esperar(t, mk(m1+","+m2, m1), mk(m1, m1), "membro #/components/schemas/B removido da requisição")
}

func TestRenomearParametroDeCaminhoNaoQuebra(t *testing.T) {
	op := func(nome string) string {
		return `{"parameters":[{"in":"path","name":"` + nome + `","required":true,"schema":{"type":"string"}}],"responses":{"200":{"description":"ok"}}}`
	}
	a := []byte(`{"paths":{"/pedidos/{id}":{"get":` + op("id") + `}}}`)
	n := []byte(`{"paths":{"/pedidos/{pedido_id}":{"get":` + op("pedido_id") + `}}}`)
	esperar(t, a, n, "")
	removido := []byte(`{"paths":{"/outros/{x}":{"get":` + op("x") + `}}}`)
	esperar(t, a, removido, "operação removida: GET /pedidos/{}")
}

func TestSchemaAutorreferenteTermina(t *testing.T) {
	arv := func(extra string) []byte {
		return []byte(`{"paths":{"/x":{"post":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/No"}}}}}}}},
"components":{"schemas":{"No":{"type":"object","properties":{"filho":{"$ref":"#/components/schemas/No"},"v":{"type":"` + extra + `"}}}}}}`)
	}
	esperar(t, arv("string"), arv("string"), "")
	esperar(t, arv("string"), arv("integer"), "tipo da resposta mudou")
}

func TestCadeiaDeRefsECicloDeRefs(t *testing.T) {
	s := []byte(`{"paths":{"/x":{"post":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/A"}}}}}}}},
"components":{"schemas":{"A":{"$ref":"#/components/schemas/B"},"B":{"$ref":"#/components/schemas/A"}}}}`)
	esperar(t, s, s, "") // ciclo puro de $ref não trava
}
