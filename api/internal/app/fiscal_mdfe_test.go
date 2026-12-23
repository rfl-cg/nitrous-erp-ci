package app_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
)

// MDFE-01: MDF-e da carga de entrega. O emissor simulado cobre o fluxo inteiro (como a NF-e); o motor de verdade (XSD oficial,
// assinatura, SOAP) é exercitado contra um SVRS falso. Nada vai à SEFAZ real.

type cenarioMDFe struct {
	cenarioEntrega
	h *harness
}

// cenarioMDFeNovo monta a empresa com a loja fiscal (SP), a carga de duas vendas com NF-e autorizada e um veículo cadastrado.
func cenarioMDFeNovo(t *testing.T, nome string) (cenarioMDFe, string, string) {
	t.Helper()
	h := setup(t)
	k := novoCenarioEntrega(t, h, nome)
	expect(t, k.c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET cpf = '52998224725' WHERE id = $1`, k.diegoFunc); err != nil {
		t.Fatal(err)
	}
	m := cenarioMDFe{k, h}
	v1, v2 := k.venda(t), k.venda(t)
	m.nota(t, v1, 1, "3550308", "São Paulo", "SP")
	m.nota(t, v2, 2, "3509502", "Campinas", "SP")
	rv := k.c.do("POST", "/v1/entregas/veiculos", veiculoMDFe("ABC1D23"))
	expect(t, rv, 201)
	veiculo := rv.M()["id"].(string)
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "veiculo_id": veiculo, "paradas": []map[string]any{{"pedido_id": v1}, {"pedido_id": v2}}})
	expect(t, r, 201)
	carga := r.M()["id"].(string)
	expect(t, k.diego.do("PUT", "/v1/entregas/"+carga+"/separacao", map[string]any{"conferida_papel": true}), 200)
	return m, carga, veiculo
}

func veiculoMDFe(placa string) map[string]any {
	return map[string]any{"placa": placa, "uf": "SP", "tara_kg": 1800, "capacidade_kg": 1200, "tipo_rodado": "05", "tipo_carroceria": "02"}
}

func chaveNFeDeTeste(n int) string {
	base := fmt.Sprintf("3526111122233300018155001%09d1%08d", n, 20000000+n)
	dv, _ := sefaz.DigitoVerificador(base)
	return fmt.Sprintf("%s%d", base, dv)
}

// nota grava uma NF-e autorizada ligada à venda (o fluxo de emitir a NF-e tem os seus próprios testes).
func (m cenarioMDFe) nota(t *testing.T, pedido string, n int, codMun, cidade, uf string) string {
	t.Helper()
	chave := chaveNFeDeTeste(n)
	dest := fmt.Sprintf(`{"nome":"Cliente %d","documento":"11444777000161","codigo_municipio":"%s","cidade":"%s","uf":"%s"}`, n, codMun, cidade, uf)
	if _, err := m.h.db.Sys.Exec(context.Background(), `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, serie, numero, origem, status, pedido_id, destinatario, total, chave, token, autorizada_em)
		SELECT gen_random_uuid(), tenant_id, loja_id, 55, 1, $2::int, 'venda', 'autorizada', id, $3::jsonb, 31.20, $4, md5(random()::text || $2::int::text), now() FROM pedidos WHERE id = $1`, pedido, 9000+n, dest, chave); err != nil {
		t.Fatal(err)
	}
	return chave
}

func (m cenarioMDFe) emitir(t *testing.T, carga, veiculo string, extra map[string]any) resp {
	t.Helper()
	b := map[string]any{"entrega_id": carga, "peso_kg": "25,5"}
	if veiculo != "" {
		b["veiculo_id"] = veiculo
	}
	for k, v := range extra {
		b[k] = v
	}
	return m.c.do("POST", "/v1/fiscal/mdfe", b)
}

func TestMDFeSimuladoFluxoCompleto(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe Fluxo")
	m.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})

	// veículo: validação e duplicidade
	expect(t, m.c.do("POST", "/v1/entregas/veiculos", veiculoMDFe("12")), 422)
	expect(t, m.c.do("POST", "/v1/entregas/veiculos", veiculoMDFe("ABC1D23")), 409)
	bad := veiculoMDFe("DEF1G23")
	bad["renavam"] = "123"
	expect(t, m.c.do("POST", "/v1/entregas/veiculos", bad), 422)

	// preparo: as duas NF-e, uma por município, e o entregador como condutor
	var pre notas.MDFePreparo
	r := m.c.do("GET", "/v1/fiscal/mdfe/preparo?entrega_id="+carga, nil)
	expect(t, r, 200)
	r.JSON(&pre)
	if len(pre.Notas) != 2 || len(pre.Pendencias) != 0 || pre.UFFim != "SP" || pre.CondutorCPF != "52998224725" || pre.Ambiente != 2 || len(pre.Veiculos) != 1 || pre.ValorCarga != "62.40" {
		t.Fatalf("preparo: %+v", pre)
	}

	// sem peso nos itens e sem informar: recusa com o campo
	r = m.emitir(t, carga, veiculo, map[string]any{"peso_kg": ""})
	expect(t, r, 422)
	// veículo inexistente
	expect(t, m.emitir(t, carga, "00000000-0000-4000-8000-000000000000", nil), 422)

	// emissão: autorizada (simulada), homologação, numeração própria, itens por município
	r = m.emitir(t, carga, "", map[string]any{"lacres": []string{"L1"}}) // sem veiculo_id: usa o veículo da carga
	expect(t, r, 201)
	var d notas.MDFeDocumento
	r.JSON(&d)
	if d.Status != "autorizado" || !d.Simulado || d.Ambiente != 2 || d.Numero != 1 || d.Serie != 1 || len(d.Chave) != 44 || d.Chave[20:22] != "58" || d.QtdNFe != 2 ||
		len(d.Itens) != 2 || d.Placa != "ABC1D23" || len(d.Condutores) != 1 || d.PesoKG != "25.5000" || d.PodeCancelarAte == nil || d.Protocolo == "" {
		t.Fatalf("MDF-e: %+v", d)
	}
	// uma carga só tem um MDF-e ativo
	expect(t, m.emitir(t, carga, veiculo, nil), 409)

	// lista, detalhe, XML e DAMDFE
	var pg notas.MDFePagina
	m.c.do("GET", "/v1/fiscal/mdfe?status=autorizado&q=ABC1D23", nil).JSON(&pg)
	if pg.Total != 1 || pg.Items[0].ID != d.ID || pg.Items[0].EntregaNumero == nil {
		t.Fatalf("lista: %+v", pg)
	}
	var vazio notas.MDFePagina
	m.c.do("GET", "/v1/fiscal/mdfe?status=encerrado", nil).JSON(&vazio)
	if vazio.Total != 0 {
		t.Fatal("filtro de status")
	}
	pdf := m.c.do("GET", "/v1/fiscal/mdfe/"+d.ID.String()+"/damdfe", nil)
	expect(t, pdf, 200)
	if !strings.HasPrefix(string(pdf.Body), "%PDF") {
		t.Fatal("DAMDFE não é PDF")
	}
	x := m.c.do("GET", "/v1/fiscal/mdfe/"+d.ID.String()+"/xml", nil)
	expect(t, x, 200)
	if !strings.Contains(string(x.Body), "<mdfeProc") || !strings.Contains(string(x.Body), d.Chave) {
		t.Fatalf("XML: %s", x.Body)
	}

	// inclusão de condutor: 110114, sequencial; repetir o mesmo CPF é recusado
	r = m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/condutores", map[string]any{"nome": "Pedro Alves", "cpf": "111.444.777-35"})
	expect(t, r, 200)
	r.JSON(&d)
	if len(d.Condutores) != 2 || len(d.Eventos) != 1 || d.Eventos[0].Tipo != "110114" || !d.Eventos[0].Aceito {
		t.Fatalf("condutor: %+v", d)
	}
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/condutores", map[string]any{"nome": "Pedro Alves", "cpf": "11144477735"}), 409)
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/condutores", map[string]any{"nome": "X", "cpf": "123"}), 422)

	// consulta (simulada) mantém autorizado
	r = m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizado" {
		t.Fatal(r.M())
	}

	// encerramento no último município (padrão) e depois nada mais vale
	r = m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/encerrar", map[string]any{})
	expect(t, r, 200)
	d = notas.MDFeDocumento{} // zera: pode_cancelar_ate vem omitido depois de encerrar e o JSON não apaga o valor antigo
	r.JSON(&d)
	if d.Status != "encerrado" || d.ProtocoloEncerramento == "" || d.EncerradoEm == nil || d.PodeCancelarAte != nil {
		t.Fatalf("encerrado: %+v", d)
	}
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/encerrar", map[string]any{}), 409)
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/cancelar", map[string]any{"justificativa": "Manifesto emitido por engano na carga"}), 409)

	// encerrado, a carga aceita outro manifesto (numeração segue: 2)
	r = m.emitir(t, carga, veiculo, nil)
	expect(t, r, 201)
	var d2 notas.MDFeDocumento
	r.JSON(&d2)
	if d2.Numero != 2 {
		t.Fatalf("numeração: %d", d2.Numero)
	}
	// cancelamento: justificativa curta é recusada; dentro do prazo cancela
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d2.ID.String()+"/cancelar", map[string]any{"justificativa": "curta"}), 422)
	r = m.c.do("POST", "/v1/fiscal/mdfe/"+d2.ID.String()+"/cancelar", map[string]any{"justificativa": "Manifesto emitido por engano na carga"})
	expect(t, r, 200)
	r.JSON(&d2)
	if d2.Status != "cancelado" || d2.ProtocoloCancelamento == "" || d2.CanceladoEm == nil {
		t.Fatalf("cancelado: %+v", d2)
	}
	// depois do prazo de 24 horas só o encerramento
	r = m.emitir(t, carga, veiculo, nil)
	expect(t, r, 201)
	var d3 notas.MDFeDocumento
	r.JSON(&d3)
	if _, err := m.h.db.Sys.Exec(context.Background(), `UPDATE mdfe_documentos SET autorizado_em = now() - interval '25 hours' WHERE id = $1`, d3.ID); err != nil {
		t.Fatal(err)
	}
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d3.ID.String()+"/cancelar", map[string]any{"justificativa": "Manifesto emitido por engano na carga"}), 409)

	// a auditoria registra o que aconteceu
	var n int
	m.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'mdfe' AND acao IN ('criado','autorizado','encerramento','cancelamento')`).Scan(&n)
	if n < 4 {
		t.Fatalf("auditoria: %d", n)
	}
}

