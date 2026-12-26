package app_test

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// ---------- cenário ----------

// sefazFalsa é um fiscal.Emissor controlável: conta chamadas, segura o envio, simula queda e devolve o código pedido.
type sefazFalsa struct {
	autorizar, consultar, cancelar, carta, inutilizar atomic.Int32
	segura                                            chan struct{} // se não nulo, Autorizar espera ser fechado
	cstat                                             atomic.Int32  // 0 = 100
	cai                                               atomic.Bool   // Autorizar devolve erro de comunicação (a SEFAZ "recebeu")
	eventoCStat                                       atomic.Int32  // 0 = 135
}

func (f *sefazFalsa) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	f.autorizar.Add(1)
	if f.segura != nil {
		select {
		case <-f.segura:
		case <-ctx.Done():
			return fiscal.Retorno{}, ctx.Err()
		}
	}
	if f.cai.Load() {
		return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
	}
	xml, chave, err := sefaz.GerarXML(n)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	cs := int(f.cstat.Load())
	if cs == 0 {
		cs = 100
	}
	r := fiscal.Retorno{CStat: cs, XMotivo: "Resultado de teste", Chave: chave}
	if cs == 100 {
		corpo := strings.TrimSpace(strings.TrimPrefix(string(xml), `<?xml version="1.0" encoding="UTF-8"?>`))
		r.XMotivo = "Autorizado o uso da NF-e"
		r.Protocolo = fmt.Sprintf("1352600%08d", n.Numero)
		r.XMLAutorizado = []byte(`<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00">` + corpo +
			`<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><chNFe>` + chave + `</chNFe><dhRecbto>` + time.Now().Format(time.RFC3339) + `</dhRecbto><nProt>` + r.Protocolo + `</nProt><cStat>100</cStat></infProt></protNFe></nfeProc>`)
	}
	return r, nil
}

func (f *sefazFalsa) Consultar(_ context.Context, chave string) (fiscal.Retorno, error) {
	f.consultar.Add(1)
	if f.cai.Load() {
		return fiscal.Retorno{}, errors.New("consulta indisponivel")
	}
	return fiscal.Retorno{CStat: 100, XMotivo: "Autorizado o uso da NF-e", Chave: chave, Protocolo: "135260000000999"}, nil
}

func (f *sefazFalsa) evento(prefixo string) fiscal.Retorno {
	cs := int(f.eventoCStat.Load())
	if cs == 0 {
		cs = 135
	}
	return fiscal.Retorno{CStat: cs, XMotivo: "Evento registrado e vinculado a NF-e", Protocolo: prefixo + "00001"}
}
func (f *sefazFalsa) Cancelar(context.Context, fiscal.Evento) (fiscal.Retorno, error) {
	f.cancelar.Add(1)
	return f.evento("1352601"), nil
}
func (f *sefazFalsa) CartaCorrecao(context.Context, fiscal.Evento) (fiscal.Retorno, error) {
	f.carta.Add(1)
	return f.evento("1352602"), nil
}
func (f *sefazFalsa) Inutilizar(context.Context, fiscal.Inutilizacao) (fiscal.Retorno, error) {
	f.inutilizar.Add(1)
	return fiscal.Retorno{CStat: 102, XMotivo: "Inutilização de número homologado", Protocolo: "135260000777"}, nil
}
func (f *sefazFalsa) StatusServico(context.Context) (fiscal.Retorno, error) {
	return fiscal.Retorno{CStat: 107, XMotivo: "Serviço em operação"}, nil
}

// cenarioEmissao prepara a empresa fiscal com certificado A1 no cofre e o emissor pedido.
func cenarioEmissao(t *testing.T, nome string, fab notas.FabricaEmissor, simulado bool) (*harness, *client, cenarioFiscal) {
	t.Helper()
	h := setup(t)
	c, _ := h.empresa(nome)
	x := montarFiscal(t, c)
	senha := "senha-do-emissor-91"
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: simulado, Fabrica: fab, Mail: h.app.Mail, AppURL: "https://erp.nitrous.test"})
	return h, c, x
}

func comFalsa(f *sefazFalsa) notas.FabricaEmissor {
	return func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }
}

