package app_test

// X-09c: conciliação da nota que ficou aguardando porque a SEFAZ já tem a numeração com OUTRA chave (539): desistir
// (adotar o XML da outra chave é a X-09d: fiscal_adocao_test.go).

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
)

// divergente é a SEFAZ roteirizada que, ao receber a nota, responde 539 apontando a chave X (outro cNF) e a confirma na consulta.
type divergente struct {
	h         *harness
	c         *client
	x         cenarioFiscal
	f         *sefazRoteiro
	id        string
	outra     string // chave X
	protocolo string
}

func novoDivergente(t *testing.T, nome string, cstatOutra int) *divergente {
	t.Helper()
	d := &divergente{f: novoRoteiro()}
	d.h, d.c, d.x = cenarioEmissao(t, nome, comRoteiro(d.f), false)
	d.f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		n.CodigoNumerico = "99999999"
		r := autorizadaDe(n)
		d.outra, d.protocolo = r.Chave, r.Protocolo
		d.f.consultarFn = func(k string) (fiscal.Retorno, error) {
			if k != d.outra {
				return fiscal.Retorno{CStat: 217, Chave: k}, nil
			}
			return fiscal.Retorno{CStat: cstatOutra, Chave: k, Protocolo: d.protocolo}, nil
		}
		return fiscal.Retorno{CStat: 539, XMotivo: "Duplicidade [chNFe:" + d.outra + "]"}, nil
	}
	d.id = novaNFe(t, d.c, d.x, nil)["id"].(string)
	return d
}

// emitirDivergente envia a nota e confere o estado de espera: 409, divergência com a chave X, cstat 539 e nota travada.
func (d *divergente) emitirDivergente(t *testing.T) map[string]any {
	t.Helper()
	r := d.c.do("POST", "/v1/fiscal/nfe/"+d.id+"/emitir", nil)
	expect(t, r, 409)
	n := lerNotaJSON(t, d.c, d.id)
	dv, _ := n["divergencia"].(map[string]any)
	if n["status"] != "rascunho" || n["emissao_incerta"] != true || n["cstat"] != float64(539) || dv == nil || dv["chave_sefaz"] != d.outra {
		t.Fatalf("a nota deveria esperar a conciliação com a chave %s e cstat 539: %v", d.outra, n)
	}
	return n
}

func (d *divergente) conciliar(acao string) resp {
	return d.c.do("POST", "/v1/fiscal/nfe/"+d.id+"/conciliar", map[string]any{"acao": acao})
}

func acoesDaNota(t *testing.T, c *client, id string) []string {
	t.Helper()
	var evs []map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id+"/eventos", nil).JSON(&evs)
	var out []string
	for _, e := range evs {
		out = append(out, e["acao"].(string))
	}
	return out
}

func TestFiscalConciliarNotaDenegadaDaSefazDizQueNaoHaOQueCancelar(t *testing.T) {
	d := novoDivergente(t, "Mercado Conciliar Denegada", 302)
	r := d.c.do("POST", "/v1/fiscal/nfe/"+d.id+"/emitir", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "denegou a chave "+d.outra) || strings.Contains(string(r.Body), "autorizou") {
		t.Fatalf("a mensagem deveria dizer que a SEFAZ denegou a outra chave: %s", r.Body)
	}
	n := lerNotaJSON(t, d.c, d.id)
	if dv := n["divergencia"].(map[string]any); dv["denegada"] != true || !strings.Contains(n["motivo"].(string), "denegou") {
		t.Fatalf("a divergência deveria ser de uma chave denegada: %v", n)
	}
	r = d.conciliar("desistir")
	expect(t, r, 200)
	if o := r.M()["orientacao"].(string); !strings.Contains(o, "denegada") || strings.Contains(o, "Cancele a chave") {
		t.Fatalf("a orientação deveria dizer que nota denegada não se cancela: %s", o)
	}
}

func TestFiscalConciliarDesistirDevolveANotaEditavelEOrientaCancelar(t *testing.T) {
	d := novoDivergente(t, "Mercado Conciliar Desistir", 100)
	d.emitirDivergente(t)

	r := d.conciliar("desistir")
	expect(t, r, 200)
	n := r.M()["nota"].(map[string]any)
	if n["status"] != "rejeitada" || n["chave"] != "" || n["emissao_incerta"] != false || n["editavel"] != true || n["cstat"] != float64(539) || n["divergencia"] != nil {
		t.Fatalf("a nota deveria voltar rejeitada e editável: %s", r.Body)
	}
	if o := r.M()["orientacao"].(string); !strings.Contains(o, d.outra) || !strings.Contains(strings.ToLower(o), "cancele a chave") {
		t.Fatalf("a orientação deveria mandar cancelar a chave %s: %s", d.outra, o)
	}
	if !slices.Contains(acoesDaNota(t, d.c, d.id), "conciliada_desistida") {
		t.Fatal("a desistência deveria ficar na auditoria")
	}
	// já resolvida: não há o que conciliar de novo, e o número pode ser trocado
	expect(t, d.conciliar("desistir"), 409)
	numero := int(n["numero"].(float64)) + 50
	body := notaBody(d.x, "Venda de mercadoria", destCompleto, "3", "20,00")
	body["numero"] = numero
	expect(t, d.c.do("PUT", "/v1/fiscal/nfe/"+d.id, body), 200)
}

