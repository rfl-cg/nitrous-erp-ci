package app_test

// X-52: no primeiro teste real da LUXUS em Produção (SEFAZ-BA, 29/11/2026), a NF-e nº 1 voltou 539 («Duplicidade de NF-e, com
// diferença na Chave de Acesso») porque outro sistema já tinha usado a série 1, nº 1, em 2017. O motivo da BA não traz "chNFe:", a
// nota ficou «aguardando confirmação» para sempre e não havia como desistir nem excluir.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

const textoNumeroEmUso = "Este número já foi usado em outro sistema nesta série. Ajuste a numeração ou use uma série nova."

// chaveNumeracao gera a chave da nota n com outra emissão e outro cNF (a mesma numeração).
func chaveNumeracao(t *testing.T, n fiscal.Nota, emissao time.Time, cnf string) string {
	t.Helper()
	n.Emissao, n.CodigoNumerico = emissao, cnf
	k, _, err := sefaz.GerarChave(n)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// motivo539BA reproduz o formato do motivo da SEFAZ-BA: "<chave da SEFAZ> diferente de <nossa chave> e nRec: ...", sem "chNFe:".
func motivo539BA(sefazTem, nossa string) string {
	return "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso. " + sefazTem + " diferente de " + nossa + " e nRec: 291000012345678"
}

// conferirNumeroEmUso confere a rejeição definitiva: rejeitada, editável, sem chave, cstat 539, com outro número e a orientação.
func conferirNumeroEmUso(t *testing.T, n map[string]any, numeroAntigo float64) {
	t.Helper()
	if n["status"] != "rejeitada" || n["emissao_incerta"] != false || n["editavel"] != true || n["chave"] != "" || n["cstat"] != float64(539) || n["divergencia"] != nil {
		t.Fatalf("a nota deveria virar rejeitada e editável, sem chave: %v", n)
	}
	if n["numero"] == numeroAntigo {
		t.Fatalf("a nota não pode reusar o número %v, que a SEFAZ já tem com outra chave: %v", numeroAntigo, n)
	}
	if !strings.Contains(n["motivo"].(string), textoNumeroEmUso) {
		t.Fatalf("o motivo deveria orientar a ajustar a numeração: %v", n["motivo"])
	}
}

func TestFiscalRejeicao539SemChaveLiberaANotaComOutroNumero(t *testing.T) {
	for _, caso := range []struct {
		nome  string
		chave func(t *testing.T, n fiscal.Nota, nossa string) string // motivo do 539
	}{
		{"formato da BA com chave de 2017", func(t *testing.T, n fiscal.Nota, nossa string) string {
			return motivo539BA(chaveNumeracao(t, n, time.Date(2017, 2, 10, 10, 0, 0, 0, time.FixedZone("BRT", -10800)), "00000001"), nossa)
		}},
		{"sem chave no motivo", func(*testing.T, fiscal.Nota, string) string {
			return "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso"
		}},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			f := novoRoteiro()
			var nossa, antiga string
			_, c, x := cenarioEmissao(t, "Numero em uso "+caso.nome, comRoteiro(f), false)
			f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
				nossa = chaveNumeracao(t, n, n.Emissao, n.CodigoNumerico)
				m := caso.chave(t, n, nossa)
				if i := strings.Index(m, "Acesso. "); i >= 0 {
					antiga = m[i+8 : i+8+44]
				}
				return fiscal.Retorno{CStat: 539, XMotivo: m}, nil
			}
			consultadas := []string{}
			f.consultarFn = func(k string) (fiscal.Retorno, error) {
				consultadas = append(consultadas, k)
				return fiscal.Retorno{CStat: 217, XMotivo: "Rejeição: NF-e não consta na base de dados da SEFAZ", Chave: k}, nil
			}
			nota := novaNFe(t, c, x, nil)
			id := nota["id"].(string)
			r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
			expect(t, r, 200)
			conferirNumeroEmUso(t, r.M(), nota["numero"].(float64))
			// A chave de 2017 não é desta nota (anterior a ela): não se consulta nem se concilia; só a nossa chave é consultada.
			if len(consultadas) != 1 || consultadas[0] != nossa {
				t.Fatalf("deveria consultar só a chave desta nota (%s): %v (antiga %s)", nossa, consultadas, antiga)
			}
			if !slices.Contains(acoesDaNota(t, c, id), "numero_em_uso_sefaz") {
				t.Fatal("a rejeição definitiva deveria ficar na auditoria")
			}
			// O número antigo nunca mais é oferecido: nem informado à mão.
			body := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
			body["numero"] = nota["numero"]
			expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, body), 422)
			// A nota pode ser emitida de novo (com o novo número) ou excluída.
			f.autorizarFn = nil
			r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
			expect(t, r, 200)
			if r.M()["status"] != "autorizada" {
				t.Fatalf("a nota com o novo número deveria ser autorizada: %s", r.Body)
			}
		})
	}
}