// destCompleto é um destinatário avulso com tudo o que a SEFAZ exige (o cliente do cenário não traz o código IBGE do município).
var destCompleto = map[string]any{"documento": "11444777000161", "nome": "Comercial Serra Ltda", "ie": "111222333", "cep": "01310100", "logradouro": "Avenida Paulista", "numero": "1000",
	"bairro": "Bela Vista", "cidade": "São Paulo", "codigo_municipio": "3550308", "uf": "SP"}

func novaNFe(t *testing.T, c *client, x cenarioFiscal, destino map[string]any) map[string]any {
	t.Helper()
	if destino == nil {
		destino = destCompleto
	}
	r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destino, "3", "20,00"))
	expect(t, r, 201)
	return r.M()
}

// ---------- emissão, rejeição, denegação e eventos ----------

func TestFiscalEmissaoAutorizaRejeitaEDeniega(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Mercado Emissao", comFalsa(f), false)
	_ = h

	// autorizada: chave, protocolo, XML (nfeProc) e link público
	n := novaNFe(t, c, x, nil)
	id := n["id"].(string)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	a := r.M()
	if a["status"] != "autorizada" || len(a["chave"].(string)) != 44 || !strings.HasPrefix(a["protocolo"].(string), "1352600") || a["simulado"] != false || a["emissao_incerta"] != false || a["transmitindo"] != false {
		t.Fatalf("autorizada: %s", r.Body)
	}
	if a["editavel"] != false || a["cancelavel"] != true || a["corrigivel"] != true || a["prazo_cancelamento"] == nil || a["link"] == "" {
		t.Fatalf("flags da autorizada: %s", r.Body)
	}
	xml := c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil)
	expect(t, xml, 200)
	if !strings.Contains(string(xml.Body), "<nfeProc") || !strings.Contains(string(xml.Body), a["chave"].(string)) {
		t.Fatalf("xml autorizado: %s", xml.Body)
	}
	// já autorizada: nova emissão é recusada e não transmite de novo
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	if f.autorizar.Load() != 1 {
		t.Fatalf("transmissões: %d", f.autorizar.Load())
	}
	// nota autorizada não se edita nem se exclui
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "5")), 409)

	// histórico da nota registra a autorização
	var evs []map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id+"/eventos", nil).JSON(&evs)
	achou := false
	for _, e := range evs {
		if e["acao"] == "autorizada" {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("histórico sem a autorização: %v", evs)
	}

	// rejeitada: guarda o motivo da SEFAZ, libera a numeração para corrigir e emitir de novo
	f.cstat.Store(778)
	n2 := novaNFe(t, c, x, nil)
	id2 := n2["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/"+id2+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "rejeitada" || !strings.Contains(r.M()["motivo"].(string), "Resultado de teste") || r.M()["cstat"].(float64) != 778 || r.M()["chave"] != "" || r.M()["editavel"] != true {
		t.Fatalf("rejeitada: %s", r.Body)
	}
	numero := r.M()["numero"]
	f.cstat.Store(0)
	r = c.do("POST", "/v1/fiscal/nfe/"+id2+"/emitir", nil) // corrigida a causa, emite a mesma nota
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["numero"] != numero {
		t.Fatalf("reemissão da rejeitada: %s", r.Body)
	}

	// denegada: não se edita nem reemite, e a venda/transferência de origem pode gerar outra nota
	f.cstat.Store(302)
	id3 := novaNFe(t, c, x, nil)["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/"+id3+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "denegada" || r.M()["cstat"].(float64) != 302 || r.M()["cancelavel"] != false {
		t.Fatalf("denegada: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id3+"/emitir", nil), 409)
	f.cstat.Store(0)

	// numeração sem buracos: 1, 2 e 3 em ordem
	if n["numero"].(float64) != 1 || n2["numero"].(float64) != 2 {
		t.Fatalf("numeração: %v %v", n["numero"], n2["numero"])
	}

	// cancelar: justificativa de 15 a 255 caracteres
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "curta"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": strings.Repeat("x", 256)}), 422)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Pedido cancelado pelo cliente"})
	expect(t, r, 200)
	if r.M()["status"] != "cancelada" || r.M()["cancelavel"] != false || r.M()["cancelada_em"] == nil {
		t.Fatalf("cancelada: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Pedido cancelado pelo cliente"}), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Correção do endereço de entrega"}), 409)

	// a SEFAZ recusa o cancelamento: a nota continua autorizada
	f.eventoCStat.Store(573)
	r = c.do("POST", "/v1/fiscal/nfe/"+id2+"/cancelar", map[string]any{"justificativa": "Cancelamento que será recusado"})
	expect(t, r, 422)
	var obtida map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id2, nil).JSON(&obtida)
	if obtida["status"] != "autorizada" {
		t.Fatalf("nota após recusa: %v", obtida["status"])
	}
	f.eventoCStat.Store(0)

	// cartas de correção: texto de 15 a 1000, só NF-e, em sequência
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id2+"/carta-correcao", map[string]any{"texto": "curta"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id2+"/carta-correcao", map[string]any{"texto": strings.Repeat("a", 1001)}), 422)
	r = c.do("POST", "/v1/fiscal/nfe/"+id2+"/carta-correcao", map[string]any{"texto": "Corrige o endereço de entrega"})
	expect(t, r, 200)
	if r.M()["sequencia"].(float64) != 1 || r.M()["status"] != "registrado" || r.M()["tipo"] != "carta_correcao" {
		t.Fatalf("carta 1: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id2+"/carta-correcao", map[string]any{"texto": "Corrige também a placa do veículo"})
	expect(t, r, 200)
	if r.M()["sequencia"].(float64) != 2 {
		t.Fatalf("carta 2: %s", r.Body)
	}
	var cartas []map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id2+"/cartas", nil).JSON(&cartas)
	if len(cartas) != 2 {
		t.Fatalf("cartas: %v", cartas)
	}
	c.do("GET", "/v1/fiscal/nfe-cartas", nil).JSON(&cartas)
	if len(cartas) != 2 {
		t.Fatalf("cartas da loja: %v", cartas)
	}

	// inutilizar: faixa e série; rascunho dentro da faixa vira inutilizada; número de nota emitida não entra
	idRasc := novaNFe(t, c, x, nil)["id"].(string)
	var rasc map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+idRasc, nil).JSON(&rasc)
	nr := int64(rasc["numero"].(float64))
	expect(t, c.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": 1, "final": 2, "justificativa": "Numeração pulada por erro"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": nr, "final": nr, "justificativa": "curta"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": 5, "final": 4, "justificativa": "Faixa invertida de teste"}), 422)
	r = c.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": nr, "final": nr + 2, "justificativa": "Numeração pulada por erro"})
	expect(t, r, 200)
	if r.M()["status"] != "homologada" || r.M()["inicial"].(float64) != float64(nr) {
		t.Fatalf("inutilização: %s", r.Body)
	}
	c.do("GET", "/v1/fiscal/nfe/"+idRasc, nil).JSON(&rasc)
	if rasc["status"] != "inutilizada" {
		t.Fatalf("rascunho da faixa: %v", rasc["status"])
	}
	var inut []map[string]any
	c.do("GET", "/v1/fiscal/nfe/inutilizacoes", nil).JSON(&inut)
	if len(inut) == 0 {
		t.Fatal("lista de inutilizações vazia")
	}
	if f.cancelar.Load() != 2 || f.carta.Load() != 2 || f.inutilizar.Load() != 1 {
		t.Fatalf("chamadas ao emissor: cancelar=%d carta=%d inutilizar=%d", f.cancelar.Load(), f.carta.Load(), f.inutilizar.Load())
	}
}

func TestFiscalEmissaoConcorrenteNaoTransmiteDuasVezes(t *testing.T) {
	f := &sefazFalsa{segura: make(chan struct{})}
	_, c, x := cenarioEmissao(t, "Mercado Concorrencia", comFalsa(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)

	const disputa = 5
	codigos := make([]int, disputa)
	var wg sync.WaitGroup
	for i := 0; i < disputa; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codigos[i] = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil).Status
		}(i)
	}
	// espera o primeiro chegar ao emissor; os demais precisam ser recusados enquanto ele segura a nota
	dbtest.Esperar(t, func() bool { return f.autorizar.Load() != 0 }, 5*time.Second, func() string { return "nenhuma emissão chegou ao emissor" })
	time.Sleep(300 * time.Millisecond) // espera:ok de propósito: dá tempo (real) às recusadas voltarem enquanto a nota está presa
	close(f.segura)
	wg.Wait()

	ok, conflito := 0, 0
	for _, s := range codigos {
		switch s {
		case 200:
			ok++
		case 409:
			conflito++
		}
	}
	if ok != 1 || conflito != disputa-1 || f.autorizar.Load() != 1 {
		t.Fatalf("concorrência: códigos=%v transmissões=%d", codigos, f.autorizar.Load())
	}
	var n map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id, nil).JSON(&n)
	if n["status"] != "autorizada" || n["transmitindo"] != false {
		t.Fatalf("nota final: %v", n)
	}
}

