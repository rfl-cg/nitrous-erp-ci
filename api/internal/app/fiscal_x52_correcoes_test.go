package app_test

// X-52, segunda revisão independente: nota parada para sempre por envio anterior com outra chave, documento DF-e quebrado que trava o
// NSU e o ambiente no evento do número em uso.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// notaComEnvioAnterior rejeita o 1º envio (225) e deixa a nota pronta para um 2º envio com outra chave, que volta 539. Devolve a
// primeira chave; antes() roteiriza a consulta dessa chave (a outra volta 217).
func notaComEnvioAnterior(t *testing.T, nome string) (h *harness, c *client, f *sefazRoteiro, id string, numero float64, primeira *string) {
	t.Helper()
	f = novoRoteiro()
	var x cenarioFiscal
	h, c, x = cenarioEmissao(t, nome, comRoteiro(f), false)
	primeira = new(string)
	f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		*primeira = chaveNumeracao(t, n, n.Emissao, n.CodigoNumerico)
		return fiscal.Retorno{CStat: 225, XMotivo: "Rejeição: Falha no Schema XML"}, nil
	}
	nota := novaNFe(t, c, x, nil)
	id, numero = nota["id"].(string), nota["numero"].(float64)
	c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	if n := lerNotaJSON(t, c, id); n["status"] != "rejeitada" {
		t.Fatalf("a primeira tentativa deveria ser rejeitada: %v", n)
	}
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso"}, nil
	}
	return
}

func respostaDaChaveAnterior(f *sefazRoteiro, primeira *string, r fiscal.Retorno) {
	f.consultarFn = func(k string) (fiscal.Retorno, error) {
		if k == *primeira {
			r.Chave = k
			return r, nil
		}
		return fiscal.Retorno{CStat: 217, Chave: k}, nil
	}
}

// Achado 1a e 1c: a chave anterior autorizada na SEFAZ leva a nota à conciliação (também pela consulta, que devolve a nota).
func TestFiscal539EnvioAnteriorAutorizadoEntraNaConciliacao(t *testing.T) {
	for _, via := range []string{"emitir", "consultar"} {
		t.Run(via, func(t *testing.T) {
			_, c, f, id, _, primeira := notaComEnvioAnterior(t, "Envio anterior autorizado "+via)
			if via == "emitir" {
				respostaDaChaveAnterior(f, primeira, fiscal.Retorno{CStat: 100, Protocolo: "135000000000009"})
				expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
			} else {
				respostaDaChaveAnterior(f, primeira, fiscal.Retorno{CStat: 105, XMotivo: "Lote em processamento"})
				expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
				if n := lerNotaJSON(t, c, id); n["divergencia"] != nil || n["emissao_incerta"] != true {
					t.Fatalf("com a chave anterior em processamento a nota só espera: %v", n)
				}
				respostaDaChaveAnterior(f, primeira, fiscal.Retorno{CStat: 100, Protocolo: "135000000000009"})
				r := c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil)
				expect(t, r, 200)
				nota, _ := r.M()["nota"].(map[string]any)
				if r.M()["atualizada"] != true || nota["id"] != id {
					t.Fatalf("a consulta deveria devolver a nota em conciliação: %s", r.Body)
				}
			}
			n := lerNotaJSON(t, c, id)
			dv, _ := n["divergencia"].(map[string]any)
			if dv == nil || dv["chave_sefaz"] != *primeira {
				t.Fatalf("a nota deveria esperar a conciliação com a chave anterior %s: %v", *primeira, n)
			}
			r := c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "desistir"})
			expect(t, r, 200)
		})
	}
}

// Achado 1b: 526 (chave fora do prazo de consulta) prova que não há o que conferir: o número é liberado. Só 217 e 526 liberam.
func TestFiscal539EnvioAnteriorComRespostaDefinitivaLiberaONumero(t *testing.T) {
	h, c, f, id, numero, primeira := notaComEnvioAnterior(t, "Envio anterior 526")
	_ = h
	respostaDaChaveAnterior(f, primeira, fiscal.Retorno{CStat: 526, XMotivo: "Rejeição: chave inválida"})
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	conferirNumeroEmUso(t, lerNotaJSON(t, c, id), numero)
}