// Uma chave da numeração que a SEFAZ-BA aponta no formato dela (sem "chNFe:"), do mês desta nota e autorizada: segue para a
// conciliação (adotar ou desistir), como o 539 com "chNFe:".
func TestFiscalRejeicao539FormatoBAComChaveAtualVaiParaConciliacao(t *testing.T) {
	f := novoRoteiro()
	var outra string
	_, c, x := cenarioEmissao(t, "Numero em uso conciliar BA", comRoteiro(f), false)
	f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		outra = chaveNumeracao(t, n, n.Emissao, "99999999")
		nossa := chaveNumeracao(t, n, n.Emissao, n.CodigoNumerico)
		f.consultarFn = func(k string) (fiscal.Retorno, error) {
			if k == outra {
				return fiscal.Retorno{CStat: 100, Chave: k, Protocolo: "135260000000999"}, nil
			}
			return fiscal.Retorno{CStat: 217, Chave: k}, nil
		}
		return fiscal.Retorno{CStat: 539, XMotivo: motivo539BA(outra, nossa)}, nil
	}
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	n := lerNotaJSON(t, c, id)
	dv, _ := n["divergencia"].(map[string]any)
	if n["emissao_incerta"] != true || dv == nil || dv["chave_sefaz"] != outra {
		t.Fatalf("a nota deveria esperar a conciliação com a chave %s: %v", outra, n)
	}
}

// A nota que já ficou parada (539 sem chave e a consulta da própria chave falhou na hora) se resolve depois: a consulta que volta 217
// a libera, e então ela pode ser excluída; pelo «Conciliar › desistir», a mesma confirmação vale.
func TestFiscalNotaParadaApos539SeResolveComConsulta217(t *testing.T) {
	for _, via := range []string{"consultar", "desistir"} {
		t.Run(via, func(t *testing.T) {
			f := novoRoteiro()
			_, c, x := cenarioEmissao(t, "Numero em uso parada "+via, comRoteiro(f), false)
			f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
				return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso"}, nil
			}
			f.consultarFn = func(string) (fiscal.Retorno, error) { return fiscal.Retorno{}, errors.New("timeout na consulta") }
			nota := novaNFe(t, c, x, nil)
			id := nota["id"].(string)
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
			n := esperaIncerta(t, c, id, x, "539 sem confirmação")
			if n["cstat"] != float64(539) {
				t.Fatalf("a nota deveria guardar o 539: %v", n)
			}
			// Enquanto a SEFAZ não confirma, desistir é recusado e a nota continua parada.
			if via == "desistir" {
				expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "desistir"}), 409)
				esperaIncerta(t, c, id, x, "desistir sem confirmação")
			}
			f.consultarFn = nil // 217: não consta na base da SEFAZ
			var final map[string]any
			if via == "consultar" {
				r := c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil)
				expect(t, r, 200)
				if r.M()["atualizada"] != true {
					t.Fatalf("a consulta 217 deveria resolver a nota: %s", r.Body)
				}
				final = lerNotaJSON(t, c, id)
			} else {
				r := c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "desistir"})
				expect(t, r, 200)
				if o := r.M()["orientacao"].(string); !strings.Contains(o, textoNumeroEmUso) {
					t.Fatalf("a orientação deveria falar da numeração: %s", o)
				}
				final = r.M()["nota"].(map[string]any)
			}
			conferirNumeroEmUso(t, final, nota["numero"].(float64))
			r := c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{id}})
			expect(t, r, 200)
			if r.M()["afetadas"] != float64(1) {
				t.Fatalf("a nota liberada deveria poder ser excluída: %s", r.Body)
			}
		})
	}
}