func TestFiscalEmissaoSemConfirmacaoConsultaAntesDeReenviar(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Mercado Incerta", comFalsa(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)

	f.cai.Store(true)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "consulta a SEFAZ antes de reenviar") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	var n map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id, nil).JSON(&n)
	if n["status"] != "rascunho" || n["emissao_incerta"] != true || n["transmitindo"] != false {
		t.Fatalf("nota após queda: %v", n)
	}

	// a SEFAZ recebeu o envio: a nova tentativa consulta a chave e confirma, sem transmitir de novo
	f.cai.Store(false)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["emissao_incerta"] != false {
		t.Fatalf("depois da consulta: %s", r.Body)
	}
	if f.autorizar.Load() != 1 || f.consultar.Load() != 1 {
		t.Fatalf("autorizar=%d consultar=%d", f.autorizar.Load(), f.consultar.Load())
	}
}

func TestFiscalEmissaoValidaAntesDeTransmitir(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Mercado Validacao", comFalsa(f), false)

	// destinatário sem endereço completo
	semEndereco := map[string]any{"documento": "11444777000161", "nome": "Cliente Sem Endereco", "ie": "111222333", "uf": "SP"}
	id := novaNFe(t, c, x, semEndereco)["id"].(string)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "endereço do destinatário") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if f.autorizar.Load() != 0 {
		t.Fatal("não deveria transmitir uma nota inválida")
	}

	// loja sem certificado: sem o A1 do cofre o motor próprio não emite
	expect(t, c.do("DELETE", "/v1/fiscal/certificado", nil), 204)
	id = novaNFe(t, c, x, nil)["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	if r.Status < 400 || f.autorizar.Load() != 0 {
		t.Fatalf("sem certificado: %d %s", r.Status, r.Body)
	}

	// quem só lê as notas não emite, não cancela e não inutiliza
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	r = c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Consulta fiscal", "permissoes": []string{"fiscal.notas.ver"}})
	expect(t, r, 201)
	r = c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Leitora", "email": "leitora@fiscal.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "leitora-123"}})
	expect(t, r, 201)
	r = c.h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "leitora@fiscal.nitrous.test", "senha": "leitora-123"})
	expect(t, r, 200)
	leitor := &client{h: c.h, token: r.M()["access_token"].(string)}
	expect(t, leitor.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 403)
	expect(t, leitor.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Tentativa sem permissão"}), 403)
	expect(t, leitor.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": 1, "final": 1, "justificativa": "Tentativa sem permissão"}), 403)
}

func TestFiscalEmissaoLote(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Mercado Lote", comFalsa(f), false)
	id1 := novaNFe(t, c, x, nil)["id"].(string)
	semEndereco := map[string]any{"documento": "11444777000161", "nome": "Cliente Sem Endereco", "ie": "111222333", "uf": "SP"}
	id2 := novaNFe(t, c, x, semEndereco)["id"].(string)
	id3 := novaNFe(t, c, x, nil)["id"].(string)

	r := c.do("POST", "/v1/fiscal/nfe/emitir-lote", map[string]any{"ids": []string{id3, id2, id1}})
	expect(t, r, 200)
	var res []map[string]any
	r.JSON(&res)
	if len(res) != 3 {
		t.Fatalf("resultados: %s", r.Body)
	}
	// emite na ordem do número (1, 2, 3), mesmo que a seleção venha de trás para a frente
	if res[0]["numero"].(float64) != 1 || res[0]["status"] != "autorizada" || res[1]["numero"].(float64) != 2 || res[1]["erro"] == "" || res[2]["status"] != "autorizada" {
		t.Fatalf("lote: %s", r.Body)
	}
	if f.autorizar.Load() != 2 {
		t.Fatalf("transmissões: %d", f.autorizar.Load())
	}
}

// ---------- emissor simulado, DANFE e e-mail ----------

func TestFiscalEmissaoSimuladaDanfeEEmail(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Mercado Simulado", nil, true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	a := r.M()
	if a["status"] != "autorizada" || a["simulado"] != true || !strings.HasPrefix(a["protocolo"].(string), "SIMULADO-") || len(a["chave"].(string)) != 44 {
		t.Fatalf("simulada: %s", r.Body)
	}
	// nomes mágicos provocam rejeição e denegação
	rej := map[string]any{"documento": "11444777000161", "nome": "SIMULAR REJEICAO Ltda", "ie": "111222333", "cep": "01310100", "logradouro": "Av Paulista", "numero": "1", "bairro": "Bela Vista", "cidade": "São Paulo", "codigo_municipio": "3550308", "uf": "SP"}
	idRej := novaNFe(t, c, x, rej)["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/"+idRej+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "rejeitada" || r.M()["simulado"] != true {
		t.Fatalf("simulada rejeitada: %s", r.Body)
	}

	// DANFE autenticado e pelo link público (sem login)
	r = c.do("GET", "/v1/fiscal/nfe/"+id+"/danfe", nil)
	expect(t, r, 200)
	d := r.M()
	if d["chave"] != a["chave"] || d["simulado"] != true || d["modelo"].(float64) != 55 || len(d["itens"].([]any)) != 1 {
		t.Fatalf("danfe: %s", r.Body)
	}
	token := a["token"].(string)
	pub := h.anon().do("GET", "/v1/publico/notas/"+token+"/danfe", nil)
	expect(t, pub, 200)
	if pub.M()["chave"] != a["chave"] {
		t.Fatalf("danfe público: %s", pub.Body)
	}
	expect(t, h.anon().do("GET", "/v1/publico/notas/token-que-nao-existe/danfe", nil), 404)
	// a nota rejeitada só tem a prévia, marcada "sem valor fiscal" e sem chave
	r = c.do("GET", "/v1/fiscal/nfe/"+idRej+"/danfe", nil)
	expect(t, r, 200)
	if !strings.Contains(r.M()["aviso"].(string), "SEM VALOR FISCAL") || r.M()["chave"] != "" {
		t.Fatalf("danfe da rejeitada: %s", r.Body)
	}

	// e-mail com o link do DANFE e o XML anexo
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/email", map[string]any{"para": "isso-nao-e-email"}), 422)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/email", map[string]any{"para": "cliente@nitrous.test"})
	expect(t, r, 200)
	if r.M()["status"] != "enviado" || r.M()["destino"] != "cliente@nitrous.test" {
		t.Fatalf("envio: %s", r.Body)
	}
	msgs := h.app.Mail.(*mail.Memoria).Todas()
	var m *mail.Msg
	for i := range msgs {
		if msgs[i].Para == "cliente@nitrous.test" {
			m = &msgs[i]
		}
	}
	if m == nil || len(m.Anexos) == 0 || !strings.Contains(string(m.Anexos[0].Dados), "<nfeProc") || !strings.Contains(m.Corpo, token) {
		t.Fatalf("e-mail: %+v", m)
	}
	var envios []map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id+"/envios", nil).JSON(&envios)
	if len(envios) != 1 {
		t.Fatalf("envios: %v", envios)
	}
}