func TestFiscalConciliarSoServeParaNotaAguardandoConciliacao(t *testing.T) {
	f := novoRoteiro()
	_, c, x := cenarioEmissao(t, "Mercado Conciliar Estado", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	// rascunho que nunca foi enviado
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "desistir"}), 409)
	// ação que não existe; adotar existe (X-09d), mas só serve para nota aguardando conciliação: rascunho que nunca foi enviado dá 409
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "apagar"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "adotar"}), 409)
	// nota autorizada
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "desistir"}), 409)
	// sem divergência registrada (aguardando por outro motivo)
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 204, XMotivo: "Rejeição: Duplicidade de NF-e"}, nil
	}
	id2 := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id2+"/emitir", nil), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id2+"/conciliar", map[string]any{"acao": "desistir"}), 409)
}

// O UPDATE do chaveDivergente confere a situação da nota: se ela mudou durante o envio, nada é sobrescrito.
func TestFiscalChaveDivergenteNaoSobrescreveNotaQueMudou(t *testing.T) {
	d := novoDivergente(t, "Mercado Divergente Mudou", 100)
	inner := d.f.autorizarFn
	d.f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		if _, err := d.h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET status='inutilizada' WHERE id=$1`, d.id); err != nil {
			t.Error(err)
		}
		return inner(n)
	}
	r := d.c.do("POST", "/v1/fiscal/nfe/"+d.id+"/emitir", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "mudou de situação") {
		t.Fatalf("o aviso deveria dizer que a nota mudou: %s", r.Body)
	}
	var cstat *int
	var status string
	if err := d.h.db.Sys.QueryRow(context.Background(), `SELECT status, cstat FROM notas_fiscais WHERE id=$1`, d.id).Scan(&status, &cstat); err != nil {
		t.Fatal(err)
	}
	if status != "inutilizada" || cstat != nil {
		t.Fatalf("a nota inutilizada não podia ser mexida: %s %v", status, cstat)
	}
	if slices.Contains(acoesDaNota(t, d.c, d.id), "chave_divergente") {
		t.Fatal("sem alteração, sem auditoria de divergência")
	}
}

// M2: o nfeProc remontado a partir do XML guardado é conferido antes de gravar, mesmo quando o retorno não traz o nfeProc.
func TestFiscalConsultaNaoRemontaProcDeXMLGuardadoDeOutraChave(t *testing.T) {
	f := novoRoteiro()
	h, c, x := cenarioEmissao(t, "Mercado Proc Remontado", comRoteiro(f), false)
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 204, XMotivo: "Rejeição: Duplicidade de NF-e"}, nil
	}
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	chave := lerNotaJSON(t, c, id)["chave"].(string)

	// o XML guardado na reserva é de outra chave (cNF diferente): o protocolo da chave da nota não pode ser colado nele
	outra := chave[:35] + "77777777" + chave[43:]
	guardado := `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe` + outra + `" versao="4.00"><ide><cNF>77777777</cNF></ide></infNFe></NFe>`
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET xml_enviado=$2 WHERE id=$1`, id, guardado); err != nil {
		t.Fatal(err)
	}
	f.consultarFn = func(k string) (fiscal.Retorno, error) { return confirmada(k), nil }
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 409)
	esperaNenhumProcGravado(t, h, id)
	if n := lerNotaJSON(t, c, id); n["divergencia"] == nil || n["cstat"] != float64(539) {
		t.Fatalf("a divergência deveria ficar registrada para conciliar: %v", n)
	}
}

func TestMCPConciliarNFeUsaOMesmoService(t *testing.T) {
	d := novoDivergente(t, "Mercado MCP Conciliar", 100)
	d.emitirDivergente(t)
	regrasMCP(t, d.c, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	leitura := d.c.h.sessaoMCP(t, d.c)
	emissor := d.c.h.sessaoMCP(t, d.c, "mcp:read", "mcp:write")

	ctx := context.Background()
	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "conciliar_nfe", Arguments: map[string]any{"id": d.id, "acao": "desistir"}})
	if res == nil || !res.IsError {
		t.Fatal("conciliar_nfe muda a nota: uma chave só de leitura não pode chamá-la")
	}
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "conciliar_nfe", Arguments: map[string]any{"id": d.id, "acao": "adotar"}})
	if res != nil && !res.IsError {
		t.Fatalf("conciliar_nfe não adota (só a sessão de uma pessoa, X-09d): %+v", res)
	}
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "conciliar_nfe", Arguments: map[string]any{"id": d.id, "acao": "desistir"}})
	if res == nil || res.IsError || !strings.Contains(textoMCP(res), `"status":"rejeitada"`) {
		t.Fatalf("conciliar_nfe desistir: %+v", res)
	}
	if n := lerNotaJSON(t, d.c, d.id); n["status"] != "rejeitada" || n["emissao_incerta"] != false {
		t.Fatalf("a nota deveria ter desistido da numeração: %v", n)
	}
}