// Uma nota incerta por outro motivo (sem 539) não é liberada por um 217: o lote pode ainda estar em processamento.
func TestFiscalConsulta217NaoLiberaNotaIncertaSem539(t *testing.T) {
	f := novoRoteiro()
	_, c, x := cenarioEmissao(t, "Numero em uso sem 539", comRoteiro(f), false)
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) { return fiscal.Retorno{}, errors.New("timeout no envio") }
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	esperaIncerta(t, c, id, x, "timeout")
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 200)
	esperaIncerta(t, c, id, x, "depois do 217")
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "desistir"}), 409)
}

// Revisão da X-52: uma consulta (ou «desistir») atrasada que recebe o 217 não renumera a nota que outro fluxo já resolveu enquanto
// ela esperava a SEFAZ: a nota mudou de chave (novo envio) ou deixou de estar parada no 539.
func TestFiscalConsulta217AtrasadaNaoRenumeraNotaJaResolvida(t *testing.T) {
	for _, caso := range []struct{ nome, sql string }{
		{"outra chave", `UPDATE notas_fiscais SET chave = left(chave, 35) || '87654321' || right(chave, 1) WHERE id = $1`},
		{"já resolvida", `UPDATE notas_fiscais SET emissao_incerta = false, cstat = 204 WHERE id = $1`},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			f := novoRoteiro()
			h, c, x := cenarioEmissao(t, "Numero em uso corrida "+caso.nome, comRoteiro(f), false)
			f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
				return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso"}, nil
			}
			f.consultarFn = func(string) (fiscal.Retorno, error) { return fiscal.Retorno{}, errors.New("timeout na consulta") }
			nota := novaNFe(t, c, x, nil)
			id := nota["id"].(string)
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
			esperaIncerta(t, c, id, x, "539 sem confirmação")
			// Enquanto a consulta espera a SEFAZ, a nota é resolvida por outro caminho; o 217 chega depois.
			f.consultarFn = func(k string) (fiscal.Retorno, error) {
				if _, err := h.db.Sys.Exec(context.Background(), caso.sql, id); err != nil {
					t.Error(err)
				}
				return fiscal.Retorno{CStat: 217, XMotivo: "Rejeição: NF-e não consta na base de dados da SEFAZ", Chave: k}, nil
			}
			antes := lerNotaJSON(t, c, id)
			r := c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil)
			if r.Status == 200 && r.M()["atualizada"] == true {
				t.Fatalf("a consulta atrasada não deveria mudar a nota: %s", r.Body)
			}
			depois := lerNotaJSON(t, c, id)
			if depois["numero"] != nota["numero"] || depois["chave"] == "" || depois["chave"] == nil {
				t.Fatalf("a nota foi renumerada por uma consulta atrasada: antes %v, depois %v", antes, depois)
			}
			if slices.Contains(acoesDaNota(t, c, id), "numero_em_uso_sefaz") {
				t.Fatal("a consulta atrasada não deveria consumir o número")
			}
		})
	}
}