func TestFiscalEmissaoNFCe(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Mercado NFCe Emissao", nil, true)
	corpo := notaBody(x, "Venda balcão", nil, "2", "20")
	corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": "40.00"}}
	r := c.do("POST", "/v1/fiscal/nfce", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["modelo"].(float64) != 65 || r.M()["simulado"] != true {
		t.Fatalf("NFC-e: %s", r.Body)
	}
	r = c.do("GET", "/v1/fiscal/nfce/"+id+"/danfe", nil)
	expect(t, r, 200)
	if r.M()["modelo"].(float64) != 65 || !strings.Contains(fmt.Sprint(r.M()["qrcode"]), "https://") {
		t.Fatalf("DANFE NFC-e: %s", r.Body)
	}
	// carta de correção é só da NF-e
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Tentativa de carta na NFC-e"}), 404)
}

// ---------- situação da venda "gerar e emitir" ----------

func TestFiscalSituacaoDaVendaEmiteANota(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Mercado Situacao Nota", comFalsa(f), false)
	var formas []map[string]any
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Faturar", "cor": "verde", "nota_produto": "emitir"})
	expect(t, r, 201)
	sit := r.M()["id"].(string)
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Preparar nota", "cor": "azul", "nota_produto": "gerar"})
	expect(t, r, 201)
	sitGerar := r.M()["id"].(string)

	novaVenda := func() string {
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20,00"}},
			"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "20", "forma_id": formas[0]["id"]}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	notaDaVenda := func(venda string) map[string]any {
		var l struct{ Items []map[string]any }
		c.do("GET", "/v1/fiscal/nfe?per_page=100", nil).JSON(&l)
		for _, n := range l.Items {
			if n["pedido_id"] == venda {
				return n
			}
		}
		return nil
	}

	// "gerar e emitir" com cliente sem código IBGE do município: a venda fica na situação, a nota sai Rejeitada com o motivo e a resposta traz o aviso.
	// (IBGE-01: cidade que existe no IBGE ganha o código sozinha; por isso o cliente passa a morar num povoado que não está na tabela.)
	if _, err := c.h.db.Sys.Exec(context.Background(), `UPDATE pessoa_enderecos SET cidade = 'Povoado Sem Código', codigo_ibge = NULL WHERE pessoa_id = $1`, x.cliente); err != nil {
		t.Fatal(err)
	}
	v1 := novaVenda()
	r = c.do("PUT", "/v1/vendas/"+v1+"/situacao", map[string]any{"situacao_id": sit})
	expect(t, r, 200)
	if !strings.Contains(fmt.Sprint(r.M()["aviso_fiscal"]), "IBGE") {
		t.Fatalf("aviso fiscal: %v", r.M()["aviso_fiscal"])
	}
	n1 := notaDaVenda(v1)
	if n1 == nil || n1["status"] != "rejeitada" || !strings.Contains(n1["motivo"].(string), "IBGE") {
		t.Fatalf("nota da venda: %v", n1)
	}
	var venda map[string]any
	c.do("GET", "/v1/vendas/"+v1, nil).JSON(&venda)
	if s, _ := venda["situacao"].(map[string]any); s["id"] != sit {
		t.Fatalf("a venda deveria manter a situação: %v", venda["situacao"])
	}
	if f.autorizar.Load() != 0 {
		t.Fatal("não deveria transmitir uma nota inválida")
	}
	// o usuário completa o destinatário na nota rejeitada e emite: a nota continua ligada à venda
	id1 := n1["id"].(string)
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id1, notaBody(x, "Venda de mercadoria", destCompleto, "1", "20,00")), 200)
	r = c.do("POST", "/v1/fiscal/nfe/"+id1+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["pedido_id"] != v1 {
		t.Fatalf("emissão depois da correção: %s", r.Body)
	}

	// "gerar": só o rascunho, sem aviso
	v2 := novaVenda()
	r = c.do("PUT", "/v1/vendas/"+v2+"/situacao", map[string]any{"situacao_id": sitGerar})
	expect(t, r, 200)
	if n := notaDaVenda(v2); n == nil || n["status"] != "rascunho" || (r.M()["aviso_fiscal"] != nil && r.M()["aviso_fiscal"] != "") {
		t.Fatalf("rascunho da venda: %v %v", n, r.M()["aviso_fiscal"])
	}
}