func TestFiscal539EnvioAnteriorEmProcessamentoEspera(t *testing.T) {
	// 105 em processamento, 656 consumo indevido (a SEFAZ nem olhou a chave) e 999 não catalogado: nada prova ausência, a nota espera
	for _, r := range []fiscal.Retorno{
		{CStat: 105, XMotivo: "Lote em processamento"},
		{CStat: 656, XMotivo: "Rejeição: consumo indevido"},
		{CStat: 999, XMotivo: "Rejeição: erro não catalogado"},
	} {
		t.Run(fmt.Sprint(r.CStat), func(t *testing.T) {
			_, c, f, id, numero, primeira := notaComEnvioAnterior(t, fmt.Sprintf("Envio anterior %d", r.CStat))
			respostaDaChaveAnterior(f, primeira, r)
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
			if n := lerNotaJSON(t, c, id); n["emissao_incerta"] != true || n["numero"] != numero {
				t.Fatalf("cStat %d: a nota espera com o mesmo número: %v", r.CStat, n)
			}
		})
	}
}

// Achado 4: o evento do número em uso guarda o ambiente.
func TestFiscalNumeroEmUsoGuardaOAmbienteNoEvento(t *testing.T) {
	h, c, f, id, _, primeira := notaComEnvioAnterior(t, "Numero em uso ambiente")
	respostaDaChaveAnterior(f, primeira, fiscal.Retorno{CStat: 217})
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	var amb *string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT dados->>'ambiente' FROM audit_log WHERE entidade='nota_fiscal' AND entidade_id=$1 AND acao='numero_em_uso_sefaz'`, id).Scan(&amb); err != nil {
		t.Fatal(err)
	}
	if amb == nil || (*amb != "1" && *amb != "2") {
		t.Fatalf("o evento deveria trazer o ambiente: %v", amb)
	}
}

// Achado 2: documento com NUL, UTF-8 inválido ou valor fora da faixa não trava o NSU.
func TestFiscalDistribuicaoDocumentoQuebradoNaoTravaONSU(t *testing.T) {
	k1 := chaveTeste("22333444000181", 55, 1, 7801)
	k2 := chaveTeste("22333444000181", 55, 1, 7802)
	sujo := []byte(fmt.Sprintf("<nfeProc><NFe><infNFe Id=\"NFe%s\"><emit><CNPJ>22333444000181</CNPJ><xNome>Forn\x00\xffecedor</xNome></emit><dest><CNPJ>%s</CNPJ></dest><total><ICMSTot><vNF>12.34</vNF>", k1, cnpjLoja))
	estouro := []byte(fmt.Sprintf(`<resNFe><chNFe>%s</chNFe><CNPJ>22333444000181</CNPJ><xNome>Forn</xNome><dhEmi>2026-11-01T12:00:00-03:00</dhEmi><vNF>99999999999999999999999.00</vNF></resNFe>`, k2))
	f := &destinatarioFalso{}
	f.distribuirFn = func(_ context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
		if nsu != "000000000000000" {
			return fiscal.Distribuicao{CStat: 137, UltNSU: nsu, MaxNSU: nsu}, nil
		}
		return fiscal.Distribuicao{CStat: 138, UltNSU: "000000000000002", MaxNSU: "000000000000002", Documentos: []fiscal.DocumentoDFe{
			{NSU: "000000000000001", Schema: "procNFe_v4.00.xsd", XML: sujo},
			{NSU: "000000000000002", Schema: "resNFe_v1.01.xsd", XML: estouro},
		}}, nil
	}
	_, c, _ := cenarioEmissao(t, "Distribuicao quebrada", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	r := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	expect(t, r, 200)
	if m := r.M(); m["nsu"] != "000000000000002" {
		t.Fatalf("o NSU deveria avançar apesar dos documentos quebrados: %s", r.Body)
	}
	if strings.Contains(string(r.Body), "erro") {
		t.Logf("resposta: %s", r.Body)
	}
}