func TestMDFeRegrasDaCarga(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe Regras")
	m.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})

	// uma venda sem NF-e autorizada impede o manifesto, com o número da venda
	v3 := m.venda(t)
	r := m.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": m.diegoFunc, "paradas": []map[string]any{{"pedido_id": v3}}})
	expect(t, r, 201)
	semNota := r.M()["id"].(string)
	expect(t, m.diego.do("PUT", "/v1/entregas/"+semNota+"/separacao", map[string]any{"conferida_papel": true}), 200)
	r = m.emitir(t, semNota, veiculo, nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "não tem NF-e autorizada") {
		t.Fatalf("motivo: %s", r.Body)
	}
	var pre notas.MDFePreparo
	m.c.do("GET", "/v1/fiscal/mdfe/preparo?entrega_id="+semNota, nil).JSON(&pre)
	if len(pre.Pendencias) != 1 {
		t.Fatalf("pendências: %+v", pre)
	}

	// carga ainda separando
	v4 := m.venda(t)
	m.nota(t, v4, 4, "3550308", "São Paulo", "SP")
	r = m.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": m.diegoFunc, "paradas": []map[string]any{{"pedido_id": v4}}})
	expect(t, r, 201)
	expect(t, m.emitir(t, r.M()["id"].(string), veiculo, nil), 422)

	// reboque que não é reboque, condutor sem CPF e CPF inválido
	expect(t, m.emitir(t, carga, veiculo, map[string]any{"reboque_ids": []string{veiculo}}), 422)
	expect(t, m.emitir(t, carga, veiculo, map[string]any{"condutor_nome": "Maria", "condutor_cpf": "123"}), 422)
	if _, err := m.h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET cpf = NULL WHERE id = $1`, m.diegoFunc); err != nil {
		t.Fatal(err)
	}
	r = m.emitir(t, carga, veiculo, nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "CPF") {
		t.Fatalf("motivo: %s", r.Body)
	}
	// o condutor avulso resolve, com reboque cadastrado
	rb := m.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "XYZ-9876", "uf": "SP", "tara_kg": 900, "capacidade_kg": 3000, "tipo_carroceria": "01", "reboque": true})
	expect(t, rb, 201)
	r = m.emitir(t, carga, veiculo, map[string]any{"condutor_nome": "Maria Souza", "condutor_cpf": "529.982.247-25", "reboque_ids": []string{rb.M()["id"].(string)}})
	expect(t, r, 201)
	var d notas.MDFeDocumento
	r.JSON(&d)
	if len(d.Reboques) != 1 || d.Reboques[0] != "XYZ9876" || d.Condutores[0].Nome != "Maria Souza" {
		t.Fatalf("avulso: %+v", d)
	}
	// um veículo de reboque não pode ser a tração
	expect(t, m.emitir(t, semNota, rb.M()["id"].(string), nil), 422)

	// a loja configurada em produção continua emitindo em homologação (ambiente 2) e o manifesto simulado vem marcado
	cfg := configBody(map[string]any{"nfe": map[string]any{"ambiente": 1, "serie": 1, "ultimo": 0, "icms_fora_base_piscofins": false, "danfe_simplificado": false, "info_complementar": ""}})
	expect(t, m.c.do("PUT", "/v1/fiscal/config", cfg), 200)
	m.c.do("GET", "/v1/fiscal/mdfe/"+d.ID.String(), nil).JSON(&d)
	if d.Ambiente != 2 {
		t.Fatal("ambiente do MDF-e")
	}

	// permissões: o entregador (só entregas) não vê nem emite
	expect(t, m.diego.do("GET", "/v1/fiscal/mdfe", nil), 403)
	expect(t, m.diego.do("POST", "/v1/fiscal/mdfe", map[string]any{"entrega_id": carga, "veiculo_id": veiculo}), 403)

	// veículo: editar e excluir
	vid := rb.M()["id"].(string)
	expect(t, m.c.do("PUT", "/v1/entregas/veiculos/"+vid, map[string]any{"placa": "XYZ9876", "uf": "BA", "tara_kg": 950, "capacidade_kg": 3100, "reboque": true, "ativo": false}), 200)
	expect(t, m.c.do("DELETE", "/v1/entregas/veiculos/"+vid, nil), 204)
	expect(t, m.c.do("DELETE", "/v1/entregas/veiculos/"+vid, nil), 404)
}

func TestMDFeSimuladoRejeicao(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe Rejeicao")
	m.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})
	cfg := configBody(map[string]any{"razao_social": "Mercado SIMULAR REJEICAO MDFE Ltda"})
	expect(t, m.c.do("PUT", "/v1/fiscal/config", cfg), 200)
	r := m.emitir(t, carga, veiculo, nil)
	expect(t, r, 422)
	var pg notas.MDFePagina
	m.c.do("GET", "/v1/fiscal/mdfe", nil).JSON(&pg)
	if pg.Total != 1 || pg.Items[0].Status != "rejeitado" || pg.Items[0].CStat == nil || *pg.Items[0].CStat != 539 {
		t.Fatalf("rejeitado: %+v", pg)
	}
	// rejeitado não bloqueia nova emissão (e o número da rejeitada não se repete)
	expect(t, m.c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	r = m.emitir(t, carga, veiculo, nil)
	expect(t, r, 201)
	if r.M()["numero"].(float64) != 2 {
		t.Fatalf("numeração: %v", r.M()["numero"])
	}
}

// svrsFalsoApp é um SVRS de mentira (HTTPS) para o motor de verdade: lê a mensagem, confere o que importa e responde.
type svrsFalsoApp struct {
	mu       sync.Mutex
	cstat    int
	chamadas []string
	enviado  []byte
}

func (f *svrsFalsoApp) handler(t *testing.T) http.HandlerFunc {
	// o recebimento é o meio-dia de hoje (relógio fixo do teste): o prazo de 24 h do cancelamento corre a partir dele
	recebido := relogioFixo(t).Format(time.RFC3339)
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		d := etree.NewDocument()
		if err := d.ReadFromBytes(b); err != nil {
			t.Error(err)
			return
		}
		var msg *etree.Element
		var walk func(e *etree.Element)
		walk = func(e *etree.Element) {
			if e.Tag == "mdfeDadosMsg" {
				msg = e
			}
			for _, c := range e.ChildElements() {
				walk(c)
			}
		}
		walk(d.Root())
		ws := strings.TrimPrefix(msg.SelectAttrValue("xmlns", ""), "http://www.portalfiscal.inf.br/mdfe/wsdl/")
		f.mu.Lock()
		defer f.mu.Unlock()
		f.chamadas = append(f.chamadas, ws)
		res := ""
		switch ws {
		case "MDFeRecepcaoSinc":
			f.enviado = []byte(strings.TrimSpace(msg.Text()))
			chave := chaveDoEnvio(t, f.enviado)
			if f.cstat == 100 {
				res = fmt.Sprintf(`<retMDFe xmlns="http://www.portalfiscal.inf.br/mdfe" versao="3.00"><tpAmb>2</tpAmb><cUF>35</cUF><verAplic>RS</verAplic><cStat>100</cStat><xMotivo>Autorizado o uso do MDF-e</xMotivo><protMDFe versao="3.00"><infProt><tpAmb>2</tpAmb><verAplic>RS</verAplic><chMDFe>%s</chMDFe><dhRecbto>%s</dhRecbto><nProt>135260000000777</nProt><cStat>100</cStat><xMotivo>Autorizado o uso do MDF-e</xMotivo></infProt></protMDFe></retMDFe>`, chave, recebido)
			} else {
				res = fmt.Sprintf(`<retMDFe xmlns="http://www.portalfiscal.inf.br/mdfe" versao="3.00"><tpAmb>2</tpAmb><cUF>35</cUF><verAplic>RS</verAplic><cStat>%d</cStat><xMotivo>Rejeicao: teste do servidor falso</xMotivo></retMDFe>`, f.cstat)
			}
		case "MDFeRecepcaoEvento":
			ev := d.FindElement("//eventoMDFe/infEvento")
			if ev == nil {
				t.Errorf("sem evento: %s", b)
				return
			}
			res = fmt.Sprintf(`<retEventoMDFe xmlns="http://www.portalfiscal.inf.br/mdfe" versao="3.00"><infEvento><tpAmb>2</tpAmb><verAplic>RS</verAplic><cOrgao>35</cOrgao><cStat>135</cStat><xMotivo>Evento registrado e vinculado a MDF-e</xMotivo><chMDFe>%s</chMDFe><tpEvento>%s</tpEvento><nSeqEvento>%s</nSeqEvento><nProt>135260000000888</nProt></infEvento></retEventoMDFe>`,
				ev.SelectElement("chMDFe").Text(), ev.SelectElement("tpEvento").Text(), ev.SelectElement("nSeqEvento").Text())
		case "MDFeConsNaoEnc":
			item := ""
			switch cnpj := d.FindElement("//consMDFeNaoEnc/CNPJ").Text(); cnpj {
			case cnpjLoja:
				item = "<infMDFe><chMDFe>" + chaveDoEnvio(t, f.enviado) + "</chMDFe></infMDFe>"
			case cnpjLojaBMDFe:
			default:
				t.Errorf("CNPJ inesperado: %s", cnpj)
			}
			res = `<retConsMDFeNaoEnc xmlns="http://www.portalfiscal.inf.br/mdfe" versao="3.00"><tpAmb>2</tpAmb><verAplic>RS</verAplic><cStat>111</cStat><xMotivo>Consulta realizada</xMotivo>` + item + `</retConsMDFeNaoEnc>`
		case "MDFeConsulta":
			ch := d.FindElement("//consSitMDFe/chMDFe").Text()
			res = fmt.Sprintf(`<retConsSitMDFe xmlns="http://www.portalfiscal.inf.br/mdfe" versao="3.00"><tpAmb>2</tpAmb><verAplic>RS</verAplic><cStat>100</cStat><xMotivo>Autorizado</xMotivo><cUF>35</cUF><protMDFe versao="3.00"><infProt><tpAmb>2</tpAmb><verAplic>RS</verAplic><chMDFe>%s</chMDFe><dhRecbto>%s</dhRecbto><nProt>135260000000777</nProt><cStat>100</cStat><xMotivo>Autorizado</xMotivo></infProt></protMDFe></retConsSitMDFe>`, ch, recebido)
		default:
			t.Errorf("serviço inesperado: %s", ws)
		}
		w.Header().Set("Content-Type", "application/soap+xml")
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body>%s</s:Body></s:Envelope>`, res)
	}
}