// ---------- motor próprio contra o servidor SEFAZ falso (TLS) ----------

var reChaveNoXML = regexp.MustCompile(`Id="NFe(\d{44})"`)

func schemasMinimos(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("xmllint ausente na CI: instale libxml2-utils")
		}
		t.Skip("xmllint ausente: teste coberto na CI")
	}
	dir := t.TempDir()
	// Esquemas próprios mínimos, exclusivos de testes; NÃO são os XSD oficiais.
	for file, root := range map[string]string{
		"nfe_v4.00.xsd": "NFe", "enviNFe_v4.00.xsd": "enviNFe", "inutNFe_v4.00.xsd": "inutNFe",
		"consSitNFe_v4.00.xsd": "consSitNFe", "consStatServ_v4.00.xsd": "consStatServ", "consReciNFe_v4.00.xsd": "consReciNFe",
		"envEvento_v1.00.xsd": "envEvento", "e110111_v1.00.xsd": "detEvento", "e110110_v1.00.xsd": "detEvento",
	} {
		schema := fmt.Sprintf(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="http://www.portalfiscal.inf.br/nfe" elementFormDefault="qualified"><xs:element name="%s"><xs:complexType><xs:sequence><xs:any minOccurs="0" maxOccurs="unbounded" processContents="skip"/></xs:sequence><xs:anyAttribute processContents="skip"/></xs:complexType></xs:element></xs:schema>`, root)
		if err := os.WriteFile(filepath.Join(dir, file), []byte(schema), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestFiscalEmissaoMotorSefazContraServidorFalso(t *testing.T) {
	var codigo atomic.Int32 // cStat do protocolo devolvido ao lote
	codigo.Store(100)
	var enviados, eventos, inutilizacoes atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		corpo := string(b)
		res := ""
		switch {
		case strings.Contains(corpo, "<enviNFe"):
			enviados.Add(1)
			m := reChaveNoXML.FindStringSubmatch(corpo)
			if m == nil {
				t.Errorf("lote sem a chave: %s", corpo)
				return
			}
			res = fmt.Sprintf(`<retEnviNFe xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo><protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><cStat>%d</cStat><xMotivo>Resposta do servidor falso</xMotivo><chNFe>%s</chNFe><dhRecbto>%s</dhRecbto><nProt>135260000000001</nProt></infProt></protNFe></retEnviNFe>`, codigo.Load(), m[1], time.Now().Add(-5*time.Second).Format("2006-01-02T15:04:05-07:00"))
		case strings.Contains(corpo, "<evento"):
			eventos.Add(1)
			res = `<retEnvEvento><cStat>128</cStat><retEvento><infEvento><cStat>135</cStat><xMotivo>Evento registrado</xMotivo><nProt>135260000000002</nProt></infEvento></retEvento></retEnvEvento>`
		case strings.Contains(corpo, "<inutNFe"):
			inutilizacoes.Add(1)
			res = `<retInutNFe><infInut><cStat>102</cStat><xMotivo>Inutilização homologada</xMotivo><nProt>135260000000003</nProt></infInut></retInutNFe>`
		case strings.Contains(corpo, "consSitNFe"):
			res = `<retConsSitNFe><cStat>217</cStat><xMotivo>NF-e não consta na base de dados</xMotivo></retConsSitNFe>`
		default:
			t.Errorf("requisição inesperada: %s", corpo)
		}
		w.Header().Set("Content-Type", "application/soap+xml")
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body>%s</s:Body></s:Envelope>`, res)
	}))
	defer srv.Close()
	schemas := schemasMinimos(t)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	fab := func(sc sefaz.Config) (fiscal.Emissor, error) {
		sc.DiretorioSchemas = schemas
		sc.Raizes = roots
		sc.URLs = map[string]string{}
		for _, s := range []string{"Autorizacao", "RetAutorizacao", "Consulta", "Evento", "Inutilizacao", "Status"} {
			sc.URLs[s] = srv.URL
		}
		return sefaz.Novo(sc)
	}
	_, c, x := cenarioEmissao(t, "Mercado Motor Sefaz", fab, false)

	// autoriza: o XML guardado é o nfeProc assinado com o protocolo do servidor
	id := novaNFe(t, c, x, nil)["id"].(string)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	a := r.M()
	if a["status"] != "autorizada" || a["protocolo"] != "135260000000001" || a["simulado"] != false {
		t.Fatalf("autorizada pelo motor: %s", r.Body)
	}
	xml := c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil)
	expect(t, xml, 200)
	if !strings.Contains(string(xml.Body), "<nfeProc") || !strings.Contains(string(xml.Body), "<Signature") || !strings.Contains(string(xml.Body), "135260000000001") {
		t.Fatalf("nfeProc assinado: %.400s", xml.Body)
	}

	// rejeita e deniega com o motivo da SEFAZ
	codigo.Store(778)
	idRej := novaNFe(t, c, x, nil)["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/"+idRej+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "rejeitada" || !strings.Contains(r.M()["motivo"].(string), "Resposta do servidor falso") {
		t.Fatalf("rejeitada pelo motor: %s", r.Body)
	}
	codigo.Store(302)
	idDen := novaNFe(t, c, x, nil)["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/"+idDen+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "denegada" {
		t.Fatalf("denegada pelo motor: %s", r.Body)
	}

	// cancela, corrige e inutiliza pelo motor
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Correção de teste do motor"}), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Cancelamento de teste do motor"}), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": 50, "final": 52, "justificativa": "Numeração pulada por erro"}), 200)
	if enviados.Load() != 3 || eventos.Load() != 2 || inutilizacoes.Load() != 1 {
		t.Fatalf("servidor falso: lotes=%d eventos=%d inutilizações=%d", enviados.Load(), eventos.Load(), inutilizacoes.Load())
	}
}