// Revisão da X-52: a NFC-e que volta 539 + 217 recebe outro número sem a marca de «tentativa normal enviada»: o novo número nunca foi
// à SEFAZ e não pode virar candidato a substituição por contingência.
func TestFiscalNFCe539LiberaSemMarcaDeEnvioNormal(t *testing.T) {
	f := novoRoteiro()
	h, c, x := cenarioEmissao(t, "Numero em uso NFCe", comRoteiro(f), false)
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso"}, nil
	}
	f.consultarFn = func(k string) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 217, XMotivo: "Rejeição: NF-e não consta na base de dados da SEFAZ", Chave: k}, nil
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"csc": "12345678901234567890123456789012"})), 200)
	corpo := notaBody(x, "Venda balcão", nil, "2", "20")
	corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": "40.00"}}
	r := c.do("POST", "/v1/fiscal/nfce", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	numero := r.M()["numero"].(float64)
	r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	expect(t, r, 200)
	conferirNumeroEmUso(t, r.M(), numero)
	var marcada bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT normal_enviada_em IS NOT NULL FROM notas_fiscais WHERE id = $1`, id).Scan(&marcada); err != nil {
		t.Fatal(err)
	}
	if marcada {
		t.Fatal("o novo número não foi enviado: normal_enviada_em deveria ficar vazio")
	}
}

// Revisão da X-52: a nota já enviada com o mesmo número e outra chave (rejeitada, corrigida e enviada de novo, com outro cNF) só tem o
// número liberado pelo 539 + 217 se a SEFAZ também não tiver a chave anterior. Se tiver (ou a consulta falhar), o 539 pode ser nosso.
func TestFiscal539NaoLiberaNumeroComEnvioAnteriorDeOutraChave(t *testing.T) {
	f := novoRoteiro()
	_, c, x := cenarioEmissao(t, "Numero em uso envio anterior", comRoteiro(f), false)
	var primeira string
	f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		primeira = chaveNumeracao(t, n, n.Emissao, n.CodigoNumerico)
		return fiscal.Retorno{CStat: 225, XMotivo: "Rejeição: Falha no Schema XML"}, nil
	}
	nota := novaNFe(t, c, x, nil)
	id := nota["id"].(string)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	if n := lerNotaJSON(t, c, id); n["status"] != "rejeitada" {
		t.Fatalf("a primeira tentativa deveria ser rejeitada: %d %s / %v", r.Status, r.Body, n)
	}
	f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		if chaveNumeracao(t, n, n.Emissao, n.CodigoNumerico) == primeira {
			t.Fatal("o novo envio deveria ter outra chave")
		}
		return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso"}, nil
	}
	// A SEFAZ diz ter a primeira chave (consulta 100 sem XML aproveitável não importa aqui: basta não ser 217).
	f.consultarFn = func(k string) (fiscal.Retorno, error) {
		if k == primeira {
			return fiscal.Retorno{CStat: 999, XMotivo: "Rejeição: erro não catalogado", Chave: k}, nil
		}
		return fiscal.Retorno{CStat: 217, XMotivo: "Rejeição: NF-e não consta na base de dados da SEFAZ", Chave: k}, nil
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	n := lerNotaJSON(t, c, id)
	if n["emissao_incerta"] != true || len(n["chave"].(string)) != 44 || n["editavel"] != false || n["numero"] != nota["numero"] || slices.Contains(acoesDaNota(t, c, id), "numero_em_uso_sefaz") {
		t.Fatalf("o número não pode ser liberado enquanto a chave anterior não for confirmada ausente: %v", n)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["atualizada"] == true {
		t.Fatalf("a consulta também não deveria liberar: %s", r.Body)
	}
	// Confirmada a ausência da chave anterior, a consulta libera o número.
	f.consultarFn = nil
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil)
	expect(t, r, 200)
	conferirNumeroEmUso(t, lerNotaJSON(t, c, id), nota["numero"].(float64))
}