func chaveDoEnvio(t *testing.T, envio []byte) string {
	t.Helper()
	raw, _ := base64.StdEncoding.DecodeString(string(envio))
	zr, err := gzipLeitor(raw)
	if err != nil {
		t.Fatal(err)
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(zr); err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(d.FindElement("//infMDFe").SelectAttrValue("Id", ""), "MDFe")
}

const cnpjLojaBMDFe = "11444777000161"

func instalarA1MDFe(t *testing.T, c *client, cnpj string) {
	t.Helper()
	senha := "senha-do-emissor-91"
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpj, senha)), "senha": senha}), 200)
}

func (m cenarioMDFe) configurarSVRS(t *testing.T, f *svrsFalsoApp) {
	t.Helper()
	srv := httptest.NewUnstartedServer(f.handler(t))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	raizes := x509.NewCertPool()
	raizes.AddCert(srv.Certificate())
	urls := map[string]string{"MDFeNaoEncerr": srv.URL, "MDFeAutorizacao": srv.URL, "MDFeConsulta": srv.URL, "MDFeEvento": srv.URL}
	m.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{URLsMDFe: urls, RaizesMDFe: raizes})
}

// O motor de verdade (XML oficial validado pelo XSD, assinatura com o A1 do cofre, SOAP/mTLS) contra o SVRS falso.
func TestMDFeMotorSefazContraServidorFalso(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe Motor")
	instalarA1MDFe(t, m.c, cnpjLoja)
	f := &svrsFalsoApp{cstat: 539}
	m.configurarSVRS(t, f)

	// rejeição da SEFAZ: o manifesto fica «rejeitado» com cStat e motivo
	r := m.emitir(t, carga, veiculo, nil)
	expect(t, r, 422)
	var pg notas.MDFePagina
	m.c.do("GET", "/v1/fiscal/mdfe", nil).JSON(&pg)
	if pg.Total != 1 || pg.Items[0].Status != "rejeitado" || !strings.Contains(pg.Items[0].Motivo, "Rejeicao") || pg.Items[0].Simulado {
		t.Fatalf("rejeitado: %+v", pg)
	}

	// autorização: o XML assinado passou no XSD oficial antes de sair; o mdfeProc guardado traz o protocolo
	f.cstat = 100
	r = m.emitir(t, carga, veiculo, nil)
	expect(t, r, 201)
	var d notas.MDFeDocumento
	r.JSON(&d)
	if d.Status != "autorizado" || d.Protocolo != "135260000000777" || d.Numero != 2 || d.Simulado || d.Ambiente != 2 {
		t.Fatalf("autorizado: %+v", d)
	}
	x := m.c.do("GET", "/v1/fiscal/mdfe/"+d.ID.String()+"/xml", nil)
	if !strings.Contains(string(x.Body), "<mdfeProc") || !strings.Contains(string(x.Body), "<Signature") || !strings.Contains(string(x.Body), "<qrCodMDFe>") {
		t.Fatalf("XML: %s", x.Body)
	}
	if pdf := m.c.do("GET", "/v1/fiscal/mdfe/"+d.ID.String()+"/damdfe", nil); pdf.Status != 200 || !strings.HasPrefix(string(pdf.Body), "%PDF") {
		t.Fatal("DAMDFE")
	}

	// consulta, condutor, encerramento e cancelamento (de outra carga) pelo mesmo motor
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/consultar", nil), 200)
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/condutores", map[string]any{"nome": "Pedro Alves", "cpf": "11144477735"}), 200)
	r = m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/encerrar", map[string]any{"uf": "SP", "municipio_codigo": "3509502"})
	expect(t, r, 200)
	if r.M()["status"] != "encerrado" || r.M()["protocolo_encerramento"] != "135260000000888" {
		t.Fatal(r.M())
	}
	// município de outra UF no encerramento é barrado antes de ir à SEFAZ
	r = m.emitir(t, carga, veiculo, nil)
	expect(t, r, 201)
	id2 := r.M()["id"].(string)
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+id2+"/encerrar", map[string]any{"uf": "BA", "municipio_codigo": "3509502"}), 422)
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+id2+"/cancelar", map[string]any{"justificativa": "Manifesto emitido por engano na carga"}), 200)

	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.chamadas {
		if c != "MDFeRecepcaoSinc" && c != "MDFeRecepcaoEvento" && c != "MDFeConsulta" {
			t.Fatalf("serviço: %s", c)
		}
	}
}