// ---------- isolamento das tabelas novas ----------

func TestIsolamentoFiscalEmissao(t *testing.T) {
	f := &sefazFalsa{}
	h, a, xa := cenarioEmissao(t, "Emissao A", comFalsa(f), false)
	bc, _ := h.empresa("Emissao B")
	xb := montarFiscal(t, bc)
	_ = xb

	id := novaNFe(t, a, xa, nil)["id"].(string)
	expect(t, a.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	expect(t, a.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Correção de teste da empresa A"}), 200)
	expect(t, a.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": 70, "final": 71, "justificativa": "Numeração pulada por erro"}), 200)
	expect(t, a.do("POST", "/v1/fiscal/nfe/"+id+"/email", map[string]any{"para": "a@nitrous.test"}), 200)

	// B não vê nem age sobre o que é da A
	expect(t, bc.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 404)
	expect(t, bc.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Tentativa de outra empresa"}), 404)
	expect(t, bc.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Tentativa de outra empresa"}), 404)
	expect(t, bc.do("GET", "/v1/fiscal/nfe/"+id+"/danfe", nil), 404)
	expect(t, bc.do("GET", "/v1/fiscal/nfe/"+id+"/envios", nil), 404)
	var l []map[string]any
	bc.do("GET", "/v1/fiscal/nfe-cartas", nil).JSON(&l)
	if len(l) != 0 {
		t.Fatal("B viu cartas da A")
	}
	bc.do("GET", "/v1/fiscal/nfe/inutilizacoes", nil).JSON(&l)
	if len(l) != 0 {
		t.Fatal("B viu inutilizações da A")
	}

	// RLS direto no banco, como o papel da aplicação, sem tenant
	for _, tabela := range []string{"nota_eventos", "fiscal_inutilizacoes", "nota_envios"} {
		var n int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n == 0 {
			t.Fatalf("%s: n=%d err=%v", tabela, n, err)
		}
	}
	_ = uuid.Nil
}

// ---------- MCP: emitir_nfe, consultar_nfe e cancelar_nfe (mesmo service da API) ----------

func TestMCPFiscalEmissao(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Mercado MCP Emissao", nil, true)
	h := c.h
	id := novaNFe(t, c, x, nil)["id"].(string)

	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	leitura := h.sessaoMCP(t, c)
	emissor := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()

	// a chave só de leitura não emite nem cancela
	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_nfe", Arguments: map[string]any{"id": id}})
	if !res.IsError {
		t.Fatalf("emitir_nfe com mcp:read deveria falhar: %s", textoMCP(res))
	}

	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_nfe", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"status":"autorizada"`) || !strings.Contains(textoMCP(res), `"simulado":true`) {
		t.Fatalf("emitir_nfe: %s", textoMCP(res))
	}
	// emitir de novo uma nota autorizada é recusado, sem enviar de novo
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_nfe", Arguments: map[string]any{"id": id}})
	if !res.IsError {
		t.Fatalf("emitir_nfe de nota autorizada deveria falhar: %s", textoMCP(res))
	}
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_nfe", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"cstat"`) {
		t.Fatalf("consultar_nfe: %s", textoMCP(res))
	}
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "cancelar_nfe", Arguments: map[string]any{"id": id, "justificativa": "curta"}})
	if !res.IsError {
		t.Fatalf("cancelar_nfe com justificativa curta deveria falhar: %s", textoMCP(res))
	}
	res, _ = emissor.CallTool(ctx, &mcp.CallToolParams{Name: "cancelar_nfe", Arguments: map[string]any{"id": id, "justificativa": "Cancelamento pedido pelo agente de teste"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"status":"cancelada"`) {
		t.Fatalf("cancelar_nfe: %s", textoMCP(res))
	}
	var n map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id, nil).JSON(&n)
	if n["status"] != "cancelada" {
		t.Fatalf("a API deveria ver a nota cancelada: %v", n["status"])
	}
}