func TestIsolamentoMDFe(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe Isola A")
	instalarA1MDFe(t, m.c, cnpjLoja)
	m.configurarSVRS(t, &svrsFalsoApp{cstat: 100})
	r := m.emitir(t, carga, veiculo, nil)
	expect(t, r, 201)
	id := r.M()["id"].(string)

	b, _ := m.h.empresa("MDFe Isola B")
	var pg notas.MDFePagina
	b.do("GET", "/v1/fiscal/mdfe", nil).JSON(&pg)
	if pg.Total != 0 {
		t.Fatal("B viu MDF-e da A")
	}
	expect(t, b.do("GET", "/v1/fiscal/mdfe/"+id, nil), 404)
	expect(t, b.do("POST", "/v1/fiscal/mdfe/"+id+"/consultar", nil), 404)
	expect(t, b.do("GET", "/v1/fiscal/mdfe/"+id+"/damdfe", nil), 404)
	expect(t, b.do("PUT", "/v1/entregas/veiculos/"+veiculo, veiculoMDFe("ZZZ9A99")), 404)
	// a rota não leva id: a empresa B (com fiscal.mdfe.ver, como todo administrador) consulta o próprio CNPJ e não recebe nada da A
	const rota = "/v1/fiscal/mdfe/nao-encerrados"
	ra := m.c.do("GET", rota, nil)
	expect(t, ra, 200)
	var aLista, bLista notas.MDFeNaoEncerrados
	ra.JSON(&aLista)
	if len(aLista.Itens) != 1 || aLista.Itens[0].LocalID == nil || aLista.Itens[0].LocalID.String() != id {
		t.Fatalf("A deveria ver o próprio manifesto: %s", ra.Body)
	}
	expect(t, b.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"cnpj": cnpjLojaBMDFe})), 200)
	instalarA1MDFe(t, b, cnpjLojaBMDFe)
	ne := b.do("GET", rota, nil)
	expect(t, ne, 200)
	ne.JSON(&bLista)
	if bLista.Itens == nil || len(bLista.Itens) != 0 {
		t.Fatalf("esperava lista vazia para B: %s", ne.Body)
	}
	expect(t, b.do("GET", "/v1/fiscal/mdfe/preparo?entrega_id="+carga, nil), 404)

	ctx := context.Background()
	var tenantB, lojaB string
	m.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'MDFe Isola B'`).Scan(&tenantB)
	m.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	// FK composta: a empresa B não pode apontar para a carga, o veículo ou o manifesto da A
	var err error
	_, err = m.h.db.Sys.Exec(ctx, `INSERT INTO mdfe_documentos (tenant_id, loja_id, entrega_id, serie, numero, uf_inicio, uf_fim, placa, codigo_numerico, peso_kg, valor_carga, qtd_nfe)
		VALUES ($1, $2, $3, 1, 99, 'SP', 'SP', 'AAA0A00', '12345678', 1, 1, 1)`, tenantB, lojaB, carga)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da carga deveria barrar: %v", err)
	}
	_, err = m.h.db.Sys.Exec(ctx, `INSERT INTO mdfe_eventos (tenant_id, mdfe_id, tipo, sequencia, aceito) VALUES ($1, $2, '110112', 1, true)`, tenantB, id)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do manifesto deveria barrar: %v", err)
	}
	for _, tabela := range []string{"mdfe_documentos", "mdfe_itens", "mdfe_eventos"} {
		var n int
		if err := m.h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPMDFe(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe MCP")
	m.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})
	regrasMCP(t, m.c, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	s := m.h.sessaoMCPNome(t, m.c, "Agente MDF-e", "mcp:read", "mcp:write")
	ctx := context.Background()
	texto := textoMCP
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_mdfe", Arguments: map[string]any{"entrega_id": carga, "veiculo_id": veiculo, "peso_kg": "20"}})
	if res.IsError || !strings.Contains(texto(res), `"status":"autorizado"`) {
		t.Fatalf("emitir_mdfe: %s", texto(res))
	}
	id := strings.Split(strings.Split(texto(res), `"id":"`)[1], `"`)[0]
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_mdfe", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(texto(res), `"status":"autorizado"`) {
		t.Fatalf("consultar_mdfe: %s", texto(res))
	}
	// segunda emissão da mesma carga: erro do service (conflito), como na API
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_mdfe", Arguments: map[string]any{"entrega_id": carga, "veiculo_id": veiculo, "peso_kg": "20"}})
	if !res.IsError {
		t.Fatalf("emitir_mdfe repetido: %s", texto(res))
	}
	// só leitura não emite
	sl := m.h.sessaoMCPNome(t, m.c, "Leitor", "mcp:read")
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_mdfe", Arguments: map[string]any{"entrega_id": carga, "veiculo_id": veiculo}}); err == nil && !res.IsError {
		t.Fatal("chave só de leitura emitiu")
	}
}

func gzipLeitor(b []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// Regras da revisão: veículo e condutor da carga, percurso por UFs vizinhas, placa com manifesto aberto, NF-e em outro manifesto,
// loja diferente e consulta de não encerrados.
func TestMDFeVeiculoPercursoEAlertas(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe Revisao")
	m.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})

	// o entregador padrão do veículo é o condutor (CPF próprio), e o preparo sugere o percurso
	outro := m.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Bruno Motorista", "cpf": "11144477735", "lojas": []string{m.loja}, "acesso": map[string]any{"permitir": false}})
	expect(t, outro, 201)
	expect(t, m.c.do("PUT", "/v1/entregas/veiculos/"+veiculo, map[string]any{"placa": "ABC1D23", "uf": "SP", "tara_kg": 1800, "capacidade_kg": 1200, "entregador_id": outro.M()["id"]}), 200)
	var pre notas.MDFePreparo
	m.c.do("GET", "/v1/fiscal/mdfe/preparo?entrega_id="+carga, nil).JSON(&pre)
	if pre.VeiculoID == nil || pre.VeiculoID.String() != veiculo || len(pre.Percurso) != 0 || pre.Veiculos[0].CondutorNome != "Bruno Motorista" || !pre.Veiculos[0].FiscalOK {
		t.Fatalf("preparo: %+v", pre)
	}
	// percurso informado que não anda por UFs vizinhas é recusado; UF final sem divisa pede o caminho
	r := m.emitir(t, carga, "", map[string]any{"uf_fim": "BA", "percurso_ufs": []string{"RJ"}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "divisa") {
		t.Fatalf("percurso: %s", r.Body)
	}
	expect(t, m.emitir(t, carga, "", map[string]any{"uf_fim": "BA"}), 201) // sem percurso: o caminho mais curto (SP → MG → BA)
	var pg notas.MDFePagina
	m.c.do("GET", "/v1/fiscal/mdfe", nil).JSON(&pg)
	d := pg.Items[0]
	if d.UFFim != "BA" || len(d.Condutores) != 1 || d.Condutores[0].Nome != "Bruno Motorista" {
		t.Fatalf("manifesto: %+v", d)
	}

	// outra carga com a mesma placa: bloqueia, oferecendo encerrar o aberto
	v5 := m.venda(t)
	m.nota(t, v5, 5, "3550308", "São Paulo", "SP")
	rc := m.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": m.diegoFunc, "veiculo_id": veiculo, "paradas": []map[string]any{{"pedido_id": v5}}})
	expect(t, rc, 201)
	c2 := rc.M()["id"].(string)
	expect(t, m.diego.do("PUT", "/v1/entregas/"+c2+"/separacao", map[string]any{"conferida_papel": true}), 200)
	r = m.emitir(t, c2, "", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Encerre") || !strings.Contains(string(r.Body), "ABC1D23") {
		t.Fatalf("placa aberta: %s", r.Body)
	}
	// depois de encerrar o primeiro, a placa fica livre
	expect(t, m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/encerrar", map[string]any{"uf": "BA", "municipio_codigo": "2927408"}), 200)
	expect(t, m.emitir(t, c2, "", nil), 201)

	// veículo sem dados fiscais (tara e capacidade) não emite
	sem := m.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "SEM1A23"})
	expect(t, sem, 201)
	v6 := m.venda(t)
	m.nota(t, v6, 6, "3550308", "São Paulo", "SP")
	r3 := m.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": m.diegoFunc, "veiculo_id": sem.M()["id"], "paradas": []map[string]any{{"pedido_id": v6}}})
	expect(t, r3, 201)
	expect(t, m.diego.do("PUT", "/v1/entregas/"+r3.M()["id"].(string)+"/separacao", map[string]any{"conferida_papel": true}), 200)
	r = m.emitir(t, r3.M()["id"].(string), "", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "dados fiscais") {
		t.Fatalf("dados fiscais: %s", r.Body)
	}

	// consulta de não encerrados: só alerta (no simulado, nada foi consultado)
	var ne notas.MDFeNaoEncerrados
	rn := m.c.do("GET", "/v1/fiscal/mdfe/nao-encerrados", nil)
	expect(t, rn, 200)
	rn.JSON(&ne)
	if !ne.Simulado || ne.Aviso == "" || ne.Itens == nil {
		t.Fatalf("não encerrados: %+v", ne)
	}
}

// A NF-e que já está num manifesto ativo de outra carga bloqueia a emissão, com o número do manifesto.
func TestMDFeNFeEmOutroManifesto(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe NFe Duplicada")
	m.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})
	expect(t, m.emitir(t, carga, veiculo, nil), 201)
	// outra carga com a venda da primeira NF-e (a venda saiu da carga e voltou numa nova)
	var pedido string
	m.h.db.Sys.QueryRow(context.Background(), `SELECT pedido_id::text FROM notas_fiscais WHERE chave = $1`, chaveNFeDeTeste(1)).Scan(&pedido)
	if _, err := m.h.db.Sys.Exec(context.Background(), `UPDATE entrega_paradas SET status = 'nao_entregue' WHERE entrega_id = $1`, carga); err != nil {
		t.Fatal(err)
	}
	if _, err := m.h.db.Sys.Exec(context.Background(), `UPDATE entregas SET status = 'cancelada' WHERE id = $1`, carga); err != nil {
		t.Fatal(err)
	}
	r := m.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": m.diegoFunc, "paradas": []map[string]any{{"pedido_id": pedido}}})
	expect(t, r, 201)
	c2 := r.M()["id"].(string)
	expect(t, m.diego.do("PUT", "/v1/entregas/"+c2+"/separacao", map[string]any{"conferida_papel": true}), 200)
	var pre notas.MDFePreparo
	m.c.do("GET", "/v1/fiscal/mdfe/preparo?entrega_id="+c2, nil).JSON(&pre)
	if len(pre.Pendencias) != 1 || !strings.Contains(pre.Pendencias[0], "já está no MDF-e nº 1") {
		t.Fatalf("pendências: %+v", pre.Pendencias)
	}
}

// Achados da revisão: dois «Encerrar» ao mesmo tempo gravam um evento aceito só, o reboque repetido entra uma vez e a consulta
// com cStat 217 (a SEFAZ não conhece o manifesto) rejeita o pendente, sem travar a carga, e continua reversível.
func TestMDFeCorridaDeEventosReboqueRepetidoEConsulta217(t *testing.T) {
	m, carga, veiculo := cenarioMDFeNovo(t, "MDFe Corrida")
	m.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})

	rb := veiculoMDFe("REB1A23")
	rb["reboque"] = true
	rr := m.c.do("POST", "/v1/entregas/veiculos", rb)
	expect(t, rr, 201)
	reboque := rr.M()["id"].(string)
	r := m.emitir(t, carga, veiculo, map[string]any{"reboque_ids": []string{reboque, reboque}})
	expect(t, r, 201)
	var d notas.MDFeDocumento
	r.JSON(&d)
	if len(d.Reboques) != 1 || d.Reboques[0] != "REB1A23" {
		t.Fatalf("reboques: %v", d.Reboques)
	}

	// dois «Encerrar» ao mesmo tempo: um passa, o outro perde com conflito, e só um evento aceito fica
	var wg sync.WaitGroup
	status := make([]int, 2)
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i] = m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/encerrar", map[string]any{"uf": "SP", "municipio_codigo": "3509502"}).Status
		}()
	}
	wg.Wait()
	if !(status[0] == 200 && status[1] == 409) && !(status[0] == 409 && status[1] == 200) {
		t.Fatalf("encerrar duplo: %v", status)
	}
	var n int
	if err := m.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM mdfe_eventos WHERE mdfe_id = $1 AND tipo = '110112' AND aceito`, d.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("eventos aceitos de encerramento: %d (%v)", n, err)
	}
	// o índice único barra o segundo evento aceito igual, mesmo por fora do service
	if _, err := m.h.db.Sys.Exec(context.Background(), `INSERT INTO mdfe_eventos (tenant_id, mdfe_id, tipo, sequencia, aceito) SELECT tenant_id, id, '110112', 1, true FROM mdfe_documentos WHERE id = $1`, d.ID); err == nil {
		t.Fatal("o índice único deveria barrar o segundo evento aceito")
	}

	// consulta com cStat 217: pendente (envio perdido) vira rejeitado e libera a carga; outro código deixa pendente
	r = m.emitir(t, carga, veiculo, nil)
	expect(t, r, 201)
	r.JSON(&d)
	if _, err := m.h.db.Sys.Exec(context.Background(), `UPDATE mdfe_documentos SET status = 'pendente', cstat = NULL WHERE id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}
	expect(t, m.emitir(t, carga, veiculo, nil), 409) // pendente trava a carga
	expect(t, m.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"razao_social": "Mercado SIMULAR MDFE NAO CONSTA Ltda"})), 200)
	r = m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/consultar", nil)
	expect(t, r, 200)
	var c notas.MDFeDocumento
	r.JSON(&c)
	if c.Status != "rejeitado" || c.CStat == nil || *c.CStat != 217 || !strings.Contains(c.Motivo, "217") {
		t.Fatalf("217: %+v", c)
	}
	// reversível: se a SEFAZ passa a conhecer o manifesto, a consulta o promove a autorizado
	expect(t, m.c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	r = m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/consultar", nil)
	expect(t, r, 200)
	r.JSON(&c)
	if c.Status != "autorizado" {
		t.Fatalf("promoção: %+v", c)
	}
	// 217 num manifesto já autorizado não o rejeita
	expect(t, m.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"razao_social": "Mercado SIMULAR MDFE NAO CONSTA Ltda"})), 200)
	r = m.c.do("POST", "/v1/fiscal/mdfe/"+d.ID.String()+"/consultar", nil)
	expect(t, r, 200)
	r.JSON(&c)
	if c.Status != "autorizado" {
		t.Fatalf("autorizado com 217: %+v", c)
	}
}
